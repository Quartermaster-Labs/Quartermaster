package autogen

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLiveOffload_Parsing(t *testing.T) {
	args := []string{
		"-m", "/models/qwen.gguf", "-ngl", "99", "-c", "8192",
		"-ctk", "q8_0", "-ctv", "q8_0", "--no-kv-offload",
		"--spec-type", "draft-mtp", "--ctx-checkpoints", "0",
		"--n-cpu-moe", "12",
	}

	if v, _ := argVal(args, "-m", "--model"); v != "/models/qwen.gguf" {
		t.Fatalf("model = %q", v)
	}
	if got := atoiFlag(args, "-c", "--ctx-size"); got != 8192 {
		t.Fatalf("ctx = %d", got)
	}
	if got := flagStr(args, "-ctk", "--cache-type-k"); got != "q8_0" {
		t.Fatalf("ctk = %q", got)
	}
	if !hasFlag(args, "--no-kv-offload") {
		t.Fatal("expected --no-kv-offload detected")
	}
	if got := specTypes(args); got != "draft-mtp" {
		t.Fatalf("spec = %q", got)
	}
	if n, ok := atoiFlagOK(args, "--ctx-checkpoints"); !ok || n != 0 {
		t.Fatalf("ctx-checkpoints = %d ok=%v", n, ok)
	}
	if _, idx := argVal(args, "--missing"); idx != -1 {
		t.Fatalf("absent flag idx = %d", idx)
	}
}

func TestLiveOffload_Rewrite(t *testing.T) {
	// MoE: --n-cpu-moe present -> bumped in place, -ngl untouched value rewritten.
	moe := []string{"-m", "x.gguf", "-ngl", "99", "--n-cpu-moe", "12"}
	_, nglIdx := argVal(moe, "-ngl")
	_, ncIdx := argVal(moe, "--n-cpu-moe")
	got := rewriteOffload(moe, nglIdx, ncIdx, 99, 40)
	want := []string{"-m", "x.gguf", "-ngl", "99", "--n-cpu-moe", "40"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("moe bump: got %v want %v", got, want)
	}

	// Dense: no --n-cpu-moe -> -ngl reduced, no flag appended (newNcpu 0).
	dense := []string{"-m", "x.gguf", "-ngl", "32"}
	_, nglIdx = argVal(dense, "-ngl")
	got = rewriteOffload(dense, nglIdx, -1, 10, 0)
	want = []string{"-m", "x.gguf", "-ngl", "10"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dense reduce: got %v want %v", got, want)
	}

	// MoE without baked flag -> append --n-cpu-moe.
	bare := []string{"-m", "x.gguf", "-ngl", "99"}
	_, nglIdx = argVal(bare, "-ngl")
	got = rewriteOffload(bare, nglIdx, -1, 99, 8)
	want = []string{"-m", "x.gguf", "-ngl", "99", "--n-cpu-moe", "8"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("moe append: got %v want %v", got, want)
	}

	// rewriteOffload must not mutate the input slice.
	if !reflect.DeepEqual(bare, []string{"-m", "x.gguf", "-ngl", "99"}) {
		t.Fatalf("input mutated: %v", bare)
	}
}

func TestLiveOffload_NoGpuReadingIsNoop(t *testing.T) {
	args := []string{"-m", "x.gguf", "-ngl", "99", "--n-cpu-moe", "12"}
	out, err := LiveOffloadArgs(Settings{}, args, 0, false, nil)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(out, args) {
		t.Fatalf("expected unchanged, got %v", out)
	}
}

func TestLiveOffload_NonLlamaCmdIsNoop(t *testing.T) {
	// A custom cmd with no --max-vram and no .gguf model -> left alone.
	args := []string{"--model", "/models/flux.safetensors", "-ngl", "10"}
	out, err := LiveOffloadArgs(Settings{}, args, 4, true, nil)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(out, args) {
		t.Fatalf("expected unchanged, got %v", out)
	}
}

func TestLiveOffload_SdMaxVram(t *testing.T) {
	base := []string{"sd-server", "--diffusion-model", "flux.gguf", "--max-vram", "6.5", "--vae-tiling"}

	// Tight live VRAM: 5.5 free - 1.0 headroom = 4.5 < 6.5 baked -> tighten.
	out, err := LiveOffloadArgs(Settings{}, base, 5.5, true, nil)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if v, _ := argVal(out, "--max-vram"); v != "4.5" {
		t.Errorf("--max-vram = %q, want 4.5", v)
	}

	// Ample live VRAM: 8.0 - 1.0 = 7.0 >= 6.5 baked -> leave the baked budget.
	out, err = LiveOffloadArgs(Settings{}, base, 8.0, true, nil)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(out, base) {
		t.Errorf("ample VRAM should not loosen baked budget, got %v", out)
	}

	// Barely any free VRAM: clamps to the floor, never negative, never refused.
	out, _ = LiveOffloadArgs(Settings{}, base, 1.2, true, nil)
	if v, _ := argVal(out, "--max-vram"); v != "0.5" {
		t.Errorf("--max-vram = %q, want floor 0.5", v)
	}

	// No GPU reading -> baked plan trusted.
	out, _ = LiveOffloadArgs(Settings{}, base, 0, false, nil)
	if !reflect.DeepEqual(out, base) {
		t.Errorf("no reading should be a noop, got %v", out)
	}
}

func TestLiveOffload_BudgetCap(t *testing.T) {
	// Target below live free binds: the spawn snapshot is not a safe budget on a
	// desktop, where dwm/Discord/a VR runtime grow into VRAM after the load.
	if got := liveBudgetGB(Settings{TargetVramGB: 20.5}, 22.5); got != 20.5 {
		t.Fatalf("target should cap free: got %v want 20.5", got)
	}
	// Target above what the card actually has left must not talk us into an OOM.
	if got := liveBudgetGB(Settings{TargetVramGB: 22.8}, 18.0); got != 18.0 {
		t.Fatalf("free should win when tighter: got %v want 18.0", got)
	}
	// Unset target leaves live free as the only bound (hand-written config).
	if got := liveBudgetGB(Settings{}, 12.0); got != 12.0 {
		t.Fatalf("unset target: got %v want 12.0", got)
	}
}

// The whole point of the ctx trim: when the live budget lands a hair under what
// the baked plan assumed, the sizer's answer is to spill a layer (a dense
// model's weights AND its KV to RAM, crossed every token) to buy back a few
// tenths of a GB. Giving up a block of context buys the same VRAM and costs
// only window, so trimCtxForPlacement has to find a smaller ctx that keeps the
// baked placement rather than letting the placement rewrite happen.
func TestLiveOffload_TrimCtxKeepsBakedPlacement(t *testing.T) {
	meta := Metadata{
		Architecture: "llama", BlockCount: 32,
		HeadCountKv: 8, KeyLength: 128, ValueLength: 128,
		ContextLength: 131072, EmbeddingLength: 4096,
		FileSizeGB: 12,
	}
	s := Settings{
		TargetVramGB: 24, VramOverheadGB: 0.5, MaxRamGB: 64,
		DenseCtxLadder: []int{131072, 65536, 32768}, DenseMinCtx: 4096,
	}
	in := EstimateInput{Ctx: 32768, KvK: "q8_0", KvV: "q8_0", TargetVramGB: 24}

	baked, err := EstimatePlan(s, meta, in)
	if err != nil {
		t.Fatal(err)
	}
	if baked.Ngl < int(meta.BlockCount) {
		t.Fatalf("setup: expected a whole-model fit at 24GB, got ngl=%d", baked.Ngl)
	}

	// Walk the budget down until the sizer first gives up a layer. That is the
	// "64/65" the user reported, reproduced without guessing a magic number.
	var short EstimateResult
	tight := in
	for b := 23.9; b > 12; b -= 0.1 {
		tight.TargetVramGB = b
		short, err = EstimatePlan(s, meta, tight)
		if err != nil {
			t.Fatal(err)
		}
		if short.Ngl < baked.Ngl {
			break
		}
	}
	if short.Ngl >= baked.Ngl {
		t.Fatalf("setup: never lost a layer down to 12GB (ngl=%d)", short.Ngl)
	}

	ctx, trimmed, ok := trimCtxForPlacement(s, meta, tight, baked.Ngl, baked.NCpuMoe)
	if !ok {
		t.Fatalf("no trim found at %.1fGB (ngl would drop %d->%d)", tight.TargetVramGB, baked.Ngl, short.Ngl)
	}
	if ctx >= in.Ctx || ctx%4096 != 0 {
		t.Fatalf("trimmed ctx = %d, want a smaller multiple of 4096", ctx)
	}
	if ctx < int(float64(in.Ctx)*ctxTrimFloorFrac) {
		t.Fatalf("trimmed ctx %d is below the %.0f%% floor", ctx, ctxTrimFloorFrac*100)
	}
	if trimmed.Ngl < baked.Ngl || trimmed.NCpuMoe > baked.NCpuMoe {
		t.Fatalf("trim did not restore the baked placement: ngl=%d ncpumoe=%d", trimmed.Ngl, trimmed.NCpuMoe)
	}
}

// An AUTO window baked against a budget the card does not have (targetVramGB
// pinned above what the desktop leaves free) must be trimmed past the 60% floor
// before a layer is spilled: that floor guards a window the user CHOSE. Measured
// 2026-11-19: a 262k auto window, 16.6 GB free, and the guard kept all 262k while
// spilling 20 of 65 dense layers. A pinned window keeps the old floor.
func TestLiveOffload_TrimAutoCtxPastFloor(t *testing.T) {
	meta := Metadata{
		Architecture: "llama", BlockCount: 32,
		HeadCountKv: 8, KeyLength: 128, ValueLength: 128,
		ContextLength: 131072, EmbeddingLength: 4096,
		FileSizeGB: 12,
	}
	s := Settings{
		TargetVramGB: 24, VramOverheadGB: 0.5, MaxRamGB: 64,
		DenseCtxLadder: []int{131072, 65536, 32768}, DenseMinCtx: 8192,
	}
	in := EstimateInput{Ctx: 131072, KvK: "q8_0", KvV: "q8_0", TargetVramGB: 30}
	baked, err := EstimatePlan(s, meta, in)
	if err != nil {
		t.Fatal(err)
	}
	if baked.Ngl < int(meta.BlockCount) {
		t.Fatalf("setup: expected a whole-model fit, got ngl=%d", baked.Ngl)
	}

	// A budget that holds the whole model at 40k but not at the 60% floor (~78k).
	at40k := in
	at40k.Ctx = 40960
	fit40k, err := EstimatePlan(s, meta, at40k)
	if err != nil {
		t.Fatal(err)
	}
	tight := in
	tight.TargetVramGB = fit40k.EstVramGB + 0.05
	if short, _ := EstimatePlan(s, meta, tight); short.Ngl >= baked.Ngl {
		t.Fatalf("setup: %.2fGB still fits the full window (ngl=%d)", tight.TargetVramGB, short.Ngl)
	}

	if _, _, ok := trimCtxForPlacement(s, meta, tight, baked.Ngl, baked.NCpuMoe); ok {
		t.Fatal("pinned window was trimmed below the 60% floor")
	}

	auto := s
	auto.CtxAuto = true
	ctx, trimmed, ok := trimCtxForPlacement(auto, meta, tight, baked.Ngl, baked.NCpuMoe)
	if !ok {
		t.Fatal("auto window: no trim found")
	}
	if ctx >= int(float64(in.Ctx)*ctxTrimFloorFrac) || ctx < 40960 {
		t.Fatalf("auto trim ctx = %d, want in [40960, 60%% of %d)", ctx, in.Ctx)
	}
	if trimmed.Ngl < baked.Ngl {
		t.Fatalf("auto trim spilled anyway: ngl=%d want %d", trimmed.Ngl, baked.Ngl)
	}

	// Too tight even at the sizer minimum: the smallest probed window comes back
	// with its own (worse) placement, so the spill is costed at THAT window.
	starved := in
	starved.TargetVramGB = 10
	ctx, trimmed, ok = trimCtxForPlacement(auto, meta, starved, baked.Ngl, baked.NCpuMoe)
	if !ok || ctx != s.DenseMinCtx {
		t.Fatalf("starved auto trim = (%d, ok=%v), want the %d minimum", ctx, ok, s.DenseMinCtx)
	}
	if trimmed.Ngl >= baked.Ngl {
		t.Fatalf("starved: expected a spill at the minimum window, ngl=%d", trimmed.Ngl)
	}
}

// The step is per-slot: with --parallel 4 the total -c has to move in 4x4096
// blocks, or each slot ends up holding a non-multiple of the sizer's block.
func TestLiveOffload_TrimStepsWholeSlots(t *testing.T) {
	if got := argSlots([]string{"-m", "x.gguf", "-np", "4"}); got != 4 {
		t.Fatalf("slots = %d want 4", got)
	}
	if got := argSlots([]string{"-m", "x.gguf"}); got != 1 {
		t.Fatalf("slots default = %d want 1", got)
	}

	args := []string{"-m", "x.gguf", "-c", "32768", "-ngl", "99"}
	_, idx := argVal(args, "-c", "--ctx-size")
	out := rewriteCtx(args, idx, 24576)
	if !reflect.DeepEqual(out, []string{"-m", "x.gguf", "-c", "24576", "-ngl", "99"}) {
		t.Fatalf("rewriteCtx: %v", out)
	}
	if args[3] != "32768" {
		t.Fatalf("rewriteCtx mutated its input: %v", args)
	}
}

// When the guard keeps a partial baked placement, the footprint it reports must
// be the baked one, not the live plan's (which here fits the whole model):
// the demotion check compares the launch against it, and the live figure
// overstated VRAM and missed the CPU layers' host share.
func TestLiveOffload_PlacedAtBakedPricesTheLaunch(t *testing.T) {
	meta := Metadata{
		Architecture: "llama", BlockCount: 32,
		HeadCountKv: 8, KeyLength: 128, ValueLength: 128,
		ContextLength: 32768, EmbeddingLength: 4096,
		FileSizeGB: 12,
	}
	s := Settings{TargetVramGB: 24, VramOverheadGB: 0.5, MaxRamGB: 64, DenseMinCtx: 8192}
	in := EstimateInput{Ctx: 32768, KvK: "q8_0", KvV: "q8_0", TargetVramGB: 30}
	res, err := EstimatePlan(s, meta, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Ngl < int(meta.BlockCount) || res.EstRamGB != 0 {
		t.Fatalf("setup: expected a whole-model fit, got ngl=%d ram=%.2f", res.Ngl, res.EstRamGB)
	}

	if got := placedAtBaked(s, meta, in, res, 99, 0); got != placedOf(res) {
		t.Errorf("baked full placement: got %+v, want the live plan %+v", got, placedOf(res))
	}

	got := placedAtBaked(s, meta, in, res, 24, 0) // 8 of 32 layers baked onto the CPU
	if got.RamGB <= 0 || got.VramGB >= res.EstVramGB {
		t.Fatalf("baked -ngl 24: got %+v, want host share > 0 and VRAM < %.2f", got, res.EstVramGB)
	}
	if sum, want := got.VramGB+got.RamGB, res.EstVramGB+res.EstRamGB; sum < want-0.6 || sum > want+0.6 {
		t.Errorf("baked -ngl 24 moved %.2fGB total, want ~%.2fGB (same model, only placement differs)", sum, want)
	}
}

// The config editor previews the launch the demotion penalty produces: an auto
// window is trimmed to fit the cap while the placement stays whole, a pinned one
// keeps its 60% floor, and a cap at or above the budget changes nothing.
func TestEstimateUnderLiveCap(t *testing.T) {
	meta := Metadata{
		Architecture: "llama", BlockCount: 32,
		HeadCountKv: 8, KeyLength: 128, ValueLength: 128,
		ContextLength: 131072, EmbeddingLength: 4096,
		FileSizeGB: 12,
	}
	s := Settings{
		TargetVramGB: 30, VramOverheadGB: 0.5, MaxRamGB: 64,
		DenseCtxLadder: []int{131072, 65536, 32768}, DenseMinCtx: 8192,
	}
	auto := EstimateInput{KvK: "q8_0", KvV: "q8_0"}

	live, baked, capped, err := EstimateUnderLiveCap(s, meta, auto, 30, true)
	if err != nil {
		t.Fatal(err)
	}
	if capped || live != baked {
		t.Fatalf("cap at the budget must change nothing (capped=%v)", capped)
	}
	if baked.Ctx != 131072 || baked.Ngl < int(meta.BlockCount) {
		t.Fatalf("setup: want the full 131072 window whole on GPU, got ctx=%d ngl=%d", baked.Ctx, baked.Ngl)
	}

	at40k := auto
	at40k.Ctx = 40960
	fit40k, err := EstimatePlan(s, meta, at40k)
	if err != nil {
		t.Fatal(err)
	}
	capGB := fit40k.EstVramGB + 0.05
	live, baked, capped, err = EstimateUnderLiveCap(s, meta, auto, capGB, true)
	if err != nil {
		t.Fatal(err)
	}
	if !capped || baked.Ctx != 131072 {
		t.Fatalf("capped=%v planned ctx=%d, want true and 131072", capped, baked.Ctx)
	}
	if live.Ctx < 40960 || live.Ctx >= baked.Ctx || live.Ngl < baked.Ngl {
		t.Fatalf("auto under %.2fGB: ctx=%d ngl=%d, want a trimmed window >= 40960 with ngl %d", capGB, live.Ctx, live.Ngl, baked.Ngl)
	}
	if live.EstVramGB > capGB+1e-9 || live.TargetVramGB != capGB {
		t.Fatalf("auto under %.2fGB: est %.2f against target %.2f", capGB, live.EstVramGB, live.TargetVramGB)
	}

	// A window the user chose is not trimmed below 60%: the cap spills layers.
	pinned := auto
	pinned.Ctx = 131072
	live, _, capped, err = EstimateUnderLiveCap(s, meta, pinned, capGB, false)
	if err != nil {
		t.Fatal(err)
	}
	if !capped || live.Ctx != 131072 || live.Ngl >= baked.Ngl {
		t.Fatalf("pinned under %.2fGB: ctx=%d ngl=%d, want 131072 with a spilled layer", capGB, live.Ctx, live.Ngl)
	}
}

// A placement the user chose launches as written, even when the live estimate
// says it is over budget: the estimate is a model, the pin a measurement
// (measured 2026-12-05: a pinned --n-cpu-moe 0 re-placed as 4 on a 22.5 GB
// estimate for a 21.2 GB load, -20% decode). A chosen window is not trimmed to
// make room; an auto one is, to keep the pin.
func TestLiveOffload_PinnedPlacementLaunchesAsWritten(t *testing.T) {
	meta := Metadata{
		Architecture: "llama", BlockCount: 32,
		HeadCountKv: 8, KeyLength: 128, ValueLength: 128,
		ContextLength: 131072, EmbeddingLength: 4096,
		FileSizeGB: 12,
	}
	s := Settings{
		TargetVramGB: 24, VramOverheadGB: 0.5, MaxRamGB: 64,
		DenseCtxLadder: []int{131072, 65536, 32768}, DenseMinCtx: 8192,
		PlacementPinned: true,
	}
	in := EstimateInput{Ctx: 65536, KvK: "q8_0", KvV: "q8_0", TargetVramGB: 30}
	full, err := EstimatePlan(s, meta, in)
	if err != nil {
		t.Fatal(err)
	}
	if full.Ngl < int(meta.BlockCount) {
		t.Fatalf("setup: expected a whole-model fit, got ngl=%d", full.Ngl)
	}
	// A budget 1 GB under the full placement: the unpinned guard spills layers.
	tight := in
	tight.TargetVramGB = full.EstVramGB - 1
	res, err := EstimatePlan(s, meta, tight)
	if err != nil {
		t.Fatal(err)
	}
	if res.Ngl >= full.Ngl {
		t.Fatalf("setup: %.2fGB still fits every layer", tight.TargetVramGB)
	}

	args := []string{"-m", "x.gguf", "-ngl", "99", "-c", "65536"}
	var logs []string
	logf := func(m string) { logs = append(logs, m) }

	// Chosen window: nothing rewritten, footprint priced at the pinned placement.
	out, placed, err := pinnedPlan(s, meta, tight, res, args, 30, 99, 0, logf)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, args) {
		t.Fatalf("pinned launch rewritten: %v", out)
	}
	if math.Abs(placed.VramGB-full.EstVramGB) > 0.01 || placed.RamGB != 0 {
		t.Errorf("placed = %+v, want the full-GPU footprint %.2fGB", placed, full.EstVramGB)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "pinned placement kept anyway") {
		t.Errorf("log = %q, want the over-budget warning", logs)
	}
	if !placed.Fixed {
		t.Error("pinned placement + chosen window: want Fixed")
	}

	// Auto window: trimmed so the pinned placement fits the budget.
	auto := s
	auto.CtxAuto = true
	logs = nil
	out, placed, err = pinnedPlan(auto, meta, tight, res, args, 30, 99, 0, logf)
	if err != nil {
		t.Fatal(err)
	}
	if ctx := atoiFlag(out, "-c"); ctx >= 65536 || ctx <= 0 {
		t.Fatalf("auto window not trimmed: %v", out)
	}
	if placed.Fixed {
		t.Error("auto window: the guard can still trim it, want !Fixed")
	}
	if ngl, _ := argVal(out, "-ngl"); ngl != "99" {
		t.Fatalf("auto trim touched the placement: %v", out)
	}
	if len(logs) != 2 || !strings.Contains(logs[1], "pinned placement kept (") {
		t.Errorf("log = %q, want the trim then a clean keep", logs)
	}
}

// The guard sizes -c per slot. Estimated as one window, a total past the
// trained length was clamped to it (2 x 128k on a 128k model charged one
// window of KV), and the attention masks were priced at the total, which
// excused a real 2 x 128k spill as pinned host memory.
func TestLiveOffload_ParallelSizesPerSlot(t *testing.T) {
	meta := Metadata{
		Architecture: "llama", BlockCount: 32,
		HeadCountKv: 8, KeyLength: 128, ValueLength: 128,
		ContextLength: 131072, EmbeddingLength: 4096,
		FileSizeGB: 12, TokenEmbdGB: 0.25,
	}
	s := Settings{
		TargetVramGB: 80, VramOverheadGB: 0.5, MaxRamGB: 64,
		DenseCtxLadder: []int{131072, 65536, 32768}, DenseMinCtx: 4096,
	}
	dir := t.TempDir()
	model := filepath.Join(dir, "m.gguf")
	writeStub(t, dir, "m.gguf", 1)
	fi, err := os.Stat(model)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.ToSlash(model)
	metaCacheMu.Lock()
	metaCache[key] = cachedMeta{size: ggufSetSizeBytes(model, fi.Size()), mtime: fi.ModTime().UnixNano(), meta: meta}
	metaCacheMu.Unlock()
	t.Cleanup(func() {
		metaCacheMu.Lock()
		delete(metaCache, key)
		metaCacheMu.Unlock()
	})

	plan := func(c string, np ...string) PlacedEstimate {
		t.Helper()
		args := append([]string{"-m", model, "-c", c, "-ngl", "99", "-ub", "512", "-ctk", "q8_0", "-ctv", "q8_0"}, np...)
		out, placed, err := LiveOffloadPlan(s, args, 80, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out, args) {
			t.Fatalf("argv rewritten with ample VRAM: %v", out)
		}
		return placed
	}
	one := plan("131072")
	two := plan("262144", "-np", "2")

	// A second 128k window is a second 128k of KV.
	ws, err := EstimatePlan(s, meta, EstimateInput{Ctx: 131072, KvK: "q8_0", KvV: "q8_0", TargetVramGB: 80})
	if err != nil {
		t.Fatal(err)
	}
	if extra := two.VramGB - one.VramGB; extra < ws.KvReserveGB*0.9 {
		t.Errorf("2 x 128k charged %.2f GB over 1 x 128k, want about one more window of KV (%.2f GB)", extra, ws.KvReserveGB)
	}
	// The masks are per slot: both launches pin the same host memory.
	if math.Abs(two.PinnedGB-one.PinnedGB) > 1e-9 {
		t.Errorf("pinned at 2 x 128k = %.3f GB, want the 1 x 128k figure %.3f", two.PinnedGB, one.PinnedGB)
	}
	// Same with the total inside the trained length, where no clamp hides it
	// (Qwen4-35B-A3B: 2 x 128k on a 256k model).
	if a, b := plan("65536"), plan("131072", "-np", "2"); math.Abs(b.PinnedGB-a.PinnedGB) > 1e-9 {
		t.Errorf("pinned at 2 x 64k = %.3f GB, want the 1 x 64k figure %.3f", b.PinnedGB, a.PinnedGB)
	}
	if want := PinnedHostGB(meta, 131072, 512, 99); math.Abs(one.PinnedGB-want) > 1e-9 {
		t.Errorf("pinned = %.3f, want %.3f", one.PinnedGB, want)
	}
}
