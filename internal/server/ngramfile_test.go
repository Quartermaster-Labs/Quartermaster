package server

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
)

// writeNgramTableGguf lays down the header of an n-gram table: split.no 1, no
// general.architecture, one per_layer_token_embd.weight tensor.
func writeNgramTableGguf(t *testing.T, path string) {
	t.Helper()
	var b []byte
	u64 := func(v uint64) { b = binary.LittleEndian.AppendUint64(b, v) }
	u32 := func(v uint32) { b = binary.LittleEndian.AppendUint32(b, v) }
	str := func(s string) { u64(uint64(len(s))); b = append(b, s...) }

	b = append(b, "GGUF"...)
	u32(3)
	u64(1) // tensors
	u64(1) // kvs
	str("split.no")
	u32(4) // uint32
	u32(1)
	str("per_layer_token_embd.weight")
	u32(2) // dims
	u64(128)
	u64(1024)
	u32(0) // F32
	u64(0)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestServer_ngramFileErr(t *testing.T) {
	dir := t.TempDir()
	table := filepath.Join(dir, "ngram-BF16.gguf")
	writeNgramTableGguf(t, table)
	model := writeMinimalGguf(t, filepath.Join(dir, "model.gguf"), "qwen4exp")

	tests := []struct {
		name, path, wantSub string
	}{
		{"empty auto-pairs", "", ""},
		{"none sentinel", autogen.NoneSentinel, ""},
		{"a real table", table, ""},
		{"missing", filepath.Join(dir, "gone.gguf"), "not found"},
		{"directory", dir, "directory"},
		{"a model, not a table", model, "not an n-gram table"},
	}
	for _, tc := range tests {
		got := ngramFileErr(tc.path)
		if tc.wantSub == "" && got != "" {
			t.Errorf("%s: rejected: %s", tc.name, got)
		}
		if tc.wantSub != "" && !strings.Contains(got, tc.wantSub) {
			t.Errorf("%s: got %q, want it to mention %q", tc.name, got, tc.wantSub)
		}
	}
}

// vram is the tempting third choice and gets its own explanation: the engine
// pins the table to host memory.
func TestServer_ngramIoErr(t *testing.T) {
	for _, ok := range []string{"", "disk", "ram"} {
		if msg := ngramIoErr(ok); msg != "" {
			t.Errorf("%q rejected: %s", ok, msg)
		}
	}
	if msg := ngramIoErr("vram"); !strings.Contains(msg, "host memory") {
		t.Errorf("vram: got %q, want a message saying the engine keeps the table in host memory", msg)
	}
	if msg := ngramIoErr("nvme"); msg == "" {
		t.Error("an unknown value must be rejected")
	}
}

// The DTO round trip carries both knobs, on the model and on a variant.
func TestServer_ngramDTORoundTrip(t *testing.T) {
	var ov autogen.Override
	applyOverrideFields(&ov, overrideDTO{NgramFile: " /t.gguf ", NgramIo: " RAM "})
	if ov.NgramFile != "/t.gguf" || ov.NgramIo != "ram" {
		t.Fatalf("apply: %+v", ov)
	}
	if d := toOverrideDTO(ov); d.NgramFile != "/t.gguf" || d.NgramIo != "ram" {
		t.Fatalf("toOverrideDTO: %+v", d)
	}
	vs := toVariantSpec(variantDTO{Name: "v", NgramFile: "none", NgramIo: "disk"})
	if vs.NgramFile != "none" || vs.NgramIo != "disk" {
		t.Fatalf("toVariantSpec: %+v", vs)
	}
	if d := variantToDTO(vs); d.NgramFile != "none" || d.NgramIo != "disk" {
		t.Fatalf("variantToDTO: %+v", d)
	}
}
