package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/event"
	"github.com/quartermaster-labs/quartermaster/internal/perf"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// apiModel is one entry in the /api/events modelStatus payload.
type apiModel struct {
	Id           string         `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	State        string         `json:"state"`
	Unlisted     bool           `json:"unlisted"`
	PeerID       string         `json:"peerID"`
	Aliases      []string       `json:"aliases,omitempty"`
	Capabilities map[string]any `json:"capabilities,omitempty"`
	// Family is the gguf path shared by a model's variants (ctx tiers, game,
	// judge); the UI groups rows by it. Empty when the cmd has no model path.
	Family string `json:"family,omitempty"`
	// Group is the model's swap group; Listeners are the listen addresses that
	// expose that group (its catalog/port). The UI sections the catalog by these
	// so each port shows only its own models. Empty when ungrouped/unrestricted.
	Group     string   `json:"group,omitempty"`
	Listeners []string `json:"listeners,omitempty"`
	// Ctx is the context window ONE conversation gets, 0 when the command takes
	// no such flag (image/audio backends). On a multi-slot model that is the
	// launched -c divided by Slots: llama.cpp splits -c evenly across the slots,
	// so reporting it raw would promise 4x the context any single chat can hold.
	Ctx int `json:"ctx,omitempty"`
	// Slots is the number of concurrent conversation slots the model serves
	// (--parallel N). Omitted for the single-slot default.
	Slots int `json:"slots,omitempty"`
	// ModelKey / FamilyKey are the Models table's grouping keys, derived from the
	// gguf HEADER where it carries an identity and from the model id otherwise
	// (see modelKeys). Rows sharing a ModelKey are one model listed once with a
	// pill per quant; rows sharing a FamilyKey are finetunes of one base. The UI
	// must not re-derive these from the id - that guessing game is what made one
	// model show up as several rows.
	ModelKey  string `json:"modelKey,omitempty"`
	FamilyKey string `json:"familyKey,omitempty"`
	// Quant is the weight type named by the gguf FILENAME ("Q4_K_M"), and SizeGB
	// its on-disk size. Both drive the Models table's spreadsheet columns; "" / 0
	// when the command has no model path or the file is unreadable.
	//
	// QuantLabel is the same fact read off the TENSORS ("Q4_K", "IQ4_XS mix"),
	// sent only when the filename named nothing, and is display-only: the table
	// merges two folders' copies of a model on Quant, and a computed label two
	// unrelated builds happen to share is not that agreement. See modelKeys.
	Quant      string  `json:"quant,omitempty"`
	QuantLabel string  `json:"quantLabel,omitempty"`
	SizeGB     float64 `json:"sizeGB,omitempty"`
	// EstVramGB / EstRamGB are the autogen sizer's predicted footprint for this
	// model, carried in the generated config. EstVramGB is also the router's
	// admission input; EstRamGB is non-zero only when weights are CPU-offloaded.
	EstVramGB float64 `json:"estVramGB,omitempty"`
	EstRamGB  float64 `json:"estRamGB,omitempty"`
	// GenDefaults are the image-generation defaults this model is launched with,
	// read back off its own command line (--steps/--cfg-scale/...). The playground
	// sends an explicit value on EVERY /sdapi request, so those launch flags are
	// otherwise dead: a per-request field always wins. Surfacing them lets the UI
	// seed its panel from the model's real configuration instead of a hardcoded
	// substring table. nil for anything that is not an image model.
	GenDefaults *apiGenDefaults `json:"genDefaults,omitempty"`
	// RunningCmd is the actual argv the process spawned with, set only while the
	// model is running. It differs from the config command after a live config
	// edit (new args apply on next load) or a spawn-time offload rewrite, so the
	// UI shows what the model is REALLY loaded with, not the pending config.
	RunningCmd string `json:"runningCmd,omitempty"`
	// DemotedMB is how much of the RUNNING process Windows placed in system memory
	// instead of VRAM at load (vramdemotion.go). 0 = none detected or not checked.
	// A demoted model decodes several times slower at long context, so the UI
	// says so and offers a reload, which is placed with that much less VRAM.
	DemotedMB int `json:"demotedMB,omitempty"`
	// DemotedFixed: that demoted load was a pinned placement with a chosen
	// window, launched over the card as written. A reload spills the same way,
	// so the UI names the knobs instead of offering one.
	DemotedFixed bool `json:"demotedFixed,omitempty"`
	// Failure is why its last load did not work, or why it quit while running;
	// gone once it starts again. Admin callers only: the text is the backend's own
	// and names files on this machine.
	Failure *apiFailure `json:"failure,omitempty"`
	// PromptEnhancer is the rewrite model this IMAGE model hands its prompt to
	// before rendering, already joined to its system prompt. nil for every model
	// that has not opted in, which is all of them by default. The playground
	// shows an Enhance button only when this is present.
	PromptEnhancer *apiPromptEnhancer `json:"promptEnhancer,omitempty"`
	// PromptEnhancerEdit is the enhancer for the img2img direction (Qwen ships
	// PE-T2I and PE-I2I as a pair and they are not interchangeable). Resolved the
	// same way; nil when the model named none, in which case the client falls
	// back to PromptEnhancer for both directions.
	PromptEnhancerEdit *apiPromptEnhancer `json:"promptEnhancerEdit,omitempty"`
	// AlphaPrompt is the model-card wording that asks this image model for a
	// transparent background (see imagealpha.go). nil = no such mode; the
	// playground shows its transparency button only when this is present.
	AlphaPrompt *alphaPrompt `json:"alphaPrompt,omitempty"`
}

// apiPromptEnhancer is the resolved rewrite model an image model delegates its
// prompt to: the model's `promptEnhancer` id joined to the top-level
// promptEnhancers entry it names, so the client gets the id AND the fixed system
// prompt in one payload instead of fetching a second document.
//
// Resolved here rather than shipped raw because a dangling id is a normal state
// (the enhancer's gguf was deleted, the settings row was removed) and the client
// has nothing useful to do with one. Unresolvable => nil, which the UI reads as
// "this model has no enhancer" and hides the button.
type apiPromptEnhancer struct {
	Model string `json:"model"`
	// Name is the display label; always filled, falling back to Model, so the
	// UI never has to decide what to render.
	Name string `json:"name"`
	// SystemPrompt is the fixed instruction the enhancer runs under. Sent in
	// full: the client builds the rewrite request itself, and a PE model without
	// its prompt answers the instruction instead of rewriting it.
	SystemPrompt string `json:"systemPrompt"`
	// Vision: attach the reference image(s) to the rewrite request.
	Vision bool `json:"vision,omitempty"`
}

// promptEnhancerFor resolves one of a model's enhancer ids into the payload the
// client needs to make the rewrite call: the id, a label, and the system prompt
// to run under. modelPrompt is the IMAGE MODEL's own prompt for this direction.
//
// The settings row is optional. An id can arrive from three places now - a
// settings row, free text typed into the model editor, or name-based detection
// on disk - and only the first has a row. An id with no row used to resolve to
// nil, which hid the button with no explanation; it now resolves to itself, and
// the prompt comes from whichever source has one:
//
//	the image model's own prompt  >  the shared row's  >  none
//
// The model wins because it is the more specific statement: the same rewriter is
// reused across checkpoints that want very different output, and the prompt the
// user pasted into THIS model's dialog is the one they wrote for it.
//
// The lookup is case-insensitive: the ids are filename-derived and get copied
// between the settings page and the model editor by hand.
func promptEnhancerFor(cfg config.Config, enhancerID, modelPrompt string) *apiPromptEnhancer {
	id := strings.TrimSpace(enhancerID)
	if id == "" || strings.EqualFold(id, autogen.PEDisabled) {
		return nil
	}
	out := &apiPromptEnhancer{Model: id, Name: id}
	hasRow := false
	for key, e := range cfg.PromptEnhancers {
		if !strings.EqualFold(strings.TrimSpace(key), id) {
			continue
		}
		hasRow = true
		out.Model = strings.TrimSpace(key)
		out.Name = strings.TrimSpace(e.Name)
		if out.Name == "" {
			out.Name = out.Model
		}
		out.SystemPrompt = e.SystemPrompt
		out.Vision = e.Vision
		break
	}
	if p := strings.TrimSpace(modelPrompt); p != "" {
		out.SystemPrompt = modelPrompt
	}
	// With no row there is nobody to declare vision, and the id itself is the only
	// evidence. An "-i2i" rewriter is asked to rewrite an instruction ABOUT a
	// picture, so withholding that picture is the worse default. A row that says
	// vision: false is a deliberate statement and is left alone.
	if dir, _, ok := autogen.PromptEnhancerID(id); !hasRow && ok && dir == autogen.PEDirEdit {
		out.Vision = true
	}
	return out
}

// apiGenDefaults is the sd-server generation defaults carried on a model's
// launch line. Zero/empty fields mean the flag is absent, i.e. the model states
// no opinion and the client should keep its own default.
type apiGenDefaults struct {
	Steps   int     `json:"steps,omitempty"`
	Cfg     float64 `json:"cfg,omitempty"`
	Sampler string  `json:"sampler,omitempty"`
	Width   int     `json:"width,omitempty"`
	Height  int     `json:"height,omitempty"`
	// Frames and Fps are video-only (--video-frames / --fps). Present here
	// rather than in a separate struct because the Video tab is a clone of the
	// Images panel and reads the same object; an image model simply leaves them
	// zero. Frames matters more than it looks: sd-server's own default is 1,
	// i.e. a single still, so a Video tab that did not seed from this would ask
	// for one frame unless the user thought to change it.
	Frames int `json:"frames,omitempty"`
	Fps    int `json:"fps,omitempty"`
}

// genDefaults reads the generation flags autogen emitted onto an image model's
// command line. It is deliberately parsed from the command rather than carried
// as separate config fields: the command is what the process actually runs
// with, so a hand-edited cmd cannot drift from what the UI reports.
func genDefaults(info *config.CmdInfo) *apiGenDefaults {
	g := &apiGenDefaults{}
	if v, ok := info.Value("--steps"); ok {
		g.Steps, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if v, ok := info.Value("--cfg-scale"); ok {
		g.Cfg, _ = strconv.ParseFloat(strings.TrimSpace(v), 64)
	}
	if v, ok := info.Value("--sampling-method"); ok {
		g.Sampler = strings.TrimSpace(v)
	}
	if v, ok := info.Value("--width", "-W"); ok {
		g.Width, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if v, ok := info.Value("--height", "-H"); ok {
		g.Height, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if v, ok := info.Value("--video-frames"); ok {
		g.Frames, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if v, ok := info.Value("--fps"); ok {
		g.Fps, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if *g == (apiGenDefaults{}) {
		return nil
	}
	return g
}

// modelListeners adds the port a model has to itself to its group's addresses.
func modelListeners(group []string, mc config.ModelConfig) []string {
	if mc.ListenPort == 0 {
		return group
	}
	return append(slices.Clone(group), config.ModelPortAddr(mc.ListenPort))
}

// groupIndex maps each model ID to its group name (first group listing it as a
// member), and each group to the sorted listen addresses that expose it. Used
// to tag the modelStatus payload so the UI can section the catalog by port.
func (s *Server) groupIndex() (modelGroup map[string]string, groupListeners map[string][]string) {
	cfg := s.config()
	modelGroup = make(map[string]string)
	for gid, gc := range cfg.Groups {
		for _, mid := range gc.Members {
			if _, exists := modelGroup[mid]; !exists {
				modelGroup[mid] = gid
			}
		}
	}
	groupListeners = make(map[string][]string)
	for addr, lc := range cfg.Listeners {
		for _, gid := range lc.Groups {
			groupListeners[gid] = append(groupListeners[gid], addr)
		}
	}
	for gid := range groupListeners {
		sort.Strings(groupListeners[gid])
	}
	return modelGroup, groupListeners
}

type apiFailure struct {
	Reason string `json:"reason"`
	// At is unix ms: it tells one failure from the next, so dismissing the last
	// one does not hide a new one.
	At      int64 `json:"at"`
	Crashed bool  `json:"crashed,omitempty"`
}

func (s *Server) modelFailure(id string) *apiFailure {
	f, ok := s.local.LastFailure(id)
	if !ok {
		return nil
	}
	return &apiFailure{Reason: f.Reason, At: f.At.UnixMilli(), Crashed: f.Crashed}
}

// hideFailures drops what a playground caller, who may be anyone on the LAN,
// has no business reading.
func hideFailures(models []apiModel) {
	for i := range models {
		models[i].Failure = nil
	}
}

// modelStatus returns every configured model joined with its current process
// state (defaulting to "stopped"), followed by peer models.
func (s *Server) modelStatus() []apiModel {
	running := s.local.RunningModels()
	cfg := s.config()

	ids := make([]string, 0, len(cfg.Models))
	for id := range cfg.Models {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	modelGroup, groupListeners := s.groupIndex()

	models := make([]apiModel, 0, len(ids))
	for _, id := range ids {
		mc := cfg.Models[id]
		state := "stopped"
		var runningCmd string
		if st, ok := running[id]; ok {
			state = string(st)
			// Actual spawned argv — what the model is really serving under, which
			// differs from mc.Cmd after a live edit or offload rewrite. "" until ready.
			runningCmd, _ = s.local.LaunchedCmd(id)
		}
		_, capsMap, _, _ := renderCapabilities(mc.Capabilities)
		// Whether the voice list can be read WITHOUT loading the model. For every
		// other speech engine the list lives inside the process, so the playground
		// must not fetch it on tab open; for audio.cpp we answer it off disk
		// (audiocppvoices.go), and gating on "model is ready" there is what hid a
		// freshly cloned voice from the picker.
		if !mc.AudioCpp.Empty() {
			if capsMap == nil {
				capsMap = map[string]any{}
			}
			capsMap["voice_list_offline"] = true
		}
		gid := modelGroup[id]
		info := config.ParseCmd(mc.Cmd)
		// A decision model on a llama-server from before /v1/systemone existed
		// cannot serve it. The UI asks for a backend update before loading one
		// (decisionsupport.go); unknown (exe not found) claims nothing.
		if mc.Capabilities.Decision && len(info.Argv) > 0 {
			if ok, known := backendServesSystemOne(info.Argv[0]); known && !ok {
				capsMap["decision_backend_outdated"] = true
			}
		}
		ctxSize, slots := perSlotCtx(info)
		gguf := modelGguf(mc)
		family := catalogFamily(mc)
		if !mc.AudioCpp.Empty() {
			gguf = family // the block may name a folder, which has no size or quant
		}
		quantName, quantLabel, modelKey, familyKey := modelKeys(gguf, id)
		modelKey = engineScopedKey(modelKey, mc)
		models = append(models, apiModel{
			Id:                 id,
			Name:               mc.Name,
			Description:        mc.Description,
			State:              state,
			Unlisted:           mc.Unlisted,
			Aliases:            mc.Aliases,
			Capabilities:       capsMap,
			Family:             family,
			Group:              gid,
			Listeners:          modelListeners(groupListeners[gid], mc),
			Ctx:                ctxSize,
			Slots:              slots,
			ModelKey:           modelKey,
			FamilyKey:          familyKey,
			Quant:              quantName,
			QuantLabel:         quantLabel,
			SizeGB:             fileSizeGB(gguf),
			GenDefaults:        genDefaults(info),
			PromptEnhancer:     promptEnhancerFor(cfg, mc.PromptEnhancer, mc.PromptEnhancerPrompt),
			PromptEnhancerEdit: promptEnhancerFor(cfg, mc.PromptEnhancerEdit, mc.PromptEnhancerEditPrompt),
			AlphaPrompt:        modelAlphaPrompt(id, mc.Cmd),
			EstVramGB:          mc.EstVramGB,
			EstRamGB:           mc.EstRamGB,
			RunningCmd:         runningCmd,
			DemotedMB:          s.demotion.liveMB(id),
			DemotedFixed:       s.demotion.liveFixed(id),
			Failure:            s.modelFailure(id),
		})
	}

	for peerID, peer := range cfg.Peers {
		for _, modelID := range peer.Models {
			models = append(models, apiModel{Id: modelID, PeerID: peerID})
		}
	}

	return models
}

// handleAPICatalog serves the FULL local catalog as JSON — the same payload the
// dashboard gets pushed over /api/events, but pullable. Unlike /v1/models it is
// not the OpenAI discovery route: it is not filtered by an API key's model scope
// and it keeps unlisted entries (synthetic ctx/backend variants), so an
// inspection client (the quartermaster_inspect chat tool) sees every model that
// exists rather than the slice one key is allowed to call.
func (s *Server) handleAPICatalog(w http.ResponseWriter, r *http.Request) {
	models := s.modelStatus()
	if !s.adminAllowed(r) {
		hideFailures(models)
	}
	writeJSON(w, map[string]any{"models": models})
}

// handleAPIUnloadAll stops every running local process.
func (s *Server) handleAPIUnloadAll(w http.ResponseWriter, r *http.Request) {
	s.local.Unload(apiUnloadTimeout)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"msg": "ok"})
}

// handleAPIUnloadModel stops a single named local process.
func (s *Server) handleAPIUnloadModel(w http.ResponseWriter, r *http.Request) {
	requested := strings.TrimPrefix(r.PathValue("model"), "/")
	cfg := s.config()
	realName, found := cfg.RealModelName(requested)
	if !found {
		shared.SendResponse(w, r, http.StatusNotFound, "model not found")
		return
	}
	if !s.local.Handles(realName) {
		shared.SendResponse(w, r, http.StatusNotFound, "no local server found for requested model")
		return
	}
	s.local.Unload(apiUnloadTimeout, realName)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// handleAPIMetrics serves the activity log as a JSON array.
func (s *Server) handleAPIMetrics(w http.ResponseWriter, r *http.Request) {
	data, err := s.metrics.getMetricsJSON()
	if err != nil {
		shared.SendResponse(w, r, http.StatusInternalServerError, "failed to get metrics")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

// handleAPIBackendMetrics serves the latest scraped backend /metrics + /props
// snapshot (per running llama-server: KV-cache fill, slots, throughput totals).
func (s *Server) handleAPIBackendMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.backendMetrics.snapshot())
}

// handleAPIVramTotal answers the one thing the playground needs from the GPU
// monitor: how big the card (pool) is, for the Video tab's fit warning. It is on
// pgChain so a remote playground can ask once, where /api/performance is admin
// only (a denied poll logged a WARN every 2s). Total only, on purpose: live
// usage and the desktop's other VRAM holders stay behind the admin gate.
// total_mb is 0 when there is no GPU telemetry.
func (s *Server) handleAPIVramTotal(w http.ResponseWriter, r *http.Request) {
	total := 0
	if s.perf != nil {
		_, gpuStats := s.perf.Current()
		if p := pooledVramStats(gpuStats, s.offloadSettingsVal().MultiGpuEnabled(), s.offloadSettingsVal().DevicePolicy()); p != nil {
			total = p.TotalMB
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]int{"total_mb": total})
}

// handleAPIPerformance serves the buffered system/GPU stats, optionally
// filtered to samples after the ?after=<RFC3339> timestamp.
func (s *Server) handleAPIPerformance(w http.ResponseWriter, r *http.Request) {
	if s.perf == nil {
		shared.SendResponse(w, r, http.StatusServiceUnavailable, "performance monitor not available")
		return
	}

	sysStats, gpuStats := s.perf.Current()

	// Computed BEFORE the ?after= filter below. Pooling needs one sample per
	// device, and the filter is a plain timestamp cut that can drop a card whose
	// newest reading happens to predate the cursor, which would silently halve
	// the pooled total for that poll.
	pooled := pooledVramStats(gpuStats, s.offloadSettingsVal().MultiGpuEnabled(), s.offloadSettingsVal().DevicePolicy())

	if afterStr := r.URL.Query().Get("after"); afterStr != "" {
		after, err := time.Parse(time.RFC3339, afterStr)
		if err != nil {
			shared.SendResponse(w, r, http.StatusBadRequest, "invalid 'after' timestamp, use RFC3339 format")
			return
		}
		filteredSys := make([]perf.SysStat, 0, len(sysStats))
		for _, st := range sysStats {
			if st.Timestamp.After(after) {
				filteredSys = append(filteredSys, st)
			}
		}
		sysStats = filteredSys

		filteredGpu := make([]perf.GpuStat, 0, len(gpuStats))
		for _, g := range gpuStats {
			if g.Timestamp.After(after) {
				filteredGpu = append(filteredGpu, g)
			}
		}
		gpuStats = filteredGpu
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"sys_stats": sysStats,
		"gpu_stats": gpuStats,
		// The VRAM gauge's numbers, pooled across every eligible adapter. The
		// gauge cannot derive these from gpu_stats: that is a flat per-device
		// history, so "the newest entry" is whichever card the monitor
		// enumerated last, and a 12 GB + 16 GB pair drew a 16 GB bar (issue #4).
		// Null when there is no GPU telemetry, which the UI shows as no reading.
		"gpu_pooled": pooled,
		"foreign":    s.foreignGPU(r.Context()),
		// Idle system-VRAM floor (MiB) sampled server-side; 0 = not observed yet.
		"system_mb": s.systemVramMB.Load(),
		// OOM guard: VRAM (MiB) held by everything that is NOT one of our
		// children, and the card total it is measured against. Unlike "foreign"
		// above — which counts only stray llama-server/sd-server instances by name
		// — this is the whole rest of the desktop (a game, a browser, the
		// compositor), because that is what actually shrinks the budget the router
		// admits models into. Omitted when there is no trustworthy reading.
		"guard": s.vramGuardStats(),
	})
}

// foreignVram is the current-snapshot tally of GPU memory held by llama-server /
// sd-server processes that this instance did NOT spawn — i.e. a stray llama.cpp
// left running elsewhere. The UI shows MB as a red gauge segment.
type foreignVram struct {
	MB    int            `json:"mb"`
	Procs []perf.GpuProc `json:"procs,omitempty"`
}

// isInferenceProc reports whether a GPU process name looks like a llama.cpp /
// stable-diffusion server. ponytail: substring heuristic; widen if other
// backends with distinct binary names show up.
func isInferenceProc(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "llama-server") || strings.Contains(n, "sd-server")
}

// foreignGPU lists inference processes using GPU memory whose pid is not one of
// our managed children. Uses nvidia-smi on NVIDIA and a vendor-neutral PDH
// per-process VRAM source on non-NVIDIA Windows (AMD/Intel); zero tally when no
// source is available.
func (s *Server) foreignGPU(ctx context.Context) foreignVram {
	procs := perf.QueryComputeApps(ctx)
	if len(procs) == 0 {
		return foreignVram{}
	}
	ours := make(map[int]bool)
	for _, pid := range s.local.RunningPIDs() {
		ours[pid] = true
	}
	out := foreignVram{}
	for _, p := range procs {
		if ours[p.PID] || !isInferenceProc(p.Name) {
			continue
		}
		out.MB += p.MemMB
		out.Procs = append(out.Procs, p)
	}
	return out
}

// pooledVram is the VRAM gauge's view of the machine: one bar covering every
// adapter the router will actually load on, matching the pooled budget it admits
// against. Devices is carried so the UI can say "across 2 GPUs" rather than
// leaving a 28 GB total looking like a card nobody owns.
type pooledVram struct {
	UsedMB  int `json:"used_mb"`
	TotalMB int `json:"total_mb"`
	Devices int `json:"devices"`
}

// pooledVramStats sums the newest reading of each eligible adapter. nil when
// there is no usable telemetry, so the UI renders "no GPU reading" instead of a
// zeroed bar. Deliberately NOT a perf.GpuStat: the pooled figure is only
// meaningful for memory, and a synthetic stat would carry a temperature and a
// power draw that belong to no physical card.
func pooledVramStats(gpus []perf.GpuStat, multi bool, policy autogen.GpuPolicy) *pooledVram {
	eligible := autogen.EligibleGpuStats(gpus, multi, policy)
	if len(eligible) == 0 {
		return nil
	}
	stat, ok := pooledGPUStat(gpus, multi, policy)
	if !ok {
		return nil
	}
	return &pooledVram{UsedMB: stat.MemUsedMB, TotalMB: stat.MemTotalMB, Devices: len(eligible)}
}

// vramGuardStats reports the OOM guard's current view of the card for the
// dashboard: foreign VRAM, the card total, and the ceiling the router admits
// against. nil when the guard isn't wired (hand-written config, no perf
// monitor) or has no trustworthy reading yet — the UI must then show nothing
// rather than a zero, which would read as "nothing else is using the GPU".
func (s *Server) vramGuardStats() map[string]any {
	if s.vramGuard == nil {
		return nil
	}
	foreignMB, floorMB, totalMB, ok := s.vramGuard.snapshot()
	if !ok {
		return nil
	}
	// floor_mb is the desktop's idle cost. Only foreign_mb ABOVE it is pressure —
	// showing the raw foreign figure alone would make an idle box look loaded.
	out := map[string]any{"foreign_mb": foreignMB, "floor_mb": floorMB, "total_mb": totalMB}
	if ceilingGB, ok := s.vramGuard.ceilingGB(); ok {
		out["ceiling_gb"] = math.Round(ceilingGB*10) / 10
	}
	return out
}

// handleAPIVersion serves the build metadata.
func (s *Server) handleAPIVersion(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"version":    s.build.Version,
		"commit":     s.build.Commit,
		"build_date": s.build.Date,
	}
	// The machine's name heads the side menu. This route is open to every listener,
	// so only whoever may use the dashboard is told it.
	if s.adminAllowed(r) && !isPlaygroundRequest(r) {
		if host, err := os.Hostname(); err == nil {
			out["host"] = host
		}
	}
	// Surface the update status so the UI can show an "update available" banner.
	// blocked/restart come along so the banner can say what will actually happen
	// (restart itself vs "restart the service to apply") instead of promising a
	// seamless swap the environment won't allow.
	if s.updater != nil && s.updater.Enabled() {
		st := s.updater.Status()
		out["update_available"] = st.Available
		out["latest_version"] = st.Latest
		out["release_url"] = st.ReleaseURL
		out["update_blocked"] = st.Blocked
		out["update_restart"] = st.Restart
		out["update_phase"] = st.Phase
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// handleAPICapture returns the stored request/response capture for a metric ID.
func (s *Server) handleAPICapture(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		shared.SendResponse(w, r, http.StatusBadRequest, "invalid capture ID")
		return
	}

	capture := s.metrics.getCaptureByID(id)
	if capture == nil {
		shared.SendResponse(w, r, http.StatusNotFound, "capture not found")
		return
	}

	jsonBytes, err := json.Marshal(capture)
	if err != nil {
		shared.SendResponse(w, r, http.StatusInternalServerError, "failed to marshal capture")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(jsonBytes)
}

type messageType string

const (
	msgTypeModelStatus    messageType = "modelStatus"
	msgTypeLogData        messageType = "logData"
	msgTypeMetrics        messageType = "metrics"
	msgTypeInFlight       messageType = "inflight"
	msgTypeLiveTokens     messageType = "liveTokens"
	msgTypeBackendMetrics messageType = "backendMetrics"
)

type messageEnvelope struct {
	Type messageType `json:"type"`
	Data string      `json:"data"`
}

// handleAPIEvents streams server events (model status, log data, metrics,
// in-flight counts) to the client as Server-Sent Events.
func (s *Server) handleAPIEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// prevent nginx from buffering SSE
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		shared.SendResponse(w, r, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	// internal/event already has a 50K event buffer
	// a 1K message buffer should be enough, watch the logs for the warning that the sendBuffer is full
	sendBuffer := make(chan messageEnvelope, 1024)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	send := func(msg messageEnvelope) {
		select {
		case sendBuffer <- msg:
		case <-ctx.Done():
			s.proxylog.Warn("handleAPIEvents send suppressed due to context done")
		default:
			s.proxylog.Warn("handleAPIEvents sendBuffer full, dropped message")
		}
	}
	fullFeed := s.adminAllowed(r)
	sendModels := func() {
		models := s.modelStatus()
		if !fullFeed {
			hideFailures(models)
		}
		if data, err := json.Marshal(models); err == nil {
			send(messageEnvelope{Type: msgTypeModelStatus, Data: string(data)})
		}
	}
	sendLogData := func(source string, data []byte) {
		if j, err := json.Marshal(map[string]string{"source": source, "data": string(data)}); err == nil {
			send(messageEnvelope{Type: msgTypeLogData, Data: string(j)})
		}
	}
	sendMetrics := func(metrics []ActivityLogEntry) {
		if j, err := json.Marshal(metrics); err == nil {
			send(messageEnvelope{Type: msgTypeMetrics, Data: string(j)})
		}
	}
	sendInFlight := func(total int) {
		if j, err := json.Marshal(map[string]int{"total": total}); err == nil {
			send(messageEnvelope{Type: msgTypeInFlight, Data: string(j)})
		}
	}
	sendBackendMetrics := func(metrics []BackendMetrics) {
		if j, err := json.Marshal(metrics); err == nil {
			send(messageEnvelope{Type: msgTypeBackendMetrics, Data: string(j)})
		}
	}
	sendLiveTokens := func(e shared.LiveTokensEvent) {
		if j, err := json.Marshal(map[string]any{
			"model":          e.Model,
			"request_id":     e.RequestID,
			"done":           e.Done,
			"output_tokens":  e.OutputTokens,
			"elapsed_ms":     e.ElapsedMs,
			"first_token_ms": e.FirstTokenMs,
			// Live prefill (llama-server prompt_progress); prompt_total 0 = none.
			"prompt_total":     e.PromptTotal,
			"prompt_cache":     e.PromptCache,
			"prompt_processed": e.PromptProcessed,
			"prompt_ms":        e.PromptMs,
		}); err == nil {
			send(messageEnvelope{Type: msgTypeLiveTokens, Data: string(j)})
		}
	}

	defer event.On(func(e shared.ProcessStateChangeEvent) { sendModels() })()
	defer event.On(func(e shared.ConfigFileChangedEvent) { sendModels() })()
	defer event.On(func(e shared.ModelStatusChangedEvent) { sendModels() })()
	defer event.On(func(e shared.LiveTokensEvent) { sendLiveTokens(e) })()

	// A playground caller subscribes to model status only. It reaches this route
	// (pgChain) purely to populate its model picker, and it may be a stranger on
	// the LAN, so the server's log stream, request history and backend telemetry
	// are not part of the deal. An admin caller — the dashboard — gets the lot.
	if fullFeed {
		defer s.proxylog.OnLogData(func(data []byte) { sendLogData("proxy", data) })()
		defer s.upstreamlog.OnLogData(func(data []byte) { sendLogData("upstream", data) })()
		defer event.On(func(e ActivityLogEvent) { sendMetrics([]ActivityLogEntry{e.Metrics}) })()
		defer event.On(func(e shared.InFlightRequestsEvent) { sendInFlight(e.Total) })()
		defer event.On(func(e BackendMetricsEvent) { sendBackendMetrics(e.Metrics) })()
	}

	// initial payload
	if fullFeed {
		sendLogData("proxy", s.proxylog.GetHistory())
		sendLogData("upstream", s.upstreamlog.GetHistory())
	}
	sendModels()
	if fullFeed {
		sendMetrics(s.metrics.getMetrics())
		sendInFlight(int(s.inflight.Current()))
		sendBackendMetrics(s.backendMetrics.snapshot())
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownCtx.Done():
			return
		case msg := <-sendBuffer:
			data, err := json.Marshal(msg)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event:message\ndata:%s\n\n", data)
			flusher.Flush()
		}
	}
}

// perSlotCtx is the context window ONE conversation gets under a launch
// command, and the slot count when it serves more than one (0 otherwise):
// -c is the pool all -np slots share, so the raw -c would promise N times the
// context any single chat can hold.
func perSlotCtx(info *config.CmdInfo) (ctx, slots int) {
	if v, ok := info.Value("-c", "--ctx-size"); ok {
		ctx, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if v, ok := info.Value("-np", "--parallel"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 1 {
			slots = n
			ctx /= n
		}
	}
	return ctx, slots
}

// slotsFull reports whether model has at least as many requests in flight as
// its llama-server has slots (-np / --parallel), so one more would queue inside
// the process. A command without the flag answers false: llama-server's own
// default is not 1, and a non-llama backend batches requests, so an unknown
// slot count is never reported as full.
func (s *Server) slotsFull(model string) bool {
	cfg := s.config()
	id, ok := cfg.RealModelName(model)
	if !ok {
		return false
	}
	cmd := cfg.Models[id].Cmd
	if running, ok := s.local.LaunchedCmd(id); ok && running != "" {
		cmd = running
	}
	v, ok := config.ParseCmd(cmd).Value("-np", "--parallel")
	if !ok {
		return false
	}
	slots, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || slots < 1 {
		return false
	}
	n, ok := s.local.Inflight(id)
	// n counts the asking request itself, so "full" is more than slots.
	return ok && n > int64(slots)
}

// modelState is the process state behind a model id, "" when it is not running.
func (s *Server) modelState(model string) process.ProcessState {
	cfg := s.config()
	id, ok := cfg.RealModelName(model)
	if !ok {
		return ""
	}
	return s.local.RunningModels()[id]
}

// conversationCtx is perSlotCtx for a model id, read off the command the model
// is RUNNING under when it is up (a live edit or offload rewrite can differ from
// the config), else the configured one. 0 = unknown model or no -c flag.
func (s *Server) conversationCtx(model string) int {
	if strings.HasPrefix(model, "@") {
		return s.farCtx(model)
	}
	cfg := s.config()
	id, ok := cfg.RealModelName(model)
	if !ok {
		return 0
	}
	cmd := cfg.Models[id].Cmd
	if running, ok := s.local.LaunchedCmd(id); ok && running != "" {
		cmd = running
	}
	ctx, _ := perSlotCtx(config.ParseCmd(cmd))
	return ctx
}
