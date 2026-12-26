package autogen

// The Strata backend (kind "strata", class "llm"). See strata.md for the
// verified facts and the reasons behind every choice here.
//
// Strata serves its OWN installed models, not discovered ggufs: each install
// leaves a run config (install\strata-<model>.json) and `strata serve --config`
// starts that model. So this file does the opposite of every other emitter: it
// discovers run configs instead of model files, and a gguf pinned to a Strata
// row is refused. Nothing is parsed, converted or downloaded here; preparing a
// model is Strata's own setup.py.
//
// QM keeps ONE scheduler, so everything Strata would schedule itself (lazy load,
// idle unload, a free-VRAM floor, a before-load hook) is forced off in the run
// config QM launches. That derived copy is written at spawn time by
// internal/server/strataconfig.go from the typed `strata:` block emitted here.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// errStrataGguf is why a gguf pinned to a Strata row is skipped.
var errStrataGguf = errors.New("Strata cannot run a gguf: it serves its own installed models (listed as strata-<name>); pin this model to a llama.cpp or vllm backend")

const (
	// strataIDPrefix keeps a Strata model id clear of any gguf row id.
	strataIDPrefix = "strata-"
	// strataFallbackRamGB is the host RAM charged for a model whose run config
	// carries no size. Deliberately high: the measured case (a 19.9 GB native
	// pack) read its experts into ~20 GB of pinned RAM, and under-charging a
	// model that lands the box in swap is worse than refusing a co-resident one.
	strataFallbackRamGB = 24.0
	// strataRamOverheadGB is added to a known model size: the engine's own
	// buffers and the Python server beside the expert arena.
	strataRamOverheadGB = 1.0
	// strataMinReserveMiB is the least VRAM Strata is told to leave free. The
	// engine counts it against the VRAM free at load, so the desktop is already
	// outside it; the reserve only has to keep Windows from demoting GPU memory to
	// system RAM, which the engine warns about under 1024 MiB free. 1024 itself
	// left 997 MiB at the first request (allocations after the expert cache), so
	// the floor carries 128 MiB of slack. Measured: reserve 1024 against 3012 gave
	// +6% prefill (a larger expert cache), with no demotion. The spawn raises it
	// when the model's budget is below the free VRAM (strataLiveReserveMiB).
	strataMinReserveMiB = 1152
	// strataPrefill is the --prefill QM sets: chunks of up to 32768 prompt tokens.
	// Setup writes 4096; measured on Qwen4, a 24k prompt went 1917 -> 2883 t/s
	// (fp16 KV) at 32768, and 65536 added nothing. Only replaces a --prefill the
	// run config already carries, since only those engines are known to take it.
	strataPrefill = "auto:32768"
	// strataPrefillLong is the chunk for a launch whose KV holds more than
	// strataPrefillLongCells cells (window x slots). A chunk borrows its buffers
	// from the expert cache while a prompt is read, and a long window has already
	// spent much of that cache on its KV. Measured on Qwen4 IQ4_XS, int8 KV, a
	// 24 GB 7900 XTX (2026-12-07), auto:20480 against auto:32768 read prompts
	// -8% at a 32K window, -2% at 64K, even at 128K, and +16% (24k prompt) / +6%
	// (48k) at 256K.
	strataPrefillLong      = "auto:20480"
	strataPrefillLongCells = 131072
	// strataMTPDir is the folder Strata's converter leaves the MTP draft head in,
	// under the run config's custom_source; strataMTPMarker is a file it always holds.
	strataMTPDir    = "mtp-rt"
	strataMTPMarker = "dense.bin"
	// strataHealthTimeoutSec is the per-model readiness wait. The listen socket
	// opens only after the engine reports ready, and a real load is 1-3 minutes
	// of filling RAM, which a short global timeout would cut off.
	strataHealthTimeoutSec = 600
	// strataRamKeepGiB is the --ram-keep-gib QM asks for when the run config sets
	// none. Strata's default (0) reads every expert into a pinned RAM arena when it
	// fits at all, which left a 31 GB box under 1 GB free. 8 is what Strata's own
	// setup recommends for a 32 GB host, and it is the engine's Windows floor for
	// the partial copy anyway.
	strataRamKeepGiB = 8
)

// StrataModel is one installed Strata model, read from its run config.
type StrataModel struct {
	// Name is the run config's model_name, the id Strata itself serves.
	Name string
	// File is the run config path.
	File string
	// Display, Arch and Family label the model (display_name, arch, base_family).
	Display, Arch, Family string
	// SizeBytes is the run config's custom_bytes, 0 when it carries none.
	SizeBytes int64
	// RamKeepGiB is the run config's own --ram-keep-gib, -1 when its args set none.
	RamKeepGiB float64
	// Backend is the run config's engine family ("hip", "cuda", ...), and
	// HasHipOrdinal whether setup recorded the card's HIP ordinal (stratahip.go).
	Backend       string
	HasHipOrdinal bool
	// HasPrefill is whether the run config's args set --prefill.
	HasPrefill bool
	// MTP is the model's MTP head folder (<custom_source>/mtp-rt), "" when none.
	MTP string
	// BaseModel is the run config's base_model (the quant, e.g. "UD-IQ4_XS"):
	// with Family it keys the VRAM profile (strataknobs.go).
	BaseModel string
	// Kv, Spec, MaxContext and Prefill are the run config's own --kv, --spec,
	// --max-context and --prefill ("" / 0 when its args set none), the values a
	// knob left on its default falls back to.
	Kv         string
	Spec       int
	MaxContext int
	Prefill    string
	// Native is the run config's --native gguf ("" when none): its header gives
	// the KV cost per token without a load (strataload.go).
	Native string
	// Log is the file the engine appends its own log to (the run config's
	// "log"), "" when none. The load figures are there and not on stdout,
	// which `strata serve` keeps to progress lines (strataloads.go).
	Log string
	// Loads are the model's recorded loads (StrataLoadsFor), attached by the
	// caller that knows the store; the VRAM model is fitted from them.
	Loads []StrataLoad
	// HasVision is whether the run config has its own "vision" section (setup
	// was run with pictures on). QM then authors none (stratavision.go).
	HasVision bool
	// EffortLevels is the reasoning-effort ladder of the chat template the
	// engine renders with (<tokenizer>/chat_template.jinja in the model's pack),
	// read by the same scanner as a gguf's baked template. Nil when the pack has
	// no template or it declares no ladder: the playground then offers on/off.
	EffortLevels []string
	// Parallel is the run config's batch slot count (strataParallel), 0 when it
	// asks for none.
	Parallel int
	// PleGB is the size of the run config's --ple-gguf (the n-gram table), 0
	// when it names none or the file is gone. PleIo is its own --ple-io
	// ("direct", "mmap", "ram"; "" when its args set none, which leaves the
	// engine's residency policy to choose).
	PleGB float64
	PleIo string
	// KvResident is the run config's own --kv-resident, 0 when it sets none
	// (the whole K/V in VRAM).
	KvResident int
}

// strataRunConfig is the subset of a run config discovery reads.
type strataRunConfig struct {
	ModelName   string `json:"model_name"`
	DisplayName string `json:"display_name"`
	Arch        string `json:"arch"`
	BaseFamily  string `json:"base_family"`
	BaseModel   string `json:"base_model"`
	CustomBytes int64  `json:"custom_bytes"`
	// Args and CustomSource are read only to find the files setup left in the
	// models folder (strataLeftovers).
	Args         []string `json:"args"`
	CustomSource string   `json:"custom_source"`
	// Backend and HipOrdinal decide whether QM pins the HIP device (stratahip.go).
	Backend    string `json:"backend"`
	HipOrdinal any    `json:"hip_ordinal"`
	// Log is the engine's log file, which the load recorder reads.
	Log string `json:"log"`
	// Vision is setup's picture-reader section, read only for its presence.
	Vision map[string]any `json:"vision"`
	// Tokenizer is the pack's tokenizer folder, which holds the chat template.
	Tokenizer string `json:"tokenizer"`
	// Parallel is the batch slot count (serve passes it as --batch N). Untyped so
	// a string or float there cannot fail the whole run config's decode.
	Parallel any `json:"parallel"`
}

// strataBackends returns the registry rows that launch Strata, one per data
// dir, each paired with that dir. Derived build rows are skipped (they repeat
// their component's row) and so is a row whose data dir cannot be found.
func strataBackends(s Settings) (rows []BackendEntry, dirs []string) {
	seen := map[string]bool{}
	for _, e := range s.Backends {
		if !kindIsStrata(e.Kind) || e.Build || strings.TrimSpace(e.Path) == "" {
			continue
		}
		dir := strataDataDirOf(s, e)
		key := strings.ToLower(filepath.ToSlash(dir))
		if dir == "" || seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, e)
		dirs = append(dirs, dir)
	}
	return rows, dirs
}

// StrataBackendID is the id of the backend row whose install holds runConfig
// (the emitter serves it with that row), "" when none does.
func StrataBackendID(s Settings, runConfig string) string {
	rows, dirs := strataBackends(s)
	want := strings.ToLower(filepath.Clean(filepath.FromSlash(runConfig)))
	for i, d := range dirs {
		for _, f := range strataRunConfigs(d) {
			if strings.ToLower(filepath.Clean(f)) == want {
				return rows[i].ID
			}
		}
	}
	return ""
}

// strataDataDirOf finds the Strata data dir for a backend row: the explicit
// setting, else the nearest ancestor of the launcher that holds a terminal\
// folder (the launcher sits at <data>\terminal\<ver|current>\bin\strata.cmd).
func strataDataDirOf(s Settings, e BackendEntry) string {
	if d := strings.TrimSpace(s.StrataDataDir); d != "" {
		return filepath.Clean(d)
	}
	dir := filepath.Dir(strings.TrimSpace(e.Path))
	for i := 0; i < 6 && dir != "" && dir != "."; i++ {
		if fi, err := os.Stat(filepath.Join(dir, "terminal")); err == nil && fi.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// strataRunConfigs lists the run config files of a data dir, name order.
func strataRunConfigs(dataDir string) []string {
	files, _ := filepath.Glob(filepath.Join(dataDir, "install", "strata-*.json"))
	sort.Strings(files)
	return files
}

// DiscoverStrataModels reads every installed model's run config under a data
// dir. A file that is not a run config (unreadable, not JSON, no model_name) is
// skipped rather than failing the whole discovery: the install folder is
// Strata's, and QM must keep serving everything else when it holds something odd.
func DiscoverStrataModels(dataDir string) []StrataModel {
	var out []StrataModel
	for _, f := range strataRunConfigs(dataDir) {
		if m, ok := ReadStrataModel(f); ok {
			out = append(out, m)
		}
	}
	return out
}

// strataArgFloat reads a numeric `--flag v` / `--flag=v` from engine args, -1
// when the flag is absent or its value is not a number.
func strataArgFloat(args []string, flag string) float64 {
	for i, a := range args {
		v, ok := "", false
		switch {
		case a == flag && i+1 < len(args):
			v, ok = args[i+1], true
		case strings.HasPrefix(a, flag+"="):
			v, ok = strings.TrimPrefix(a, flag+"="), true
		}
		if ok {
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && f >= 0 {
				return f
			}
			return -1
		}
	}
	return -1
}

// strataRamKeep is the --ram-keep-gib a model launches with: the run config's
// own value when it sets one (0 included, a deliberate "arena whenever it
// fits"), else strataRamKeepGiB.
func strataRamKeep(m StrataModel) float64 {
	if m.RamKeepGiB >= 0 {
		return m.RamKeepGiB
	}
	return strataRamKeepGiB
}

// strataEnv is the environment the Terminal needs. The launcher (strata.cmd)
// sets Python's own variables itself; the engine is found only through
// STRATA_COMPONENTS_DIR (without it the start fails with "no engine package").
func strataEnv(dataDir string) []string {
	return []string{
		"STRATA_DATA_DIR=" + dataDir,
		"STRATA_COMPONENTS_DIR=" + filepath.Join(dataDir, "components"),
		"STRATA_INSTALL_DIR=" + filepath.Join(dataDir, "install"),
		"STRATA_CONTROL_INSTALL=1",
	}
}

// strataHasFlag reports whether an engine argv sets flag (`--flag v` or `--flag=v`).
func strataHasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag || strings.HasPrefix(a, flag+"=") {
			return true
		}
	}
	return false
}

// strataMTPHead returns the MTP head folder a custom model's converter left
// beside its source files, or "" when there is none. A folder without the dense
// part of the head is a partial conversion and is not used.
func strataMTPHead(customSource string) string {
	src := strings.TrimSpace(customSource)
	if src == "" {
		return ""
	}
	dir := filepath.Join(src, strataMTPDir)
	if fi, err := os.Stat(filepath.Join(dir, strataMTPMarker)); err != nil || fi.IsDir() {
		return ""
	}
	return dir
}

// strataEstRamGB is the host RAM charged to a Strata model.
func strataEstRamGB(m StrataModel) float64 {
	if m.SizeBytes > 0 {
		return round2(float64(m.SizeBytes)/gib + strataRamOverheadGB)
	}
	return strataFallbackRamGB
}

// strataCmdLines is the launch command, exe first. --config is NOT here: the
// spawn hook appends the derived run config (the audio.cpp pattern), and a
// --config typed into the custom arguments stands as written.
func strataCmdLines(be BackendEntry, ov *Override) []string {
	lines := []string{
		imageArg(be.Path),
		"serve",
		"--host 127.0.0.1",
		"--port ${PORT}",
	}
	if extra := strings.TrimSpace(ov.CustomArgsText()); extra != "" {
		lines = append(lines, extra)
	}
	return lines
}

// strataModelID picks the served id: strata-<name>, numbered when another model
// (a gguf row, an earlier Strata model) already holds it.
func strataModelID(name string, taken func(string) bool) string {
	id := strataIDPrefix + name
	base := id
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

// emitStrataModels writes one model block per installed Strata model. Runs
// after the gguf loop so a gguf keeps its id on a collision. rows are the
// discovered gguf rows, where a model's vision projector is found.
func emitStrataModels(b *strings.Builder, s Settings, overrides []Override, rows []GgufRow, seen map[string]bool, emitted *[]string) {
	backends, dirs := strataBackends(s)
	for i, be := range backends {
		for _, m := range DiscoverStrataModels(dirs[i]) {
			emitStrataModel(b, s, overrides, rows, be, dirs[i], m, seen, emitted)
		}
	}
}

func emitStrataModel(b *strings.Builder, s Settings, overrides []Override, rows []GgufRow, be BackendEntry, dataDir string, m StrataModel, seen map[string]bool, emitted *[]string) {
	// Per-model overrides match on the run config path, the only file a Strata
	// model has that QM can name.
	row := GgufRow{FullPath: filepath.ToSlash(m.File), FileName: filepath.Base(m.File)}
	ov := ResolveOverride(row, overrides)
	if ov != nil && ov.Skip {
		return
	}
	taken := func(n string) bool { return seen[n] || slices.Contains(*emitted, n) }
	name := strataModelID(m.Name, taken)
	seen[name] = true
	emitStrataEntry(b, s, rows, be, dataDir, m, ov, name, emitted)
	// Named variants are served as "<id>-<variant>", each its own launch shape
	// over the same run config (as image variants are over the same gguf). They
	// share the run config, so they share its recorded loads and VRAM model.
	if ov == nil {
		return
	}
	for _, v := range ov.Variants {
		vn := strings.TrimSpace(v.Name)
		if vn == "" || taken(name+"-"+vn) {
			continue
		}
		seen[name+"-"+vn] = true
		vov := mergeStrataVariant(*ov, v)
		emitStrataEntry(b, s, rows, be, dataDir, m, &vov, name+"-"+vn, emitted)
	}
}

// mergeStrataVariant overlays a Strata variant onto its model's override: the
// variant inherits every field it leaves empty and overrides what it sets.
// Unlisted is the variant's own (it is a distinct served id); Variants is
// cleared so the variant is not re-expanded.
func mergeStrataVariant(base Override, v VariantSpec) Override {
	o := base
	o.Variants = nil
	o.CtxVariants = nil
	o.Unlisted = v.Unlisted
	if v.Ctx > 0 {
		o.Ctx = v.Ctx
	}
	if v.VramTargetGB > 0 {
		o.VramTargetGB = v.VramTargetGB
	}
	if v.Parallel > 0 {
		o.Parallel = v.Parallel
	}
	if v.StrataKv != "" {
		o.StrataKv = v.StrataKv
	}
	if v.StrataMtp != "" {
		o.StrataMtp = v.StrataMtp
	}
	if v.StrataSpec > 0 {
		o.StrataSpec = v.StrataSpec
	}
	if v.StrataPrefill != "" {
		o.StrataPrefill = v.StrataPrefill
	}
	if v.StrataRamKeepGiB > 0 {
		o.StrataRamKeepGiB = v.StrataRamKeepGiB
	}
	if v.NgramIo != "" {
		o.NgramIo = v.NgramIo
	}
	if v.StrataKvResident != 0 {
		o.StrataKvResident = v.StrataKvResident
	}
	if v.Mmproj != "" {
		o.Mmproj = v.Mmproj
	}
	if v.SlotCache != nil {
		o.SlotCache = v.SlotCache
	}
	mergeAccess(&o, v)
	// The variant inherits the model's EFFECTIVE text (none while the model's is
	// switched off), and its own text always applies ("none" drops it): the
	// pins.go rule for llama variants.
	inherited := base.CustomArgsText()
	if strings.TrimSpace(v.CustomArgs) == "" {
		inherited = inheritStr(v.ExtraArgs, inherited)
	}
	o.CustomArgs = inheritStr(v.CustomArgs, inherited)
	o.ExtraArgs, o.CustomArgsOff = "", false
	o.Env = inheritEnv(v.Env, o.Env)
	return o
}

// emitStrataEntry writes one served id for a Strata model: the model itself, or
// one of its variants (ov already merged).
func emitStrataEntry(b *strings.Builder, s Settings, rows []GgufRow, be BackendEntry, dataDir string, m StrataModel, ov *Override, name string, emitted *[]string) {
	budget := vllmBudgetGB(s, ov)

	fmt.Fprintf(b, "\n  # strata=%s arch=%s family=%s (Strata, %s)\n", m.Name, orDash(m.Arch), orDash(m.Family), filepath.ToSlash(m.File))
	fmt.Fprintf(b, "  %q:\n", name)
	b.WriteString("    cmd: >\n")
	for _, line := range strataCmdLines(be, ov) {
		fmt.Fprintf(b, "      %s\n", line)
	}
	fmt.Fprintf(b, "    ttl: %d\n", s.TtlSec)
	// The Terminal's own variables are the derived layer; the row's and the
	// model's launch env (env.go) go on top, as for every other kind.
	writeLaunchEnv(b, s, ov, be.Path, strataEnv(dataDir))
	// The port opens only once the engine is ready, so a 200 here means resident.
	b.WriteString("    checkEndpoint: /health\n")
	fmt.Fprintf(b, "    healthCheckTimeout: %d\n", strataHealthTimeoutSec)
	// Strata sizes its own GPU use, so the scheduler is told the whole budget is
	// taken: nothing else may be co-resident on the card with it.
	writeEstVram(b, budget)
	mmproj := strataProjector(m, ov, rows)
	estRam := strataEstRamGB(m) + strataPleRamGB(m, StrataBlock(m, ov))
	visionGpu := mmproj != "" && StrataVisionOnGPU(ov)
	if mmproj != "" {
		estRam += strataVisionRamGB(mmproj, visionGpu)
	}
	sc := StrataBlock(m, ov)
	// A streamed K/V sits in pinned RAM, which nothing can page out.
	estRam += strataKvPinnedGB(m, sc)
	writeEstRam(b, estRam)
	if ov != nil && ov.Unlisted {
		b.WriteString("    unlisted: true\n")
	}
	writeDisplayName(b, s, name)
	writeAccess(b, ov)
	b.WriteString("    strata:\n")
	fmt.Fprintf(b, "      source: %q\n", sc.Source)
	fmt.Fprintf(b, "      reserveMiB: %d\n", sc.ReserveMiB)
	if sc.MaxContext > 0 {
		fmt.Fprintf(b, "      maxContext: %d\n", sc.MaxContext)
	}
	if hip := strataHipOrdinal(s, dataDir, m); hip != nil {
		fmt.Fprintf(b, "      hipOrdinal: %d\n", *hip)
	}
	if sc.RamKeepGiB > 0 {
		fmt.Fprintf(b, "      ramKeepGiB: %s\n", strconv.FormatFloat(sc.RamKeepGiB, 'f', -1, 64))
	}
	if sc.Prefill != "" {
		fmt.Fprintf(b, "      prefill: %q\n", sc.Prefill)
	}
	if sc.MTP != "" {
		fmt.Fprintf(b, "      mtp: %q\n", sc.MTP)
	}
	if sc.Kv != "" {
		fmt.Fprintf(b, "      kv: %q\n", sc.Kv)
	}
	if sc.Spec > 0 {
		fmt.Fprintf(b, "      spec: %d\n", sc.Spec)
	}
	if sc.KvResident != 0 {
		fmt.Fprintf(b, "      kvResident: %d\n", sc.KvResident)
	}
	if mmproj != "" {
		fmt.Fprintf(b, "      mmproj: %q\n", filepath.ToSlash(mmproj))
	}
	// The reader's VRAM is inside the budget above: it starts before the
	// engine, which sizes its expert cache around it.
	if visionGpu {
		b.WriteString("      mmprojGpu: true\n")
	}
	// The slot cache, enrolled the way a llama model is (generate_cmd.go): the
	// cache on fleet-wide and slotCache: true on the model. The folder is the one
	// the server's slot cache reads, as llama's --slot-save-path is. Not with
	// batch slots: the engine refuses save/restore there (StrataConfig.SavesSlots).
	if sc.Parallel > 1 {
		fmt.Fprintf(b, "      parallel: %d\n", sc.Parallel)
	} else if s.SlotCache.On() && ov != nil && ov.SlotCache != nil && *ov.SlotCache {
		fmt.Fprintf(b, "      slotSavePath: %q\n", slotKvPath(s.SlotCache))
	}
	vision := m.HasVision || mmproj != ""
	if vision || len(m.EffortLevels) > 0 {
		b.WriteString("    capabilities:\n")
		if vision {
			b.WriteString("      in: [text, image]\n")
			b.WriteString("      out: [text]\n")
		}
		// Without a ladder here the playground shows thinking as plain on/off and
		// the proxy passes a client's reasoning_effort through untranslated.
		if len(m.EffortLevels) > 0 {
			fmt.Fprintf(b, "      reasoningEffort: [%s]\n", strings.Join(m.EffortLevels, ", "))
		}
	}
	*emitted = append(*emitted, name)
}

func orDash(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

// strataHashInput folds the run configs' name, size and mtime into the regen
// hash, so installing or removing a Strata model regenerates the config. The
// data dir is outside the models root, which is all the walk covers.
func strataHashInput(s Settings) []byte {
	var out []byte
	for _, d := range strataDataDirs(s) {
		out = append(out, d...)
		out = append(out, 0)
		for _, f := range strataRunConfigs(d) {
			fi, err := os.Stat(f)
			if err != nil || fi.IsDir() {
				continue
			}
			out = append(out, fmt.Sprintf("%s\x00%d\x00%d\n", filepath.Base(f), fi.Size(), fi.ModTime().UnixNano())...)
		}
	}
	return out
}
