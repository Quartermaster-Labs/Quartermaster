package server

// Load-plan estimate: reconstructs an autogen.EstimateInput from a rendered
// launch command so the UI can show the VRAM/KV breakdown for a model exactly
// as it is currently configured, without re-deriving it from the override.

import (
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// handleAPIModelEstimate previews the load plan (VRAM/RAM, ngl, n_cpu_moe,
// chosen ctx) for a candidate tuning without persisting anything. Query params:
// ctx, kvK, kvV, spec, ropeScaling (strings), kvInRam (bool), vram (float target
// GB), cpuOffload (int layers pinned to CPU), ctxCheckpoints, checkpointMinStep,
// ub, parallel (ints), custom (verbatim launch text whose pins are the last
// word), actual=true (seed from the loaded command).
// Powers the editor's live memory estimate.
// cmdArgv splits a rendered launch command into argv exactly the way the
// process layer will, so a quoted path containing spaces ("C:\Program
// Files\...") survives as one token — strings.Fields would shred it and the
// flag after it would be misread. Returns nil for an unparseable command; the
// callers below then simply find no flags and fall back to their defaults.
func cmdArgv(cmd string) []string {
	return config.ParseCmd(cmd).Argv
}

// estimateInputFromCmd reconstructs the placement-relevant inputs from a
// model's rendered llama-server command so an estimate reflects the actually
// loaded variant (ctx, checkpoints, spec, kv) instead of re-sizing the solo
// profile with defaults. Unknown flags are ignored.
func estimateInputFromCmd(cmd string) autogen.EstimateInput {
	in := autogen.EstimateInput{}
	ctxTotal := 0
	ctxSet := false
	toks := cmdArgv(cmd)
	for i := 0; i < len(toks); i++ {
		next := func() (string, bool) {
			if i+1 < len(toks) {
				return toks[i+1], true
			}
			return "", false
		}
		switch toks[i] {
		case "-c", "--ctx-size":
			if v, ok := next(); ok {
				if n, err := strconv.Atoi(v); err == nil {
					ctxTotal, ctxSet = n, true
				}
			}
		case "-np", "--parallel":
			if v, ok := next(); ok {
				in.Parallel, _ = strconv.Atoi(v)
			}
		case "--ctx-checkpoints":
			if v, ok := next(); ok {
				if n, err := strconv.Atoi(v); err == nil {
					in.CtxCheckpoints = &n
				}
			}
		case "-cms", "--checkpoint-min-step":
			// Spacing scales each checkpoint's KV term, so the preview must charge
			// the same step the argv runs with.
			if v, ok := next(); ok {
				in.CheckpointMinStep, _ = strconv.Atoi(v)
			}
		case "--spec-type":
			// Chained spec backends (draft-mtp + ngram-map-k4v) appear as repeated
			// --spec-type; accumulate into the "+"-joined list the sizer expects.
			if v, ok := next(); ok {
				if in.Spec == "" {
					in.Spec = v
				} else {
					in.Spec += "+" + v
				}
			}
		case "--rope-scaling":
			// Decides whether the sizer may pick a ctx past the trained length, so
			// the preview must read it back off the argv like -c itself.
			if v, ok := next(); ok {
				in.RopeScaling = v
			}
		case "-ub", "--ubatch-size":
			// The compute buffer scales with the physical batch, so the preview must
			// charge the same ub the argv runs with.
			if v, ok := next(); ok {
				in.Ub, _ = strconv.Atoi(v)
			}
		case "-ctk":
			if v, ok := next(); ok {
				in.KvK = v
			}
		case "-ctv":
			if v, ok := next(); ok {
				in.KvV = v
			}
		case "-ctkd", "--cache-type-k-draft":
			if v, ok := next(); ok {
				in.KvKDraft = v
			}
		case "-ctvd", "--cache-type-v-draft":
			if v, ok := next(); ok {
				in.KvVDraft = v
			}
		case "--no-kv-offload":
			in.KvInRam = true
		case "-md", "--model-draft", "--spec-draft-model":
			if v, ok := next(); ok {
				if fi, err := os.Stat(v); err == nil {
					in.DraftGB = float64(fi.Size()) / (1 << 30)
					in.DraftPath = v
				}
			}
		case "--spec-draft-n-ubatch":
			if v, ok := next(); ok {
				in.DraftUb, _ = strconv.Atoi(v)
			}
		}
	}
	// A rendered command with a drafter but no draft ubatch runs the draft
	// context at its own -ub, whatever the emitter would pick today.
	if in.DraftPath != "" && in.DraftUb <= 0 {
		in.DraftUb = -1
	}
	if ctxSet {
		// -c in a rendered command is the TOTAL pool (buildCmdLines emits
		// prof.Ctx * slots); the estimate works per slot and multiplies the KV
		// slope by Parallel, so decode it back the way the pin path does.
		in.Ctx = ctxTotal / max(autogen.EffectiveParallel(&autogen.Override{Parallel: in.Parallel}), 1)
		if in.Ctx < 1 {
			in.Ctx = 1
		}
		// A window read off a real command is a decision, not a sizer pick: the
		// process runs it whatever the ladder would have chosen. Marking it exact
		// keeps the preview from re-rounding a live -c 5000 down to 4096 (and
		// from shrinking a kv-in-RAM window to the RAM budget).
		in.CtxExact = true
	}
	if in.Parallel > 0 {
		in.Parallel = autogen.EffectiveParallel(&autogen.Override{Parallel: in.Parallel})
	}
	// A cmd with no checkpoint flags runs at llama-server's OWN defaults (32
	// snapshots spaced 8192 apart), not at the arch defaults the generator would
	// have picked, so the preview has to charge those or it under-reserves the
	// per-checkpoint global-KV term by up to 32x the spacing it assumed. Generated
	// cmds always carry both flags; this only catches hand-written ones.
	if in.CheckpointMinStep <= 0 {
		in.CheckpointMinStep = autogen.LlamaDefaultCheckpointMinStep
	}
	// Same rule for the draft cache type: a cmd with no -ctkd runs the MTP draft
	// context on llama's f16 default whatever -ctk says, so the preview must
	// charge f16 rather than the emitter's matched-to-main default.
	if in.KvKDraft == "" {
		in.KvKDraft = "f16"
	}
	if in.KvVDraft == "" {
		in.KvVDraft = "f16"
	}
	if in.CtxCheckpoints == nil {
		n := autogen.LlamaDefaultCtxCheckpoints
		in.CtxCheckpoints = &n
	}
	return in
}

// forcedOffloadFromCmd maps a rendered command's GPU/CPU layer split to the
// EstimateInput.CpuOffload the sizer's applyForcedOffload expects, so an estimate
// can reproduce the exact placement a running process launched with (incl. the
// spawn-time LiveOffloadArgs guard's extra offload) rather than re-deriving it.
// MoE: --n-cpu-moe N is the offload count directly. Dense: -ngl G of BlockCount
// layers => BlockCount-G on CPU. ok=false when the argv carries no placement flag
// (or dims are unknown) so the caller leaves the sizer to choose.
func forcedOffloadFromCmd(cmd string, meta autogen.Metadata) (int, bool) {
	toks := cmdArgv(cmd)
	ngl, nglSet := 0, false
	ncpu, ncpuSet := 0, false
	for i := 0; i+1 < len(toks); i++ {
		switch toks[i] {
		case "-ngl", "--n-gpu-layers", "--gpu-layers":
			if v, err := strconv.Atoi(toks[i+1]); err == nil {
				ngl, nglSet = v, true
			}
		case "--n-cpu-moe", "--cpu-moe":
			if v, err := strconv.Atoi(toks[i+1]); err == nil {
				ncpu, ncpuSet = v, true
			}
		}
	}
	if meta.IsMoE {
		if ncpuSet {
			return ncpu, true
		}
		return 0, false
	}
	blocks := int(meta.BlockCount)
	if nglSet && blocks > 0 {
		n := blocks - ngl
		if n < 0 {
			n = 0
		}
		return n, true
	}
	return 0, false
}

// mmprojPathFromCmd returns the "--mmproj" projector path in a rendered command,
// or "" when the command loads no projector (non-vision model).
// cmdHasFlag reports whether a launch command line carries a bare flag token.
func cmdHasFlag(cmd, flag string) bool {
	for _, tok := range cmdArgv(cmd) {
		if tok == flag {
			return true
		}
	}
	return false
}

// cmdDeviceNone reports whether a launch command pins llama.cpp to no GPU at
// all (`--device none`, the `device: cpu` override).
func cmdDeviceNone(cmd string) bool {
	toks := cmdArgv(cmd)
	for i := 0; i+1 < len(toks); i++ {
		if (toks[i] == "--device" || toks[i] == "-dev") && strings.EqualFold(toks[i+1], "none") {
			return true
		}
	}
	return false
}

func mmprojPathFromCmd(cmd string) string {
	toks := cmdArgv(cmd)
	for i := 0; i+1 < len(toks); i++ {
		if toks[i] == "--mmproj" {
			return toks[i+1]
		}
	}
	return ""
}

// mmprojOnGPU decides whether the estimate charges the vision projector's VRAM.
// The editor sends its UNSAVED placement as `form` (gpu|ram|none), and that wins
// over the saved cmd: reading only the cmd moved the bar after a save and a
// reload of the panel, never on the toggle. Custom launch text that carries
// --no-mmproj-offload wins over both, as it does at spawn (ComposeCmd appends it
// last). An empty form falls back to the saved cmd, which is what the
// dashboard's band (actual=true) relies on.
func mmprojOnGPU(cmd, form, custom string) bool {
	if cmdHasFlag(custom, "--no-mmproj-offload") {
		return false
	}
	if form != "" {
		return strings.EqualFold(form, "gpu")
	}
	return !cmdHasFlag(cmd, "--no-mmproj-offload")
}

func (s *Server) handleAPIModelEstimate(w http.ResponseWriter, r *http.Request) {
	realID, gguf, cmd, ok := s.resolveModelOverrideKey(w, r)
	if !ok {
		return
	}
	if mc, ok := s.config().Models[realID]; ok && !mc.Strata.Empty() {
		s.strataEstimate(w, r, mc)
		return
	}
	// modelFamily hands back whatever path the command names, and for a package
	// model (TRELLIS.2) that is a DIRECTORY: the sizer would fail reading it as a
	// gguf and answer 500. There is no llama load plan to preview for these, so
	// say that instead -- the dashboard asks for every model that goes ready.
	if fi, err := os.Stat(gguf); err == nil && fi.IsDir() {
		shared.SendResponse(w, r, http.StatusBadRequest, "this model has no gguf payload to size")
		return
	}
	gf, err := autogen.LoadGenerateFile(s.autogen.GeneratePath, s.autogen.ModelsDir)
	if err != nil {
		shared.SendResponse(w, r, http.StatusInternalServerError, "loading settings failed: "+err.Error())
		return
	}
	meta, err := autogen.ReadGgufMetadataCached(gguf)
	if err != nil {
		shared.SendResponse(w, r, http.StatusInternalServerError, "reading gguf metadata failed: "+err.Error())
		return
	}
	// An audio.cpp gguf has no transformer hyperparameters (block_count 0), so the
	// llama sizer would 500 on it the same way it does on a package directory.
	if autogen.IsAudioCppModel(meta) {
		shared.SendResponse(w, r, http.StatusBadRequest, "this model has no gguf payload to size")
		return
	}
	q := r.URL.Query()
	// actual=true: seed from the loaded command, for surfaces that describe what is
	// loaded RIGHT NOW (the dashboard's VRAM band, stores/vram.ts). Prefer the
	// RUNNING cmd (post spawn-time LiveOffloadArgs guard) over the config cmd: the
	// guard can offload MORE layers than the baked plan against live free VRAM, so
	// the config cmd's -ngl is pre-guard and would disagree with the staging area.
	// The config editor does NOT send this: its panel is a candidate for the form,
	// and a running process can be older than the config (a save applies without a
	// restart), so seeding from it snapped the readout back to the old window right
	// after a save. Without the flag the input starts blank and the sizer re-derives
	// placement from the form fields.
	var in autogen.EstimateInput
	// Context the pinned placement below was actually measured at, so a preview of
	// a DIFFERENT window can discard the pin (see the ctx param).
	seededCtx := 0
	if q.Get("actual") == "true" {
		seedCmd := cmd
		if rc, running := s.local.LaunchedCmd(realID); running && rc != "" {
			seedCmd = rc
		}
		in = estimateInputFromCmd(seedCmd)
		seededCtx = in.Ctx
		// Pin the actual GPU/CPU layer split from the running argv so EstimatePlan
		// reports the loaded placement instead of re-sizing it against the budget.
		if n, ok := forcedOffloadFromCmd(seedCmd, meta); ok {
			in.CpuOffload, in.CpuOffloadSet = n, true
		}
		in.CpuDevice = cmdDeviceNone(seedCmd)
	}
	if v := q.Get("device"); v != "" {
		in.CpuDevice = v == "cpu"
	}
	// Explicit query params override the seed (the config editor's form fields).
	if v := q.Get("kvK"); v != "" {
		in.KvK = v
	}
	if v := q.Get("kvV"); v != "" {
		in.KvV = v
	}
	if v := q.Get("spec"); v != "" {
		in.Spec = v
	}
	if v := q.Get("kvInRam"); v != "" {
		in.KvInRam = v == "true"
	}
	if v := q.Get("ctxCheckpoints"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			in.CtxCheckpoints = &n
		}
	}
	if v := q.Get("checkpointMinStep"); v != "" {
		in.CheckpointMinStep, _ = strconv.Atoi(v)
	}
	if v := q.Get("ub"); v != "" {
		in.Ub, _ = strconv.Atoi(v)
	}
	if v := q.Get("parallel"); v != "" {
		// Slot count: each slot carries its own window over the shared -c pool, so
		// the KV cost model has to know how many are resident.
		in.Parallel, _ = strconv.Atoi(v)
	}
	if v := q.Get("ropeScaling"); v != "" {
		// Decides whether the sizer may pick a ctx past the trained length; without
		// it an editor preview of a rope-extended window silently sizes the clamped
		// one and reports a KV reserve the launch won't have.
		in.RopeScaling = v
	}
	if v := q.Get("ctx"); v != "" {
		// A form-field window is a sizer input, not a pin: it goes through the
		// ladder (and the RAM-budget clamp) exactly as the save will, so it must
		// not inherit the exactness of a command seeded above.
		in.Ctx, _ = strconv.Atoi(v)
		in.CtxExact = false
	}
	// The pinned layer split above describes ONE window: the one the process was
	// launched with. The editor keeps sending actual=true while its own ctx field
	// differs (it only drops the flag once a field is edited), so a freshly-seeded
	// modal previewed every context with the running placement nailed on. On a
	// model the spawn-time guard had shaved a layer off, that reported "1 layer in
	// RAM / 0.3 GB" at 32k and 64k windows that fit entirely on the GPU — and
	// non-monotonically, since moving the slider cleared the flag and the same
	// model suddenly gained the layer back at a LARGER ctx. Different window =>
	// re-derive the placement. An explicit cpuOffload query param is parsed after
	// this and still wins, so a deliberate what-if is unaffected.
	if seededCtx > 0 && in.Ctx != seededCtx {
		in.CpuOffload, in.CpuOffloadSet = 0, false
	}
	if v := q.Get("vram"); v != "" {
		in.TargetVramGB, _ = strconv.ParseFloat(v, 64)
	} else {
		// No explicit budget: mirror EnsureConfig's autoVram so the preview sizes
		// against the same live free-VRAM budget the config was baked with.
		// Otherwise the estimate uses the larger static targetVramGB and reports a
		// bigger ctx (e.g. 128k) than the config's actual -c (e.g. 98k).
		autogen.ResolveAutoVram(&gf.Settings, nil)
	}
	// Present means pinned, 0 included (every layer on GPU); auto omits it.
	if v := q.Get("cpuOffload"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			in.CpuOffload, in.CpuOffloadSet = n, true
		}
	}
	// A paired draft sidecar (an MTP/DFlash gguf in the model's dir, or one
	// inherited from a family sibling — autogen/family.go) costs real VRAM
	// once the active spec is a draft backend. The config-editor path starts blank
	// (no -md in the cmd to stat), so seed DraftGB from the sidecar's on-disk size
	// — otherwise draftOverheadGB charges only its flat 0.1 GB pad and the estimate
	// bar under-reports the drafter's weights (0.4-1.3 GB here). Harmless for
	// non-draft specs: draftOverheadGB ignores DraftGB unless spec is draft-*.
	// DraftKind travels with it: an empty spec means AUTO, and EstimatePlan needs
	// the sidecar's kind to resolve the same spec the emitter would (a paired mtp
	// gguf makes an otherwise-plain model draft-capable). Without it a model left
	// on auto spec previews without the drafter's VRAM.
	if in.DraftGB == 0 {
		if path, kind, sizeGB, _ := autogen.DraftSidecarFor(gf.Settings.RootList(), gguf); sizeGB > 0 {
			in.DraftGB = sizeGB
			in.DraftKind = kind
			in.DraftPath = path
		}
	}
	// A "-vision" twin loads an mmproj projector whose weights + CLIP compute
	// buffer cost VRAM the bare-LLM sizer is blind to (the -m gguf carries no
	// vision info). Charge the same footprint generate-time bakes into the twin's
	// Overhead (mmprojVramGB) so the editor bar and the status-rail breakdown size
	// the vision load correctly — otherwise the sizer picks an unaffordably large
	// ctx and the projector's VRAM is misattributed to the CUDA slice.
	// A twin launched with --no-mmproj-offload runs the CLIP tower on the CPU, so
	// it has no projector footprint to charge — preview it the way it launches.
	gpuMmproj := mmprojOnGPU(cmd, q.Get("mmproj"), q.Get("custom"))
	if in.MmprojGB == 0 && gpuMmproj {
		mp := mmprojPathFromCmd(cmd)
		if mp == "" && q.Get("mmproj") != "" {
			mp, _, _ = autogen.MmprojSidecarFor(gf.Settings.RootList(), gguf)
		}
		if mp != "" {
			if fi, err := os.Stat(mp); err == nil {
				// Same footprint generate-time bakes: projector weights + the
				// per-projector CLIP compute buffer (modeled from mmproj hparams,
				// flat VisionOverheadGB fallback).
				in.MmprojGB = autogen.MmprojVramGB(mp, float64(fi.Size())/(1<<30), gf.Settings)
			}
		}
	}

	// Custom launch arguments are the last word, exactly as they are at spawn
	// (ComposeCmd appends them last and llama-server keeps the last flag): fold
	// their pins over the form params so the preview sizes the launch the text
	// describes instead of the one the sizer would have picked alone. See
	// autogen/pins.go; a knob the text does not pin is untouched.
	if v := q.Get("custom"); v != "" {
		autogen.PinsFromArgs(v).ApplyToEstimate(&in, meta)
	}

	// A model whose last load was demoted into system memory is placed against
	// less than the free reading at its next spawn (vramdemotion.go), which
	// trims its window. Preview that launch, not the baked one, or the editor
	// promises a window no launch gets. actual=true already seeds from the
	// running argv, which carries the trim.
	out := modelEstimateResponse{}
	held, atFree := 0.0, 0.0
	if q.Get("actual") != "true" {
		free, fok := s.freeVramGB()
		held, atFree = s.demotion.heldBack(realID, free, fok)
	}
	if held > 0 && atFree > held {
		var baked autogen.EstimateResult
		var capped bool
		out.EstimateResult, baked, capped, err = autogen.EstimateUnderLiveCap(gf.Settings, meta, in, atFree-held, in.Ctx == 0)
		if capped {
			out.HeldBackGB = held
			out.PlannedCtx = baked.Ctx
			out.PlannedVramGB = baked.TargetVramGB
		}
	} else {
		out.EstimateResult, err = autogen.EstimatePlan(gf.Settings, meta, in)
	}
	if err != nil {
		shared.SendResponse(w, r, http.StatusInternalServerError, "estimate failed: "+err.Error())
		return
	}
	out.OverCardGB, out.CardRoomGB = s.overCard(realID, out.EstimateResult)
	writeJSON(w, out)
}

// overCardSlackGB is how far a plan may run past the card before the editor
// says so: the credited estimate lands within a few hundred MB of a measured
// load, and a warning that fires on a config that runs fine is ignored.
const overCardSlackGB = 0.25

// overCard reports how far est runs past the card itself: its total VRAM less
// the idle desktop floor (systemVramMB), against the estimate with its safety
// headroom and the model's measured credit taken off, i.e. what the load is
// expected to really hold. A plan the sizer placed never gets there (it sizes
// to a budget below the card); one whose window AND placement are pinned does,
// because nothing in it can give, and Windows pages the rest into system memory
// at load. That is how --parallel 2 at a pinned 128k on a pinned --n-cpu-moe 0
// spilled 3 GB and cost 22% of decode with no word from the editor. The
// targetVramGB budget is the wrong bar: the healthy 1 x 128k of the same model
// is over it by 1.6 GB.
//
// The credit is the model's stored one whatever its key, since a preview is by
// definition not the config it was measured under; the error it corrects is a
// property of the model's estimate more than of one tuning. Zero, zero when
// there is no idle floor yet or the plan is Strata (its cache fills the budget).
func (s *Server) overCard(model string, est autogen.EstimateResult) (overGB, roomGB float64) {
	if s.perf == nil || est.Strata || est.EstVramGB <= 0 {
		return 0, 0
	}
	floorMB := s.systemVramMB.Load()
	if floorMB <= 0 {
		return 0, 0
	}
	_, gpus := s.perf.Current()
	st, ok := pooledGPUStat(gpus, s.offloadSettingsVal().MultiGpuEnabled(), s.offloadSettingsVal().DevicePolicy())
	if !ok {
		return 0, 0
	}
	credit := est.CreditGB
	if credit <= 0 && s.autogen != nil {
		if m, _ := autogen.LoadVramCredits(s.autogen.GeneratePath); m != nil {
			credit = m[model].GB
		}
	}
	return overCardGB(est.EstVramGB, est.OverheadGB, credit, int64(st.MemTotalMB), floorMB)
}

// overCardGB is overCard's arithmetic: the expected footprint (estimate less
// headroom and credit) against the card's total less its idle floor.
func overCardGB(estGB, headroomGB, creditGB float64, totalMB, floorMB int64) (overGB, roomGB float64) {
	if totalMB <= floorMB || floorMB <= 0 {
		return 0, 0
	}
	roomGB = float64(totalMB-floorMB) / 1024
	if over := estGB - headroomGB - creditGB - roomGB; over >= overCardSlackGB {
		return over, roomGB
	}
	return 0, roomGB
}

// modelEstimateResponse is the estimate plus, when the demotion penalty caps
// the next launch, what was held back and the plan as configured.
type modelEstimateResponse struct {
	autogen.EstimateResult
	// HeldBackGB is the VRAM the next spawn holds back because this model's
	// last load was demoted. The embedded plan is the capped one.
	HeldBackGB float64 `json:"heldBackGB,omitempty"`
	// PlannedCtx / PlannedVramGB are the window and budget the config was
	// baked with, before the cap.
	PlannedCtx    int     `json:"plannedCtx,omitempty"`
	PlannedVramGB float64 `json:"plannedVramGB,omitempty"`
	// OverCardGB is how far the plan runs past the card itself (overCard), 0
	// when it fits; CardRoomGB is that room: total VRAM less the idle floor.
	OverCardGB float64 `json:"overCardGB,omitempty"`
	CardRoomGB float64 `json:"cardRoomGB,omitempty"`
}

// --- Global settings editor (dashboard GPU-memory card) ---
