package autogen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// A Strata model borrows the projector of a gguf row of the same model (arch,
// width, vocab), ignoring block count; and setup's own vision section, an
// mmproj: none override, or a missing --native author nothing.
func TestStrataProjector(t *testing.T) {
	meta := map[string]Metadata{
		"trunk.gguf":   {Architecture: "qwen4exp", EmbeddingLength: 2048, BlockCount: 40},
		"other.gguf":   {Architecture: "qwen3moe", EmbeddingLength: 2048, BlockCount: 48},
		"vocab.gguf":   {Architecture: "qwen4exp", EmbeddingLength: 2048, BlockCount: 41, VocabSize: 1},
		"q4.gguf":      {Architecture: "qwen4exp", EmbeddingLength: 2048, BlockCount: 41, VocabSize: 248320},
		"wide.mmproj":  {VisionProjectionDim: 4096},
		"other.mmproj": {VisionProjectionDim: 2048},
		"q4.mmproj":    {VisionProjectionDim: 2048},
	}
	read := func(p string) (Metadata, error) { return meta[p], nil }
	rows := []GgufRow{
		{FullPath: "other.gguf", MmprojPath: "other.mmproj"},
		{FullPath: "vocab.gguf", MmprojPath: "q4.mmproj"},
		{FullPath: "q4.gguf", MmprojPath: "wide.mmproj"},
		{FullPath: "q4.gguf", MmprojPath: "q4.mmproj"},
	}
	// vocab.gguf's vocab is checked only when the trunk carries one too.
	if got := strataProjectorFrom("trunk.gguf", rows[:2], read); got != "q4.mmproj" {
		t.Errorf("unknown trunk vocab: got %q", got)
	}
	meta["trunk.gguf"] = Metadata{Architecture: "qwen4exp", EmbeddingLength: 2048, BlockCount: 40, VocabSize: 248320}
	if got := strataProjectorFrom("trunk.gguf", rows, read); got != "q4.mmproj" {
		t.Errorf("got %q, want q4.mmproj (arch, vocab and projection width gate the rest)", got)
	}

	m := StrataModel{Native: "trunk.gguf"}
	if got := strataProjector(StrataModel{Native: "trunk.gguf", HasVision: true}, nil, rows); got != "" {
		t.Errorf("setup's own vision overridden by %q", got)
	}
	if got := strataProjector(StrataModel{}, nil, rows); got != "" {
		t.Errorf("no --native, still %q", got)
	}
	if got := strataProjector(m, &Override{Mmproj: "none"}, rows); got != "" {
		t.Errorf("mmproj: none ignored: %q", got)
	}
	if got := strataProjector(m, &Override{MmprojFile: "pinned.gguf"}, rows); got != "pinned.gguf" {
		t.Errorf("mmprojFile ignored: %q", got)
	}
}

// A pinned projector reaches the generated block, prices the reader into RAM,
// and advertises image input.
func TestGenerate_StrataVision(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	gen := func(ov []Override) config.ModelConfig {
		t.Helper()
		out, err := Generate(GenerateFile{Settings: strataSettings(t, launcher), Overrides: ov}, "test")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
		if err != nil {
			t.Fatalf("generated config does not load: %v\n%s", err, out)
		}
		return cfg.Models["strata-demo"]
	}
	plain := gen(nil)
	if plain.Strata.Mmproj != "" || len(plain.Capabilities.In) != 0 {
		t.Fatalf("vision invented: mmproj %q, in %v", plain.Strata.Mmproj, plain.Capabilities.In)
	}
	mmproj := filepath.Join(dataDir, "mmproj-F16.gguf")
	if err := os.WriteFile(mmproj, make([]byte, 1<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	m := gen([]Override{{Match: "*/strata-demo.json", MmprojFile: mmproj}})
	if m.Strata.Mmproj != filepath.ToSlash(mmproj) {
		t.Errorf("mmproj = %q", m.Strata.Mmproj)
	}
	if strings.Join(m.Capabilities.In, ",") != "text,image" {
		t.Errorf("in = %v", m.Capabilities.In)
	}
	if got, want := m.EstRamGB-plain.EstRamGB, 1.0/1024+strataVisionOverheadGB; got < want-0.01 || got > want+0.01 {
		t.Errorf("reader RAM = %.3f GB, want %.3f", got, want)
	}
	if m.Strata.MmprojGpu {
		t.Error("reader on the GPU without the pin")
	}

	// mmproj: gpu moves the projector off RAM; the VRAM total is unchanged
	// (the engine sizes its cache around the reader).
	g := gen([]Override{{Match: "*/strata-demo.json", MmprojFile: mmproj, Mmproj: "gpu"}})
	if !g.Strata.MmprojGpu || g.Strata.Mmproj != m.Strata.Mmproj {
		t.Errorf("gpu pin: mmprojGpu %v, mmproj %q", g.Strata.MmprojGpu, g.Strata.Mmproj)
	}
	if got := g.EstRamGB - plain.EstRamGB; got < strataVisionOverheadGB-0.01 || got > strataVisionOverheadGB+0.01 {
		t.Errorf("GPU reader RAM = %.3f GB, want %.3f", got, strataVisionOverheadGB)
	}
	if g.EstVramGB != m.EstVramGB {
		t.Errorf("GPU reader moved the budget: %.2f vs %.2f", g.EstVramGB, m.EstVramGB)
	}
}
