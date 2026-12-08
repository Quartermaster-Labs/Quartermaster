package autogen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An n-gram table as publishers ship it: the header of a shard 2 (split.no 1,
// no general.architecture), one per_layer_token_embd.weight tensor.
func writeNgramTable(t *testing.T, path string) {
	t.Helper()
	writeGgufKVsTensors(t, path, [][2]any{
		{"split.no", 1},
		{"split.count", 2},
		{"split.tensors.count", 912},
	}, []ggufTensor{{hostTableTensor, []uint64{128, 1 << 10}}})
}

// File 1 of a split Qwen4 build: a real architecture, no table tensor.
func writeQwen4Shard1(t *testing.T, path string) {
	t.Helper()
	writeGgufKVsTensors(t, path, [][2]any{
		{"general.architecture", "qwen4exp"},
		{"qwen4exp.block_count", 4},
		{"qwen4exp.embedding_length", 128},
		{"split.no", 0},
		{"split.count", 2},
	}, []ggufTensor{{"token_embd.weight", []uint64{128, 1024}}})
}

func rowByBase(t *testing.T, rows []GgufRow, base string) GgufRow {
	t.Helper()
	for _, r := range rows {
		if strings.HasPrefix(r.FileName, base) {
			return r
		}
	}
	t.Fatalf("no row for %q in %v", base, rows)
	return GgufRow{}
}

func TestNgram_MetadataDetection(t *testing.T) {
	dir := t.TempDir()
	table := filepath.Join(dir, "Qwen4-35B-A3B-ngram-BF16.gguf")
	model := filepath.Join(dir, "Qwen4-35B-A3B-IQ3_XXS-00001-of-00002.gguf")
	writeNgramTable(t, table)
	writeQwen4Shard1(t, model)

	if m, err := ReadGgufMetadata(table); err != nil || !m.NgramTable {
		t.Fatalf("table: NgramTable=%v err=%v, want true", m.NgramTable, err)
	}
	if m, err := ReadGgufMetadata(model); err != nil || m.NgramTable {
		t.Fatalf("model shard 1: NgramTable=%v err=%v, want false", m.NgramTable, err)
	}
	// split.no 0 is the FIRST shard of a set, never a table, even without an arch.
	first := filepath.Join(dir, "first.gguf")
	writeGgufKVsTensors(t, first, [][2]any{{"split.no", 0}}, []ggufTensor{{hostTableTensor, []uint64{128, 1 << 10}}})
	if m, err := ReadGgufMetadata(first); err != nil || m.NgramTable {
		t.Fatalf("split.no 0 with no arch: NgramTable=%v err=%v, want false", m.NgramTable, err)
	}
}

// The table is dropped from the model list (no SKIPPED row, no row at all) and
// the model whose shard 2 is missing gets it, from its folder or ngram/, BF16
// before Q8_0.
func TestNgram_DiscoveryAutoPair(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "ISTA-DASLab", "Qwen4-GSQ-GGUF")
	model := filepath.Join(repo, "Qwen4-35B-A3B-IQ3_XXS-00001-of-00002.gguf")
	writeQwen4Shard1(t, model)
	q8 := filepath.Join(repo, ngramSubdir, "Qwen4-35B-A3B-ngram-Q8_0.gguf")
	bf16 := filepath.Join(repo, ngramSubdir, "Qwen4-35B-A3B-ngram-BF16.gguf")
	writeNgramTable(t, q8)
	writeNgramTable(t, bf16)

	rows, err := DiscoverGgufModels(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want only the model (tables are not models): %+v", len(rows), rows)
	}
	if rows[0].NgramPath != bf16 {
		t.Fatalf("NgramPath = %q, want the BF16 table %q", rows[0].NgramPath, bf16)
	}

	// Only a Q8_0 left: that one.
	if err := os.Remove(bf16); err != nil {
		t.Fatal(err)
	}
	rows, _ = DiscoverGgufModels(root)
	if len(rows) != 1 || rows[0].NgramPath != q8 {
		t.Fatalf("Q8_0 only: rows=%+v, want NgramPath %q", rows, q8)
	}

	// A table beside the model (no ngram/ folder) pairs too.
	local := filepath.Join(repo, "table-whatever.gguf")
	writeNgramTable(t, local)
	if err := os.Remove(q8); err != nil {
		t.Fatal(err)
	}
	rows, _ = DiscoverGgufModels(root)
	if len(rows) != 1 || rows[0].NgramPath != local {
		t.Fatalf("same-folder table: rows=%+v, want NgramPath %q", rows, local)
	}
}

// With shard 2 beside file 1 llama.cpp finds it itself: nothing to pair.
func TestNgram_CompleteSetPairsNothing(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "unsloth", "Qwen4-GGUF")
	writeQwen4Shard1(t, filepath.Join(repo, "Qwen4-IQ4_XS-00001-of-00002.gguf"))
	writeNgramTable(t, filepath.Join(repo, "Qwen4-IQ4_XS-00002-of-00002.gguf"))
	// A stray table in ngram/ must not be paired onto a complete set.
	writeNgramTable(t, filepath.Join(repo, ngramSubdir, "Qwen4-ngram-BF16.gguf"))

	rows, err := DiscoverGgufModels(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1: %+v", len(rows), rows)
	}
	if rows[0].NgramPath != "" {
		t.Fatalf("complete set got NgramPath %q, want none", rows[0].NgramPath)
	}
	line := strings.Join(buildCmdLines(Settings{}, Metadata{Architecture: "qwen4exp", BlockCount: 4}, rows[0], profile{Name: "t", Ctx: 8192}, 8192, 99, 0, "q8_0", "q8_0", false, &Override{}), " ")
	if strings.Contains(line, "--ple") {
		t.Fatalf("complete set must emit no --ple: %s", line)
	}
}

func ngramCmd(row GgufRow, ov *Override) string {
	s := Settings{}
	s.applyDefaults()
	meta := Metadata{Architecture: "qwen4exp", BlockCount: 41}
	return strings.Join(buildCmdLines(s, meta, row, profile{Name: "t", Ctx: 8192}, 8192, 99, 0, "q8_0", "q8_0", false, ov), " ")
}

func TestNgram_EmitAndOverrides(t *testing.T) {
	row := GgufRow{FullPath: "/m/q-00001-of-00002.gguf", NgramPath: `D:\m\ngram\t-BF16.gguf`}

	got := ngramCmd(row, &Override{})
	if !strings.Contains(got, "--ple D:/m/ngram/t-BF16.gguf") {
		t.Fatalf("auto-pair should emit --ple with forward slashes: %s", got)
	}
	// A paired table needs mmap for lazy streaming even on a whole-GPU load.
	if strings.Contains(got, "--load-mode") {
		t.Fatalf("a paired table keeps mmap (no --load-mode none): %s", got)
	}

	explicit := filepath.Join(t.TempDir(), "mine.gguf")
	writeNgramTable(t, explicit)
	got = ngramCmd(row, &Override{NgramFile: explicit})
	want := "--ple " + filepath.ToSlash(explicit)
	if !strings.Contains(got, want) || strings.Contains(got, "t-BF16") {
		t.Fatalf("explicit path should replace the pair (%s): %s", want, got)
	}

	for _, none := range []string{"none", "NONE"} {
		got = ngramCmd(row, &Override{NgramFile: none})
		if strings.Contains(got, "--ple") {
			t.Fatalf("%q must emit no --ple: %s", none, got)
		}
	}

	if got = ngramCmd(GgufRow{FullPath: "/m/plain.gguf"}, &Override{}); strings.Contains(got, "--ple") {
		t.Fatalf("a model with no table emits no --ple: %s", got)
	}
}

func TestNgram_FileVariantInherit(t *testing.T) {
	const modelWide = "D:/m/ngram/a-BF16.gguf"
	tests := []struct{ name, variant, want string }{
		{"empty inherits", "", modelWide},
		{"none clears", NoneSentinel, ""},
		{"explicit pins", "D:/m/ngram/b-Q8_0.gguf", "D:/m/ngram/b-Q8_0.gguf"},
	}
	for _, tc := range tests {
		eff := Override{NgramFile: modelWide}
		v := VariantSpec{Name: "x", NgramFile: tc.variant}
		mergeInheritStrings(&eff, &v)
		if eff.NgramFile != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, eff.NgramFile, tc.want)
		}
	}
	// "none" at the model level is normalised the way every sentinel field is.
	o := Override{NgramFile: "none"}
	NormalizeNone(&o)
	if o.NgramFile != "" {
		t.Errorf("NormalizeNone left NgramFile %q", o.NgramFile)
	}
}

// ngramIo "ram" is mmap off; the explicit mmap knob outranks it, and "disk"
// or blank changes nothing.
func TestNgram_IoMapsToLoadMode(t *testing.T) {
	row := GgufRow{FullPath: "/m/q-00001-of-00002.gguf", NgramPath: "/m/ngram/t.gguf"}
	if got := ngramCmd(row, &Override{NgramIo: "ram"}); !strings.Contains(got, "--load-mode none") {
		t.Fatalf("ram should drop mmap: %s", got)
	}
	for _, io := range []string{"", "disk"} {
		if got := ngramCmd(row, &Override{NgramIo: io}); strings.Contains(got, "--load-mode") {
			t.Fatalf("ngramIo %q must leave mmap alone: %s", io, got)
		}
	}
	// Explicit mmap on wins over ram: one --load-mode, never both.
	got := ngramCmd(row, &Override{NgramIo: "ram", Mmap: "on"})
	if strings.Contains(got, "--load-mode") || strings.Count(got, "--no-mmap") > 0 {
		t.Fatalf("explicit mmap on must win over ngramIo ram: %s", got)
	}
	// And ram without any table file (shard 2 inside the set) still reads it in.
	inSet := ngramCmd(GgufRow{FullPath: "/m/plain.gguf"}, &Override{NgramIo: "ram"})
	if strings.Count(inSet, "--load-mode none") != 1 {
		t.Fatalf("ram on a model with an in-set table: %s", inSet)
	}
}

func TestNgram_ValidIo(t *testing.T) {
	for _, ok := range []string{"", "disk", "ram", " RAM "} {
		if !ValidNgramIo(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"vram", "gpu", "mmap"} {
		if ValidNgramIo(bad) {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestNgram_FlagTable(t *testing.T) {
	for _, name := range []string{"--ple", "--shard"} {
		def, ok := LookupFlag(name)
		if !ok || def.Knob != "ngramFile" || !def.Value {
			t.Errorf("%s: %+v ok=%v, want a value flag owning ngramFile", name, def, ok)
		}
	}
}

// A table read into RAM is charged to estRamGB; one streamed from disk is not.
func TestNgram_RamResidentCharged(t *testing.T) {
	row := GgufRow{FullPath: "/m/q-00001-of-00002.gguf", NgramPath: "/m/ngram/t.gguf", NgramSizeGB: 38.1}
	meta := Metadata{HostWeightsGB: 10.7}
	if gb := ngramResidentGB(meta, row, &Override{NgramIo: "ram"}); gb != 38.1 {
		t.Errorf("paired table in RAM = %g, want 38.1", gb)
	}
	if gb := ngramResidentGB(meta, GgufRow{FullPath: "/m/plain.gguf"}, &Override{NgramIo: "ram"}); gb != 10.7 {
		t.Errorf("in-set table in RAM = %g, want 10.7", gb)
	}
	for _, ov := range []*Override{nil, {}, {NgramIo: "disk"}, {NgramIo: "ram", NgramFile: NoneSentinel}} {
		want := 0.0
		if ov != nil && ov.NgramIo == "ram" {
			want = 10.7 // "none" drops the external table, the in-set one is still read in
		}
		if gb := ngramResidentGB(meta, row, ov); gb != want {
			t.Errorf("%+v charged %g, want %g", ov, gb, want)
		}
	}
	var b strings.Builder
	emitProfile(&b, Settings{MaxRamGB: 30}, meta, row, profile{Name: "q"}, 4096, 99, 0, LoadPlan{EstRamGB: 2}, "f16", "f16", false, &Override{NgramIo: "ram"})
	if !strings.Contains(b.String(), "estRamGB: 40.1") {
		t.Errorf("estRamGB not charged:\n%s", b.String())
	}
}

// File 1 of a Qwen4 build that states its n-gram layout, as real ones do:
// split.tensors.count plus the qwen4exp.ple.* hash parameters.
func writeQwen4Shard1Ple(t *testing.T, path string, headVocabs []int) {
	t.Helper()
	writeGgufKVsTensors(t, path, [][2]any{
		{"general.architecture", "qwen4exp"},
		{"qwen4exp.block_count", 4},
		{"qwen4exp.embedding_length", 128},
		{"qwen4exp.embedding_length_per_layer_input", 128},
		{"qwen4exp.ple.ngram_size", 3},
		{"qwen4exp.ple.head_vocab_sizes", headVocabs},
		{"split.no", 0},
		{"split.count", 2},
		{"split.tensors.count", 912},
	}, []ggufTensor{{"token_embd.weight", []uint64{128, 1024}}})
}

func TestNgram_LayoutMetadata(t *testing.T) {
	model := filepath.Join(t.TempDir(), "m-00001-of-00002.gguf")
	writeQwen4Shard1Ple(t, model, []int{1009, 1013})
	m, err := ReadGgufMetadata(model)
	if err != nil {
		t.Fatal(err)
	}
	want := "embedding_length_per_layer_input=128;ple.head_vocab_sizes=[1009,1013];ple.ngram_size=3"
	if m.NgramLayout != want || m.SplitTensors != 912 {
		t.Fatalf("NgramLayout=%q SplitTensors=%d, want %q / 912", m.NgramLayout, m.SplitTensors, want)
	}
	plain := filepath.Join(t.TempDir(), "plain.gguf")
	writeQwen4Shard1(t, plain)
	if m, _ := ReadGgufMetadata(plain); m.NgramLayout != "" {
		t.Fatalf("model without ple KVs: NgramLayout=%q, want empty", m.NgramLayout)
	}
}

// A shard 1 shipped without its table borrows the one a family sibling loads:
// the same model's other build first (ISTA's standalone BF16 table for SC117's
// abliterated tune of it), else the base's complete set (unsloth's shard 2).
// A different hash layout or an unrelated name gets nothing.
func TestNgram_FamilyFallback(t *testing.T) {
	root := t.TempDir()
	hv := []int{1009, 1013}
	ista := filepath.Join(root, "ISTA-DASLab", "Qwen4-35B-A3B-GSQ-RCO-GGUF")
	writeQwen4Shard1Ple(t, filepath.Join(ista, "Qwen4-35B-A3B-GSQ-RCO-IQ3_XXS-00001-of-00002.gguf"), hv)
	istaTable := filepath.Join(ista, ngramSubdir, "Qwen4-35B-A3B-ngram-BF16.gguf")
	writeNgramTable(t, istaTable)
	ud := filepath.Join(root, "unsloth", "Qwen4-35B-A3B-GGUF", "UD-IQ4_XS")
	writeQwen4Shard1Ple(t, filepath.Join(ud, "Qwen4-35B-A3B-UD-IQ4_XS-00001-of-00002.gguf"), hv)
	udShard2 := filepath.Join(ud, "Qwen4-35B-A3B-UD-IQ4_XS-00002-of-00002.gguf")
	writeNgramTable(t, udShard2)
	abl := filepath.Join(root, "SC117", "Qwen4-35B-A3B-abliterated-GSQ-RCO-GGUF", "Qwen4-35B-A3B-GSQ-RCO-IQ3_XXS-abliterated-00001-of-00002.gguf")
	writeQwen4Shard1Ple(t, abl, hv)
	// Same family name, different hash layout: a table indexed differently.
	odd := filepath.Join(root, "x", "Qwen4-35B-A3B-Odd-IQ3_XXS-00001-of-00002.gguf")
	writeQwen4Shard1Ple(t, odd, []int{2003, 2011})
	// Same layout, unrelated name: names gate a donation like a drafter's.
	stranger := filepath.Join(root, "y", "Stranger-9B-Q4_K_M-00001-of-00002.gguf")
	writeQwen4Shard1Ple(t, stranger, hv)

	rows, err := DiscoverGgufModels(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := rowByBase(t, rows, "Qwen4-35B-A3B-GSQ-RCO-IQ3_XXS-abliterated").NgramPath; got != istaTable {
		t.Fatalf("abliterated NgramPath = %q, want ISTA's table %q (same model, other build)", got, istaTable)
	}
	if got := rowByBase(t, rows, "Qwen4-35B-A3B-UD-IQ4_XS").NgramPath; got != "" {
		t.Fatalf("complete set got NgramPath %q, want none", got)
	}
	if got := rowByBase(t, rows, "Qwen4-35B-A3B-Odd").NgramPath; got != "" {
		t.Fatalf("different layout borrowed %q, want none", got)
	}
	if got := rowByBase(t, rows, "Stranger-9B").NgramPath; got != "" {
		t.Fatalf("unrelated name borrowed %q, want none", got)
	}

	// The config editor says where it came from.
	m, err := ReadGgufMetadata(abl)
	if err != nil {
		t.Fatal(err)
	}
	if _, path, _, inherited := NgramInfoFor([]string{root}, abl, m); path != istaTable || !inherited {
		t.Fatalf("NgramInfoFor = %q inherited=%v, want %q inherited", path, inherited, istaTable)
	}

	// Without ISTA's build the base's complete set lends its shard 2.
	if err := os.RemoveAll(filepath.Join(root, "ISTA-DASLab")); err != nil {
		t.Fatal(err)
	}
	rows, _ = DiscoverGgufModels(root)
	if got := rowByBase(t, rows, "Qwen4-35B-A3B-GSQ-RCO-IQ3_XXS-abliterated").NgramPath; got != udShard2 {
		t.Fatalf("abliterated NgramPath = %q, want unsloth's shard 2 %q", got, udShard2)
	}
}
