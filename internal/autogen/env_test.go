package autogen

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseEnvText(t *testing.T) {
	got, errs := ParseEnvText("# fork knobs\r\nGGML_CUDA_ZC=3\n\n  GGML_SCHED_FASTXFER = 7\nOPTS=a=b c\nEMPTY=\nbad line\n1X=2\n")
	want := []string{"GGML_CUDA_ZC=3", "GGML_SCHED_FASTXFER= 7", "OPTS=a=b c", "EMPTY="}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entries = %q, want %q", got, want)
	}
	if len(errs) != 2 {
		t.Errorf("errors = %v, want 2 (no '=', bad name)", errs)
	}
	if err := ValidateEnvText("A=1\nB=2"); err != nil {
		t.Errorf("valid text rejected: %v", err)
	}
	if err := ValidateEnvText(" none "); err != nil {
		t.Errorf("sentinel rejected: %v", err)
	}
	if err := ValidateEnvText("A=1\nnot env"); err == nil {
		t.Error("malformed line accepted")
	}
}

func TestMergeEnv_LaterLayerWinsInPlace(t *testing.T) {
	got := mergeEnv([]string{"A=1", "B=2"}, nil, []string{"C=3", "A=9"})
	want := []string{"A=9", "B=2", "C=3"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mergeEnv = %q, want %q", got, want)
	}
}

func TestInheritEnv(t *testing.T) {
	cases := []struct{ variant, model, want string }{
		{"", "A=1", "A=1"},
		{"none", "A=1", ""},
		{"B=2", "", "B=2"},
		{"B=2", "A=1", "A=1\nB=2"},
	}
	for _, c := range cases {
		if got := inheritEnv(c.variant, c.model); got != c.want {
			t.Errorf("inheritEnv(%q, %q) = %q, want %q", c.variant, c.model, got, c.want)
		}
	}
}

func TestBackendEnv_RowSelection(t *testing.T) {
	s := Settings{Backends: []BackendEntry{
		{ID: "fork-b2", Kind: "llama", Path: "/fork/llama-server", Build: true, Component: "fork"},
		{ID: "fork", Kind: "llama", Path: "/fork/llama-server", Managed: true, Component: "fork", Env: "GGML_CUDA_ZC=3"},
		{ID: "fork-old", Kind: "llama", Path: "/fork-old/llama-server", Build: true, Component: "fork"},
		{ID: "stock", Kind: "llama", Path: "/stock/llama-server", Env: "STOCK=1"},
	}}
	cases := []struct {
		name    string
		backend string
		exe     string
		want    []string
	}{
		{"explicit id", "stock", "/fork/llama-server", []string{"STOCK=1"}},
		{"auto-pick by path prefers the visible row", "", "/fork/llama-server", []string{"GGML_CUDA_ZC=3"}},
		{"pinned build row inherits its managed row", "fork-old", "", []string{"GGML_CUDA_ZC=3"}},
		{"unknown exe", "", "/elsewhere/llama-server", nil},
	}
	for _, c := range cases {
		got := backendEnv(s, &Override{Backend: c.backend}, c.exe)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: backendEnv = %q, want %q", c.name, got, c.want)
		}
	}
}

// The llama emit merges derived pins, the backend row and the model, in that
// order, with the model winning on a shared name; and emits nothing when no
// layer has anything (an existing config regenerates byte-identical).
func TestEmitProfile_LaunchEnv(t *testing.T) {
	s := Settings{ServerExe: "/fork/llama-server", TtlSec: 600, Backends: []BackendEntry{
		{ID: "fork", Kind: "llama", Path: "/fork/llama-server", Env: "GGML_CUDA_ZC=3\nGGML_SCHED_FASTXFER=7"},
	}}
	meta := Metadata{Architecture: "qwen4", BlockCount: 41}
	row := GgufRow{FullPath: "/models/q.gguf"}

	var b strings.Builder
	ov := &Override{Env: "GGML_MOE_HOST_OFFLOAD=0\nGGML_CUDA_ZC=1"}
	emitProfile(&b, s, meta, row, profile{Name: "q", TensorSplit: []float64{0.5, 0.5}}, 8192, 99, 7, LoadPlan{}, "f16", "f16", false, ov)
	want := "    env:\n" +
		"      - \"CUDA_DEVICE_ORDER=PCI_BUS_ID\"\n" +
		"      - \"GGML_CUDA_ZC=1\"\n" +
		"      - \"GGML_SCHED_FASTXFER=7\"\n" +
		"      - \"GGML_MOE_HOST_OFFLOAD=0\"\n"
	if !strings.Contains(b.String(), want) {
		t.Errorf("merged env block missing; want\n%s\ngot\n%s", want, b.String())
	}

	var plain strings.Builder
	s.Backends[0].Env = ""
	emitProfile(&plain, s, meta, row, profile{Name: "q"}, 8192, 99, 0, LoadPlan{}, "f16", "f16", false, &Override{})
	if strings.Contains(plain.String(), "env:") {
		t.Errorf("no env anywhere, but an env block was emitted:\n%s", plain.String())
	}
}
