package autogen

// Strata's per-model knobs and the VRAM breakdown the config editor and the
// dashboard draw for a Strata model. See strata.md ("Knobs" and "VRAM model").

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// StrataKvTypes are the --kv values the engine takes, largest first.
var StrataKvTypes = []string{"fp16", "int8", "fp8", "k8v4", "q4_0"}

// StrataMtpOff is the Override.StrataMtp value that launches without the head.
const StrataMtpOff = "off"

// StrataDefaultPrefill is the --prefill QM sets when the run config carries one,
// and StrataLongPrefill the one it sets instead when the launch's KV holds more
// than StrataLongPrefillCells cells (window x slots; strataPrefillFor).
const (
	StrataDefaultPrefill   = strataPrefill
	StrataLongPrefill      = strataPrefillLong
	StrataLongPrefillCells = strataPrefillLongCells
)

// strataPrefillFor is the --prefill Auto launches with for a window of ctx
// tokens and the given slot count (0 or 1 = one). Every slot reserves a full
// window of KV, so the cells, not the window, are what the cache loses.
func strataPrefillFor(ctx, slots int) string {
	if ctx*max(slots, 1) > strataPrefillLongCells {
		return strataPrefillLong
	}
	return strataPrefill
}

// StrataDefaultRamKeepGiB is the --ram-keep-gib QM asks for when the run config
// sets none.
const StrataDefaultRamKeepGiB = strataRamKeepGiB

// StrataMaxParallel is the most batch slots the engine takes (--batch 1-64).
const StrataMaxParallel = 64

// StrataKvResidentMin is the smallest --kv-resident the engine takes;
// StrataKvResidentDefault the window the editor's "on" asks for, the one
// Strata's own setup writes (--kv-streaming on => --kv-resident 32768): the
// attention reads a 32K window, so that much stays in VRAM.
const (
	StrataKvResidentMin     = 20480
	StrataKvResidentDefault = 32768
	// StrataKvStreamOff is the override value that strips the flag.
	StrataKvStreamOff = -1
)

var strataPrefillRe = regexp.MustCompile(`^(auto(:[0-9]+)?|[0-9]+)$`)

// StrataKnobErr validates the Strata fields of an override before it is saved.
// Every value lands in the engine argv, so a free-form string must not reach it.
func StrataKnobErr(ov Override) error {
	if ov.StrataKv != "" && !slices.Contains(StrataKvTypes, ov.StrataKv) {
		return fmt.Errorf("strata KV type %q: want one of %s", ov.StrataKv, strings.Join(StrataKvTypes, ", "))
	}
	if ov.StrataMtp != "" && ov.StrataMtp != StrataMtpOff {
		return fmt.Errorf("strata MTP %q: want \"\" (on when the model has a head) or %q", ov.StrataMtp, StrataMtpOff)
	}
	if ov.StrataSpec != 0 && (ov.StrataSpec < 2 || ov.StrataSpec > 8) {
		return fmt.Errorf("strata draft tokens %d: want 2-8, or 0 for the default", ov.StrataSpec)
	}
	if ov.StrataPrefill != "" && !strataPrefillRe.MatchString(ov.StrataPrefill) {
		return fmt.Errorf("strata prompt chunk %q: want N, auto or auto:N", ov.StrataPrefill)
	}
	if ov.StrataRamKeepGiB < 0 || ov.StrataRamKeepGiB > 1024 {
		return fmt.Errorf("strata RAM to keep free %g GiB: out of range", ov.StrataRamKeepGiB)
	}
	if r := ov.StrataKvResident; r != 0 && r != StrataKvStreamOff && (r < StrataKvResidentMin || r > 1<<24) {
		return fmt.Errorf("strata KV streaming window %d: want %d or more cells, -1 for off, or 0 for the run config's own", r, StrataKvResidentMin)
	}
	if ov.Parallel < 0 || ov.Parallel > StrataMaxParallel {
		return fmt.Errorf("strata batch slots %d: want 1-%d, or 0 for the run config's own", ov.Parallel, StrataMaxParallel)
	}
	for _, v := range ov.Variants {
		vov := mergeStrataVariant(Override{}, v)
		if err := StrataKnobErr(vov); err != nil {
			return fmt.Errorf("variant %q: %w", v.Name, err)
		}
	}
	return nil
}

// strataLogPath is the run config's "log", resolved against the run config's
// folder when relative.
func strataLogPath(runConfig, log string) string {
	log = strings.TrimSpace(log)
	if log == "" || filepath.IsAbs(log) {
		return log
	}
	return filepath.Join(filepath.Dir(runConfig), log)
}

// ReadStrataModel reads one run config. ok is false for a file that is not one
// (unreadable, not JSON, no model_name).
func ReadStrataModel(path string) (StrataModel, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return StrataModel{}, false
	}
	var rc strataRunConfig
	if json.Unmarshal(raw, &rc) != nil || strings.TrimSpace(rc.ModelName) == "" {
		return StrataModel{}, false
	}
	return StrataModel{
		Name:       strings.TrimSpace(rc.ModelName),
		File:       path,
		Display:    strings.TrimSpace(rc.DisplayName),
		Arch:       strings.TrimSpace(rc.Arch),
		Family:     strings.TrimSpace(rc.BaseFamily),
		BaseModel:  strings.TrimSpace(rc.BaseModel),
		SizeBytes:  rc.CustomBytes,
		RamKeepGiB: strataArgFloat(rc.Args, "--ram-keep-gib"),
		Backend:    strings.ToLower(strings.TrimSpace(rc.Backend)),
		// Strata treats an empty string as unset too (serve/server.py hip_visible).
		HasHipOrdinal: rc.HipOrdinal != nil && strings.TrimSpace(fmt.Sprint(rc.HipOrdinal)) != "",
		HasPrefill:    strataHasFlag(rc.Args, "--prefill"),
		MTP:           strataMTPHead(rc.CustomSource),
		Kv:            strataArgString(rc.Args, "--kv"),
		Spec:          int(math.Max(0, strataArgFloat(rc.Args, "--spec"))),
		MaxContext:    int(math.Max(0, strataArgFloat(rc.Args, "--max-context"))),
		Prefill:       strataArgString(rc.Args, "--prefill"),
		Native:        strataArgString(rc.Args, "--native"),
		Log:           strataLogPath(path, rc.Log),
		HasVision:     len(rc.Vision) > 0,
		EffortLevels:  strataEffortLevels(path, rc.Tokenizer),
		Parallel:      strataParallel(rc),
		PleGB:         strataFileGB(strataArgString(rc.Args, "--ple-gguf")),
		PleIo:         strings.ToLower(strataArgString(rc.Args, "--ple-io")),
		KvResident:    int(math.Max(0, strataArgFloat(rc.Args, "--kv-resident"))),
	}, true
}

// strataFileGB is a file's size in GiB, 0 for "" or a file that is gone.
func strataFileGB(path string) float64 {
	if path == "" {
		return 0
	}
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return round2(float64(fi.Size()) / gib)
}

// strataPleRamGB is the n-gram table a block locks in RAM: its whole file
// when the block (or, on Auto, the run config) says --ple-io ram, else 0. The
// engine's own residency policy can also pick RAM on Auto, but only when the
// RAM is free at load, so it never needs to be reserved for.
func strataPleRamGB(m StrataModel, sc config.StrataConfig) float64 {
	pio := sc.PleIo
	if pio == "" {
		pio = m.PleIo
	}
	if pio != NgramIoRam {
		return 0
	}
	return m.PleGB
}

// strataParallel is the run config's batch slot count: the "parallel" key, else
// a --batch / --slots in its args (the engine's own flag and its alias). 0 when
// neither asks for more than one. A malformed value counts as none.
func strataParallel(rc strataRunConfig) int {
	n := 0
	switch v := rc.Parallel.(type) {
	case float64:
		n = int(v)
	case string:
		n, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if n <= 1 {
		for _, f := range []string{"--batch", "--slots"} {
			if a, err := strconv.Atoi(strataArgString(rc.Args, f)); err == nil && a > n {
				n = a
			}
		}
	}
	if n <= 1 {
		return 0
	}
	return n
}

// strataEffortLevels reads the effort ladder out of the pack's chat template.
// A relative tokenizer folder is taken from the run config's folder, as the
// log is.
func strataEffortLevels(runConfig, tokenizer string) []string {
	tokenizer = strings.TrimSpace(tokenizer)
	if tokenizer == "" {
		return nil
	}
	if !filepath.IsAbs(tokenizer) {
		tokenizer = filepath.Join(filepath.Dir(runConfig), tokenizer)
	}
	return chatTemplateFileEffortLevels(filepath.Join(tokenizer, "chat_template.jinja"))
}

// strataArgString reads a `--flag v` / `--flag=v` value from engine args, ""
// when the flag is absent.
func strataArgString(args []string, flag string) string {
	for i, a := range args {
		switch {
		case a == flag && i+1 < len(args):
			return strings.TrimSpace(args[i+1])
		case strings.HasPrefix(a, flag+"="):
			return strings.TrimSpace(strings.TrimPrefix(a, flag+"="))
		}
	}
	return ""
}

// StrataBlock is the `strata:` block a model launches with: QM's defaults with
// the override's knobs on top. The HIP ordinal is not here: the emitter adds it,
// and finding it may run Strata's device probe, which a preview must not.
func StrataBlock(m StrataModel, ov *Override) config.StrataConfig {
	if ov == nil {
		ov = &Override{}
	}
	sc := config.StrataConfig{
		Source: filepath.ToSlash(m.File),
		// The floor only: the spawn raises it to the free VRAM beyond estVramGB.
		ReserveMiB: strataMinReserveMiB,
		MaxContext: ov.Ctx,
		// Always set when non-zero, even when it repeats the run config's own
		// value: the spawn-time RAM check reads it from here to know the engine will
		// fit itself to the free RAM instead of demanding the whole arena.
		RamKeepGiB: strataRamKeep(m),
		Kv:         ov.StrataKv,
		Spec:       ov.StrataSpec,
		Parallel:   m.Parallel,
		KvResident: ov.StrataKvResident,
	}
	// The slot count: the override's, else the run config's own. 1 is how an
	// override turns a batched run config back into one request at a time, and
	// is stored as 0 (the block's "solo").
	if ov.Parallel > 0 {
		sc.Parallel = ov.Parallel
	}
	if sc.Parallel <= 1 {
		sc.Parallel = 0
	}
	if ov.StrataRamKeepGiB > 0 {
		sc.RamKeepGiB = ov.StrataRamKeepGiB
	}
	switch {
	case ov.StrataPrefill != "":
		sc.Prefill = ov.StrataPrefill
	case m.HasPrefill:
		// Only replaces a --prefill the run config already carries, since only
		// those engines are known to take it.
		ctx := sc.MaxContext
		if ctx <= 0 {
			ctx = m.MaxContext
		}
		if ctx <= 0 {
			ctx = strataDefaultCtx
		}
		sc.Prefill = strataPrefillFor(ctx, sc.Parallel)
	}
	if m.MTP != "" && ov.StrataMtp != StrataMtpOff {
		sc.MTP = filepath.ToSlash(m.MTP)
	}
	// The n-gram table: the same knob as llama's (Override.NgramIo), but on
	// Strata "" and "disk" differ. "" keeps the run config's --ple-io and the
	// engine's residency policy; "disk" forces direct reads.
	if pio := strings.ToLower(strings.TrimSpace(ov.NgramIo)); pio == NgramIoDisk || pio == NgramIoRam {
		sc.PleIo = pio
	}
	return sc
}

// strataProfile is a model's VRAM cost model, fitted from the engine's own load
// log lines ("expert cache N slots", "draft layer loaded, N MiB", "N MiB of VRAM
// free with everything loaded"): by hand for the built-in seeds below, by
// fitStrataProfile (strataload.go) from a model's recorded loads. The expert
// cache is ELASTIC: it takes whatever the budget leaves after everything else,
// so the knobs move VRAM between the cache and the rest rather than changing
// the total.
type strataProfile struct {
	// source is StrataSourceBuiltin or StrataSourceMeasured; loads how many
	// loads a measured profile was fitted from.
	source string
	loads  int
	// trainedCtx is the model's longest window: the gguf's context_length when
	// the model has one (fitStrataProfile reads it), else the seed's.
	trainedCtx int
	// fixedMiB is every non-expert weight resident on the GPU.
	fixedMiB float64
	// kvBytes is the attention KV per token for each --kv type; kvExtraBytes is
	// the per-token cost on top that does not shrink with the type (the
	// GatedDeltaNet layers' scratch and indexing), stateMiB the recurrent state.
	kvBytes      map[string]float64
	kvExtraBytes float64
	stateMiB     float64
	// mtpBaseMiB is the MTP head's weights and graph; its own KV costs
	// kvBytes*mtpShare + mtpExtraBytes per token (mtpShare: one attention layer
	// of the model's, 1/10 for Qwen4).
	mtpBaseMiB    float64
	mtpShare      float64
	mtpExtraBytes float64
	// scratch is the compute and staging buffers the engine reports nowhere,
	// measured as the gap between the logged figures and the budget, by window:
	// linear between the measured windows, flat beyond them (strataScratchAt).
	scratch []strataPoint
	// slotMiB is one cached expert; maxSlots every expert of every layer.
	slotMiB  float64
	maxSlots int
	// chunkBaseMiB + chunkMiBPerToken is what a prompt chunk borrows from the
	// expert cache while a prompt is read (given back for generation).
	chunkBaseMiB, chunkMiBPerToken float64
}

// strataPoint is one measured window's unreported buffers.
type strataPoint struct{ ctx, mib float64 }

// strataProfiles is keyed by base_family/base_model (lower case): the expert
// and dense sizes depend on the quant as well as the architecture.
var strataProfiles = map[string]strataProfile{
	// Qwen4-35B-A3B UD-IQ4_XS on a 7900 XTX (HIP), Strata 0.1.74, from load
	// logs at 32K/128K/256K windows with fp16 and int8 KV (2026-12-05). The
	// window is the gguf's (qwen4exp.context_length 1048576), which Strata's own
	// fitter allows a gguf quant (qwen4_fit.py MAX_CONTEXT); the measurements
	// stop at 256K, so the scratch past it is held flat (strataScratchAt).
	"qwen4-35b-a3b/ud-iq4_xs": {
		trainedCtx:       1048576,
		fixedMiB:         2734,
		kvBytes:          map[string]float64{"fp16": 20480, "int8": 10560, "fp8": 10560, "k8v4": 8160, "q4_0": 5760},
		kvExtraBytes:     1280,
		stateMiB:         60,
		mtpBaseMiB:       893,
		mtpShare:         0.1,
		mtpExtraBytes:    128,
		scratch:          []strataPoint{{32768, 1740}, {65536, 2200}},
		slotMiB:          1.625,
		maxSlots:         10240,
		chunkBaseMiB:     273,
		chunkMiBPerToken: 0.265,
	},
}

// strataProfileFor is m's VRAM model: fitted from its recorded loads (m.Loads)
// when they give one, else the built-in seed for its family and quant.
func strataProfileFor(m StrataModel) (strataProfile, bool) {
	seed, seeded := strataProfiles[strings.ToLower(m.Family+"/"+m.BaseModel)]
	if seeded {
		seed.source = StrataSourceBuiltin
	}
	if loads := strataFitLoads(m); len(loads) > 0 {
		if p, ok := fitStrataProfile(m, seed, seeded, loads); ok {
			return p, true
		}
	}
	return seed, seeded
}

// StrataTrainedCtx is the model's longest window when its profile is known, 0
// otherwise.
func StrataTrainedCtx(m StrataModel) int {
	p, _ := strataProfileFor(m)
	return p.trainedCtx
}

// StrataProfiled reports whether QM has a VRAM model for this Strata model.
func StrataProfiled(m StrataModel) bool {
	_, ok := strataProfileFor(m)
	return ok
}

// strataDefaultCtx is the window assumed when neither the block nor the run
// config names one.
const strataDefaultCtx = 32768

// strataKvStreamCells is the --kv-resident window a launch streams with: the
// block's, else the run config's own. 0 when the K/V is not streamed: off, or
// a context no bigger than the window (the engine streams only past it).
func strataKvStreamCells(m StrataModel, sc config.StrataConfig, ctx int) int {
	n := sc.KvResident
	if n == 0 {
		n = m.KvResident
	}
	if n <= 0 || ctx <= n {
		return 0
	}
	return n
}

// strataKvPinnedGB is the pinned RAM a launch's streamed K/V takes (the whole
// K/V of every session), 0 when it does not stream or the model has no profile.
func strataKvPinnedGB(m StrataModel, sc config.StrataConfig) float64 {
	ctx := sc.MaxContext
	if ctx <= 0 {
		ctx = m.MaxContext
	}
	if ctx <= 0 {
		ctx = strataDefaultCtx
	}
	if strataKvStreamCells(m, sc, ctx) == 0 {
		return 0
	}
	// Any budget: only the RAM side is read.
	return StrataEstimate(m, sc, 24).KvPinnedRamGB
}

// strataPrefillTokens is the prompt chunk a --prefill value asks for, 0 when it
// does not name one ("auto" alone sizes itself inside the engine).
func strataPrefillTokens(v string) int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "auto")
	v = strings.TrimPrefix(v, ":")
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// StrataEstimate splits a Strata model's VRAM budget into its parts for the
// block it launches with. budgetGB is the model's estVramGB: the reserve the
// spawn sets leaves the engine exactly that much to fill. An unprofiled model
// gets the budget as one undivided total.
func StrataEstimate(m StrataModel, sc config.StrataConfig, budgetGB float64) EstimateResult {
	ctx := sc.MaxContext
	if ctx <= 0 {
		ctx = m.MaxContext
	}
	if ctx <= 0 {
		ctx = strataDefaultCtx
	}
	estRam := strataEstRamGB(m) + strataPleRamGB(m, sc)
	if sc.Mmproj != "" {
		estRam += strataVisionRamGB(sc.Mmproj, sc.MmprojGpu)
	}
	res := EstimateResult{Ctx: ctx, EstVramGB: round2(budgetGB), TargetVramGB: budgetGB, EstRamGB: estRam, IsMoE: true, Strata: true}
	p, ok := strataProfileFor(m)
	if !ok || budgetGB <= 0 {
		return res
	}
	res.StrataProfiled = true
	kv := sc.Kv
	if kv == "" {
		kv = m.Kv
	}
	kvB, ok := p.kvBytes[kv]
	if !ok {
		kv, kvB = "int8", p.kvBytes["int8"]
	}
	res.StrataKv = kv
	const mib = 1024 * 1024
	c := float64(ctx)
	// Batch slots: each is a session of its own beside the solo one, sized to
	// the same window (the engine logs "--batch: N slot sessions on CUDA0 (X GiB
	// each)"), and comes out of the expert cache. Measured on Qwen4 int8:
	// 0.18/0.25/1.55 GiB at 10K/16K/128K, within 3% of one solo session's KV.
	sessions := 1.0
	if sc.Parallel > 1 {
		sessions += float64(sc.Parallel)
		res.StrataBatch = sc.Parallel
	}
	kvMiB := (c*(kvB+p.kvExtraBytes)/mib + p.stateMiB) * sessions
	// KV streaming: only the window's K/V stays on the card; the per-cell
	// indexing (kvExtraBytes) does not stream (Strata measured ~1.8 KB per cell
	// beyond 32K on an RTX 5090), and the whole K/V goes to pinned RAM.
	if n := strataKvStreamCells(m, sc, ctx); n > 0 {
		kvMiB = ((float64(n)*kvB+c*p.kvExtraBytes)/mib + p.stateMiB) * sessions
		res.StrataKvResident = n
		res.KvPinnedRamGB = round2(c * (kvB + p.kvExtraBytes) * sessions / gib)
		res.EstRamGB = round2(res.EstRamGB + res.KvPinnedRamGB)
	}
	mtpMiB := 0.0
	if sc.MTP != "" {
		mtpMiB = p.mtpBaseMiB + c*(kvB*p.mtpShare+p.mtpExtraBytes)/mib
	}
	scratch := strataScratchAt(p.scratch, c)
	// The GPU picture reader loads before the engine, so the cache is what is
	// left after it.
	readerMiB := 0.0
	if sc.Mmproj != "" && sc.MmprojGpu {
		readerMiB = strataVisionGpuMiB
	}
	cache := budgetGB*1024 - p.fixedMiB - kvMiB - mtpMiB - scratch - readerMiB
	if maxCache := p.slotMiB * float64(p.maxSlots); p.maxSlots > 0 && cache > maxCache {
		// Every expert fits: the engine stops there and the rest stays free.
		cache = maxCache
	}
	cache = math.Max(0, cache)
	res.ExpertSlots = int(cache / p.slotMiB)
	chunk := 0.0
	if n := strataPrefillTokens(sc.Prefill); n > 0 {
		chunk = math.Min(cache, p.chunkBaseMiB+p.chunkMiBPerToken*float64(min(n, ctx)))
	}
	gb := func(v float64) float64 { return round2(v / 1024) }
	res.KvReserveGB = gb(kvMiB)
	res.DraftGB = gb(mtpMiB)
	res.ComputeBufGB = gb(scratch)
	res.MmprojGB = gb(readerMiB)
	res.PromptChunkGB = gb(chunk)
	res.ExpertCacheGB = gb(cache - chunk)
	res.EstVramGB = gb(p.fixedMiB + kvMiB + mtpMiB + scratch + readerMiB + cache)
	return res
}
