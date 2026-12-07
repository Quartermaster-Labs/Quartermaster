package server

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/event"
	"github.com/quartermaster-labs/quartermaster/internal/perf"
	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// A load can pass the placement guard and still not land in VRAM. On Windows,
// when a process allocates past what the video memory manager will keep
// resident, the allocation does not fail: WDDM places the overflow in system
// memory and never moves it back. The model loads and answers, and decode at
// long context runs several times slower, because every step reads the whole
// KV and part of it now crosses PCIe (2026-11-19: 4.75 t/s at 64k instead of
// ~55, with 1.8 GB of llama-server sitting in system RAM).
//
// Nothing BEFORE the load predicts it. The adapter-wide free figure read 20.6 GB
// against a 19.5 GB estimate, and DXGI's per-process Budget is a near-fixed
// slice of the card (~91%) that does not net out what other processes hold.
// What the desktop's compositor and a streaming host really pin is not in
// either number. So the check runs AFTER the load, on the process's own
// counters, and feeds what it finds back into the next placement of that model.
//
// "After the load" means after the first request that generated, not after
// "ready". Quartermaster starts llama-server with --no-warmup, so at ready the
// compute graph has never run and part of the footprint is not committed yet:
// the 27B read 19032 MB in VRAM and 823 MB shared 3 s after ready, and 19789 /
// 922 after one 16-token reply. Measured at ready, that unfinished footprint
// against the full estimate looked like 0.8 GB demoted when nothing was.
//
// And not after ANY request: after one that processed a real prompt
// (demotionMinPromptTokens). How much host memory llama-server pins depends on
// how much the first request touched. Qwen4-35B-A3B 2 x 168k read 468 MB shared
// after a 23-token "hi" and 1767 to 1811 MB after pi's 25k-token first turn,
// same plan, same card, prefill at full speed (2026-12-07). Checked on "hi", the
// shallow figure was learned as the model's pinned baseline; every later load
// opened by a real prompt then read ~1.3 GB over it and was flagged as demoted,
// and each flag held back more VRAM (0.6, then 1.1 GB) from a load that had not
// spilled.

const (
	// demotionCheckDelay lets PDH publish the allocations the first generating
	// request just committed.
	demotionCheckDelay = 2 * time.Second
	// demotionMinPromptTokens is the prompt a request must have processed (not
	// served from cache) before the process is checked. Below it the footprint
	// is not the one the model runs at: see above.
	demotionMinPromptTokens = 4096
	// demotionFloorMB is the smallest demotion worth reporting. Per-process
	// counters wobble by tens of MB, and the estimate is a model, not a meter.
	demotionFloorMB = 512
	// demotionLearnedFloorMB replaces it when the host share comes from a
	// learned baseline (autogen/pinnedbaseline.go) instead of the formula: the
	// excuse is then a measurement of this model, not a model of it, and what is
	// left is counter wobble. 2 x 64k on Qwen4 spilled 530 MB past its learned
	// 368 and ran prefill 7x slower, so 512 would sit right at the edge of it.
	demotionLearnedFloorMB = 256
	// wholeGpuRamGB: a plan whose host share is below this put the whole model
	// on the GPU, the only kind of load the pinned baseline learns from.
	wholeGpuRamGB = 0.1
)

// demotedMB is how much of a loaded process sits in system memory that the plan
// put in VRAM. Each input alone over-reports:
//
//   - estimate minus dedicated is also large when the ESTIMATE is high (a
//     dynamic-resolution mmproj priced at its maximum image size, checkpoints
//     the sizer reserves but llama keeps in host RAM), with nothing demoted;
//   - shared usage is never zero for a healthy llama-server either: llama.cpp
//     pins the input embedding, the attention masks and a small runtime
//     remainder in host memory on every placement, 1 to 2 GB depending on the
//     model, the window and -ub (autogen.PinnedHostGB);
//   - a PARTIAL placement puts its CPU layers (or CPU experts) in host memory on
//     purpose, and llama.cpp allocates those weights as pinned host buffers,
//     which WDDM reports as the process's shared usage.
//
// A demotion shows in BOTH: VRAM comes up short AND the shortfall reappears as
// shared memory beyond what the plan put there itself. The smaller of the two is
// what both agree on.
//
// hostGB is the host share the plan accounts for: EstRamGB plus the pinned
// share (autogen.PinnedHostGB). Without EstRamGB every partial load
// read as demoted: 2026-11-20, a dense 27B at -ngl 56/50/52 read 3344/4760/4290
// MB shared, which is the ~0.9 GB baseline plus exactly the 9/15/13 CPU layers,
// against a VRAM gap of ~1.9 GB that did not move however much was held back.
// Each false positive raised the hold-back, the next load spilled more layers,
// shared grew with them, and the check fired again: the hold-back reached 5.7 GB
// and a reload with 20.9 GB free placed 15 GB. estRam also counts the CPU
// layers' KV, which is ordinary (unpinned) RAM, so the subtraction is generous:
// it can miss a small demotion on a partial load, never invent one.
//
// Without the pinned share every WHOLE-model load whose estimate ran high by
// more than the floor read as demoted, since its shared usage alone (982 to
// 1846 MB, 2026-11-28) cleared the floor: five of the six loads flagged
// between 11-23 and 11-28 were healthy ones benchmarked at full speed, and
// each false flag held back VRAM the next load could have used.
func demotedMB(estGB, hostGB float64, dedicatedMB, sharedMB int) int {
	short := int(estGB*1024) - dedicatedMB
	unplanned := sharedMB - int(hostGB*1024)
	return max(0, min(short, unplanned))
}

// demotionPenalty is how much VRAM the next placement of a model assumes it
// cannot have, and the free reading of the load that was demoted.
type demotionPenalty struct {
	gb     float64
	freeGB float64
}

// spawnPlan is what a spawn was placed against: est VRAM, the share it put in
// host memory on purpose, the host memory llama.cpp pins on top of that, and
// the raw free reading.
type spawnPlan struct {
	vramGB, ramGB, pinnedGB, freeGB float64
	// fixed: a pinned placement with a chosen window, which the guard launched
	// as written (autogen.PlacedEstimate.Fixed). A demotion of it earns no
	// penalty: holding VRAM back changes nothing the guard may adjust, and the
	// editor would promise a smaller next launch that never comes.
	fixed bool
	// The calibration the estimate was made under (autogen/vramcredit.go):
	// the entry's calibrationKey, the credit already folded into vramGB, and
	// the headroom the estimate carries. calibKey "" = not calibratable.
	calibKey             string
	creditGB, headroomGB float64
	// baselineKey files the load's shared usage under the learned pinned
	// baseline (autogen.PinnedBaselineKey); "" = do not learn, keep the formula.
	baselineKey string
}

// demotionTracker joins the spawn-time plan to the post-load measurement. All
// state is in memory: a restart forgets every penalty, which is the right
// default for a condition that a reboot is usually what clears.
type demotionTracker struct {
	mu      sync.Mutex
	plans   map[string]spawnPlan // model -> placement of the last spawn
	penalty map[string]demotionPenalty
	live    map[string]int  // model -> demoted MB of the process running now
	armed   map[string]bool // model -> ready, its first deep-enough request not seen yet
}

func newDemotionTracker() *demotionTracker {
	return &demotionTracker{
		plans:   map[string]spawnPlan{},
		penalty: map[string]demotionPenalty{},
		live:    map[string]int{},
		armed:   map[string]bool{},
	}
}

// penaltyGB is the VRAM to hold back when placing model against a raw free
// reading of freeGB. A penalty retires itself once free has risen by at least
// the amount it holds back: whatever pinned the hidden VRAM (a streaming host,
// a heavy compositor) shows up in the free figure too, if only partly, so a
// reading that much higher means it has gone. Without that, one bad evening
// would cost the model its context until the next restart.
func (d *demotionTracker) penaltyGB(model string, freeGB float64) float64 {
	if d == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p, ok := d.penalty[model]
	if !ok {
		return 0
	}
	if freeGB >= p.freeGB+p.gb {
		delete(d.penalty, model)
		return 0
	}
	return p.gb
}

// heldBack is penaltyGB without retiring anything, for previews: the VRAM the
// next spawn of model would hold back and the free reading its demoted load
// was placed against. 0 when no penalty applies at freeGB.
func (d *demotionTracker) heldBack(model string, freeGB float64, freeOK bool) (gb, atFreeGB float64) {
	if d == nil {
		return 0, 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p, ok := d.penalty[model]
	if !ok || (freeOK && freeGB >= p.freeGB+p.gb) {
		return 0, 0
	}
	return p.gb, p.freeGB
}

// planned records what a spawn was placed against. est 0 (no llama placement
// ran) forgets the plan, so the post-load check has nothing to compare.
func (d *demotionTracker) planned(model string, estGB, ramGB, pinnedGB, freeGB float64, fixed bool, baselineKey string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if estGB <= 0 {
		delete(d.plans, model)
		return
	}
	d.plans[model] = spawnPlan{vramGB: estGB, ramGB: ramGB, pinnedGB: pinnedGB, freeGB: freeGB, fixed: fixed, baselineKey: baselineKey}
}

// calibrate attaches the calibration inputs to the plan planned just recorded.
// No-op without a plan or a key.
func (d *demotionTracker) calibrate(model, key string, creditGB, headroomGB float64) {
	if d == nil || key == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if p, ok := d.plans[model]; ok {
		p.calibKey, p.creditGB, p.headroomGB = key, creditGB, headroomGB
		d.plans[model] = p
	}
}

// measured stores a post-load result and reports whether the UI-visible value
// changed. A demotion adds to the model's penalty rather than replacing it: a
// reload that was already held back and still demoted needs more room, not
// the same amount again.
func (d *demotionTracker) measured(model string, mb int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	changed := d.live[model] != mb
	if mb == 0 {
		delete(d.live, model)
		return changed
	}
	d.live[model] = mb
	if d.plans[model].fixed {
		return changed
	}
	p := d.penalty[model]
	p.gb += float64(mb) / 1024
	p.freeGB = d.plans[model].freeGB
	d.penalty[model] = p
	return changed
}

// arm marks a freshly ready process as owed one check.
func (d *demotionTracker) arm(model string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.armed[model] = true
}

// take reports whether model's process is owed its check, and disarms it, so
// only the first deep-enough request of each process runs one.
func (d *demotionTracker) take(model string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.armed[model] {
		return false
	}
	delete(d.armed, model)
	return true
}

// stopped forgets the running process's figure and any check it was still
// owed; the penalty stays for the next spawn. Reports whether a visible figure
// was forgotten.
func (d *demotionTracker) stopped(model string) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.armed, model)
	_, had := d.live[model]
	delete(d.live, model)
	return had
}

func (d *demotionTracker) plan(model string) (spawnPlan, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, ok := d.plans[model]
	return p, ok
}

// liveMB is the demoted MB of model's running process, 0 when none or unknown.
func (d *demotionTracker) liveMB(model string) int {
	if d == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.live[model]
}

// liveFixed reports whether model's running process is demoted AND was a fixed
// plan, i.e. a reload cannot help it.
func (d *demotionTracker) liveFixed(model string) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.live[model] > 0 && d.plans[model].fixed
}

// watchDemotion arms a check for every model that becomes ready, runs it on
// that process's first generating request, and clears the figure of every
// model that stops. It runs for the server's lifetime.
//
// The signal is a completed request (ActivityLogEvent) whose prompt was deep
// enough (deepEnoughForDemotionCheck); a shorter one leaves the check owed. It
// comes from the metrics path, which every inference route and the
// playground's loopback calls pass through. It used to fire on a streamed
// reply's first token as well, so a long digest was checked seconds in, but
// that event carries no prompt size, and the check reads the footprint the
// request left behind, which only grows until it ends.
func (s *Server) watchDemotion(ctx context.Context) {
	fire := func(model string) {
		if s.demotion.take(model) {
			go s.checkDemotion(ctx, model)
		}
	}
	unsubs := []func(){
		event.On(func(e shared.ProcessStateChangeEvent) {
			if e.NewState == string(process.StateReady) {
				s.demotion.arm(e.ProcessName)
				return
			}
			if s.demotion.stopped(e.ProcessName) {
				event.Emit(shared.ModelStatusChangedEvent{Model: e.ProcessName})
			}
		}),
		event.On(func(e ActivityLogEvent) {
			if deepEnoughForDemotionCheck(e.Metrics.Tokens) {
				fire(e.Metrics.Model)
			}
		}),
	}
	go func() {
		<-ctx.Done()
		for _, u := range unsubs {
			u()
		}
	}()
}

// deepEnoughForDemotionCheck reports whether a completed request processed
// enough prompt to leave the footprint the check and the pinned baseline must
// see. InputTokens is llama-server's prompt_n: the tokens evaluated, cache hits
// excluded.
func deepEnoughForDemotionCheck(t TokenMetrics) bool {
	return t.InputTokens >= demotionMinPromptTokens
}

func (s *Server) checkDemotion(ctx context.Context, model string) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(demotionCheckDelay):
	}
	plan, ok := s.demotion.plan(model)
	if !ok {
		return
	}
	pid := s.local.RunningPIDs()[model]
	if pid <= 0 {
		return
	}
	ded, sh, ok := perf.ProcessGpuMemory(pid)
	if !ok {
		return
	}
	est := plan.vramGB
	pinned, floor, learned := s.pinnedExcuse(model, plan)
	mb := demotedMB(est, plan.ramGB+pinned, ded, sh)
	pinnedNote := fmt.Sprintf("%.1f GB pinned", pinned)
	if learned {
		pinnedNote = fmt.Sprintf("%d MB pinned learned, formula %.1f GB", int(pinned*1024), plan.pinnedGB)
	}
	// The free reading the load was placed against, and the adapter-vs-process
	// pair now, so each verdict carries the evidence for perf.ResidencySnapshot.
	res := fmt.Sprintf("; placed against free=%.1fGB", plan.freeGB)
	if r, rok := perf.ReadResidency(ctx, 4); rok {
		res += ", now " + r.String()
	}
	if mb < floor {
		// Info, not Debug: like dynoffload's "baked plan kept" line, a check that
		// only speaks when it fires cannot be told apart from one that never ran.
		s.proxylog.Infof("<%s> vram check: %d MB in VRAM, %d MB in system memory, est %.1f GB (+%.1f GB host by plan, %s) - resident as planned%s", model, ded, sh, est, plan.ramGB, pinnedNote, res)
		mb = 0
		s.recordPinnedBaseline(model, plan, sh)
	} else {
		s.proxylog.Warnf("<%s> %.1f GB of this model was placed in SYSTEM memory at load (%d MB in VRAM, %d MB shared, est %.1f GB, %.1f GB host by plan). %s%s.",
			model, float64(mb)/1024, ded, sh, est, plan.ramGB+pinned, demotionAdvice(plan.fixed), res)
	}
	if s.demotion.measured(model, mb) {
		event.Emit(shared.ModelStatusChangedEvent{Model: model})
	}
	s.recordVramCredit(model, plan, ded, mb > 0)
}

// pinnedExcuse is the pinned host share the check subtracts from shared usage,
// and the floor that goes with it: the learned baseline for a whole-GPU load
// that has one (autogen/pinnedbaseline.go), else the formula and the default
// floor.
func (s *Server) pinnedExcuse(model string, plan spawnPlan) (gb float64, floorMB int, learned bool) {
	if s.autogen == nil || plan.baselineKey == "" || plan.ramGB >= wholeGpuRamGB {
		return plan.pinnedGB, demotionFloorMB, false
	}
	mb, ok := autogen.PinnedExcuseMB(s.autogen.GeneratePath, model, plan.baselineKey, plan.pinnedGB)
	if !ok {
		return plan.pinnedGB, demotionFloorMB, false
	}
	return float64(mb) / 1024, demotionLearnedFloorMB, true
}

// pinnedBaselineKey names the server binary and model file of a launch
// command, the inputs a learned pinned baseline is filed under.
func pinnedBaselineKey(cmd string) string {
	info := config.ParseCmd(cmd)
	if len(info.Argv) == 0 {
		return ""
	}
	return autogen.PinnedBaselineKey(info.Argv[0], info.ModelPath)
}

// recordPinnedBaseline files a healthy whole-GPU load's shared usage. A flagged
// load never gets here: its shared usage includes the spill.
func (s *Server) recordPinnedBaseline(model string, plan spawnPlan, sharedMB int) {
	if s.autogen == nil || plan.baselineKey == "" || plan.ramGB >= wholeGpuRamGB {
		return
	}
	if _, err := autogen.RecordPinnedBaseline(s.autogen.GeneratePath, model, plan.baselineKey, plan.pinnedGB, sharedMB); err != nil {
		s.proxylog.Warnf("<%s> pinned baseline: %v", model, err)
	}
}

// demotionAdvice is the warning's second half. A fixed plan (pinned placement,
// chosen window) was launched over the card on purpose, so a reload repeats
// it: only the user's own knobs can make it fit.
func demotionAdvice(fixed bool) string {
	if fixed {
		return "The placement and the context are both pinned and need more than the card has, so a reload " +
			"spills the same way and decode stays slow. Lower the context or the parallel slots, or leave the placement to QM"
	}
	return "Windows did this although VRAM read free; long-context decode will be several times slower. " +
		"Reload the model: the next load holds back that much VRAM"
}

// recordVramCredit feeds the measurement back into the estimate
// (autogen/vramcredit.go): the uncredited estimate against the dedicated VRAM
// the load really holds. A change regenerates the config in the background;
// the running process keeps its argv, the next load is placed with the new
// credit.
func (s *Server) recordVramCredit(model string, plan spawnPlan, dedicatedMB int, demoted bool) {
	a := s.autogen
	if a == nil || plan.calibKey == "" || dedicatedMB <= 0 {
		return
	}
	prev, next, changed, err := autogen.UpdateVramCredit(a.GeneratePath, autogen.VramCreditMeasurement{
		Model: model, Key: plan.calibKey,
		RawEstGB: plan.vramGB + plan.creditGB, Headroom: plan.headroomGB,
		VramMB: dedicatedMB, Demoted: demoted,
	})
	if err != nil {
		s.proxylog.Warnf("<%s> vram credit: %v", model, err)
		return
	}
	if !changed {
		return
	}
	s.proxylog.Infof("<%s> vram credit %.2f -> %.2f GB (estimate %.1f GB uncredited, %d MB measured%s); regenerating config",
		model, prev, next, plan.vramGB+plan.creditGB, dedicatedMB, map[bool]string{true: ", load was demoted", false: ""}[demoted])
	go func() {
		if err := s.regenReload(); err != nil {
			s.proxylog.Warnf("<%s> vram credit regen: %v", model, err)
		}
	}()
}
