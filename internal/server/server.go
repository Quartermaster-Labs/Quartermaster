package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/backends"
	"github.com/quartermaster-labs/quartermaster/internal/chain"
	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/hub"
	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/logmon"
	"github.com/quartermaster-labs/quartermaster/internal/peimports"
	"github.com/quartermaster-labs/quartermaster/internal/perf"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/router"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
	"github.com/quartermaster-labs/quartermaster/internal/update"
)

// updateRepo is the GitHub repo (owner/name) the auto-updater polls for
// releases. Defined in internal/update because the first-run wizard fetches the
// binary from the same place, and the two must not drift apart.
const updateRepo = update.Repo

// Server owns the HTTP mux, cross-cutting middleware, and the local/peer model
// dispatch. It supersedes router.Server: it builds the local and peer routers
// directly and dispatches between them itself.
type Server struct {
	// cfg is the live config, swapped atomically by ApplyConfig on a hot reload.
	// Every reader snapshots it once via config() so a concurrent swap can't tear
	// a multi-field read. The whole point of the live reload is that this Server
	// (its SSE streams, metrics history, slotCache, background goroutines) OUTLIVES
	// a config change — only the config pointer and the cfg-derived handler swap.
	cfg atomic.Pointer[config.Config]

	muxlog      *logmon.Monitor
	proxylog    *logmon.Monitor
	upstreamlog *logmon.Monitor

	perf *perf.Monitor
	// systemVramMB is the idle system VRAM floor (MiB) on the largest GPU: the
	// min used-VRAM observed across the MOST RECENT idle stretch (a run of perf
	// samples with zero models running). Sampled by a background goroutine off
	// the perf monitor so it's captured even when no dashboard tab is open, and
	// surfaced in /api/performance for the UI gauge. 0 = never observed a long
	// enough idle stretch yet. See trackSystemVram.
	systemVramMB atomic.Int64

	// vramGuard publishes the live VRAM ceiling the router admits against and
	// sheds idle models under foreign GPU pressure. nil until WireDynamicOffload
	// runs (hand-written -config, or a build with no perf monitor).
	vramGuard *vramGuard
	// demotion checks each loaded model for VRAM that Windows quietly placed in
	// system memory, and holds that much back on its next placement
	// (vramdemotion.go). nil until WireDynamicOffload runs; every method is
	// nil-safe for the readers that run without it.
	demotion *demotionTracker
	// strataSpawns holds each Strata spawn's free-VRAM reading (model id ->
	// strataSpawnRecord) until the load is ready and recorded (strataloads.go).
	strataSpawns sync.Map
	// offloadSettings is the autogen Settings the spawn-time offload guard and
	// the vramGuard size against (targetVramGB, overheads, minGpuFraction, the
	// oomGuard* knobs). Held behind a pointer, NOT captured by value in the
	// closures, because the dashboard can edit these while we run: a settings
	// save rewrites the sidecar, regenerates config.yaml and hot-reloads, and
	// UpdateOffloadSettings re-publishes the merged file here so the next spawn
	// plans against the new budget. Captured by value, every load after a target
	// change was still sized against the target the process STARTED with —
	// raising it in the UI changed the baked config but not the live guard, which
	// then re-planned a fitting model down to a fraction of its layers and
	// refused it on the minGpuFraction floor. nil until WireDynamicOffload runs.
	offloadSettings atomic.Pointer[autogen.Settings]
	inflight        *inflightCounter
	metrics         *metricsMonitor
	backendMetrics  *backendMetricsMonitor
	slotCache       *slotCache
	promptCanon     *promptCanon
	build           BuildInfo

	local router.LocalRouter
	peer  router.Router

	// listenerModels maps a listen address to the set of real model IDs it
	// exposes. Empty when no listeners are configured (single --listen mode).
	// Swapped atomically by ApplyConfig (per-listener scoping refreshes live).
	// See listener.go.
	listenerModels atomic.Pointer[map[string]map[string]bool]

	// handler is the fully-wrapped request handler (mux + global middleware),
	// rebuilt and swapped atomically by routes() on each reload so cfg-derived
	// middleware (auth/filters/scoping) tracks the live config without dropping
	// in-flight requests or long-lived SSE streams.
	handler atomic.Pointer[http.Handler]

	// admin gates the unauthenticated admin surface (dashboard, ops, config
	// editor) by remote address, so binding a LAN/tailnet address exposes the
	// inference API without handing out model control. Set once at startup via
	// SetAdminAccess, before serving. See admin.go.
	admin adminAccess

	// backends downloads and manages inference-server builds from their upstream
	// GitHub releases (the Settings → Backends tab). Always non-nil; installs are
	// only registered into the config when autogen is also set. See backendsapi.go.
	backends *backends.Manager

	// hub browses model hubs and downloads model files into the models folder
	// (the Models → Browse tab). Always non-nil; a download only lands somewhere
	// useful when autogen is also set, since that is what knows the models root.
	// See hubapi.go.
	hub *hub.Manager

	// autogen, when set, enables the UI model-config endpoints (cogwheel
	// override editor + variant creation). nil when the server was not started
	// with -generate. See configapi.go.
	autogen *AutogenAdmin

	// runningApp is the process-level configuration actually in force (ports,
	// remote access, update polling), so the settings page can show which saved
	// values are still waiting on a restart. Written once by main via
	// SetRunningApp before serving; read-only afterwards.
	runningApp RunningApp

	// videoJobs tracks in-flight async video renders (sd-server's job API).
	// It is what makes GET /sdcpp/v1/jobs/{id} routable at all (a job path names
	// no model) and it owns each job's scheduler lease. See videojobs.go.
	videoJobs *videoJobs

	// machines links this server to the user's other ones (machines.go). nil when
	// main did not set it up, as in tests.
	machines *link.Manager
	auto     autoRouter // autoroute.go

	// variantMu serializes minting of synthetic per-request model variants
	// (X-QM-Backend, ?ctx=N). Each mint is a read-modify-ApplyConfig cycle over
	// the whole config, so without it two concurrent first-requests would each
	// start from a stale snapshot and the later write would drop the earlier
	// variant. See variant.go.
	variantMu sync.Mutex

	// updater polls GitHub releases for a newer build (Windows release builds
	// only). shutdownHook, when set, triggers a graceful process shutdown so the
	// downloaded installer can replace the running exe. See update.go.
	updater      *update.Checker
	shutdownHook func()

	// showAppWindow raises the native desktop window (-app). nil headless; see
	// appwindow.go.
	showAppWindow func()

	// playground, when set, enables the standalone playground app (separate
	// port, per-user login + chat history). nil unless -playground-port is set.
	// See playground.go.
	playground *Playground

	// listenAddr is the main address this server is bound to, "" when nobody said
	// (connect.go).
	listenAddr string

	shutdownCtx  context.Context
	shutdownFn   context.CancelFunc
	shuttingDown atomic.Bool
}

// modelPostJSONRoutes are endpoints with a model id in the JSON request body.
var modelPostJSONRoutes = []string{
	"/v1/chat/completions",
	"/v1/responses",
	"/v1/completions",
	"/v1/messages",
	"/v1/messages/count_tokens",
	"/v1/embeddings",
	"/v1/systemone",
	"/reranking",
	"/rerank",
	"/v1/rerank",
	"/v1/reranking",
	"/infill",
	"/completion",
	"/v1/audio/speech",
	"/v1/audio/voices",
	"/v1/images/generations",
	"/sdapi/v1/txt2img",
	"/sdapi/v1/img2img",
	"/v1/segment", // SAM image segmentation -> sam3_server (model id in JSON body)

	// versionless routes, the /v/ is stripped before the request is forwarded upstream
	// see issue #728
	"/v/chat/completions",
	"/v/responses",
	"/v/completions",
	"/v/messages",
	"/v/messages/count_tokens",
	"/v/embeddings",
	"/v/rerank",
	"/v/reranking",
}

// modelPostFormRoutes are multipart/form-data endpoints with a model id in the form data
var modelPostFormRoutes = []string{
	"/v1/audio/transcriptions",
	"/v1/images/edits",
}

// modelPostRawRoutes are POST endpoints whose body IS the payload rather than a
// document naming a model, so the id arrives as ?model=<id>. The extractor only
// reads the body for JSON and form content types; a raw image falls through to
// form parsing, which still reads the query string, so no resolution code is
// needed for these — the shape matches the audio/voices GET routes.
var modelPostRawRoutes = []string{
	"/v1/3d/generations", // TRELLIS.2 image-to-mesh; the body is the source image
}

// modelGetRoutes are model-dispatched GET endpoints (the model arrives as a
// query parameter).
var modelGetRoutes = []string{
	"/v1/audio/voices",
	"/sdapi/v1/loras",
}

// modelDeleteRoutes are model-dispatched DELETE endpoints (the model arrives as
// a query parameter; a trailing path segment names the target). The voices path
// is rewritten to tts-server's /v1/voices/{name} by the reverse-proxy Director.
var modelDeleteRoutes = []string{
	"/v1/audio/voices/{name}",
}

// BuildInfo carries version metadata surfaced by GET /api/version.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

func New(cfg config.Config, muxlog *logmon.Monitor, proxylog *logmon.Monitor, upstreamlog *logmon.Monitor, perfMon *perf.Monitor, build BuildInfo) (*Server, error) {
	var local router.LocalRouter
	var err error
	switch cfg.Routing.Router.Use {
	case "matrix":
		local, err = router.NewMatrix(cfg, proxylog, upstreamlog)
		if err != nil {
			return nil, fmt.Errorf("creating matrix router: %w", err)
		}
	default: // "group"
		local, err = router.NewGroup(cfg, proxylog, upstreamlog)
		if err != nil {
			return nil, fmt.Errorf("creating group router: %w", err)
		}
	}

	// Peer targets are baked once here. ponytail: a peer host change needs a
	// restart to take effect (the UI can't edit peers; only a hand-edited config
	// or control file can) — wire a live rebuild if that ever becomes a real need.
	peer, err := router.NewPeer(cfg, proxylog)
	if err != nil {
		return nil, fmt.Errorf("creating peer router: %w", err)
	}

	shutdownCtx, shutdownFn := context.WithCancel(context.Background())
	s := &Server{
		muxlog:      muxlog,
		proxylog:    proxylog,
		upstreamlog: upstreamlog,
		perf:        perfMon,
		inflight:    &inflightCounter{},
		metrics:     newMetricsMonitor(proxylog, cfg.MetricsMaxInMemory, cfg.CaptureBuffer),
		build:       build,
		local:       local,
		peer:        peer,
		videoJobs:   newVideoJobs(),
		shutdownCtx: shutdownCtx,
		shutdownFn:  shutdownFn,
	}
	s.cfg.Store(&cfg)
	lm := cfg.ListenerModelSets()
	s.listenerModels.Store(&lm)
	s.backendMetrics = newBackendMetricsMonitor(s.llamaProxies, s.inflight.Current, s.local.Inflight, proxylog)
	go s.backendMetrics.run(s.shutdownCtx)
	go s.trackSystemVram(s.shutdownCtx)
	// slotParticipates/slotRecurrent read the LIVE config (s.config()) so a hot
	// reload that flips a model's slot-save flag is reflected without rebuilding
	// the slotCache (which would drop its saved-KV state).
	slotParticipates := func(id string) bool {
		mc, ok := s.config().Models[id]
		return ok && (config.ParseCmd(mc.Cmd).Has("--slot-save-path") || mc.Strata.SavesSlots())
	}
	// slotSlots reports how many llama-server slots a model launches with, read
	// from the live config's cmd (--parallel N / -np N). The slot cache pins each
	// conversation to one of them, so this number must match what the process was
	// actually started with; a hot reload that changes it is picked up here.
	slotSlots := func(id string) int {
		mc, ok := s.config().Models[id]
		if !ok {
			return 1
		}
		v, ok := config.ParseCmd(mc.Cmd).Value("-np", "--parallel")
		if !ok {
			return 1
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 {
			return 1
		}
		return n
	}
	// slotRecurrent reports whether a model loads a hybrid/recurrent gguf
	// (GatedDeltaNet/SSM, full_attention_interval>0). Memoized per gguf path —
	// ReadGgufMetadataCached is itself size+mtime cached, but skip even that for
	// models whose family we've already classified.
	var recurMu sync.Mutex
	recurCache := map[string]bool{}
	slotRecurrent := func(id string) bool {
		mc, ok := s.config().Models[id]
		if !ok {
			return false
		}
		// Strata: exact restores only. Its session file is the whole conversation
		// the engine held, and a partial-prefix seed (preamble, bestSeed) has never
		// been measured to reuse anything there, so it would be a multi-GB read for
		// a likely full prefill.
		if !mc.Strata.Empty() {
			return true
		}
		gguf := modelGguf(mc)
		if gguf == "" {
			return false
		}
		recurMu.Lock()
		defer recurMu.Unlock()
		if v, seen := recurCache[gguf]; seen {
			return v
		}
		meta, err := autogen.ReadGgufMetadataCached(gguf)
		v := err == nil && meta.FullAttnInterval > 0
		recurCache[gguf] = v
		return v
	}
	// slotPreamble reports whether a model may keep PREAMBLE caches (the shared
	// system+tools seed), on top of participating at all. Live-config read like
	// its siblings: fleet switch AND per-model, both defaulting on so a model
	// that opted into slot persistence gets both halves unless told otherwise.
	slotPreamble := func(id string) bool {
		c := s.config()
		if c.SlotCache.PreambleCaches != nil && !*c.SlotCache.PreambleCaches {
			return false
		}
		mc, ok := c.Models[id]
		return ok && (mc.SlotCachePreamble == nil || *mc.SlotCachePreamble)
	}
	s.slotCache = newSlotCache(cfg.SlotCache, s.runningProxies, slotParticipates, slotSlots, slotRecurrent, slotPreamble, proxylog)
	s.promptCanon = newPromptCanon()
	local.SetPreEvict(s.slotCache.saveOnEvict)    // save slot KV before a swap/TTL unload kills the process
	local.SetPostLoad(s.slotCache.restoreOnLoad)  // restore slot KV after a cold load, before serving
	s.metrics.onRecord = s.slotCache.confirmReuse // confirm restores actually reused KV (cached_tokens)
	// The backend manager installs beside the running executable and calls back
	// into the registry so a fresh install is usable without a restart.
	s.backends = backends.NewManager("", noticeLogger(proxylog))
	s.backends.GpuNames = s.gpuNames
	s.backends.OnInstalled = s.registerManagedBackend
	s.backends.Preflight = peimports.Hint // catch an archive shipped without its GPU runtime
	s.backends.Sources = s.trackedSources // user-tracked repos, merged over the built-in catalog
	// The model browser writes into the models folder and then regenerates
	// directly, rather than waiting on the -watch-models poll (up to 30s away,
	// and only running at all when that flag is set).
	hfSrc := hub.NewHF()
	hfSrc.Token = hubToken
	s.hub = hub.NewManager(s.hubModelsRoot, noticeLogger(proxylog), hfSrc)
	s.hub.OnComplete = func(hub.Job) error {
		// The job may have been a VAE or encoder (a companion download): the
		// regen must see it, not a pool scanned a few seconds ago.
		autogen.InvalidateEncoderPool()
		return s.regenReload()
	}
	s.updater = update.New(updateRepo, build.Version, noticeLogger(proxylog))
	go s.updater.Run(s.shutdownCtx)
	s.routes()
	s.checkLaunchFlags()
	s.startPreload()
	return s, nil
}

// ApplyConfig live-patches the server to a reloaded config WITHOUT tearing it
// down: the same Server (SSE streams, metrics history, slotCache, background
// goroutines, running processes) keeps running. It validates + applies the new
// config to the shared router first (router.ApplyConfig — no process eviction; a
// changed model's new launch args take effect on its next load), then swaps the
// config pointer, refreshes per-listener scoping, and rebuilds the cfg-derived
// handler in place. An invalid config leaves everything untouched. This is what
// makes a UI settings save non-disruptive — no reconnect, no state reset.
func (s *Server) ApplyConfig(newCfg config.Config) error {
	if err := s.local.ApplyConfig(newCfg); err != nil {
		return err
	}
	s.cfg.Store(&newCfg)
	lm := newCfg.ListenerModelSets()
	s.listenerModels.Store(&lm)
	s.routes() // rebuild + atomically swap the handler from the new config
	return nil
}

// config snapshots the live config. Callers reading several fields should call
// it once so a concurrent ApplyConfig swap can't tear a multi-field read.
func (s *Server) config() config.Config { return *s.cfg.Load() }

// SetShutdownHook wires the graceful-shutdown trigger used by the auto-updater
// after it launches the installer (so the running exe can be replaced).
func (s *Server) SetShutdownHook(fn func()) { s.shutdownHook = fn }

// UpdateOffloadSettings re-publishes the autogen Settings the spawn guard and
// vramGuard read, so a live settings edit (dashboard VRAM target, headroom, OOM
// guard knobs) takes effect on the next model load instead of only on restart.
// Safe to call on every hot reload: it swaps a pointer, it does not re-wire the
// spawn hook or start a second guard goroutine. No-op before WireDynamicOffload
// (nothing reads the value on a hand-written -config or a perf-less build).
func (s *Server) UpdateOffloadSettings(settings autogen.Settings) {
	if s.offloadSettings.Load() == nil {
		return
	}
	s.offloadSettings.Store(&settings)
}

// offloadSettingsVal snapshots the current offload settings. Zero value before
// WireDynamicOffload, which only the (unreachable) unwired paths can observe.
func (s *Server) offloadSettingsVal() autogen.Settings {
	if p := s.offloadSettings.Load(); p != nil {
		return *p
	}
	return autogen.Settings{}
}

// WireDynamicOffload installs the spawn-time argv rewriter that re-derives each
// model's GPU/CPU layer placement from the VRAM free RIGHT NOW (via the perf
// monitor), so a config plan sized when more VRAM was free can't OOM. It only
// ever offloads more than the baked plan, and refuses a spawn outright when a
// model can't fit even fully offloaded. No-op without a perf monitor (no live
// reading to act on). Call once after New (and after each hot-reload re-New).
func (s *Server) WireDynamicOffload(settings autogen.Settings) {
	if s.perf == nil {
		// There is no live reading to place against, but the spawn slot has a
		// second tenant that does not depend on one: audio.cpp's and Strata's
		// --config have to be materialized on every spawn regardless
		// (audiocppconfig.go, strataconfig.go). Install that half alone rather
		// than leaving the slot empty.
		s.local.SetSpawnArgs(s.materializeSpawnArgs)
		return
	}
	s.offloadSettings.Store(&settings)
	// The runtime half of the guard: publish the live VRAM ceiling for the
	// router's multi-load admission, and shed idle models when a foreign GPU app
	// grows into the resident set. See vramguard.go.
	guard := newVramGuard(s)
	s.vramGuard = guard
	s.local.SetLiveVramBudget(guard.ceilingGB)
	go guard.run(s.shutdownCtx)
	s.demotion = newDemotionTracker()
	s.watchDemotion(s.shutdownCtx)
	s.watchStrataLoads(s.shutdownCtx)

	s.local.SetSpawnArgs(func(modelID string, args []string) ([]string, error) {
		logf := func(m string) { s.proxylog.Infof("<%s> %s", modelID, m) }
		// audio.cpp and Strata first: they only ever APPEND --config, and the placement
		// rewriter below reads llama-style flags that an audiocpp_server argv
		// does not carry, so the order costs nothing and keeps the file written
		// before anything can refuse the spawn for VRAM.
		args, err := s.materializeSpawnArgs(modelID, args)
		if err != nil {
			return nil, err
		}
		freeGB, ok := s.freeVramGB()
		// A model refused for lack of VRAM moments ago on a reading that has not
		// improved will be refused again, so short-circuit instead of paying the
		// reclaim probe loop for every retry in a client's retry storm.
		if cached, hit := guard.refusals.get(modelID, freeGB, ok); hit {
			return nil, vramGuardRefusalNote(cached)
		}
		// Evidence, not placement: what was on the card when this load was
		// placed, so a demoted load can be read against it. The post-load
		// check logs the same snapshot beside its verdict.
		if r, rok := perf.ReadResidency(s.shutdownCtx, 4); rok {
			logf(fmt.Sprintf("vram residency at spawn: free=%.1fGB, %s", freeGB, r))
		}
		// offload against a given free reading; sample takes a FRESH probe on retry.
		// lastFree tracks the reading the final verdict was made against, so a
		// refusal is memoised against the number that actually produced it rather
		// than the stale one we started from.
		lastFree := freeGB
		// over reports a plan that kept the args while its estimate exceeds the
		// reading: a pinned placement launches as written whatever the number
		// says, so its args never change and only `over` says the reading
		// mattered and is worth reconfirming after an eviction.
		offload := func(free float64, freeOK bool) ([]string, bool, error) {
			if freeOK {
				lastFree = free
			}
			// Hand the guard the LIVE per-device picture too, so a baked
			// --tensor-split can be re-derived against the card that is
			// actually free rather than the one that was free at generate
			// time. offloadSettingsVal returns a copy, so this is local.
			sv := s.offloadSettingsVal()
			sv.Gpus = s.liveGpuSet(sv.MultiGpuEnabled(), sv.DevicePolicy())
			// An auto-sized window may be trimmed further than a chosen one
			// before a layer is spilled (autogen.trimCtxForPlacement).
			mc := s.config().Models[modelID]
			sv.CtxAuto = mc.CtxAuto
			// A placement the user chose launches as written (LiveOffloadPlan).
			sv.PlacementPinned = mc.PlacementPinned
			// The measured overshoot the entry was generated with, so the guard
			// prices the plan the way generate did (autogen/vramcredit.go).
			sv.VramCreditGB = mc.VramCreditGB
			// The env it launches with: the FA staging arena's cap is switched
			// there (autogen/fastage.go). Non-nil, so a model with no env block
			// is priced at the fork's defaults rather than re-deriving a row's.
			sv.LaunchEnv = append([]string{}, mc.Env...)
			// A model whose last load was demoted into system memory is placed
			// against less than the reading: the reading is what demoted it.
			placeFree := free
			if freeOK {
				if pen := s.demotion.penaltyGB(modelID, free); pen > 0 {
					placeFree = max(0, free-pen)
					logf(fmt.Sprintf("dynoffload: free=%.1fGB, holding back %.1fGB (last load was demoted to system memory)", free, pen))
				}
			}
			out, est, err := autogen.LiveOffloadPlan(sv, args, placeFree, freeOK, logf)
			if err == nil {
				s.demotion.planned(modelID, est.VramGB, est.RamGB, est.PinnedGB, free, est.Fixed, pinnedBaselineKey(mc.Cmd))
				s.demotion.calibrate(modelID, mc.CalibrationKey, mc.VramCreditGB, sv.VramOverheadGB+mc.FaStageGB)
			}
			return out, freeOK && est.VramGB > placeFree, err
		}
		n := 0
		samplePolicy := s.offloadSettingsVal().DevicePolicy()
		sample := func() (float64, bool) {
			fresh, fok := autogen.SampleFreeVramGB(spawnVramSampleTimeout, samplePolicy)
			if fok {
				n++
				logf(fmt.Sprintf("dynoffload: re-probe %d/%d - free now %.1fGB (post-eviction reclaim)",
					n, spawnVramReclaimTries, fresh))
			}
			return fresh, fok
		}
		out, err := offloadWithReclaim(args, freeGB, ok, offload, sample,
			func() { time.Sleep(spawnVramReclaimDelay) }, spawnVramReclaimTries)
		if err != nil {
			guard.refusals.put(modelID, err, lastFree)
		} else {
			// A spawn that got through must not leave an older no behind it.
			guard.refusals.clear(modelID)
		}
		return out, err
	})
}

// offloadWithReclaim runs the offload guard once against the (possibly stale,
// cached) free reading. If that reading MATTERED — the guard refused for lack of
// VRAM, it offloaded more than the baked plan, OR it kept the baked plan while
// its estimate exceeds the reading (`over`: a pinned placement) — it re-probes a FRESH reading
// up to `tries` times, `sleep` apart, retrying the guard against each. This
// absorbs the post-eviction reclaim lag (the cached sample predates the eviction
// and the driver frees a killed process's VRAM lazily), so a stale-low sample
// can't over-offload a model that actually fits once the outgoing model's VRAM is
// reclaimed. The common ample-VRAM path — guard leaves the baked args untouched —
// still returns on the first call with no probing. `!ok` (no GPU telemetry)
// passes straight through. Pure/injectable so the retry behavior is unit-testable
// without a GPU.
//
// The pinned case is why `over` exists. A pin's args come back unchanged, which
// read as "ample VRAM" and skipped the wait, so a pinned Qwen4-35B-A3B spawned
// at free=16.9GB while the evicted Strata engine was still releasing ~7GB. The
// allocations that lost the race were demoted to system memory (~0.4GB, under
// the demotion tracker's 512MB floor, so "resident as planned"), and they were
// the prefill compute buffer: 496 t/s prefill against 3985 on a clean load,
// decode 102 against 112.
func offloadWithReclaim(orig []string, freeGB float64, ok bool,
	offload func(free float64, freeOK bool) ([]string, bool, error),
	sample func() (float64, bool), sleep func(), tries int) ([]string, error) {
	out, over, err := offload(freeGB, ok)
	settled := func() bool { return err == nil && !over && sameArgs(out, orig) }
	// Fast path: no telemetry to second-guess, or the guard trusted the baked
	// plan as-is (ample VRAM). Only a refusal, an actual offload change, or a
	// kept plan the reading cannot hold means the (stale) reading drove the
	// outcome and is worth reconfirming.
	if !ok || settled() {
		return out, err
	}
	// Keep probing while reclaim is still in flight. Accepting the FIRST
	// non-error fresh reading is wrong: a probe taken mid-reclaim reads low but
	// still "fits" (it just offloads a layer or two more), so the retry stopped
	// early and the model loaded one layer short of what the box could hold —
	// the same config landing -ngl 64 or 65 depending on probe timing. Stop only
	// when the baked plan fits untouched (best case, nothing left to gain) or
	// when free VRAM stops climbing (reclaim finished; this reading is real).
	bestFree := freeGB
	for i := 0; i < tries; i++ {
		sleep()
		fresh, fok := sample()
		if !fok {
			continue
		}
		out, over, err = offload(fresh, true)
		if settled() {
			return out, nil
		}
		if fresh <= bestFree+vramReclaimEpsilonGB && err == nil {
			return out, nil // plateaued and it fits: this is the honest placement
		}
		if fresh > bestFree {
			bestFree = fresh
		}
	}
	return out, err
}

// sameArgs reports whether two arg vectors are element-wise equal. LiveOffloadArgs
// returns the input slice unchanged when it doesn't intervene, so an inequality
// means it rewrote -ngl/--n-cpu-moe (offloaded more than the baked plan).
func sameArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// spawnVram* bound the post-eviction VRAM-reclaim wait in the dynamic-offload
// spawn guard: up to spawnVramReclaimTries fresh probes, spawnVramReclaimDelay
// apart, each capped at spawnVramSampleTimeout. ~4s worst case before a genuine
// no-fit is refused — enough for a large model's VRAM to be reclaimed by the
// driver, cheap enough not to stall a truly-impossible load for long.
const (
	spawnVramReclaimTries  = 6
	spawnVramReclaimDelay  = 700 * time.Millisecond
	spawnVramSampleTimeout = 4 * time.Second
)

// vramReclaimEpsilonGB is how much a fresh probe must exceed the best reading so
// far to count as "reclaim still in progress". Below it the driver has settled
// and further probing only burns spawn latency; telemetry jitters by tens of MB,
// so a flat compare would loop for nothing.
const vramReclaimEpsilonGB = 0.15

// liveGpuSet is the per-device view of the most recent perf sample, un-smoothed:
// what each eligible card has free right now. Feeds the spawn guard's
// --tensor-split retune; empty when there is no GPU telemetry, which the guard
// reads as "keep the baked ratio".
func (s *Server) liveGpuSet(multi bool, policy autogen.GpuPolicy) autogen.GpuSet {
	if s.perf == nil {
		return nil
	}
	_, gpus := s.perf.Current()
	return autogen.LiveGpuSet(gpus, multi, policy)
}

// freeVramGB returns the POOLED free VRAM (GB) across every eligible adapter in
// the most recent perf sample. ok is false when there's no GPU telemetry yet.
//
// Pooled to match the sizer: a model planned across two cards has to be admitted
// and reclaim-probed against the same budget it was planned against. Collapses
// to one card when multiGpu is off.
func (s *Server) freeVramGB() (float64, bool) {
	if s.perf == nil {
		return 0, false
	}
	_, gpus := s.perf.Current()
	bestStat, ok := pooledGPUStat(gpus, s.offloadSettingsVal().MultiGpuEnabled(), s.offloadSettingsVal().DevicePolicy())
	if !ok {
		return 0, false
	}
	free := bestStat.MemTotalMB - bestStat.MemUsedMB
	if free < 0 {
		free = 0
	}
	return float64(free) / 1024.0, true
}

// idleFloorMinSamples is how many consecutive idle GPU samples an idle stretch
// must produce before its minimum is published as the system floor. The first
// sample after an unload is untrustworthy — the driver has not necessarily freed
// the model's VRAM yet — so publishing it would pin the floor a whole model too
// high. Two samples (~10s at the perf monitor's cadence) is enough for the
// reading to settle without making a short idle gap unmeasurable.
const idleFloorMinSamples = 2

// trackSystemVram records the idle system-VRAM floor by subscribing to the perf
// monitor and keeping the MINIMUM used-VRAM seen on the largest GPU across the
// current idle stretch — a run of samples with zero models running. Runs
// independent of the dashboard so the floor is captured even with no UI tab open
// (the old browser-only baseline never ran unless the VRAM widget was mounted).
//
// The floor is per-stretch, not all-time, and is republished (UP as well as
// down) at the end of every idle gap. An all-time minimum silently rots: it gets
// pinned at whatever the desktop cost during its quietest moment — typically
// right after startup, before the app window, a browser and the compositor have
// claimed theirs — and is never revised. Everything the desktop grows past that
// point then lands in the dashboard's "Overhead" segment, which is a residual
// (measured model slice - estimate) and so inherits the whole error. Measured on
// an idle RX 7900 XTX: floor stuck at 616 MB while the card actually idled at
// 1729 MB, inflating a model's unexplained overhead by 1.1 GB.
//
// A stray llama-server / sd-server this instance did not spawn (foreignGPU) is
// NOT part of the floor, although nothing of ours is running while it holds the
// card. The floor means "what the desktop costs", and the config editor's
// over-card warning subtracts it from the card: with an outside llama-server
// holding 21 GB through an idle stretch, the floor rose to 22.4 GB, the card's
// room fell to 1.6 GB, and the editor told a model that runs fine at 21.2 GB
// that it was 19 GB over. Strays are a live pressure, already shown as their
// own gauge segment and charged by the vramGuard; counting them here as well
// charged them twice and made a transient look permanent.
//
// ponytail: ceiling — if a model stays resident from boot with no idle gap, the
// floor is never sampled and the UI falls back to its estimate; captured on the
// first unload. vramGuard.foreignFloorMB is an all-time minimum of the same
// shape and has the same rot; it is a budget input rather than a display
// residual, so it is left alone here.
func (s *Server) trackSystemVram(ctx context.Context) {
	if s.perf == nil {
		return
	}
	_, gpuCh, unsub := s.perf.Subscribe()
	defer unsub()
	// Minimum used-VRAM within the current idle stretch, and how many samples it
	// has seen. stretchMin < 0 = not currently idle (or the stretch just reset).
	stretchMin, stretchN := int64(-1), 0
	for {
		select {
		case <-ctx.Done():
			return
		case gpus, ok := <-gpuCh:
			if !ok {
				return
			}
			if len(s.local.RunningModels()) != 0 {
				// A model is resident: end the stretch. The published floor stays
				// as it was until the next idle stretch qualifies.
				stretchMin, stretchN = -1, 0
				continue
			}
			// Pooled used VRAM over the eligible set, matching freeVramGB.
			// The floor is subtracted from a pooled budget, so it has to be
			// the whole set's idle cost, not one card's.
			bestStat, ok := pooledGPUStat(gpus, s.offloadSettingsVal().MultiGpuEnabled(), s.offloadSettingsVal().DevicePolicy())
			if !ok {
				continue
			}
			used, ok := idleFloorSample(int64(bestStat.MemUsedMB), int64(s.foreignGPU(ctx).MB))
			if !ok {
				continue
			}
			if stretchMin < 0 || used < stretchMin {
				stretchMin = used
			}
			stretchN++
			if stretchN >= idleFloorMinSamples {
				s.systemVramMB.Store(stretchMin)
			}
		}
	}
}

// idleFloorSample is one idle reading's contribution to the system floor: the
// adapter's used VRAM less what stray inference servers hold (see
// trackSystemVram). ok=false when the subtraction leaves nothing, which means
// the stray tally and the adapter reading disagree (a stray on a card outside
// the pooled set, or two samples taken at different moments); skipping the
// reading beats publishing a floor of 0, which callers read as "never seen".
func idleFloorSample(usedMB, strayMB int64) (int64, bool) {
	if strayMB > 0 {
		usedMB -= strayMB
	}
	return usedMB, usedMB > 0
}

// runningProxies maps each READY local model to its resolved upstream base URL
// (cfg.Models[id].Proxy has ${PORT} already substituted at config load).
//
// Ready only, not merely non-stopped: RunningModels also reports StateStarting
// and StateStopping, and a caller that treats a starting model as up is talking
// to a socket that is not listening yet. It also broke the slot cache — the
// warm path holds a slot gate across the forwarded request, so a request that
// arrived mid-start took the gate and then waited for a ready signal that the
// post-start hook (restoreSlotOnLoad, on the process event loop) could not
// emit because it was blocked on that same gate. Starting models belong on the
// cold path.
func (s *Server) runningProxies() map[string]string {
	running := s.local.RunningModels()
	models := s.config().Models
	out := make(map[string]string, len(running))
	for id, st := range running {
		if st != process.StateReady {
			continue
		}
		if mc, ok := models[id]; ok && mc.Proxy != "" {
			out[id] = mc.Proxy
		}
	}
	return out
}

// llamaProxies is runningProxies narrowed to the backends the metrics monitor
// can actually read. /metrics, /slots and /props are llama.cpp's API: scraping
// them on any other backend is a 404 every 2s in that process's log, and on a
// single-threaded one (trellis2-server) a connection held open for the length of
// a generation. The slot cache keeps the unfiltered map -- it gates itself on
// --slot-save-path, which only a llama-server command carries.
func (s *Server) llamaProxies() map[string]string {
	all := s.runningProxies()
	models := s.config().Models
	out := make(map[string]string, len(all))
	for id, base := range all {
		if mc, ok := models[id]; ok && runsLlamaServer(mc.Cmd) {
			out[id] = base
		}
	}
	return out
}

// localPeerHandler dispatches a model-routed request to the local or peer
// router. The model is resolved once via shared.FetchContext.
func (s *Server) localPeerHandler(w http.ResponseWriter, r *http.Request) {
	stripVersionPrefix(r)

	data, err := shared.FetchContext(r, s.config())
	if err != nil {
		shared.SendError(w, r, shared.ErrNoModelInContext)
		return
	}

	// Reject models that this listener does not expose. Peer models are not in
	// any local group, so a restricted listener never routes to them.
	if models, scoped := listenerModelSet(r); scoped && !models[data.ModelID] {
		// Warn, not Debug: from the caller's side this is an unexplained 404 on
		// a model they can see in their own config, and the scoping that caused
		// it is invisible to them.
		s.proxylog.Warnf("dispatch: model %q is not exposed on this listener (404 to %s)", data.ModelID, clientIP(r))
		shared.SendResponse(w, r, http.StatusNotFound, fmt.Sprintf("model %q is not available on this listener", data.Model))
		return
	}
	// Reject models the request's API key is not scoped to reach.
	if models, scoped := apiKeyModelSet(r); scoped && !models[data.ModelID] {
		s.proxylog.Warnf("dispatch: model %q is not permitted for this API key (403 to %s)", data.ModelID, clientIP(r))
		shared.SendResponse(w, r, http.StatusForbidden, fmt.Sprintf("model %q is not available for this API key", data.Model))
		return
	}

	// Optional per-request context size: "model?ctx=32768" (or X-QM-Ctx) serves
	// this model from a synthetic sibling launched with that -c, re-sized by the
	// normal VRAM sizer. Deliberately AFTER the scope checks above, which ran
	// against the real model id — appending a suffix must never widen what a
	// listener or API key can reach.
	if ctx, ok := requestedCtx(r, data.Model); ok && s.local.Handles(data.ModelID) {
		syntheticID, err := s.ensureCtxVariant(data.ModelID, ctx)
		if err != nil {
			shared.SendResponse(w, r, http.StatusBadRequest, "context override failed: "+err.Error())
			return
		}
		data.ModelID = syntheticID
		*r = *r.WithContext(shared.SetContext(r.Context(), data))
	}

	// Optional per-request backend override: X-QM-Backend names a backend
	// registry id; serve this model on that backend's exe (via the real router,
	// same VRAM group, dashboard-visible) instead of its configured one. Only
	// applies to local models; peers have no backend registry.
	if be := strings.TrimSpace(r.Header.Get("X-QM-Backend")); be != "" && s.local.Handles(data.ModelID) {
		syntheticID, err := s.ensureBackendVariant(data.ModelID, be)
		if err != nil {
			shared.SendResponse(w, r, http.StatusBadRequest, "backend override failed: "+err.Error())
			return
		}
		data.ModelID = syntheticID
		*r = *r.WithContext(shared.SetContext(r.Context(), data))
	}

	switch {
	case s.local.Handles(data.ModelID):
		s.proxylog.Debugf("dispatch: using local process for model: %s", data.ModelID)
		s.local.ServeHTTP(w, r)
	case s.peer.Handles(data.ModelID):
		s.proxylog.Debugf("dispatch: using peer for model: %s", data.ModelID)
		s.peer.ServeHTTP(w, r)
	default:
		shared.SendResponse(w, r, http.StatusNotFound, fmt.Sprintf("no model called %q here. GET /v1/models lists them, GET /llms.txt explains this server", data.Model))
	}
}

// stripVersionPrefix rewrites versionless /v/... requests to their /... form
// before forwarding upstream (issue #728).
func stripVersionPrefix(r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/v/") {
		r.URL.Path = strings.TrimPrefix(r.URL.Path, "/v")
	}
}

// routes builds the mux, registers every route, and wraps the mux with the
// global CORS middleware.
func (s *Server) routes() {
	cfg := s.config()

	authMW := CreateAuthMiddleware(cfg, s.proxylog)
	modelChain := chain.New(
		authMW,
		CreateRequestContextMiddleware(cfg),
		s.borrowMiddleware,
		CreateFilterMiddleware(cfg),
		CreateFormFilterMiddleware(cfg),
		CreateInflightMiddleware(s.inflight),
		CreateMetricsMiddleware(s.metrics, cfg),
		CreateUsageDetailsMiddleware(), // inside the metrics tee: captures see what the client sees
		s.promptCanon.middleware,       // canonicalize the prompt before slotcache/upstream see it
		s.slotCache.middleware,
	)
	// API keys gate the external inference API only — they let other apps reach
	// the models. The local dashboard / admin / SSE endpoints stay open (apiChain
	// has no auth), so enabling keys never locks the operator out of their own UI.
	apiChain := chain.New()
	// Discovery (/v1/models) is part of what an external app uses, so it carries
	// auth + per-key model scoping like the inference routes.
	discoveryChain := chain.New(authMW)
	// The admin surface (dashboard, ops, captures, config editor) carries no auth
	// by design, so when the socket is bound beyond loopback it is instead gated
	// by remote address. Pass-through unless SetAdminAccess enabled it. See admin.go.
	adminChain := chain.New(s.adminMiddleware())
	// The playground listener shares this mux, so it is NOT exempt from the admin
	// guard (that exemption used to hand every host on the network the config
	// editor and the backend installer). These two chains carry the explicit
	// allowlist of admin routes the playground app needs instead: pgAssetChain
	// for the SPA bundle a logged-out browser must fetch, pgChain for the data
	// routes behind the login. Everything else stays on adminChain.
	pgAssetChain := chain.New(s.requirePlaygroundOrAdmin(false))
	pgChain := chain.New(s.requirePlaygroundOrAdmin(true))

	mux := http.NewServeMux()
	dispatch := http.HandlerFunc(s.localPeerHandler)

	for _, path := range modelPostJSONRoutes {
		var h http.Handler = dispatch
		if path == "/v1/audio/voices" {
			// audio.cpp has no POST voices route at all - a registered voice IS a
			// wav in its --voice-dir - so quartermaster writes the file itself for
			// those models and forwards everyone else's. See audiocppvoices.go.
			h = s.handleAudioCppVoicePost(dispatch)
		}
		mux.Handle("POST "+path, modelChain.Then(h))
	}
	for _, path := range modelPostFormRoutes {
		var h http.Handler = dispatch
		if path == "/v1/audio/transcriptions" {
			// Word timestamps for audio.cpp ASR (via its /details route) and 16 kHz
			// mono input for parakeet-server. See transcribe.go.
			h = s.handleTranscription(dispatch)
		}
		mux.Handle("POST "+path, modelChain.Then(h))
	}
	for _, path := range modelPostRawRoutes {
		mux.Handle("POST "+path, modelChain.Then(dispatch))
	}
	for _, path := range modelGetRoutes {
		var h http.Handler = dispatch
		if path == "/sdapi/v1/loras" {
			// sd-server lists every weight file in --lora-model-dir, which is the
			// model's own folder by default — strip the checkpoints/encoders so the
			// picker only offers things that are actually loadable as a LoRA.
			h = s.filterLorasResponse(dispatch)
		}
		if path == "/v1/audio/voices" {
			// For audio.cpp the list is two directories we own, so it is read
			// straight off disk: no model load, and each name tagged with whether
			// it is a clone or shipped with the model. See audiocppvoices.go.
			h = s.handleAudioCppVoicesGet(dispatch)
		}
		mux.Handle("GET "+path, modelChain.Then(h))
	}
	for _, path := range modelDeleteRoutes {
		var h http.Handler = dispatch
		if path == "/v1/audio/voices/{name}" {
			h = s.handleAudioCppVoiceDelete(dispatch)
		}
		mux.Handle("DELETE "+path, modelChain.Then(h))
	}

	// Async video generation, sd-server's native job API. The POST names its
	// model in the JSON body like any other model route, so it rides the full
	// model chain; handleVidGen wraps the dispatch to take a scheduler lease for
	// the life of the render. The job endpoints that follow carry ONLY a job id,
	// so they are unroutable by model extraction and are answered from the
	// server-side registry instead. They sit on discoveryChain: authenticated
	// like the inference API, but with no model to scope against. See videojobs.go.
	mux.Handle("POST /sdcpp/v1/vid_gen", modelChain.ThenFunc(s.handleVidGen))
	mux.Handle("GET /sdcpp/v1/jobs/{id}", discoveryChain.ThenFunc(s.handleVideoJob))
	mux.Handle("POST /sdcpp/v1/jobs/{id}/cancel", discoveryChain.ThenFunc(s.handleVideoJobCancel))

	// Music and stem separation on audio.cpp. Typed routes rewritten onto its
	// generic /v1/tasks/run, which takes server FILE PATHS and must never be
	// reachable as-is; uploads are staged to a temp file we own. See musicapi.go.
	mux.Handle("POST /v1/music/generations", modelChain.ThenFunc(s.handleMusic(musicGenerate)))
	mux.Handle("POST /v1/music/edits", modelChain.ThenFunc(s.handleMusic(musicEdit)))
	mux.Handle("POST /v1/audio/separations", modelChain.ThenFunc(s.handleMusic(musicSeparate)))
	mux.Handle("POST /v1/music/transcriptions", modelChain.ThenFunc(s.handleMusic(musicTranscribe)))

	// quartermaster API + custom endpoints.
	mux.Handle("GET /v1/models", discoveryChain.ThenFunc(s.handleModelCatalog))
	// Standalone ESRGAN/RealESRGAN upscale (exec-per-request, not model-dispatched).
	// Auth-gated like the inference API (discoveryChain) so an external key reaches it.
	mux.Handle("POST /v1/images/upscale", discoveryChain.ThenFunc(s.handleUpscale))
	// Tool execution APIs: external AI projects delegate web-search / YouTube
	// tool calls here instead of re-implementing them. Same API-key credential
	// as the inference routes (discoveryChain), data-plane responses.
	mux.Handle("POST /v1/tools/search", discoveryChain.ThenFunc(s.handleToolSearch))
	mux.Handle("POST /v1/tools/youtube/transcript", discoveryChain.ThenFunc(s.handleToolYouTubeTranscript))
	mux.Handle("POST /v1/tools/media/audio", discoveryChain.ThenFunc(s.handleToolMediaAudio))
	mux.Handle("POST /v1/tools/youtube/search", discoveryChain.ThenFunc(s.handleToolYouTubeSearch))
	mux.Handle("POST /v1/tools/youtube/comments", discoveryChain.ThenFunc(s.handleToolYouTubeComments))
	mux.Handle("GET /logs", adminChain.ThenFunc(s.handleLogs))
	mux.Handle("GET /logs/stream", adminChain.ThenFunc(s.handleLogStream))
	mux.Handle("GET /logs/stream/{logMonitorID...}", adminChain.ThenFunc(s.handleLogStream))

	mux.HandleFunc("GET /health", handleHealth)
	mux.HandleFunc("GET /wol-health", handleHealth)
	mux.HandleFunc("GET /{$}", s.handleRoot)
	// How to use this server, for agents (connect.go). Open like /health: with API
	// keys in use it names no model to a caller without one.
	mux.HandleFunc("GET /llms.txt", s.handleLLMsTxt)
	mux.Handle("GET /api/connect", adminChain.ThenFunc(s.handleConnect))

	// Embedded UI. Admin-gated: the dashboard drives every unauthenticated ops
	// endpoint, so serving it to a remote host would be handing out the keys.
	// One bundle serves both apps, so the playground port must be able to fetch
	// it logged-out; a remote caller who navigates to the dashboard half gets a
	// working shell whose every XHR is refused by adminChain.
	mux.Handle("GET /ui/", pgAssetChain.ThenFunc(s.handleUI))
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)

	// Prometheus metrics (wrapped by apiChain, matches the legacy endpoint).
	mux.Handle("GET /metrics", apiChain.ThenFunc(s.handleMetrics))

	// Operations endpoints.
	mux.Handle("GET /unload", adminChain.ThenFunc(s.handleUnload))
	mux.Handle("GET /running", adminChain.ThenFunc(s.handleRunning))

	// Upstream passthrough. Admin-gated: it forwards straight to a backend
	// server, bypassing the model chain (and therefore the API-key auth on it).
	mux.HandleFunc("GET /upstream", handleUpstreamRedirect)
	mux.Handle("/upstream/{upstreamPath...}", adminChain.ThenFunc(s.handleUpstream))

	// API group consumed by the UI. Unauthenticated by design (keys must never
	// lock the operator out of their own dashboard), so these are the routes the
	// admin guard covers when the socket reaches beyond loopback.
	mux.Handle("POST /api/models/unload", adminChain.ThenFunc(s.handleAPIUnloadAll))
	mux.Handle("POST /api/models/unload/{model...}", adminChain.ThenFunc(s.handleAPIUnloadModel))
	mux.Handle("GET /api/catalog", adminChain.ThenFunc(s.handleAPICatalog))
	// Model status feeds the playground's model picker, so this one is on
	// pgChain — the handler drops the log/metrics streams for a playground caller
	// (see handleAPIEvents) so the picker does not come with the server's logs.
	mux.Handle("GET /api/events", pgChain.ThenFunc(s.handleAPIEvents))
	// Inference key for logged-in playground browsers (see playground.go).
	mux.Handle("GET /api/inference-key", pgChain.ThenFunc(s.handlePlaygroundInferenceKey))
	// Card size only, for the playground Video tab (see handleAPIVramTotal).
	mux.Handle("GET /api/vram-total", pgChain.ThenFunc(s.handleAPIVramTotal))
	mux.Handle("GET /api/metrics", adminChain.ThenFunc(s.handleAPIMetrics))
	mux.Handle("GET /api/backend-metrics", adminChain.ThenFunc(s.handleAPIBackendMetrics))
	mux.Handle("GET /api/performance", adminChain.ThenFunc(s.handleAPIPerformance))
	mux.Handle("GET /api/version", apiChain.ThenFunc(s.handleAPIVersion))
	// Loopback-only by its own check, not by the chain: see handleAPIAppShow.
	mux.Handle("GET "+appWindowShowPath, apiChain.ThenFunc(s.handleAPIAppShow))
	// Same deal: loopback + a header the browser cannot forge cross-origin.
	mux.Handle("POST "+appQuitPath, apiChain.ThenFunc(s.handleAPIAppQuit))
	mux.Handle("POST /api/update", adminChain.ThenFunc(s.handleAPIUpdate))
	mux.Handle("GET /api/update/status", adminChain.ThenFunc(s.handleAPIUpdateStatus))
	mux.Handle("POST /api/update/check", adminChain.ThenFunc(s.handleAPIUpdateCheck))
	mux.Handle("GET /api/captures/{id}", adminChain.ThenFunc(s.handleAPICapture))
	// Running requests, for the status rail's in-flight panel. Admin-only: the
	// detail route returns request bodies, i.e. other people's prompts.
	mux.Handle("GET /api/inflight", adminChain.ThenFunc(s.handleAPIInflight))
	mux.Handle("GET /api/inflight/{id}", adminChain.ThenFunc(s.handleAPIInflightRequest))
	// Chat-tool fetch paths: the playground calls all four from the browser, so
	// they sit on pgChain. Each is a bounded outbound fetch (fetch_page's SSRF
	// guard, a YouTube/FX API, an image proxy) rather than an ops endpoint.
	mux.Handle("GET /api/websearch", pgChain.ThenFunc(s.handleAPIWebSearch))
	mux.Handle("POST /api/websearch", pgChain.ThenFunc(s.handleAPIWebSearch))
	mux.Handle("GET /api/youtube/meta", pgChain.ThenFunc(s.handleAPIYouTubeMeta))
	// The models of the connected machines, for the playground's picker.
	mux.Handle("GET /api/machine-models", pgChain.ThenFunc(s.handleMachineModels))
	mux.Handle("GET /api/imgproxy", pgChain.ThenFunc(s.handleAPIImageProxy))
	mux.Handle("GET /api/fx", pgChain.ThenFunc(s.handleAPIFxRate))

	// Standalone playground (separate port): which app to render + not-serious
	// per-user login & chat history. /api/mode is always safe; the rest 501/401
	// when the playground is disabled or the caller isn't logged in.
	mux.Handle("GET /api/mode", apiChain.ThenFunc(s.handlePlaygroundMode))
	mux.Handle("POST /auth/login", apiChain.ThenFunc(s.handlePlaygroundLogin))
	mux.Handle("POST /auth/signup", apiChain.ThenFunc(s.handlePlaygroundSignup))
	mux.Handle("POST /auth/logout", apiChain.ThenFunc(s.handlePlaygroundLogout))
	mux.Handle("GET /auth/me", apiChain.ThenFunc(s.handlePlaygroundMe))
	mux.Handle("GET /auth/accounts", apiChain.ThenFunc(s.handlePlaygroundAccounts))
	mux.Handle("GET /api/chats", apiChain.ThenFunc(s.handlePlaygroundChats))
	mux.Handle("PUT /api/chats", apiChain.ThenFunc(s.handlePlaygroundChats))
	mux.Handle("GET /api/prefs", apiChain.ThenFunc(s.handlePlaygroundPrefs))
	mux.Handle("PUT /api/prefs", apiChain.ThenFunc(s.handlePlaygroundPrefs))
	mux.Handle("GET /api/imagechats", apiChain.ThenFunc(s.handlePlaygroundImageChats))
	mux.Handle("PUT /api/imagechats", apiChain.ThenFunc(s.handlePlaygroundImageChats))
	mux.Handle("GET /api/videochats", apiChain.ThenFunc(s.handlePlaygroundVideoChats))
	mux.Handle("PUT /api/videochats", apiChain.ThenFunc(s.handlePlaygroundVideoChats))
	mux.Handle("GET /api/3dchats", apiChain.ThenFunc(s.handlePlaygroundThreeDChats))
	mux.Handle("PUT /api/3dchats", apiChain.ThenFunc(s.handlePlaygroundThreeDChats))
	mux.Handle("GET /api/speechchats", apiChain.ThenFunc(s.handlePlaygroundSpeechChats))
	mux.Handle("PUT /api/speechchats", apiChain.ThenFunc(s.handlePlaygroundSpeechChats))
	mux.Handle("GET /api/musicchats", apiChain.ThenFunc(s.handlePlaygroundMusicChats))
	mux.Handle("PUT /api/musicchats", apiChain.ThenFunc(s.handlePlaygroundMusicChats))
	mux.Handle("GET /api/musicscores", apiChain.ThenFunc(s.handlePlaygroundMusicScores))
	mux.Handle("PUT /api/musicscores", apiChain.ThenFunc(s.handlePlaygroundMusicScores))
	mux.Handle("POST /api/media", apiChain.ThenFunc(s.handlePlaygroundMediaUpload))
	mux.Handle("GET /api/media/{file...}", apiChain.ThenFunc(s.handlePlaygroundMedia))
	// Desktop actions on a file the assistant created (filesapi.go): loopback
	// callers only, checked in the handler.
	mux.Handle("POST /api/files/open", apiChain.ThenFunc(s.handleFilesOpen))
	mux.Handle("POST /api/files/clipboard", apiChain.ThenFunc(s.handleFilesClipboard))
	// Assistant memory is server-owned (model AND browser write it) — per-entry
	// CRUD, not the whole-blob PUT the other per-user files use. See memories.go.
	mux.Handle("GET /api/memories", apiChain.ThenFunc(s.handleMemories))
	mux.Handle("POST /api/memories", apiChain.ThenFunc(s.handleMemories))
	mux.Handle("DELETE /api/memories/{id}", apiChain.ThenFunc(s.handleMemories))

	// Server-owned turn runner: a chat turn runs as a server goroutine that
	// streams to disk + SSE, so a closed/refreshed tab no longer loses (or stops)
	// the answer. See turns_design.md / turns.go.
	mux.Handle("POST /api/chats/turn", apiChain.ThenFunc(s.handleTurnStart))
	mux.Handle("GET /api/chats/turn/stream", apiChain.ThenFunc(s.handleTurnStream))
	mux.Handle("GET /api/chats/turn/state", apiChain.ThenFunc(s.handleTurnState))
	mux.Handle("DELETE /api/chats/turn", apiChain.ThenFunc(s.handleTurnStop))
	mux.Handle("POST /api/chats/turn/approve", apiChain.ThenFunc(s.handleTurnApprove))
	mux.Handle("POST /api/chats/compact", apiChain.ThenFunc(s.handleTurnCompact))

	// Conversation titles off the vendored CPU title model, so naming a chat never
	// swaps or contends for a GPU model. Falls back to the chat model client-side
	// when this returns nothing. See titlegen.go.
	mux.Handle("POST /api/chats/title", apiChain.ThenFunc(s.handleChatTitle))

	// Per-model config editor (cogwheel) — read launch params + effective
	// override, save curated overrides, reset to autogen default, add named
	// variants. All no-op with 501 when -generate is not in use (s.autogen nil).
	mux.Handle("GET /api/models/{model}/config", adminChain.ThenFunc(s.handleAPIModelConfigGet))
	mux.Handle("PUT /api/models/{model}/override", adminChain.ThenFunc(s.handleAPIModelOverridePut))
	mux.Handle("DELETE /api/models/{model}/override", adminChain.ThenFunc(s.handleAPIModelOverrideDelete))
	mux.Handle("PUT /api/models/{model}/variant", adminChain.ThenFunc(s.handleAPIModelVariantPost))
	mux.Handle("PUT /api/models/{model}/display-name", adminChain.ThenFunc(s.handleAPIModelDisplayNamePut))
	mux.Handle("DELETE /api/models/{model}/display-name", adminChain.ThenFunc(s.handleAPIModelDisplayNameDelete))
	mux.Handle("GET /api/models/{model}/estimate", adminChain.ThenFunc(s.handleAPIModelEstimate))
	// LoRA adapters available to this model (the .gguf files in its resolved
	// LoRA folder), for the config editor's adapter picker.
	mux.Handle("GET /api/models/{model}/loras", adminChain.ThenFunc(s.handleAPIModelLoras))
	mux.Handle("PUT /api/models/{model}/preview", adminChain.ThenFunc(s.handleAPIModelCmdPreview))
	mux.Handle("PUT /api/models/{model}/adhoc-cmd", adminChain.ThenFunc(s.handleAPIModelAdhocCmd))
	mux.Handle("PUT /api/models/{model}/adhoc-load", adminChain.ThenFunc(s.handleAPIModelAdhocLoad))
	mux.Handle("DELETE /api/models/{model}/adhoc-load", adminChain.ThenFunc(s.handleAPIModelAdhocUnload))
	// Delete a model's weight file(s) from disk: GET is the dry run the
	// confirmation dialog renders, DELETE unloads, removes and regenerates.
	mux.Handle("GET /api/models/{model}/delete-plan", adminChain.ThenFunc(s.handleAPIModelDeletePlan))
	mux.Handle("DELETE /api/models/{model}/files", adminChain.ThenFunc(s.handleAPIModelDeleteFiles))

	// Global settings editor (dashboard GPU-memory card): read effective
	// settings + defaults, save a manual VRAM target/headroom patch, reset it.
	mux.Handle("GET /api/settings", adminChain.ThenFunc(s.handleAPISettingsGet))
	mux.Handle("PUT /api/settings", adminChain.ThenFunc(s.handleAPISettingsPut))
	mux.Handle("DELETE /api/settings", adminChain.ThenFunc(s.handleAPISettingsDelete))
	mux.Handle("PUT /api/settings/slotcache", adminChain.ThenFunc(s.handleAPISlotCachePut))
	// The other global-settings sections. Separate routes rather than fields on
	// PUT /api/settings because each owns a disjoint slice of the settings patch
	// and saves on its own — see configapi_globals.go. DELETE resets the advanced
	// knobs only, leaving memory/guard settings alone.
	mux.Handle("PUT /api/settings/guards", adminChain.ThenFunc(s.handleAPIGuardsPut))
	mux.Handle("PUT /api/settings/advanced", adminChain.ThenFunc(s.handleAPIAdvancedPut))
	mux.Handle("DELETE /api/settings/advanced", adminChain.ThenFunc(s.handleAPIAdvancedDelete))
	// Process-level settings (ports, remote access, updates, HF token). Unlike
	// every other settings route these do NOT regenerate or reload: they are
	// read by main() at startup, so they take effect at the next launch.
	mux.Handle("GET /api/settings/app", adminChain.ThenFunc(s.handleAPIAppSettingsGet))
	mux.Handle("PUT /api/settings/app", adminChain.ThenFunc(s.handleAPIAppSettingsPut))
	// "Start with the system" — OS state (Windows Run key), NOT autogen config,
	// so it works without -generate and is shared across installs. See autostart.go.
	mux.Handle("GET /api/autostart", adminChain.ThenFunc(s.handleAPIAutostartGet))
	mux.Handle("PUT /api/autostart", adminChain.ThenFunc(s.handleAPIAutostartPut))
	mux.Handle("GET /api/backends", adminChain.ThenFunc(s.handleAPIBackendsList))
	mux.Handle("PUT /api/settings/backends", adminChain.ThenFunc(s.handleAPIBackendsPut))
	mux.Handle("POST /api/settings/backend/pick", adminChain.ThenFunc(s.handleAPIBackendPick))
	// Managed backend installs (download/update/roll back an upstream build).
	// Distinct from the routes above, which register a hand-entered exe path.
	mux.Handle("GET /api/backends/catalog", adminChain.ThenFunc(s.handleAPIBackendCatalog))
	mux.Handle("GET /api/backends/jobs", adminChain.ThenFunc(s.handleAPIBackendJobs))
	mux.Handle("GET /api/backends/{component}/releases", adminChain.ThenFunc(s.handleAPIBackendReleases))
	mux.Handle("POST /api/backends/install", adminChain.ThenFunc(s.handleAPIBackendInstall))
	mux.Handle("POST /api/backends/activate", adminChain.ThenFunc(s.handleAPIBackendActivate))
	mux.Handle("POST /api/backends/default", adminChain.ThenFunc(s.handleAPIBackendDefault))
	mux.Handle("POST /api/backends/uninstall", adminChain.ThenFunc(s.handleAPIBackendUninstall))
	mux.Handle("GET /api/backends/{component}/resolve", adminChain.ThenFunc(s.handleAPIBackendResolve))
	mux.Handle("GET /api/backends/sources", adminChain.ThenFunc(s.handleAPIBackendSourcesList))
	mux.Handle("GET /api/backends/sources/assets", adminChain.ThenFunc(s.handleAPIBackendSourceAssets))
	mux.Handle("POST /api/backends/sources", adminChain.ThenFunc(s.handleAPIBackendSourceSave))
	mux.Handle("POST /api/backends/sources/delete", adminChain.ThenFunc(s.handleAPIBackendSourceDelete))

	// Model browser + downloader. The {id...} wildcard is required: a repo id is
	// "owner/name", i.e. it carries its own slash.
	mux.Handle("GET /api/hub/sources", adminChain.ThenFunc(s.handleAPIHubSources))
	mux.Handle("GET /api/hub/search", adminChain.ThenFunc(s.handleAPIHubSearch))
	mux.Handle("GET /api/hub/model/{id...}", adminChain.ThenFunc(s.handleAPIHubModel))
	mux.Handle("GET /api/hub/avatar", adminChain.ThenFunc(s.handleAPIHubAvatar))
	mux.Handle("GET /api/hub/estimate", adminChain.ThenFunc(s.handleAPIHubEstimate))
	mux.Handle("GET /api/hub/companions", adminChain.ThenFunc(s.handleAPIHubCompanions))
	// The audio.cpp catalog: a curated view over the same downloader, built from
	// the model_specs/ the installed backend ships (see audiocppcatalog.go).
	mux.Handle("GET /api/hub/audiocpp", adminChain.ThenFunc(s.handleAPIHubAudioCpp))
	mux.Handle("GET /api/hub/jobs", adminChain.ThenFunc(s.handleAPIHubJobs))
	mux.Handle("POST /api/hub/download", adminChain.ThenFunc(s.handleAPIHubDownload))
	mux.Handle("POST /api/hub/cancel", adminChain.ThenFunc(s.handleAPIHubCancel))
	mux.Handle("POST /api/hub/pause", adminChain.ThenFunc(s.handleAPIHubPause))
	mux.Handle("POST /api/hub/resume", adminChain.ThenFunc(s.handleAPIHubResume))
	mux.Handle("POST /api/hub/clear", adminChain.ThenFunc(s.handleAPIHubClear))
	mux.Handle("POST /api/hub/reveal", adminChain.ThenFunc(s.handleAPIHubReveal))
	mux.Handle("GET /api/hub/files", adminChain.ThenFunc(s.handleAPIHubFiles))
	mux.Handle("GET /api/hub/disk-usage", adminChain.ThenFunc(s.handleAPIHubDiskUsage))
	mux.Handle("GET /api/kvcache", adminChain.ThenFunc(s.handleAPIKvCache))
	mux.Handle("GET /api/canon", adminChain.ThenFunc(s.handleAPICanon))
	// Per-category scan folder (Models tab folder icon) — opens the host's native
	// folder dialog, then sets settings.categoryRoots[category].
	mux.Handle("POST /api/settings/root/pick", adminChain.ThenFunc(s.handleAPISettingsRootPick))
	// Per-category LoRA folder (Models tab, beside the scan folder above) — sets
	// settings.loraDirs[category], or clears it with {clear:true}.
	mux.Handle("POST /api/settings/loradir/pick", adminChain.ThenFunc(s.handleAPISettingsLoraDirPick))
	// Generic native folder dialog that returns the chosen path without persisting
	// (slot-cache directory field binds it, then saves on demand).
	mux.Handle("POST /api/pick-folder", adminChain.ThenFunc(s.handleAPIPickFolder))
	// Generic native open-file dialog, kind-whitelisted (?kind=template) — the
	// chat-template-file field binds the returned path.
	mux.Handle("POST /api/pick-file", adminChain.ThenFunc(s.handleAPIPickFile))
	// Browser-rendered picker for when the two above 501 (headless server, or
	// a dashboard open from another machine). Read-only, confined to the models
	// and backends folders.
	mux.Handle("GET /api/pick/browse", adminChain.ThenFunc(s.handleAPIPickBrowse))

	// Fleet-wide default variants (e.g. game) — surfaced per-model in the editor
	// but saved globally to settings.defaultVariants.
	mux.Handle("PUT /api/default-variants", adminChain.ThenFunc(s.handleAPIDefaultVariantsPut))

	// API-key manager (admin-only): list/create/delete named keys with optional
	// per-model scoping. 501 without -generate.
	// Connected machines (machines.go). /m/ is the model API of another machine, so
	// it takes the same key as the one here; the rest is the operator's.
	mux.Handle("/m/{machine}/{path...}", discoveryChain.ThenFunc(s.handleMachineAPI))
	mux.Handle("GET /api/machines", adminChain.ThenFunc(s.handleMachines))
	mux.Handle("GET /api/machines/tailnet", adminChain.ThenFunc(s.handleMachineTailnet))
	mux.Handle("POST /api/machines/offer", adminChain.ThenFunc(s.handleMachineOffer))
	mux.Handle("DELETE /api/machines/offer", adminChain.ThenFunc(s.handleMachineOfferCancel))
	mux.Handle("POST /api/machines/pair", adminChain.ThenFunc(s.handleMachinePair))
	mux.Handle("PUT /api/machines/auto", adminChain.ThenFunc(s.handleMachineAuto))
	mux.Handle("PUT /api/machines/borrow", adminChain.ThenFunc(s.handleMachineBorrow))
	mux.Handle("PATCH /api/machines/{id}", adminChain.ThenFunc(s.handleMachineChange))
	mux.Handle("DELETE /api/machines/{id}", adminChain.ThenFunc(s.handleMachineRemove))
	mux.Handle("/api/machines/{id}/view/{path...}", adminChain.ThenFunc(s.handleMachineView))

	mux.Handle("GET /api/apikeys", adminChain.ThenFunc(s.handleAPIKeysGet))
	mux.Handle("POST /api/apikeys", adminChain.ThenFunc(s.handleAPIKeyUpsert))
	mux.Handle("DELETE /api/apikeys/{name}", adminChain.ThenFunc(s.handleAPIKeyDelete))

	// Prompt-enhancer manager (admin-only): the rewrite models an image model can
	// delegate its prompt to, each with its fixed system prompt. Whole-list PUT.
	mux.Handle("GET /api/prompt-enhancers", adminChain.ThenFunc(s.handlePromptEnhancersGet))
	mux.Handle("PUT /api/prompt-enhancers", adminChain.ThenFunc(s.handlePromptEnhancersPut))
	mux.Handle("GET /api/prompt-enhancers/detected", adminChain.ThenFunc(s.handlePromptEnhancersDetected))
	mux.Handle("GET /api/extra-models", adminChain.ThenFunc(s.handleExtraModelsGet))
	mux.Handle("PUT /api/extra-models", adminChain.ThenFunc(s.handleExtraModelsPut))

	var h http.Handler = chain.New(CreateRequestLogMiddleware(s.proxylog), CreateCORSMiddleware(), s.createSiteGuardMiddleware()).Then(explainNotFound(mux))
	s.handler.Store(&h)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	(*s.handler.Load()).ServeHTTP(w, r)
}

// CloseStreams cancels long-lived response streams (Server-Sent Events) so a
// graceful httpServer.Shutdown can drain without blocking on them. It does not
// tear down routers; call Shutdown for that. Safe to call repeatedly.
func (s *Server) CloseStreams() {
	s.shutdownFn()
}

// Shutdown stops the local and peer routers in parallel. It is idempotent;
// repeated calls return nil without re-running shutdown.
//
// Callers must drain inflight HTTP requests (httpServer.Shutdown) before
// calling this, otherwise inflight requests 502 when their processes are torn
// down. Call CloseStreams before httpServer.Shutdown so SSE streams do not
// block the drain.
func (s *Server) Shutdown(timeout time.Duration) error {
	if !s.shuttingDown.CompareAndSwap(false, true) {
		return nil
	}
	s.shutdownFn()

	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error

	for _, rt := range []router.Router{s.local, s.peer} {
		if rt == nil {
			continue
		}
		wg.Add(1)
		go func(rt router.Router) {
			defer wg.Done()
			if err := rt.Shutdown(timeout); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}(rt)
	}

	wg.Wait()
	return errors.Join(errs...)
}
