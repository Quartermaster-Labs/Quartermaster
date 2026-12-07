package server

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
	"github.com/quartermaster-labs/quartermaster/internal/config"
)

func redirectStrataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := strataConfigDir
	strataConfigDir = func() string { return dir }
	t.Cleanup(func() { strataConfigDir = old })
	return dir
}

// recordedStrataRunConfig is the run config Strata's own setup wrote for the
// Qwen4 model, with its scheduler fields live.
func recordedStrataRunConfig(t *testing.T) string {
	t.Helper()
	p := filepath.Join("..", "autogen", "testdata", "strata-run-config.json")
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func decodeDerived(t *testing.T, raw []byte) map[string]json.RawMessage {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("derived config is not JSON: %v\n%s", err, raw)
	}
	return doc
}

func engineArgs(t *testing.T, doc map[string]json.RawMessage) []string {
	t.Helper()
	var args []string
	if err := json.Unmarshal(doc["args"], &args); err != nil {
		t.Fatal(err)
	}
	return args
}

func flagValue(args []string, flag string) (string, bool) {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func TestDeriveStrataConfig_ForcesSchedulerOffAndKeepsTheRest(t *testing.T) {
	raw, err := os.ReadFile(recordedStrataRunConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	before := decodeDerived(t, raw)

	hip := 1
	out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x", ReserveMiB: 4096, MaxContext: 32768, HipOrdinal: &hip})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(out), "\n") {
		t.Error("no trailing newline")
	}
	doc := decodeDerived(t, out)

	for key, want := range map[string]string{"lazy_load": "false", "idle_unload_s": "0", "min_free_vram_mib": "0", "hip_ordinal": "1"} {
		if string(doc[key]) != want {
			t.Errorf("%s = %s, want %s", key, doc[key], want)
		}
	}
	if _, ok := doc["before_load"]; ok {
		t.Error("before_load survived: it is Strata's own scheduling hook")
	}
	args := engineArgs(t, doc)
	if v, _ := flagValue(args, "--vram-reserve-mib"); v != "4096" {
		t.Errorf("--vram-reserve-mib = %q in %v", v, args)
	}
	if v, _ := flagValue(args, "--max-context"); v != "32768" {
		t.Errorf("--max-context = %q in %v", v, args)
	}
	// Everything QM does not own is carried across exactly as Strata wrote it.
	// (env is not in the list: QM adds STRATA_ROUTE_TAIL_SKIP to it, see
	// TestDeriveStrataConfig_ForcesOutputFidelity.)
	for _, key := range []string{"exe", "cwd", "tokenizer", "model_name", "arch", "custom_bytes", "base_family"} {
		if before[key] == nil {
			continue
		}
		var a, b any
		_ = json.Unmarshal(before[key], &a)
		_ = json.Unmarshal(doc[key], &b)
		aj, _ := json.Marshal(a)
		bj, _ := json.Marshal(b)
		if string(aj) != string(bj) {
			t.Errorf("%s changed: %s -> %s", key, aj, bj)
		}
	}
	// The source bytes are never the thing edited.
	if string(raw) == string(out) {
		t.Error("derived config identical to the source")
	}
}

func TestDeriveStrataConfig_NoOptionsLeavesEngineArgs(t *testing.T) {
	raw := []byte(`{"model_name":"m","args":["--a","1","--vram-reserve-mib=100"],"lazy_load":true,"future_key":{"x":[1,2]}}`)
	out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x"})
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeDerived(t, out)
	if got := strings.Join(engineArgs(t, doc), " "); got != "--a 1 --vram-reserve-mib=100" {
		t.Errorf("args touched: %s", got)
	}
	if string(doc["lazy_load"]) != "false" {
		t.Error("lazy_load not forced off")
	}
	var fk bytes.Buffer
	if err := json.Compact(&fk, doc["future_key"]); err != nil || fk.String() != `{"x":[1,2]}` {
		t.Errorf("unknown key not preserved: %s", doc["future_key"])
	}
	if _, ok := doc["hip_ordinal"]; ok {
		t.Error("hip_ordinal invented without a setting")
	}
}

func TestDeriveStrataConfig_ForcesOutputFidelity(t *testing.T) {
	cases := map[string]string{
		"no env":         `{"args":[],"answer_room":true}`,
		"null env":       `{"args":[],"env":null}`,
		"tail skip on":   `{"args":[],"env":{"STRATA_ROUTE_TAIL_SKIP":"7","STRATA_HC_Q8":"1"}}`,
		"other env kept": `{"args":[],"env":{"STRATA_HC_Q8":"1"}}`,
	}
	for name, raw := range cases {
		out, err := deriveStrataConfig([]byte(raw), config.StrataConfig{Source: "x"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		doc := decodeDerived(t, out)
		if string(doc["answer_room"]) != "false" {
			t.Errorf("%s: answer_room = %s, want false", name, doc["answer_room"])
		}
		var env map[string]string
		if err := json.Unmarshal(doc["env"], &env); err != nil {
			t.Fatalf("%s: env %s: %v", name, doc["env"], err)
		}
		if env["STRATA_ROUTE_TAIL_SKIP"] != "0" {
			t.Errorf("%s: STRATA_ROUTE_TAIL_SKIP = %q, want 0", name, env["STRATA_ROUTE_TAIL_SKIP"])
		}
		if strings.Contains(raw, "STRATA_HC_Q8") && env["STRATA_HC_Q8"] != "1" {
			t.Errorf("%s: another env key was dropped: %v", name, env)
		}
	}
	if _, err := deriveStrataConfig([]byte(`{"env":["x"]}`), config.StrataConfig{Source: "x"}); err == nil {
		t.Error("a non-object env accepted")
	}
}

func TestSetEngineFlag(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{[]string{"--a", "1"}, "--a 1 --f 9"},
		{[]string{"--f", "5", "--a", "1"}, "--f 9 --a 1"},
		{[]string{"--f=5", "--a", "1"}, "--f=9 --a 1"},
		{[]string{"--a", "1", "--f"}, "--a 1 --f 9"},
		{nil, "--f 9"},
	}
	for _, c := range cases {
		in := append([]string(nil), c.in...)
		if got := strings.Join(setEngineFlag(c.in, "--f", "9"), " "); got != c.want {
			t.Errorf("setEngineFlag(%v) = %q, want %q", in, got, c.want)
		}
		if strings.Join(c.in, " ") != strings.Join(in, " ") {
			t.Errorf("input mutated: %v -> %v", in, c.in)
		}
	}
}

func TestDeriveStrataConfig_RejectsNonRunConfig(t *testing.T) {
	if _, err := deriveStrataConfig([]byte("not json"), config.StrataConfig{Source: "x"}); err == nil {
		t.Error("garbage accepted")
	}
	if _, err := deriveStrataConfig([]byte(`{"args":"not-a-list"}`), config.StrataConfig{Source: "x", ReserveMiB: 1}); err == nil {
		t.Error("a non-list args accepted")
	}
}

func TestStrataSpawnArgs(t *testing.T) {
	dir := redirectStrataDir(t)
	src := recordedStrataRunConfig(t)
	s := audioCppTestServer(map[string]config.ModelConfig{
		"strata-qwen4": {Strata: config.StrataConfig{Source: src, ReserveMiB: 4096}},
		"strata-mine":  {Strata: config.StrataConfig{Source: src, ReserveMiB: 4096}},
		"llm-model":    {},
		"broken":       {Strata: config.StrataConfig{Source: filepath.Join(dir, "missing.json")}},
	})

	in := []string{"strata.cmd", "serve", "--host", "127.0.0.1", "--port", "5801"}
	args, err := s.strataSpawnArgs("strata-qwen4", in)
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != len(in)+2 || args[len(in)] != "--config" {
		t.Fatalf("args = %v, want --config appended", args)
	}
	if len(in) != 6 {
		t.Error("input slice grew in place")
	}
	written, err := os.ReadFile(args[len(in)+1])
	if err != nil {
		t.Fatalf("--config points at no file: %v", err)
	}
	if v, _ := flagValue(engineArgs(t, decodeDerived(t, written)), "--vram-reserve-mib"); v != "4096" {
		t.Errorf("written config has reserve %q", v)
	}
	// The source file is never touched.
	if _, err := os.Stat(filepath.Join(dir, "strata-qwen4.json")); err == nil {
		t.Error("wrote beside the source name")
	}

	// Respawn is stable: the same model lands on the same path.
	again, err := s.strataSpawnArgs("strata-qwen4", in)
	if err != nil || again[len(in)+1] != args[len(in)+1] {
		t.Errorf("respawn path changed: %v %v", again, err)
	}

	// A model with no strata block, and an unknown id, pass through untouched.
	other := []string{"llama-server", "--model", "x.gguf"}
	if out, err := s.strataSpawnArgs("llm-model", other); err != nil || strings.Join(out, " ") != strings.Join(other, " ") {
		t.Errorf("non-strata model rewritten: %v %v", out, err)
	}
	if out, err := s.strataSpawnArgs("nope", other); err != nil || len(out) != len(other) {
		t.Errorf("unknown model rewritten: %v %v", out, err)
	}

	// A hand-written --config or --profile stands as written.
	for _, extra := range [][]string{{"--config", "/mine.json"}, {"--config=/mine.json"}, {"--profile", "p"}, {"--profile=p"}} {
		mine := append(append([]string{}, in...), extra...)
		out, err := s.strataSpawnArgs("strata-mine", mine)
		if err != nil || strings.Join(out, " ") != strings.Join(mine, " ") {
			t.Errorf("%v: user config overridden: %v %v", extra, out, err)
		}
	}

	// An unreadable source refuses the spawn: bare `strata serve` is a usage error.
	if _, err := s.strataSpawnArgs("broken", in); err == nil || !strings.Contains(err.Error(), "strata:") {
		t.Errorf("missing source did not refuse the spawn: %v", err)
	}
}

func TestStrataConfigName(t *testing.T) {
	a, b := strataConfigName("strata-a/b"), strataConfigName("strata-a_b")
	if a == b {
		t.Errorf("distinct ids share a file: %s", a)
	}
	if strings.ContainsAny(a, `/\:`) || !strings.HasSuffix(a, ".json") {
		t.Errorf("unsafe name %q", a)
	}
	if n := strataConfigName(strings.Repeat("x", 300)); len(n) > 100 {
		t.Errorf("name length %d, want bounded", len(n))
	}
}

// The materializer composition: audio.cpp's and Strata's writers share one hook,
// and a model with neither block is untouched.
func TestMaterializeSpawnArgs_Compose(t *testing.T) {
	redirectStrataDir(t)
	redirectAudioCppDir(t)
	src := recordedStrataRunConfig(t)
	s := audioCppTestServer(map[string]config.ModelConfig{
		"strata-m": {Strata: config.StrataConfig{Source: src, ReserveMiB: 2048}},
		"plain":    {},
	})
	out, err := s.materializeSpawnArgs("strata-m", []string{"strata.cmd", "serve"})
	if err != nil || len(out) != 4 || out[2] != "--config" {
		t.Errorf("strata not materialized: %v %v", out, err)
	}
	in := []string{"llama-server"}
	if out, err := s.materializeSpawnArgs("plain", in); err != nil || len(out) != 1 {
		t.Errorf("plain model rewritten: %v %v", out, err)
	}
}

func TestStrataRowNeverTakesTheStar(t *testing.T) {
	list := []autogen.BackendEntry{
		{ID: "llama", Kind: "llama", Default: true},
		{ID: "strata", Kind: "strata"},
	}
	out := setClassDefault(append([]autogen.BackendEntry(nil), list...), "strata")
	if !out[0].Default || out[1].Default {
		t.Errorf("a Strata row captured the star: %+v", out)
	}
	if isDef, _, implicit := classDefaultForKind(list, "strata", 1); !isDef || implicit {
		// Strata is always launched by an explicit pin, never by a class pick.
		t.Errorf("classDefaultForKind(strata) = %v implicit=%v, want in use and explicit", isDef, implicit)
	}
	// With llama unstarred and Strata listed first, llama still owns the class.
	rev := []autogen.BackendEntry{{ID: "strata", Kind: "strata"}, {ID: "llama", Kind: "llama"}}
	if isDef, _, _ := classDefaultFor(rev, "llm", 0); isDef {
		t.Error("a Strata row first in the list was reported as the class default")
	}
	if isDef, _, _ := classDefaultFor(rev, "llm", 1); !isDef {
		t.Error("llama not reported as the class default behind a Strata row")
	}
}

func pinAvailRAM(t *testing.T, gb float64, ok bool) {
	t.Helper()
	old, oldSettle := availRAMGB, strataRAMSettle
	availRAMGB = func() (float64, bool) { return gb, ok }
	strataRAMSettle = 0 // a pinned figure never rises: refuse at once
	t.Cleanup(func() { availRAMGB, strataRAMSettle = old, oldSettle })
}

// Stopping a Strata engine returns before its expert arena is released, so a
// swap to another Strata model (its own variant) read 5.5 GB free that was
// 16.8 GB seconds later. The check re-reads a short figure instead of failing
// the load on it, and still refuses when the RAM never comes back.
func TestStrataRAMCheck_WaitsForEvictedArena(t *testing.T) {
	oldAvail, oldSettle, oldPoll := availRAMGB, strataRAMSettle, strataRAMPoll
	t.Cleanup(func() { availRAMGB, strataRAMSettle, strataRAMPoll = oldAvail, oldSettle, oldPoll })
	strataRAMSettle, strataRAMPoll = 2*time.Second, time.Millisecond

	readings := []float64{5.5, 6.1, 6.7, 7.4, 16.8} // the log of the failed swap, then settled
	n := 0
	availRAMGB = func() (float64, bool) {
		v := readings[min(n, len(readings)-1)]
		n++
		return v, true
	}
	if err := strataRAMCheck(20.5, 8); err != nil {
		t.Fatalf("refused while the evicted arena was still coming back: %v", err)
	}
	if n != len(readings) {
		t.Errorf("read free RAM %d times, want %d (stop as soon as it fits)", n, len(readings))
	}

	strataRAMSettle = 20 * time.Millisecond
	availRAMGB = func() (float64, bool) { return 5.5, true }
	if err := strataRAMCheck(20.5, 8); err == nil || !strings.Contains(err.Error(), "only 5.5 GB") {
		t.Errorf("RAM that never came back: err = %v, want a refusal quoting the last reading", err)
	}
}

// A Strata load copies its experts into RAM and cannot shed pages, so a spawn
// that would leave less than the margin free is refused before anything starts.
func TestStrataSpawnArgs_RefusesWhenRAMShort(t *testing.T) {
	redirectStrataDir(t)
	src := recordedStrataRunConfig(t)
	s := audioCppTestServer(map[string]config.ModelConfig{
		"strata-qwen4": {EstRamGB: 20.5, Strata: config.StrataConfig{Source: src}},
	})
	in := []string{"strata.cmd", "serve"}

	pinAvailRAM(t, 19.0, true) // the measured idle figure on the 31 GB box
	_, err := s.strataSpawnArgs("strata-qwen4", in)
	if err == nil || !strings.Contains(err.Error(), "not enough free RAM") {
		t.Fatalf("spawn with 19 GB free for a 20.5 GB model: err = %v, want a RAM refusal", err)
	}
	// A hand-written --config does not bypass the check: the engine is the same.
	if _, err := s.strataSpawnArgs("strata-qwen4", append(in, "--config", "/mine.json")); err == nil {
		t.Error("user --config bypassed the RAM check")
	}

	pinAvailRAM(t, 24.6, true) // 20.5 + 4 margin
	if _, err := s.strataSpawnArgs("strata-qwen4", in); err != nil {
		t.Errorf("spawn with enough RAM refused: %v", err)
	}

	pinAvailRAM(t, 0, false) // no reading: never block on a missing sensor
	if _, err := s.strataSpawnArgs("strata-qwen4", in); err != nil {
		t.Errorf("spawn with no RAM reading refused: %v", err)
	}
}

// With --ram-keep-gib the engine fits its expert copy to the free RAM, so the
// guard asks only for the engine's own base plus the margin.
func TestStrataSpawnArgs_RamKeepLowersTheFloor(t *testing.T) {
	redirectStrataDir(t)
	src := recordedStrataRunConfig(t)
	s := audioCppTestServer(map[string]config.ModelConfig{
		"strata-qwen4": {EstRamGB: 20.5, Strata: config.StrataConfig{Source: src, RamKeepGiB: 8}},
	})
	in := []string{"strata.cmd", "serve"}

	pinAvailRAM(t, 16.3, true) // the measured figure that the full-arena check refused
	out, err := s.strataSpawnArgs("strata-qwen4", in)
	if err != nil {
		t.Fatalf("spawn with 16.3 GB free and ramKeepGiB set refused: %v", err)
	}
	path, ok := flagValue(out, "--config")
	if !ok {
		t.Fatalf("no --config in %v", out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := flagValue(engineArgs(t, decodeDerived(t, raw)), "--ram-keep-gib"); v != "8" {
		t.Errorf("--ram-keep-gib = %q in the derived config", v)
	}

	pinAvailRAM(t, 9.0, true) // under 5.3 base + 4 margin
	if _, err := s.strataSpawnArgs("strata-qwen4", in); err == nil || !strings.Contains(err.Error(), "not enough free RAM") {
		t.Errorf("spawn with 9 GB free: err = %v, want a RAM refusal", err)
	}
}

// With an MTP head QM turns drafting on and sets its speculation defaults over
// setup's no-head baseline (--spec 2); prefill replaces setup's chunk.
func TestDeriveStrataConfig_MTPAndPrefill(t *testing.T) {
	raw, err := os.ReadFile(recordedStrataRunConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x", Prefill: "auto:32768", MTP: "D:/m/mtp-rt"})
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeDerived(t, out)
	if string(doc["drafting"]) != `"mtp"` {
		t.Errorf("drafting = %s, want mtp", doc["drafting"])
	}
	args := engineArgs(t, doc)
	for flag, want := range map[string]string{"--prefill": "auto:32768", "--mtp": "D:/m/mtp-rt", "--spec": "3", "--spec-min-p": "0.5"} {
		if v, _ := flagValue(args, flag); v != want {
			t.Errorf("%s = %q, want %q in %v", flag, v, want, args)
		}
	}
	if n := strings.Count(strings.Join(args, " "), "--spec "); n != 1 {
		t.Errorf("--spec appears %d times: %v", n, args)
	}
	var env map[string]string
	if err := json.Unmarshal(doc["env"], &env); err != nil {
		t.Fatal(err)
	}
	if env["STRATA_ARENA_RAM_WAIT_S"] != "0" {
		t.Errorf("STRATA_ARENA_RAM_WAIT_S = %q, want 0", env["STRATA_ARENA_RAM_WAIT_S"])
	}

	// No head: drafting and the spec flags stay as setup wrote them.
	out, err = deriveStrataConfig(raw, config.StrataConfig{Source: "x"})
	if err != nil {
		t.Fatal(err)
	}
	doc = decodeDerived(t, out)
	before := decodeDerived(t, raw)
	if string(doc["drafting"]) != string(before["drafting"]) {
		t.Errorf("drafting changed without a head: %s -> %s", before["drafting"], doc["drafting"])
	}
	if v, _ := flagValue(engineArgs(t, doc), "--spec"); v != "2" {
		t.Errorf("--spec = %q without a head, want setup's 2", v)
	}
}

func TestStrataLiveReserveMiB(t *testing.T) {
	cases := []struct {
		name   string
		floor  int
		free   float64
		ok     bool
		budget float64
		want   int
	}{
		// The measured box: 21 GB budget, ~21.5 GB free with the desktop up.
		{"budget near free", 1152, 21.5, true, 21, 1152},
		// A budget pinned under the free VRAM leaves the difference free.
		{"pinned budget", 1152, 21.5, true, 16, 5632},
		{"no reading", 1152, 0, false, 16, 1152},
		{"no budget", 1152, 21.5, true, 0, 1152},
		{"no floor leaves the run config alone", 0, 21.5, true, 16, 0},
	}
	for _, c := range cases {
		if got := strataLiveReserveMiB(c.floor, c.free, c.ok, c.budget); got != c.want {
			t.Errorf("%s: reserve = %d, want %d", c.name, got, c.want)
		}
	}
}

// A paired projector gives the derived copy setup's CPU reader section: the
// reader named beside the engine, the projector, the --native gguf, no GPU.
// A run config with its own section, or with no --native, is left alone.
func TestDeriveStrataConfig_Vision(t *testing.T) {
	prev := strataNumCPU
	strataNumCPU = func() int { return 64 }
	t.Cleanup(func() { strataNumCPU = prev })

	vision := func(t *testing.T, raw string, mmproj string) map[string]any {
		t.Helper()
		out, err := deriveStrataConfig([]byte(raw), config.StrataConfig{Source: "x", Mmproj: mmproj})
		if err != nil {
			t.Fatal(err)
		}
		doc := decodeDerived(t, out)
		v, ok := doc["vision"]
		if !ok {
			return nil
		}
		var m map[string]any
		if err := json.Unmarshal(v, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	const native = `"args":["--native","D:/m/trunk40.gguf","--kv","int8"]`

	v := vision(t, `{"model_name":"m","exe":"component:strata-q4-lite",`+native+`}`, "D:/m/mmproj-F16.gguf")
	if v == nil {
		t.Fatal("no vision section written")
	}
	if v["exe"] != "component:strata-q4-lite/strata-vision" || v["model"] != "D:/m/trunk40.gguf" ||
		v["gpu"] != false || v["max_tokens"] != float64(300) || v["threads"] != float64(16) ||
		v["mmproj"] != filepath.FromSlash("D:/m/mmproj-F16.gguf") {
		t.Errorf("vision = %v", v)
	}

	// A program suffix on the engine reference is replaced, not extended.
	v = vision(t, `{"model_name":"m","exe":"component:strata-q4-lite/strata-q4-lite",`+native+`}`, "p.gguf")
	if v == nil || v["exe"] != "component:strata-q4-lite/strata-vision" {
		t.Errorf("component program reader = %v", v)
	}

	// A plain engine path: the reader beside it.
	exe := filepath.Join("E:", "eng", "strata.exe")
	rawExe, _ := json.Marshal(exe)
	v = vision(t, `{"model_name":"m","exe":`+string(rawExe)+`,`+native+`}`, "p.gguf")
	if v == nil || v["exe"] != filepath.Join(filepath.Dir(exe), "strata-vision.exe") {
		t.Errorf("path reader = %v", v)
	}

	if v := vision(t, `{"model_name":"m","exe":"component:c",`+native+`,"vision":{"exe":"mine"}}`, "p.gguf"); v["exe"] != "mine" {
		t.Errorf("run config's own section replaced: %v", v)
	}
	if v := vision(t, `{"model_name":"m","exe":"component:c","args":["--kv","int8"]}`, "p.gguf"); v != nil {
		t.Errorf("section written with no --native: %v", v)
	}
	if v := vision(t, `{"model_name":"m","exe":"component:c",`+native+`}`, ""); v != nil {
		t.Errorf("section written with no projector: %v", v)
	}
}

// mmproj: gpu gives setup's GPU reader for the run config's backend, at the
// GPU image limit, with the CPU reader as fallback beside a plain engine path.
// A backend with no GPU reader keeps the CPU one.
func TestDeriveStrataConfig_VisionGPU(t *testing.T) {
	vision := func(t *testing.T, raw string) map[string]any {
		t.Helper()
		out, err := deriveStrataConfig([]byte(raw), config.StrataConfig{Source: "x", Mmproj: "p.gguf", MmprojGpu: true})
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(decodeDerived(t, out)["vision"], &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	const native = `"args":["--native","D:/m/trunk40.gguf"]`

	v := vision(t, `{"model_name":"m","backend":"hip","exe":"component:strata-q4-lite",`+native+`}`)
	if v["exe"] != "component:strata-q4-lite/strata-vision-hip" || v["gpu"] != true || v["max_tokens"] != float64(1024) {
		t.Errorf("hip component = %v", v)
	}
	if _, ok := v["cpu_exe"]; ok {
		t.Errorf("cpu_exe beside a component engine: %v", v)
	}

	exe := filepath.Join("E:", "eng", "strata.exe")
	rawExe, _ := json.Marshal(exe)
	v = vision(t, `{"model_name":"m","backend":"HIP","exe":`+string(rawExe)+`,`+native+`}`)
	if v["exe"] != filepath.Join(filepath.Dir(exe), "strata-vision-hip.exe") ||
		v["cpu_exe"] != filepath.Join(filepath.Dir(exe), "strata-vision.exe") {
		t.Errorf("hip path = %v", v)
	}

	// CUDA's GPU reader is the CPU program run with gpu: true, so no fallback.
	v = vision(t, `{"model_name":"m","backend":"cuda","exe":`+string(rawExe)+`,`+native+`}`)
	if v["exe"] != filepath.Join(filepath.Dir(exe), "strata-vision.exe") || v["gpu"] != true {
		t.Errorf("cuda = %v", v)
	}
	if _, ok := v["cpu_exe"]; ok {
		t.Errorf("cuda cpu_exe = %v", v)
	}

	v = vision(t, `{"model_name":"m","backend":"vulkan","exe":"component:c",`+native+`}`)
	if v["exe"] != "component:c/strata-vision" || v["gpu"] != false || v["max_tokens"] != float64(300) {
		t.Errorf("no GPU reader for the backend = %v", v)
	}
}

// An enrolled model's derived copy points slot_save_path at QM's slot cache
// folder, replacing the run config's own; an unenrolled one keeps whatever the
// run config says.
func TestDeriveStrataConfig_SlotSavePath(t *testing.T) {
	raw := []byte(`{"model_name":"m","exe":"component:c","slot_save_path":"sessions"}`)
	out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x", SlotSavePath: "D:/qm/slotkv"})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := json.Unmarshal(decodeDerived(t, out)["slot_save_path"], &got); err != nil || got != filepath.FromSlash("D:/qm/slotkv") {
		t.Errorf("slot_save_path = %q (%v)", got, err)
	}
	out, err = deriveStrataConfig(raw, config.StrataConfig{Source: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(decodeDerived(t, out)["slot_save_path"], &got); err != nil || got != "sessions" {
		t.Errorf("run config's own slot_save_path replaced: %q (%v)", got, err)
	}
}

// A batched model never gets QM's slot_save_path: the engine refuses every
// save there, so the run config's own value is left alone.
func TestDeriveStrataConfig_ParallelKeepsSlotSavePath(t *testing.T) {
	raw := []byte(`{"model_name":"m","exe":"component:c","slot_save_path":"sessions"}`)
	out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x", SlotSavePath: "D:/qm/slotkv", Parallel: 2})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := json.Unmarshal(decodeDerived(t, out)["slot_save_path"], &got); err != nil || got != "sessions" {
		t.Errorf("slot_save_path = %q (%v), want the run config's own", got, err)
	}
}

// The block's slot count is the one source: it goes in as "parallel" and the
// args' own --batch / --slots come out, so an override asking for fewer (or for
// one at a time) is not outvoted by the run config's args.
func TestDeriveStrataConfig_Parallel(t *testing.T) {
	raw := []byte(`{"model_name":"m","exe":"component:c","parallel":10,"args":["--kv","int8","--batch","10","--slots=8","--batch-mtp"]}`)
	for _, c := range []struct {
		par     int
		wantKey string
	}{{0, ""}, {4, "4"}} {
		out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x", Parallel: c.par})
		if err != nil {
			t.Fatal(err)
		}
		doc := decodeDerived(t, out)
		if got := string(doc["parallel"]); got != c.wantKey {
			t.Errorf("parallel %d: key = %q, want %q", c.par, got, c.wantKey)
		}
		args := engineArgs(t, doc)
		for _, f := range []string{"--batch", "--slots"} {
			if _, ok := flagValue(args, f); ok {
				t.Errorf("parallel %d: %s left in %v", c.par, f, args)
			}
		}
		if v, _ := flagValue(args, "--kv"); v != "int8" || !slices.Contains(args, "--batch-mtp") {
			t.Errorf("parallel %d: other args lost: %v", c.par, args)
		}
	}
}

func TestDropEngineFlag(t *testing.T) {
	got := dropEngineFlag([]string{"--batch", "2", "--kv", "int8", "--batch=3", "--batch-mtp", "--batch"}, "--batch")
	if strings.Join(got, " ") != "--kv int8 --batch-mtp" {
		t.Errorf("got %v", got)
	}
}

// ram and disk both pin --ple-io (disk as direct, which also keeps the
// engine's own residency policy from choosing RAM); blank leaves setup's value.
func TestDeriveStrataConfig_PleIo(t *testing.T) {
	raw, err := os.ReadFile(recordedStrataRunConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := flagValue(engineArgs(t, decodeDerived(t, raw)), "--ple-io")
	for pio, want := range map[string]string{"ram": "ram", "disk": "direct", "": before} {
		out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x", PleIo: pio})
		if err != nil {
			t.Fatal(err)
		}
		args := engineArgs(t, decodeDerived(t, out))
		if v, _ := flagValue(args, "--ple-io"); v != want {
			t.Errorf("PleIo %q: --ple-io = %q, want %q in %v", pio, v, want, args)
		}
		if n := strings.Count(strings.Join(args, " "), "--ple-io "); want != "" && n != 1 {
			t.Errorf("PleIo %q: --ple-io appears %d times", pio, n)
		}
	}
}

// The KV streaming knob: a window sets --kv-resident (replacing the run
// config's), -1 strips it, 0 leaves the run config's own.
func TestDeriveStrataConfig_KvResident(t *testing.T) {
	raw := []byte(`{"model_name":"m","exe":"component:c","args":["--kv","int8","--kv-resident","20480"]}`)
	for _, c := range []struct {
		n    int
		want string
		ok   bool
	}{{32768, "32768", true}, {-1, "", false}, {0, "20480", true}} {
		out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x", KvResident: c.n})
		if err != nil {
			t.Fatal(err)
		}
		args := engineArgs(t, decodeDerived(t, out))
		if v, ok := flagValue(args, "--kv-resident"); ok != c.ok || v != c.want {
			t.Errorf("kvResident %d: --kv-resident = %q (%v), want %q (%v): %v", c.n, v, ok, c.want, c.ok, args)
		}
		if v, _ := flagValue(args, "--kv"); v != "int8" {
			t.Errorf("kvResident %d: --kv lost: %v", c.n, args)
		}
	}
}

// The parked-conversation budget only ever rises above the engine's own 40%
// share. The 31 GB box (ramKeepGiB 8, a 20.6 GB model, ~25 GB free before
// the load) gets 4 GiB, where the engine picked ~2.3-3.2 and refused the auto
// classifier's snapshot beside the agent's.
func TestStrataConvCacheMiB(t *testing.T) {
	for _, c := range []struct {
		name        string
		avail, est  float64
		keep        float64
		ok, windows bool
		want        int
	}{
		{"31 GB box, ram-keep 8", 25.7, 20.64, 8, true, true, 4096},
		{"short reading: the engine still leaves 8 GiB", 16.3, 20.5, 8, true, true, 4096},
		{"no ram-keep, arena leaves 5 GiB: engine's 40% wins", 25.7, 20.64, 0, true, true, 0},
		{"plenty free: engine at its 8 GiB cap", 120, 20.64, 8, true, true, 0},
		{"middle: 14 GiB after load", 34.64, 20.64, 8, true, true, 8192},
		{"ram-keep 4 off Windows: too little to beat 40%", 22, 20.64, 4, true, false, 0},
		{"no reading", 0, 20.64, 8, false, true, 0},
	} {
		if got := strataConvCacheMiB(c.avail, c.ok, c.est, c.keep, c.windows); got != c.want {
			t.Errorf("%s: got %d MiB, want %d", c.name, got, c.want)
		}
	}
}

// The budget lands in the engine args, unless the run config already names
// one (the user's, or Strata's big-RAM rule from setup).
func TestDeriveStrataConfig_ConversationCache(t *testing.T) {
	for _, c := range []struct {
		args, want string
		mib        int
	}{
		{`["--kv","int8"]`, "4096", 4096},
		{`["--kv","int8","--conversation-cache-mib","12288"]`, "12288", 4096},
		{`["--kv","int8"]`, "", 0},
	} {
		raw := []byte(`{"model_name":"m","exe":"component:c","args":` + c.args + `}`)
		out, err := deriveStrataConfig(raw, config.StrataConfig{Source: "x", ConversationCacheMiB: c.mib})
		if err != nil {
			t.Fatal(err)
		}
		args := engineArgs(t, decodeDerived(t, out))
		if v, _ := flagValue(args, "--conversation-cache-mib"); v != c.want {
			t.Errorf("args %s, budget %d: --conversation-cache-mib = %q, want %q", c.args, c.mib, v, c.want)
		}
		if v, _ := flagValue(args, "--kv"); v != "int8" {
			t.Errorf("args %s: --kv lost: %v", c.args, args)
		}
	}
}
