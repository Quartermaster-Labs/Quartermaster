package server

import (
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
)

func TestRequestParamsErr(t *testing.T) {
	ok := overrideDTO{StripParams: "temperature, top_p", SetParams: "top_k: 20", Variants: []variantDTO{{Name: "a", StripParams: "none"}}}
	if msg := requestParamsErr(ok); msg != "" {
		t.Fatalf("refused: %s", msg)
	}
	for name, bad := range map[string]overrideDTO{
		"model stripped": {StripParams: "top_p, model"},
		"model set":      {SetParams: "model: x"},
		"not pairs":      {SetParams: "hello"},
		"in a variant":   {Variants: []variantDTO{{Name: "a", SetParams: "hello"}}},
	} {
		if requestParamsErr(bad) == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The editor sends back everything it was given, so a field either conversion
// drops is one a save deletes from a hand-written file.
func TestOverrideDTO_KeepsVideoAndRequestFields(t *testing.T) {
	in := autogen.Override{
		AudioVaePath: "a.safetensors", DefaultFrames: 73, DefaultFps: 24, StripParams: "top_p", SetParams: map[string]any{"seed": 1},
		Variants: []autogen.VariantSpec{{Name: "v", AudioVaePath: "b.safetensors", DefaultFrames: 90, DefaultFps: 16, StripParams: "none", SetParams: map[string]any{"seed": 2}}},
	}
	var out autogen.Override
	applyOverrideDTO(&out, *toOverrideDTO(in))
	if out.AudioVaePath != in.AudioVaePath || out.DefaultFrames != 73 || out.DefaultFps != 24 || out.StripParams != "top_p" || out.SetParams["seed"] != 1 {
		t.Fatalf("model = %+v", out)
	}
	v := out.Variants[0]
	if v.AudioVaePath != "b.safetensors" || v.DefaultFrames != 90 || v.DefaultFps != 16 || v.StripParams != "none" || v.SetParams["seed"] != 2 {
		t.Fatalf("variant = %+v", v)
	}
}
