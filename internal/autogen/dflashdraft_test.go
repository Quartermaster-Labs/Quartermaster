package autogen

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

// writeDSparkGguf lays down a header-only gguf with Inkling 2 Mini's DSpark
// drafter dims: 3 layers, one full-attention (pattern [swa, full, swa]), 8 KV
// heads of 128, a 1025-token window. The markov_w1 tensor is what marks the
// variant DSpark, as in the real file.
func writeDSparkGguf(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "dspark-Inkling-2-Mini-Q8_0.gguf")
	writeGgufKVsTensors(t, p, dsparkKVs, []ggufTensor{{"markov_w1.weight", []uint64{2304, 64}}})
	return p
}

// writePlainDflashGguf is the same header without the markov tensor, so it
// reads as a plain DFlash drafter.
func writePlainDflashGguf(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "Inkling-2-Mini-DFlash-Q8_0.gguf")
	writeGgufKVs(t, p, dsparkKVs)
	return p
}

var dsparkKVs = [][2]any{
	{"general.architecture", "dflash"},
	{"dflash.block_count", 3},
	{"dflash.embedding_length", 2304},
	{"dflash.attention.head_count", 24},
	{"dflash.attention.head_count_kv", 8},
	{"dflash.attention.key_length", 128},
	{"dflash.attention.value_length", 128},
	{"dflash.attention.sliding_window", 1025},
	{"dflash.attention.sliding_window_pattern", []bool{true, false, true}},
	{"dflash.target_layers", []int{5, 23, 41, 48}},
}

// A DSpark drafter defaults to dsparkDraftNMax, other DFlash drafters keep 5,
// and a pinned n-max wins over both.
func TestSpecDraftNMax_DSparkDefault(t *testing.T) {
	dspark, plain := writeDSparkGguf(t), writePlainDflashGguf(t)
	if v := dflashVariant(dspark); v != "dspark" {
		t.Fatalf("fixture variant %q, want dspark", v)
	}
	cases := []struct {
		name, spec, path string
		ov               *Override
		want             int
	}{
		{"dspark", "ngram-mod+draft-dflash", dspark, nil, dsparkDraftNMax},
		{"plain dflash", "draft-dflash", plain, nil, 5},
		{"no drafter file", "draft-dflash", "", nil, 5},
		{"pinned", "draft-dflash", dspark, &Override{SpecDraftNMax: 4}, 4},
		{"mtp", "draft-mtp", dspark, nil, 2},
	}
	for _, c := range cases {
		if got := specDraftNMax(c.spec, c.path, c.ov); got != c.want {
			t.Errorf("%s: n-max %d, want %d", c.name, got, c.want)
		}
	}
}

// The per-cell slope is the drafter's one full-attention layer of KV, the FA
// path's f16 copy of a quantized K and V, and the ctx x ub masks. Each term is
// pinned on its own so a regression names the piece that moved.
func TestDflashDraftCost_PerCellTerms(t *testing.T) {
	p := writeDSparkGguf(t)
	perCell := func(kv string, dub int) float64 {
		slope, _ := dflashDraftCost("draft-dflash", p, 0.39, kv, kv, "", dub)
		return slope * gib
	}
	// q8_0: 8 x 2 x 128 x 1.0625 = 2176 KV, 8 x 256 x 2 = 4096 FA copy, 6 x ub masks.
	if got, want := perCell("q8_0", 1024), 2176.0+4096+6*1024; math.Abs(got-want) > 1e-6 {
		t.Errorf("q8_0 ub 1024: %.1f B/cell, want %.1f", got, want)
	}
	if got, want := perCell("q8_0", 256), 2176.0+4096+6*256; math.Abs(got-want) > 1e-6 {
		t.Errorf("q8_0 ub 256: %.1f B/cell, want %.1f", got, want)
	}
	// f16 needs no conversion copy: 8 x 2 x 128 x 2 = 4096 KV + masks only.
	if got, want := perCell("f16", 1024), 4096.0+6*1024; math.Abs(got-want) > 1e-6 {
		t.Errorf("f16 ub 1024: %.1f B/cell, want %.1f", got, want)
	}
}

// The ctx-flat part carries the target-features buffer llama.cpp logged on the
// real load as "layer input buffer size = 72.00 MiB (4 layers)": 4 target
// layers x -b 2048 x 2304 x f32.
func TestDflashDraftCost_FeaturesBuffer(t *testing.T) {
	p := writeDSparkGguf(t)
	if md, err := ReadGgufMetadata(p); err != nil || md.DflashTargetLayers != 4 {
		t.Fatalf("target_layers read as %d (err %v), want 4", md.DflashTargetLayers, err)
	}
	_, fixed := dflashDraftCost("draft-dflash", p, 0.47, "q8_0", "q8_0", "", 256)
	kv := GetKvCostModel(mustMeta(t, p), "q8_0", "q8_0")
	acts := 256.0 * 2304 * computeActCopies * 4
	if got := (fixed-kv.ConstGB)*gib - acts; math.Abs(got-72*1024*1024) > 1 {
		t.Errorf("features buffer %.2f MiB, want 72.00", got/1024/1024)
	}
}

func mustMeta(t *testing.T, p string) Metadata {
	t.Helper()
	md, err := ReadGgufMetadata(p)
	if err != nil {
		t.Fatal(err)
	}
	return md
}

// Calibration against the real load that exposed this: Inkling 2 Mini + DSpark
// at -c 180224 -ub 1024, q8_0, ROCm b1391. The pair held 4.19 GB more than the
// target alone, ~1.1 GB of it the masks' pinned host copy, which is not VRAM.
// The plan used to charge the drafter 0.58 GB in all.
func TestDflashDraftCost_DSparkCalibration(t *testing.T) {
	p := writeDSparkGguf(t)
	const ctx, weightsGB = 180224, 0.47 // 503.9 MB on disk
	slope, fixed := dflashDraftCost("draft-dflash", p, weightsGB, "q8_0", "q8_0", "", 1024)
	device := draftOverheadGB("draft-dflash", weightsGB) + fixed + slope*float64(ctx)
	host := dflashMaskBytes * 1024 * ctx / gib
	measured := 4.19e9 / gib
	if got := device + host; math.Abs(got-measured)/measured > 0.12 {
		t.Errorf("modeled drafter %.2f GiB (device %.2f + host %.2f), measured %.2f", got, device, host, measured)
	}
	// The smaller draft ubatch is where the saving is: 6 x 768 B per cell, 0.77
	// GiB of device masks at this window (and as much again of pinned host).
	small, _ := dflashDraftCost("draft-dflash", p, weightsGB, "q8_0", "q8_0", "", 256)
	if saved := (slope - small) * ctx; math.Abs(saved-0.773) > 0.01 {
		t.Errorf("ub 1024 -> 256 saves %.3f GiB of device masks, want 0.773", saved)
	}
}

// Nothing is charged when no DFlash drafter loads: another spec, no matched
// sidecar, or an unreadable file. draftOverheadGB's flat charge stands alone.
func TestDflashDraftCost_Gates(t *testing.T) {
	p := writeDSparkGguf(t)
	cases := []struct {
		name, spec, path string
		size             float64
	}{
		{"mtp spec", "draft-mtp", p, 0.39},
		{"unmatched sidecar", "draft-dflash", p, 0},
		{"no path", "draft-dflash", "", 0.39},
		{"missing file", "draft-dflash", filepath.Join(t.TempDir(), "gone.gguf"), 0.39},
	}
	for _, c := range cases {
		if s, k := dflashDraftCost(c.spec, c.path, c.size, "q8_0", "q8_0", "", 1024); s != 0 || k != 0 {
			t.Errorf("%s: charged slope %.3g const %.3g, want 0", c.name, s, k)
		}
	}
}

// fakeBackend seeds BackendFlags' memo for a binary that does not exist, so the
// emitter's support check answers without launching anything.
func fakeBackend(t *testing.T, flags ...string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "llama-server.exe")
	backendHelpMu.Lock()
	backendHelpCache[exe] = flags
	backendHelpMu.Unlock()
	return exe
}

func TestAutoDraftUb(t *testing.T) {
	with := fakeBackend(t, "--spec-draft-n-max", draftUbatchFlag)
	without := fakeBackend(t, "--spec-draft-n-max")
	cases := []struct {
		name, exe, spec string
		ub, slots, nmax int
		want            int
	}{
		{"dflash, supported", with, "draft-dflash", 1024, 1, 5, 256},
		{"chained with ngram", with, "draft-dflash+ngram-mod", 1024, 1, 5, 256},
		{"backend lacks the flag", without, "draft-dflash", 1024, 1, 5, 0},
		{"mtp drafts at the target ub", with, "draft-mtp", 1024, 1, 2, 0},
		{"target ub already small", with, "draft-dflash", 256, 1, 5, 0},
		{"many slots lift the floor", with, "draft-dflash", 1024, 32, 5, 512},
	}
	for _, c := range cases {
		if got := autoDraftUb(c.exe, c.spec, c.ub, c.slots, c.nmax); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	// A pin wins; -1 is a decoded argv without the flag (the target's ub).
	if got := effectiveDraftUb(with, "draft-dflash", 128, 1024, 1, 5); got != 128 {
		t.Errorf("pinned: %d, want 128", got)
	}
	if got := effectiveDraftUb(with, "draft-dflash", -1, 1024, 1, 5); got != 1024 {
		t.Errorf("argv without the flag: %d, want 1024", got)
	}
}

// The emitted command and the sizer agree: a DFlash drafter on a backend with
// the flag gets --spec-draft-n-ubatch, and the solo preview charges its masks
// at that ubatch, which leaves room for a bigger window than at the target's.
func TestRenderSoloCmd_DflashDraftUbatch(t *testing.T) {
	draft := writeDSparkGguf(t)
	meta := inklingMeta()
	meta.FileSizeGB, meta.ContextLength = 14.65, 262144
	row := GgufRow{FullPath: "/m/Inkling-2-Mini-UD-IQ4_XS.gguf", DraftPath: draft, DraftKind: "dflash", DraftSizeGB: 0.47}
	ov := Override{Spec: "draft-dflash"}
	render := func(exe string) (string, int) {
		s := Settings{TargetVramGB: 22, VramOverheadGB: 1, ComputeBufFactor: 1, ServerExe: exe}
		s.applyDefaults()
		cc, err := RenderSoloCmdLayers(s, meta, row, ov)
		if err != nil {
			t.Fatal(err)
		}
		return cc.Effective, atoiFlag(strings.Fields(cc.Effective), "-c")
	}
	cmd, ctxWith := render(fakeBackend(t, draftUbatchFlag))
	if !strings.Contains(cmd, draftUbatchFlag+" 256") {
		t.Fatalf("no draft ubatch emitted: %s", cmd)
	}
	if !strings.Contains(cmd, "--spec-draft-n-max 2") {
		t.Errorf("DSpark drafter not given its n-max: %s", cmd)
	}
	cmd, ctxWithout := render(fakeBackend(t))
	if strings.Contains(cmd, draftUbatchFlag) {
		t.Fatalf("draft ubatch emitted for a backend without it: %s", cmd)
	}
	t.Logf("ctx %d with the draft ubatch, %d without", ctxWith, ctxWithout)
	if ctxWith <= ctxWithout {
		t.Errorf("ctx %d with the small draft ubatch vs %d without: the masks it spares were not credited", ctxWith, ctxWithout)
	}
}

// The editor preview prices the drafter the same way: its Draft segment grows
// with the window, and a hand-written --spec-draft-n-ubatch is sized as pinned.
func TestEstimatePlan_DflashDraftIsCtxScaled(t *testing.T) {
	draft := writeDSparkGguf(t)
	meta := inklingMeta()
	meta.FileSizeGB, meta.ContextLength = 14.65, 262144
	s := Settings{TargetVramGB: 40, VramOverheadGB: 1, ComputeBufFactor: 1, ServerExe: fakeBackend(t)}
	s.applyDefaults()
	est := func(ctx, dub int) EstimateResult {
		r, err := EstimatePlan(s, meta, EstimateInput{
			Ctx: ctx, CtxExact: true, KvK: "q8_0", KvV: "q8_0", Ub: 1024, Spec: "draft-dflash",
			DraftGB: 0.47, DraftKind: "dflash", DraftPath: draft, DraftUb: dub,
		})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	slope, fixed := dflashDraftCost("draft-dflash", draft, 0.47, "q8_0", "q8_0", "", 1024)
	small, big := est(32768, 0), est(163840, 0)
	if got, want := big.DraftGB-small.DraftGB, slope*float64(163840-32768); math.Abs(got-want) > 1e-6 {
		t.Errorf("draft charge delta %.3f GiB, want %.3f", got, want)
	}
	pinned := est(163840, 256)
	slope256, fixed256 := dflashDraftCost("draft-dflash", draft, 0.47, "q8_0", "q8_0", "", 256)
	if got, want := big.DraftGB-pinned.DraftGB, (slope-slope256)*163840+fixed-fixed256; math.Abs(got-want) > 1e-6 {
		t.Errorf("pinned draft ubatch saves %.3f GiB, want %.3f", got, want)
	}
	if p := PinsFromArgs("--spec-draft-n-ubatch 256"); p.DraftUb == nil || *p.DraftUb != 256 {
		t.Errorf("draft ubatch pin not read: %+v", p.DraftUb)
	}
}

// Muse Glimmer 1.5's DFlash2 head: 5 layers, every one sliding-window (2048),
// 8 KV heads of 128, at the target's 6656 width. With no full-attention layer
// the drafter's KV, FA copy and masks all live in the window cache, so nothing
// scales with -c. Measured on r563: -c 282624 -> 409600 grew the process by
// the target's global-layer KV alone.
var glimmerDflash2KVs = [][2]any{
	{"general.architecture", "dflash"},
	{"dflash.block_count", 5},
	{"dflash.embedding_length", 6656},
	{"dflash.attention.head_count", 32},
	{"dflash.attention.head_count_kv", 8},
	{"dflash.attention.key_length", 128},
	{"dflash.attention.value_length", 128},
	{"dflash.attention.sliding_window", 2048},
	{"dflash.attention.sliding_window_pattern", []bool{true, true, true, true, true}},
	{"dflash.target_layers", []int{2, 14, 26, 38, 50}},
}

func TestDflashDraftCost_AllSwaDrafterIsFlat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Muse-Glimmer-1.5-30B-DFlash2-Q8_0.gguf")
	writeGgufKVs(t, p, glimmerDflash2KVs)
	md := mustMeta(t, p)
	kv := GetKvCostModel(md, "q8_0", "q8_0")
	if kv.GlobalLayers != 0 || kv.LocalLayers != 5 {
		t.Fatalf("fixture reads %d global / %d local layers, want 0 / 5", kv.GlobalLayers, kv.LocalLayers)
	}
	slope, fixed := dflashDraftCost("draft-dflash", p, 1.1, "q8_0", "q8_0", "", 256)
	if slope != 0 {
		t.Errorf("all-SWA drafter slope %.1f B/cell, want 0", slope*gib)
	}
	// FA copy 8 x 256 x 2 = 4096 + masks 6 x 256, over 2048 window + 1024 ubatch cells.
	acts := 256.0 * 6656 * computeActCopies * 4
	feats := 5.0 * dflashFeatureBatch * 6656 * 4
	win := (4096.0 + 6*256) * (2048 + swaUbatchCells)
	if got, want := (fixed-kv.ConstGB)*gib, acts+feats+win; math.Abs(got-want) > 1 {
		t.Errorf("const beyond KV %.0f B, want %.0f", got, want)
	}
}
