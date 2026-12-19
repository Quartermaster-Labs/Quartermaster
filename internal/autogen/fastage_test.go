package autogen

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// stagingBuild lays out a llama build dir: the exe plus a ggml backend library
// that carries the staging marker or not, the way the rdna-boosts HIP build
// ships it (the server code and the marker are NOT in the exe).
func stagingBuild(t *testing.T, marker bool) string {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "llama-server.exe")
	if err := os.WriteFile(exe, []byte("MZ stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := []byte(strings.Repeat("x", 1024) + "GGML_CUDA_FA_STAGE_CHUNK_OTHER")
	if marker {
		lib = append(lib, []byte("..."+faStageMarker+"...")...)
	}
	if err := os.WriteFile(filepath.Join(dir, "ggml-hip.dll"), lib, 0o644); err != nil {
		t.Fatal(err)
	}
	return exe
}

func faRetain() float64 {
	if runtime.GOOS == "windows" {
		return faStageRetainWindows
	}
	return 1
}

func TestFaStageCost(t *testing.T) {
	// Glimmer 1.5's widest attention layer: 2 KV heads x 128.
	meta := Metadata{HeadCountKv: 1, HeadCountKvArr: []int64{1, 2, 1}, KeyLength: 128, ValueLength: 128}
	staging := stagingBuild(t, true)
	stock := stagingBuild(t, false)
	r := faRetain()
	mib := 1024.0 * 1024
	opCell := 2.0 * 128 * 2 // heads x dim x f16

	near := func(got, want float64) bool { return math.Abs(got-want) <= 1e-12+1e-9*math.Abs(want) }
	cases := []struct {
		name            string
		exe             string
		env             []string
		kvK, kvV        string
		inRam           bool
		slots           int
		slope, capBytes float64 // capBytes before retain; 0 = uncapped
	}{
		{"q8 both, default cap", staging, nil, "q8_0", "q8_0", false, 1, 2 * opCell, 2 * 512 * mib},
		{"slots multiply the slope, not the cap", staging, nil, "q8_0", "q8_0", false, 3, 3 * 2 * opCell, 2 * 512 * mib},
		{"f16 V is not staged", staging, nil, "q4_0", "f16", false, 1, opCell, 512 * mib},
		{"bf16 is staged", staging, nil, "bf16", "bf16", false, 1, 2 * opCell, 2 * 512 * mib},
		{"cap from env", staging, []string{"GGML_CUDA_FA_STAGE_MAX_MB=256"}, "q8_0", "q8_0", false, 1, 2 * opCell, 2 * 256 * mib},
		{"cap 0 = unbounded", staging, []string{"GGML_CUDA_FA_STAGE_MAX_MB=0"}, "q8_0", "q8_0", false, 1, 2 * opCell, 0},
		{"chunk ring bounds it", staging, []string{"GGML_CUDA_FA_STAGE_CHUNK=4096"}, "q8_0", "q8_0", false, 1, 2 * opCell, 4096 * 2 * opCell},
		{"chunk ring under an unbounded cap", staging, []string{"GGML_CUDA_FA_STAGE_MAX_MB=0", "GGML_CUDA_FA_STAGE_CHUNK=4096"}, "q8_0", "q8_0", false, 1, 2 * opCell, 4096 * 2 * opCell},
	}
	for _, c := range cases {
		slope, capGB := faStageCost(c.exe, c.env, meta, c.kvK, c.kvV, c.inRam, c.slots)
		if want := c.slope * r / gib; !near(slope, want) {
			t.Errorf("%s: slope=%g want %g", c.name, slope, want)
		}
		if want := c.capBytes * r / gib; !near(capGB, want) {
			t.Errorf("%s: cap=%g want %g", c.name, capGB, want)
		}
	}

	zero := []struct {
		name     string
		exe      string
		kvK, kvV string
		inRam    bool
	}{
		{"stock build", stock, "q8_0", "q8_0", false},
		{"no exe", "", "q8_0", "q8_0", false},
		{"f16 cache", staging, "f16", "f16", false},
		{"KV in RAM", staging, "q8_0", "q8_0", true},
	}
	for _, c := range zero {
		if s, cp := faStageCost(c.exe, nil, meta, c.kvK, c.kvV, c.inRam, 1); s != 0 || cp != 0 {
			t.Errorf("%s: got slope=%g cap=%g, want 0, 0", c.name, s, cp)
		}
	}
}

// The marker straddling a read-chunk edge must still be found.
func TestFileContains_AcrossChunks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ggml-hip.dll")
	buf := make([]byte, 4<<20-5)
	buf = append(buf, []byte(faStageMarker)...)
	if err := os.WriteFile(p, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	if !fileContains(p, []byte(faStageMarker)) {
		t.Fatal("marker across the 4 MiB edge not found")
	}
	if fileContains(p, []byte(faStageMarker+"!")) {
		t.Fatal("found a needle that is not there")
	}
}

func TestFaStageGB(t *testing.T) {
	if g := faStageGB(0.001, 0.5, 100); math.Abs(g-0.1) > 1e-12 {
		t.Errorf("below the cap: %g want 0.1", g)
	}
	if g := faStageGB(0.001, 0.5, 1000); g != 0.5 {
		t.Errorf("past the cap: %g want 0.5", g)
	}
	if g := faStageGB(0.001, 0, 1000); math.Abs(g-1) > 1e-12 {
		t.Errorf("uncapped: %g want 1", g)
	}
}

// The arena is a slope until its cap and a constant past it. sizeProfile must
// solve the window in whichever regime it lands in and fold the arena into
// kvReserve, and checkpoints must not see it.
func TestSizeProfile_FaStageRegimes(t *testing.T) {
	meta := Metadata{Architecture: "test", IsMoE: true, ExpertCount: 8, BlockCount: 32,
		HeadCountKv: 4, KeyLength: 128, ValueLength: 128, FileSizeGB: 4}
	s := Settings{MaxRamGB: 64, MoeCtxTarget: 1 << 20}
	const ptg, kcg = 0.00002, 0.1
	const modelMax = 1 << 20
	zero := 0
	base := profile{Name: "x", Target: 10, Overhead: 0.5, CtxCheckpoints: &zero}

	ctx0, _, kv0, _, err := sizeProfile(meta, s, base, ptg, kcg, modelMax, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := KvReserveGB(ctx0, ptg, kcg); math.Abs(kv0-want) > 1e-9 {
		t.Fatalf("no arena: kvReserve=%g want %g", kv0, want)
	}

	// Uncapped: a plain second slope.
	slope := base
	slope.StageSlopeGB = 0.00001
	ctx1, _, kv1, _, err := sizeProfile(meta, s, slope, ptg, kcg, modelMax, false)
	if err != nil {
		t.Fatal(err)
	}
	if ctx1 >= ctx0 {
		t.Errorf("arena slope did not shrink the window: %d vs %d", ctx1, ctx0)
	}
	if want := KvReserveGB(ctx1, ptg+slope.StageSlopeGB, kcg); math.Abs(kv1-want) > 1e-9 {
		t.Errorf("slope regime: kvReserve=%g want %g", kv1, want)
	}

	// A cap far above what the window reaches changes nothing.
	high := slope
	high.StageCapGB = 100
	if c, _, k, _, _ := sizeProfile(meta, s, high, ptg, kcg, modelMax, false); c != ctx1 || k != kv1 {
		t.Errorf("unreached cap changed the plan: ctx %d kv %g, want %d %g", c, k, ctx1, kv1)
	}

	// A cap the slope window runs past: sized again with the cap as a constant.
	capped := slope
	capped.StageCapGB = 0.5
	ctx2, _, kv2, _, err := sizeProfile(meta, s, capped, ptg, kcg, modelMax, false)
	if err != nil {
		t.Fatal(err)
	}
	if !(ctx2 > ctx1 && ctx2 < ctx0) {
		t.Errorf("capped window %d should sit between slope %d and none %d", ctx2, ctx1, ctx0)
	}
	if want := KvReserveGB(ctx2, ptg, kcg+capped.StageCapGB); math.Abs(kv2-want) > 1e-9 {
		t.Errorf("cap regime: kvReserve=%g want %g", kv2, want)
	}

	// KV in RAM: nothing to stage.
	if c, _, _, _, _ := sizeProfile(meta, s, capped, ptg, kcg, modelMax, true); c == 0 {
		t.Error("kv-in-RAM sizing failed")
	}
}

// QM ships the arena off: a staging build gets MAX_MB=1 as the lowest env
// layer, a row or model value opts back in, and a stock build gets nothing.
func TestLaunchEnv_FaStageDefaultOff(t *testing.T) {
	staging, stock := stagingBuild(t, true), stagingBuild(t, false)
	if got := launchEnv(Settings{}, nil, stock, nil); len(got) != 0 {
		t.Fatalf("stock build: env %v, want none", got)
	}
	if got := launchEnv(Settings{}, nil, staging, nil); len(got) != 1 || got[0] != faStageOff {
		t.Fatalf("staging build: env %v, want [%s]", got, faStageOff)
	}
	row := Settings{Backends: []BackendEntry{{ID: "r", Kind: "llama", Path: staging, Env: "GGML_CUDA_FA_STAGE_MAX_MB=512"}}}
	if got := launchEnv(row, nil, staging, nil); len(got) != 1 || got[0] != "GGML_CUDA_FA_STAGE_MAX_MB=512" {
		t.Fatalf("row opt-in: env %v", got)
	}
	ov := &Override{Env: "GGML_CUDA_FA_STAGE_MAX_MB=256"}
	if got := launchEnv(row, ov, staging, nil); len(got) != 1 || got[0] != "GGML_CUDA_FA_STAGE_MAX_MB=256" {
		t.Fatalf("model over row: env %v", got)
	}

	// The default prices (almost) nothing; the opt-in prices the arena.
	meta := Metadata{BlockCount: 4, HeadCountKv: 2, KeyLength: 128, ValueLength: 128}
	_, offCap := faStageCost(staging, launchEnv(Settings{}, nil, staging, nil), meta, "q8_0", "q8_0", false, 1)
	_, onCap := faStageCost(staging, launchEnv(row, nil, staging, nil), meta, "q8_0", "q8_0", false, 1)
	if round(offCap, 2) != 0 || onCap < 0.5 {
		t.Fatalf("cap off=%g on=%g", offCap, onCap)
	}
}
