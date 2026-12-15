package autogen

import (
	"path/filepath"
	"testing"
)

// ideogramTensors is the non-layer tensor table of leejet's
// ideogram_4.6-Q8_0.gguf (read off the real header), minus ref_latent_proj when
// v46 is false, which is the Ideogram 4 layout. The file carries only the two
// converter KVs, so these names are its whole identity.
func ideogramTensors(v46 bool) []ggufTensor {
	ts := []ggufTensor{
		{"adaln_proj.weight", []uint64{4608, 512}},
		{"embed_image_indicator.weight", []uint64{4608, 2}},
		{"input_proj.weight", []uint64{128, 4608}},
		{"llm_cond_norm.weight", []uint64{53248}},
		{"llm_cond_proj.weight", []uint64{53248, 4608}},
		{"layers.0.attention.qkv.weight", []uint64{4608, 13824}},
		{"final_layer.linear.weight", []uint64{4608, 128}},
	}
	if v46 {
		ts = append(ts,
			ggufTensor{"ref_latent_proj.weight", []uint64{512, 4608}},
			ggufTensor{"reference_latent_indicator.weight", []uint64{4608, 2}})
	}
	return ts
}

func TestReadGgufMetadata_Ideogram(t *testing.T) {
	kvs := [][2]string{{"converter.name", "stable-diffusion.cpp"}}
	for _, tc := range []struct {
		v46  bool
		want string
	}{{true, "ideogram4_6"}, {false, "ideogram4"}} {
		p := filepath.Join(t.TempDir(), "ideogram.gguf")
		writeGgufTensors(t, p, kvs, ideogramTensors(tc.v46))
		meta, err := ReadGgufMetadata(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := effectiveImageArch(meta); got != tc.want || !isImageArch(got) {
			t.Errorf("effectiveImageArch = %q (image=%v), want %q", got, isImageArch(got), tc.want)
		}
		if meta.CondHidden != 53248 {
			t.Errorf("%s: CondHidden = %d, want 53248 (13 x 4096)", tc.want, meta.CondHidden)
		}
	}
}

// 53248 = 13 x 4096. The text-only Qwen3-8B is the same 4096 wide and is a real
// install beside the VL one, so width alone would pick it by size.
func TestAutogen_resolveComponentsIdeogram46(t *testing.T) {
	const vl, q3 = "/m/Qwen3VL-8B-Instruct-Q8_0.gguf", "/m/Qwen3-8B-Q6_K.gguf"
	pool := &EncoderPool{Files: []ComponentFile{
		{Path: "/m/flux2/ae.safetensors", Role: RoleVae, Family: VaeFamilyFlux2},
		{Path: q3, Role: RoleLlm, Family: "qwen3", Width: 4096, SizeGB: 9.5},
		{Path: vl, Role: RoleLlm, Family: "qwen3vl", Width: 4096, SizeGB: 8.7, Mmproj: "/m/mmproj-Qwen3VL-8B-Instruct-F16.gguf"},
	}}
	name := "ideogram_4.6-Q8_0"
	c, missing := resolveComponents(EncoderSet{QwenLlm: q3}, nil, "ideogram4_6", name, pool, 53248, videoInfo{})
	if c.vae != "/m/flux2/ae.safetensors" || c.llm != vl || len(missing) != 0 {
		t.Errorf("ideogram 4.6: %+v missing=%v", c, missing)
	}
	// References go through the VAE, so even refEdit on pairs no projector.
	if c.llmVision != "" {
		t.Errorf("llmVision = %q, want none", c.llmVision)
	}
	c, _ = resolveComponents(EncoderSet{}, &Override{RefEdit: "on"}, "ideogram4_6", name, pool, 53248, videoInfo{})
	if c.llmVision != "" {
		t.Errorf("refEdit on: llmVision = %q, want none", c.llmVision)
	}
	if !IsReferenceEditModel(name, nil) {
		t.Errorf("IsReferenceEditModel(%q) = false, want true", name)
	}
	for _, n := range []string{"ideogram4-Q8_0", "ideogram4_uncond-Q8_0"} {
		if IsReferenceEditModel(n, nil) {
			t.Errorf("IsReferenceEditModel(%q) = true, want false (4 has no reference path)", n)
		}
	}
	if d := imageDefaultsFor("ideogram4_6", name, 53248); d.steps != 12 || d.cfg != 1 {
		t.Errorf("ideogram 4.6 defaults = %+v, want 12 / 1", d)
	}
}
