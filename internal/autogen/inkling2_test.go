package autogen

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// inklingSwaPattern is Inkling-2-Mini's attention.sliding_window_pattern: full
// attention (false) on physical layers 5, 11, 17 and 23.
func inklingSwaPattern() []bool {
	p := make([]bool, 24)
	for i := range p {
		p[i] = (i+1)%6 != 0
	}
	return p
}

func inklingMeta() Metadata {
	return Metadata{
		Architecture:   "inkling2_loop",
		BlockCount:     24,
		HeadCountKv:    8,
		KeyLength:      128,
		ValueLength:    128,
		KeyLengthSwa:   128,
		ValueLengthSwa: 128,
		SlidingWindow:  1024,
		SwaLayers:      inklingSwaPattern(),
		LoopStart:      6,
		LoopEnd:        18,
		LoopCount:      3,
	}
}

// The loop core runs three times and llama.cpp gives every pass its own cache
// slot, so 24 stored layers are 48 KV slots. The expected sizes are what
// llama-fit-params printed for Inkling-2-Mini-UD-IQ4_XS at -c 49152 -ub 1024
// with q8_0 KV: 816 MiB over 8 full-attention layers, 170 MiB over 40 SWA
// layers of 2048 cells (1024 window + 1024 ubatch).
func TestGetKvCostModel_LoopedSlots(t *testing.T) {
	m := inklingMeta()
	if got := m.KvSlots(); got != 48 {
		t.Fatalf("KvSlots = %d, want 48", got)
	}
	kv := GetKvCostModel(m, "q8_0", "q8_0")
	if !kv.OK {
		t.Fatal("kv model not OK")
	}
	if kv.GlobalLayers != 8 || kv.LocalLayers != 40 {
		t.Fatalf("global/local = %d/%d, want 8/40", kv.GlobalLayers, kv.LocalLayers)
	}
	const mib = 1024 * 1024
	full := kv.SlopeGB * gib * 49152 / mib
	if math.Abs(full-816) > 0.01 {
		t.Errorf("full-attention KV at 49152 = %.2f MiB, want 816", full)
	}
	swa := kv.ConstGB * gib / mib
	if math.Abs(swa-170) > 0.01 {
		t.Errorf("SWA KV = %.2f MiB, want 170", swa)
	}
}

// Slots past the physical stack replay the loop core, mirroring llama.cpp's
// llama_model_inkling2_loop::layer_phys.
func TestMetadata_PhysLayer(t *testing.T) {
	m := inklingMeta()
	for slot, want := range map[int]int{0: 0, 5: 5, 23: 23, 24: 6, 29: 11, 35: 17, 36: 6, 47: 17} {
		if got := m.PhysLayer(slot); got != want {
			t.Errorf("PhysLayer(%d) = %d, want %d", slot, got, want)
		}
	}
	// A loop range that does not fit the stack is ignored rather than trusted.
	bad := m
	bad.LoopEnd = 30
	if got := bad.KvSlots(); got != 24 {
		t.Errorf("invalid loop: KvSlots = %d, want 24", got)
	}
}

// A per-layer bool pattern wins over the every-6th default. gemma-4-E2B has full
// attention every 5th layer, which the integer default miscounted as every 6th.
func TestGetKvCostModel_BoolSwaPattern(t *testing.T) {
	p := make([]bool, 35)
	for i := range p {
		p[i] = (i+1)%5 != 0
	}
	m := Metadata{
		BlockCount: 35, HeadCountKv: 1, KeyLength: 512, ValueLength: 512,
		KeyLengthSwa: 256, ValueLengthSwa: 256, SlidingWindow: 512, SwaLayers: p,
	}
	kv := GetKvCostModel(m, "f16", "f16")
	if kv.GlobalLayers != 7 || kv.LocalLayers != 28 {
		t.Fatalf("global/local = %d/%d, want 7/28", kv.GlobalLayers, kv.LocalLayers)
	}
	// A pattern of the wrong length is ignored (falls back to every-6th).
	m.SwaLayers = p[:10]
	if kv := GetKvCostModel(m, "f16", "f16"); kv.GlobalLayers != 5 {
		t.Fatalf("short pattern: global = %d, want 5 (fallback)", kv.GlobalLayers)
	}
}

// The header parser reads the bool-array pattern and the loop keys.
func TestReadGgufMetadata_InklingLoopKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Inkling-2-Mini-Q4_K_M.gguf")
	writeGgufKVs(t, path, [][2]any{
		{"general.architecture", "inkling2_loop"},
		{"inkling2_loop.block_count", 24},
		{"inkling2_loop.loop.start", 6},
		{"inkling2_loop.loop.end", 18},
		{"inkling2_loop.loop.count", 3},
		{"inkling2_loop.attention.sliding_window", 1024},
		{"inkling2_loop.attention.sliding_window_pattern", inklingSwaPattern()},
	})
	m, err := ReadGgufMetadata(path)
	if err != nil {
		t.Fatal(err)
	}
	if m.LoopStart != 6 || m.LoopEnd != 18 || m.LoopCount != 3 {
		t.Fatalf("loop = %d/%d/%d, want 6/18/3", m.LoopStart, m.LoopEnd, m.LoopCount)
	}
	if len(m.SwaLayers) != 24 || m.SwaLayers[5] || !m.SwaLayers[4] || m.SwaLayers[23] {
		t.Fatalf("SwaLayers = %v", m.SwaLayers)
	}
	if m.KvSlots() != 48 {
		t.Fatalf("KvSlots = %d, want 48", m.KvSlots())
	}
}

// Inkling 2's DSpark head ("dspark-*.gguf") pairs like a DFlash drafter: it is
// general.architecture = dflash, and --spec-type draft-dflash builds the DSpark
// implementation from the file's own variant.
func TestDiscoverGgufModels_DSparkPairing(t *testing.T) {
	dir := t.TempDir()
	writeStub(t, dir, "Inkling-2-Mini-UD-IQ4_XS.gguf", 1024)
	writeStub(t, dir, "dspark-Inkling-2-Mini-Q8_0.gguf", 60_000_000)

	rows, err := DiscoverGgufModels(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("want 1 served row (drafter not served standalone), got %d", len(rows))
	}
	if rows[0].DraftKind != "dflash" || filepath.Base(rows[0].DraftPath) != "dspark-Inkling-2-Mini-Q8_0.gguf" {
		t.Fatalf("draft = %q %q", rows[0].DraftKind, rows[0].DraftPath)
	}
}

// A drafter whose name says nothing is still caught by its header, in the walk
// and in the editor's single-dir lookup.
func TestDiscoverGgufModels_DflashByHeader(t *testing.T) {
	dir := t.TempDir()
	writeStub(t, dir, "Some-Model-Q4_K_M.gguf", 1024)
	writeGgufKVs(t, filepath.Join(dir, "Some-Model-Speculator-Q8_0.gguf"), [][2]any{
		{"general.architecture", "dflash"},
		{"dflash.block_count", 3},
	})

	rows, err := DiscoverGgufModels(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("want 1 served row, got %d", len(rows))
	}
	if rows[0].DraftKind != "dflash" {
		t.Fatalf("DraftKind = %q, want dflash", rows[0].DraftKind)
	}
	if _, kind, _ := DraftSidecarForDir(dir); kind != "dflash" {
		t.Fatalf("DraftSidecarForDir kind = %q, want dflash", kind)
	}
}

// The variant comes from the tensor table, the way llama.cpp's dflash loader
// decides it (markov_w1 = DSpark), so a renamed file still reads right.
func TestReadGgufMetadata_DflashVariantReal(t *testing.T) {
	p := filepath.Join(realModelsRoot, "unsloth", "Inkling-2-Mini-GGUF", "dspark-Inkling-2-Mini-Q8_0.gguf")
	if _, err := os.Stat(p); err != nil {
		t.Skipf("%s absent", p)
	}
	meta, err := ReadGgufMetadata(p)
	if err != nil {
		t.Fatal(err)
	}
	if meta.DflashVariant != "dspark" {
		t.Errorf("DflashVariant = %q, want dspark", meta.DflashVariant)
	}
	target := filepath.Join(filepath.Dir(p), "Inkling-2-Mini-UD-IQ4_XS.gguf")
	if tm, err := ReadGgufMetadata(target); err == nil && tm.DflashVariant != "" {
		t.Errorf("target model got DflashVariant %q, want empty", tm.DflashVariant)
	}
}
