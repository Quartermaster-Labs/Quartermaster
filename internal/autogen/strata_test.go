package autogen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// strataFixture lays down a Strata data dir (terminal\current\bin\strata.cmd,
// components\, install\) holding the recorded run config under the given file
// names, each with its model_name rewritten to the paired name. It returns the
// data dir and the launcher path a registry row would carry.
func strataFixture(t *testing.T, models map[string]string) (dataDir, launcher string) {
	t.Helper()
	dataDir = filepath.Join(t.TempDir(), "Strata")
	bin := filepath.Join(dataDir, "terminal", "current", "bin")
	for _, d := range []string{bin, filepath.Join(dataDir, "components"), filepath.Join(dataDir, "install")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	launcher = filepath.Join(bin, "strata.cmd")
	if err := os.WriteFile(launcher, []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "strata-run-config.json"))
	if err != nil {
		t.Fatal(err)
	}
	const recorded = `"model_name": "qwen4-35b-a3b-custom-qwen4-ud-iq4xs"`
	if !strings.Contains(string(raw), recorded) {
		t.Fatal("fixture no longer carries the recorded model_name")
	}
	const recordedSrc = `"custom_source": "D:\\LLM\\Models\\strata\\gguf-src"`
	if !strings.Contains(string(raw), recordedSrc) {
		t.Fatal("fixture no longer carries the recorded custom_source")
	}
	// custom_source points into the temp dir: the recorded D: folder exists on
	// the dev box (with an MTP head), and a test must not read it.
	src, _ := json.Marshal(filepath.Join(dataDir, "gguf-src"))
	raw = []byte(strings.Replace(string(raw), recordedSrc, `"custom_source": `+string(src), 1))
	// The tokenizer folder (the chat template's home) likewise: a test that
	// wants a template writes one into <dataDir>/tokenizer.
	const recordedTok = `"tokenizer": "D:\\LLM\\Models\\strata\\packs\\qwen4-35b-a3b-custom-qwen4-ud-iq4xs\\tokenizer"`
	if !strings.Contains(string(raw), recordedTok) {
		t.Fatal("fixture no longer carries the recorded tokenizer")
	}
	tok, _ := json.Marshal(filepath.Join(dataDir, "tokenizer"))
	raw = []byte(strings.Replace(string(raw), recordedTok, `"tokenizer": `+string(tok), 1))
	for file, name := range models {
		body := strings.Replace(string(raw), recorded, `"model_name": "`+name+`"`, 1)
		if err := os.WriteFile(filepath.Join(dataDir, "install", file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dataDir, launcher
}

func strataSettings(t *testing.T, launcher string) Settings {
	t.Helper()
	return Settings{
		ModelsRoot:   t.TempDir(),
		TargetVramGB: 20,
		TtlSec:       300,
		Backends: []BackendEntry{
			{ID: "llama", Kind: "llama", Path: "llama-server", Default: true},
			{ID: "strata", Kind: "strata", Path: launcher},
		},
	}
}

func TestStrataKind_ClassAndAutoPick(t *testing.T) {
	if kindClass("strata") != "llm" || !kindServesClass("Strata", "llm") {
		t.Fatalf("strata must be class llm, got %v", kindClasses("strata"))
	}
	strata := BackendEntry{ID: "s", Kind: "strata", Path: "strata.cmd"}
	llama := BackendEntry{ID: "l", Kind: "llama", Path: "llama-server"}

	// A star on a Strata row never captures auto-pick: it cannot run a gguf.
	starred := strata
	starred.Default = true
	if got := resolveBackend(Settings{Backends: []BackendEntry{starred, llama}}, nil, "llm"); got.ID != "l" {
		t.Errorf("auto-pick landed on %q, want the llama row", got.ID)
	}
	// With nothing else registered the answer is the zero value (legacy exe), not Strata.
	if got := resolveBackend(Settings{Backends: []BackendEntry{starred}}, nil, "llm"); got.ID != "" {
		t.Errorf("auto-pick with only a Strata row = %+v, want zero", got)
	}
	// An explicit pin still reaches it, which is how a gguf gets refused.
	if got := resolveBackend(Settings{Backends: []BackendEntry{llama, strata}}, &Override{Backend: "s"}, "llm"); got.ID != "s" {
		t.Errorf("pin resolved to %q, want s", got.ID)
	}
	if got := resolveBackendPreferring(Settings{Backends: []BackendEntry{starred, llama}}, nil, "llm", "vllm"); got.ID != "l" {
		t.Errorf("preferring-resolve landed on %q, want the llama row", got.ID)
	}
}

func TestStrataKind_ClassTaken(t *testing.T) {
	strata := BackendEntry{ID: "s", Kind: "strata", Path: "x"}
	llama := BackendEntry{ID: "l", Kind: "llama", Path: "x"}
	if !ClassTaken(nil, "strata") {
		t.Error("a Strata install must never take the star, even into an empty registry")
	}
	if ClassTaken([]BackendEntry{strata}, "llama") {
		t.Error("an installed Strata row must not stop llama taking the llm star")
	}
	if !ClassTaken([]BackendEntry{strata, llama}, "vllm") {
		t.Error("a llama row still fills the class for vllm")
	}
}

func TestDiscoverStrataModels(t *testing.T) {
	dataDir, _ := strataFixture(t, map[string]string{"strata-a.json": "alpha", "strata-b.json": "beta"})
	// Not run configs: ignored, never an error.
	for name, body := range map[string]string{"strata-bad.json": "{not json", "strata-noname.json": `{"arch":"x"}`, "other.json": `{"model_name":"z"}`} {
		if err := os.WriteFile(filepath.Join(dataDir, "install", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := DiscoverStrataModels(dataDir)
	if len(got) != 2 || got[0].Name != "alpha" || got[1].Name != "beta" {
		t.Fatalf("discovered %+v, want alpha then beta", got)
	}
	m := got[0]
	if m.Arch != "qwen4exp_q4_lite" || m.Family != "qwen4-35b-a3b" || m.Display != "qwen4-ud-iq4xs" || m.SizeBytes != 19922402432 {
		t.Errorf("labels not read from the run config: %+v", m)
	}
}

func TestStrataDataDirOf(t *testing.T) {
	dataDir, launcher := strataFixture(t, nil)
	if got := strataDataDirOf(Settings{}, BackendEntry{Path: launcher}); got != dataDir {
		t.Errorf("derived %q, want %q", got, dataDir)
	}
	if got := strataDataDirOf(Settings{StrataDataDir: dataDir}, BackendEntry{Path: "elsewhere/strata.cmd"}); got != dataDir {
		t.Errorf("explicit setting ignored: %q", got)
	}
	if got := strataDataDirOf(Settings{}, BackendEntry{Path: filepath.Join(t.TempDir(), "strata.cmd")}); got != "" {
		t.Errorf("a launcher outside any Strata layout resolved to %q", got)
	}
}

func TestGenerate_StrataModel(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	s := strataSettings(t, launcher)
	hip := 0
	s.StrataHipOrdinal = &hip

	out, err := Generate(GenerateFile{Settings: s}, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatalf("generated config does not load: %v\n%s", err, out)
	}
	m, ok := cfg.Models["strata-demo"]
	if !ok {
		t.Fatalf("model not emitted:\n%s", out)
	}
	for _, want := range []string{"strata.cmd serve", "--host 127.0.0.1", "--port "} {
		if !strings.Contains(m.Cmd, want) {
			t.Errorf("cmd missing %q: %q", want, m.Cmd)
		}
	}
	// The spawn hook owns --config; the engine's own flags never appear here.
	for _, bad := range []string{"--config", "--profile", "--vram-reserve-mib", "-ngl", "-m "} {
		if strings.Contains(m.Cmd, bad) {
			t.Errorf("cmd must not carry %q: %q", bad, m.Cmd)
		}
	}
	env := strings.Join(m.Env, "\n")
	for _, want := range []string{
		"STRATA_DATA_DIR=" + dataDir,
		"STRATA_COMPONENTS_DIR=" + filepath.Join(dataDir, "components"),
		"STRATA_INSTALL_DIR=" + filepath.Join(dataDir, "install"),
		"STRATA_CONTROL_INSTALL=1",
	} {
		if !strings.Contains(env, want) {
			t.Errorf("env missing %q: %v", want, m.Env)
		}
	}
	if m.CheckEndpoint != "/health" || m.HealthCheckTimeout != strataHealthTimeoutSec {
		t.Errorf("readiness = %q / %d", m.CheckEndpoint, m.HealthCheckTimeout)
	}
	// Strata sizes its own GPU use: the scheduler is told the whole budget is taken.
	if m.EstVramGB != 20 {
		t.Errorf("estVramGB = %v, want the 20 GB budget", m.EstVramGB)
	}
	// 19922402432 B = 18.55 GiB, plus the 1 GB engine overhead.
	if m.EstRamGB != 19.55 {
		t.Errorf("estRamGB = %v, want 19.55", m.EstRamGB)
	}
	sc := m.Strata
	if sc.Source != filepath.ToSlash(filepath.Join(dataDir, "install", "strata-demo.json")) {
		t.Errorf("source = %q", sc.Source)
	}
	// The reserve is the floor only: the spawn raises it against the live free
	// VRAM, never against the card total (which would count the desktop twice).
	if sc.ReserveMiB != strataMinReserveMiB || sc.MaxContext != 0 || sc.HipOrdinal == nil || *sc.HipOrdinal != 0 {
		t.Errorf("strata block = %+v", sc)
	}
	// The recorded run config sets --prefill 4096, so QM's chunk replaces it.
	if sc.Prefill != strataPrefill {
		t.Errorf("prefill = %q, want %q", sc.Prefill, strataPrefill)
	}
	// No mtp-rt folder beside the source: no MTP.
	if sc.MTP != "" {
		t.Errorf("mtp = %q with no head on disk", sc.MTP)
	}
	// The recorded run config sets no --ram-keep-gib, so QM asks for its own.
	if sc.RamKeepGiB != strataRamKeepGiB {
		t.Errorf("ramKeepGiB = %v, want %v", sc.RamKeepGiB, strataRamKeepGiB)
	}
}

// A run config that sets --ram-keep-gib itself keeps its value, and an explicit
// 0 (Strata's "arena whenever it fits") is honoured, not replaced by QM's.
func TestGenerate_StrataRamKeepFromRunConfig(t *testing.T) {
	withCard(t, 24, true)
	for _, c := range []struct {
		args string
		want float64
	}{
		{`"--ram-keep-gib", "12"`, 12},
		{`"--ram-keep-gib=2.5"`, 2.5},
		{`"--ram-keep-gib", "0"`, 0},
	} {
		dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
		file := filepath.Join(dataDir, "install", "strata-demo.json")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		body := strings.Replace(string(raw), `"args": [`, `"args": [`+c.args+`, `, 1)
		if body == string(raw) {
			t.Fatal("fixture has no args list")
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := Generate(GenerateFile{Settings: strataSettings(t, launcher)}, "test")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
		if err != nil {
			t.Fatalf("%s: %v", c.args, err)
		}
		if got := cfg.Models["strata-demo"].Strata.RamKeepGiB; got != c.want {
			t.Errorf("%s: ramKeepGiB = %v, want %v", c.args, got, c.want)
		}
	}
}

// The MTP head is used only when the converter left a complete one beside the
// source, and --prefill is only set for an engine whose run config already
// takes it.
func TestGenerate_StrataMTPAndPrefill(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	head := filepath.Join(dataDir, "gguf-src", "mtp-rt")
	if err := os.MkdirAll(head, 0o755); err != nil {
		t.Fatal(err)
	}
	gen := func() config.StrataConfig {
		t.Helper()
		out, err := Generate(GenerateFile{Settings: strataSettings(t, launcher)}, "test")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Models["strata-demo"].Strata
	}
	// An empty folder is a partial conversion.
	if sc := gen(); sc.MTP != "" {
		t.Errorf("mtp = %q for a head with no %s", sc.MTP, strataMTPMarker)
	}
	if err := os.WriteFile(filepath.Join(head, strataMTPMarker), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if sc := gen(); sc.MTP != filepath.ToSlash(head) {
		t.Errorf("mtp = %q, want %q", sc.MTP, filepath.ToSlash(head))
	}

	// A run config with no --prefill gets none.
	file := filepath.Join(dataDir, "install", "strata-demo.json")
	var rc map[string]any
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &rc); err != nil {
		t.Fatal(err)
	}
	rc["args"] = []string{"--pack", "p"}
	raw, _ = json.Marshal(rc)
	if err := os.WriteFile(file, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if sc := gen(); sc.Prefill != "" {
		t.Errorf("prefill = %q for a run config without --prefill", sc.Prefill)
	}
}

func TestStrataEstRamGB(t *testing.T) {
	if got := strataEstRamGB(StrataModel{}); got != strataFallbackRamGB {
		t.Errorf("sizeless model = %v, want the %v GB fallback", got, strataFallbackRamGB)
	}
}

func TestGenerate_StrataOverrides(t *testing.T) {
	withCard(t, 24, true)
	_, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo", "strata-gone.json": "gone"})
	s := strataSettings(t, launcher)
	gf := GenerateFile{Settings: s, Overrides: []Override{
		{Match: "*/strata-gone.json", Skip: true},
		{Match: "*/strata-demo.json", Ctx: 16384, CustomArgs: "--engine mock", Unlisted: true},
	}}
	out, err := Generate(gf, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatalf("generated config does not load: %v\n%s", err, out)
	}
	if _, ok := cfg.Models["strata-gone"]; ok {
		t.Error("a skipped Strata model was emitted")
	}
	m := cfg.Models["strata-demo"]
	if !strings.Contains(m.Cmd, "--engine mock") {
		t.Errorf("custom args not appended: %q", m.Cmd)
	}
	if m.Strata.MaxContext != 16384 || !m.Unlisted {
		t.Errorf("override not applied: %+v unlisted=%v", m.Strata, m.Unlisted)
	}
}

// The launch env layers reach a Strata entry like any other: the Terminal's
// variables first, then the registry row's, then the model's (later wins).
func TestGenerate_StrataLaunchEnv(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	s := strataSettings(t, launcher)
	s.Backends[1].Env = "ROW_ONLY=1\nSHARED=row"
	gf := GenerateFile{Settings: s, Overrides: []Override{
		{Match: "*/strata-demo.json", Env: "SHARED=model\nMODEL_ONLY=2"},
	}}
	out, err := Generate(gf, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatalf("generated config does not load: %v\n%s", err, out)
	}
	env := cfg.Models["strata-demo"].Env
	for _, want := range []string{"STRATA_DATA_DIR=" + dataDir, "ROW_ONLY=1", "SHARED=model", "MODEL_ONLY=2"} {
		if !slices.Contains(env, want) {
			t.Errorf("env missing %q: %v", want, env)
		}
	}
	if slices.Contains(env, "SHARED=row") {
		t.Errorf("the model's value did not replace the row's: %v", env)
	}
}

func TestGenerate_StrataIDCollisions(t *testing.T) {
	withCard(t, 24, true)
	_, launcher := strataFixture(t, map[string]string{"strata-a.json": "twin", "strata-b.json": "twin", "strata-c.json": "demo"})
	s := strataSettings(t, launcher)
	// A gguf whose id is exactly strata-demo: it keeps the id, Strata is numbered.
	seededGguf(t, s.ModelsRoot, "strata-demo.gguf")
	out, err := Generate(GenerateFile{Settings: s}, "test")
	if err != nil {
		t.Fatal(err)
	}
	assertUniqueKeys(t, out)
	keys := modelKeys(out)
	for _, want := range []string{"strata-demo", "strata-demo-2", "strata-twin", "strata-twin-2"} {
		found := false
		for _, k := range keys {
			found = found || k == want
		}
		if !found {
			t.Errorf("missing model %q in %v", want, keys)
		}
	}
	// The gguf block is the llama one, the numbered one is Strata's.
	cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Models["strata-demo"].Strata.Empty() {
		t.Error("the gguf lost its id to a Strata model")
	}
	if cfg.Models["strata-demo-2"].Strata.Empty() {
		t.Error("the Strata model was not numbered after the gguf")
	}
}

func TestGenerate_GgufPinnedToStrataIsSkipped(t *testing.T) {
	withCard(t, 24, true)
	_, launcher := strataFixture(t, nil)
	s := strataSettings(t, launcher)
	seededGguf(t, s.ModelsRoot, "tiny-Q4_K_M.gguf")
	out, err := Generate(GenerateFile{Settings: s, Overrides: []Override{{Match: "*/tiny-Q4_K_M.gguf", Backend: "strata"}}}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "# SKIPPED") || !strings.Contains(out, "Strata cannot run a gguf") {
		t.Errorf("want an in-band skip reason:\n%s", out)
	}
	for _, k := range modelKeys(out) {
		if strings.Contains(k, "tiny") {
			t.Errorf("gguf pinned to Strata was emitted as %q", k)
		}
	}
	// Unpinned, the same gguf serves from llama: a Strata row never captures auto-pick.
	out, err = Generate(GenerateFile{Settings: s}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Strata cannot run a gguf") {
		t.Errorf("an unpinned gguf must not be routed to Strata:\n%s", out)
	}
}

func TestGenerate_NoStrataRowEmitsNothing(t *testing.T) {
	withCard(t, 24, true)
	dataDir, _ := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	s := Settings{ModelsRoot: t.TempDir(), TargetVramGB: 20, StrataDataDir: dataDir,
		Backends: []BackendEntry{{ID: "llama", Kind: "llama", Path: "llama-server", Default: true}}}
	out, err := Generate(GenerateFile{Settings: s}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "strata") {
		t.Errorf("run configs were emitted with no Strata backend registered:\n%s", out)
	}
}

func TestStrataHashInput_TracksRunConfigs(t *testing.T) {
	dataDir, launcher := strataFixture(t, map[string]string{"strata-a.json": "a"})
	s := strataSettings(t, launcher)
	before := string(buildHashInput(nil, nil, nil, s))
	if string(buildHashInput(nil, nil, nil, s)) != before {
		t.Fatal("hash input is not stable")
	}
	raw, _ := os.ReadFile(filepath.Join(dataDir, "install", "strata-a.json"))
	if err := os.WriteFile(filepath.Join(dataDir, "install", "strata-b.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if string(buildHashInput(nil, nil, nil, s)) == before {
		t.Error("installing a Strata model did not change the regen hash input")
	}
	// v135 introduced the Strata emitter; later bumps (merges included) are fine.
	if n, err := strconv.Atoi(strings.TrimPrefix(genVersion, "v")); err != nil || n < 135 {
		t.Errorf("genVersion = %q, want v135 or later", genVersion)
	}
}

// The spawn guard must leave a Strata argv alone: it has no model file and no
// layer knob, and re-placing it would be a second scheduler by another name.
func TestLiveOffloadPlan_LeavesStrataArgvAlone(t *testing.T) {
	args := []string{"E:/Strata/terminal/current/bin/strata.cmd", "serve", "--host", "127.0.0.1", "--port", "5801", "--config", "C:/cache/strata/x.json"}
	out, est, err := LiveOffloadPlan(Settings{TargetVramGB: 20}, args, 3, true, nil)
	if err != nil || est != (PlacedEstimate{}) || strings.Join(out, " ") != strings.Join(args, " ") {
		t.Errorf("argv rewritten or refused: %v est=%+v err=%v", out, est, err)
	}
}

// A Strata model joins the slot cache the way a llama model does: the cache on
// fleet-wide and slotCache: true on the model. Either missing emits nothing.
func TestGenerate_StrataSlotCache(t *testing.T) {
	withCard(t, 24, true)
	_, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	on := true
	path := func(enable bool, ov []Override) string {
		t.Helper()
		s := strataSettings(t, launcher)
		s.SlotCache = SlotCacheSettings{Enable: enable, Path: "D:/qm/slotkv"}
		out, err := Generate(GenerateFile{Settings: s, Overrides: ov}, "test")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
		if err != nil {
			t.Fatalf("generated config does not load: %v\n%s", err, out)
		}
		return cfg.Models["strata-demo"].Strata.SlotSavePath
	}
	enrolled := []Override{{Match: "*/strata-demo.json", SlotCache: &on}}
	if got := path(true, enrolled); got != "D:/qm/slotkv" {
		t.Errorf("enrolled: slotSavePath = %q", got)
	}
	if got := path(false, enrolled); got != "" {
		t.Errorf("cache off fleet-wide, still %q", got)
	}
	if got := path(true, nil); got != "" {
		t.Errorf("model not enrolled, still %q", got)
	}
}

// The batch slot count comes from "parallel" (number or string) or, failing
// that, --batch / --slots in the args. One slot or a bad value is 0.
func TestStrataParallel(t *testing.T) {
	cases := []struct {
		name string
		rc   strataRunConfig
		want int
	}{
		{"none", strataRunConfig{}, 0},
		{"number", strataRunConfig{Parallel: float64(2)}, 2},
		{"string", strataRunConfig{Parallel: " 3 "}, 3},
		{"one", strataRunConfig{Parallel: float64(1)}, 0},
		{"malformed", strataRunConfig{Parallel: "two"}, 0},
		{"wrong type", strataRunConfig{Parallel: true}, 0},
		{"--batch", strataRunConfig{Args: []string{"--batch", "3"}}, 3},
		{"--slots=", strataRunConfig{Args: []string{"--slots=4"}}, 4},
		{"bad arg", strataRunConfig{Args: []string{"--batch", "x"}}, 0},
		{"key wins", strataRunConfig{Parallel: float64(2), Args: []string{"--batch", "4"}}, 2},
	}
	for _, c := range cases {
		if got := strataParallel(c.rc); got != c.want {
			t.Errorf("%s: strataParallel = %d, want %d", c.name, got, c.want)
		}
	}
}

// A batched run config emits strata.parallel and no slotSavePath, even when
// enrolled in the slot cache: the engine 501s every save with batch slots,
// and a slot-cache gate would serialize its concurrent requests.
func TestGenerate_StrataParallelSkipsSlotCache(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	file := filepath.Join(dataDir, "install", "strata-demo.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(raw), "{", `{"parallel": 2,`, 1)
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	on := true
	s := strataSettings(t, launcher)
	s.SlotCache = SlotCacheSettings{Enable: true, Path: "D:/qm/slotkv"}
	out, err := Generate(GenerateFile{Settings: s, Overrides: []Override{{Match: "*/strata-demo.json", SlotCache: &on}}}, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatalf("generated config does not load: %v\n%s", err, out)
	}
	sc := cfg.Models["strata-demo"].Strata
	if sc.Parallel != 2 || sc.SlotSavePath != "" || sc.SavesSlots() {
		t.Errorf("parallel = %d, slotSavePath = %q, SavesSlots = %v", sc.Parallel, sc.SlotSavePath, sc.SavesSlots())
	}
}
