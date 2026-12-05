package server

import (
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
)

// Env is the one user-owned field the editor may set on a MANAGED row (the path
// stays server-owned), so the PUT merge has to take it from the body for both
// kinds of row, or a backend's env could never be saved from the settings page.
func TestServer_MergeBackendList_CarriesEnv(t *testing.T) {
	stored := []autogen.BackendEntry{
		{ID: "managed-llama", Kind: "llama", Path: "C:/bin/llama/llama-server.exe", Managed: true, Component: "llama", Default: true},
		{ID: "mine", Kind: "llama", Path: "C:/fork/llama-server.exe"},
	}
	body := []backendEntryDTO{
		{ID: "managed-llama", Kind: "llama", Path: "C:/whatever", Default: true, Env: "HIP_X=1"},
		{ID: "mine", Kind: "llama", Path: "C:/fork/llama-server.exe", Env: "GGML_CUDA_ZC=3\nGGML_SCHED_FASTXFER=7"},
	}
	got := mergeBackendList(body, stored)
	if got[0].Env != "HIP_X=1" || got[0].Path != stored[0].Path {
		t.Errorf("managed row = %+v, want body env and stored path", got[0])
	}
	if got[1].Env != "GGML_CUDA_ZC=3\nGGML_SCHED_FASTXFER=7" {
		t.Errorf("manual row env = %q", got[1].Env)
	}
	if dto := backendEntryToDTO(got[1]); dto.Env != got[1].Env {
		t.Errorf("GET mapping dropped env: %+v", dto)
	}
}

// A malformed line is rejected on save (generation would drop it silently), and
// a variant's bad line is reported under the variant's name.
func TestServer_OverrideEnvErr(t *testing.T) {
	if msg := overrideEnvErr(overrideDTO{Env: "A=1\n# c\n", Variants: []variantDTO{{Name: "v", Env: "none"}}}); msg != "" {
		t.Errorf("valid body rejected: %s", msg)
	}
	if msg := overrideEnvErr(overrideDTO{Env: "A 1"}); msg == "" {
		t.Error("model line without '=' accepted")
	}
	msg := overrideEnvErr(overrideDTO{Variants: []variantDTO{{Name: "long", Env: "1X=2"}}})
	if !strings.HasPrefix(msg, "variant long: ") {
		t.Errorf("variant error = %q, want it named", msg)
	}
}

// The override DTO round-trips env both ways, and a sparse variant patch only
// replaces the model's env when it carries one.
func TestServer_OverrideDTO_EnvRoundTrip(t *testing.T) {
	var ov autogen.Override
	applyOverrideDTO(&ov, overrideDTO{Env: "A=1", Variants: []variantDTO{{Name: "v", Env: "B=2"}}})
	if ov.Env != "A=1" || len(ov.Variants) != 1 || ov.Variants[0].Env != "B=2" {
		t.Fatalf("applyOverrideDTO: %+v", ov)
	}
	dto := toOverrideDTO(ov)
	if dto.Env != "A=1" || dto.Variants[0].Env != "B=2" {
		t.Errorf("toOverrideDTO: env %q, variant env %q", dto.Env, dto.Variants[0].Env)
	}
	applyVariantPatch(&ov, variantDTO{Parallel: 2})
	if ov.Env != "A=1" {
		t.Errorf("patch without env cleared it: %q", ov.Env)
	}
	applyVariantPatch(&ov, variantDTO{Env: "C=3"})
	if ov.Env != "C=3" {
		t.Errorf("patch env = %q", ov.Env)
	}
}
