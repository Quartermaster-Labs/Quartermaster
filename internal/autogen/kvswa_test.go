package autogen

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

// Muse Glimmer 1.5 30B's attention: 52 blocks of 2 KV heads x 128, a 2048
// window, three sliding-window layers then one global ([T,T,T,F] x 13).
func glimmerAttnMeta() Metadata {
	swa := make([]bool, 52)
	for i := range swa {
		swa[i] = (i+1)%4 != 0
	}
	return Metadata{
		Architecture: "muse-glimmer", BlockCount: 52,
		HeadCountKv: 2, KeyLength: 128, ValueLength: 128,
		SlidingWindow: 2048, SwaLayers: swa, ContextLength: 1048576,
	}
}

// The SWA type moves only the window constant: global layers keep the main
// quant's per-token slope, so iq4_nl globals buy context at 3744 B/token while
// the 39 f16 local layers pay their window once.
func TestGetKvCostModelSwa_Glimmer(t *testing.T) {
	meta := glimmerAttnMeta()
	same := GetKvCostModel(meta, "iq4_nl", "iq4_nl")
	if got := GetKvCostModelSwa(meta, "iq4_nl", "iq4_nl", ""); got != same {
		t.Fatalf("empty swa type %+v, want GetKvCostModel's %+v", got, same)
	}
	m := GetKvCostModelSwa(meta, "iq4_nl", "iq4_nl", "f16")
	if m.GlobalLayers != 13 || m.LocalLayers != 39 {
		t.Fatalf("layers %d global / %d local, want 13 / 39", m.GlobalLayers, m.LocalLayers)
	}
	if got := m.SlopeGB * gib; math.Abs(got-3744) > 1e-6 {
		t.Errorf("slope %.2f B/token, want 3744 (13 x 2 x 2 x 128 x 0.5625)", got)
	}
	if m.SlopeGB != same.SlopeGB {
		t.Errorf("swa type moved the slope: %g vs %g", m.SlopeGB, same.SlopeGB)
	}
	wantConst := 39.0 * 2 * (128*2 + 128*2) * (2048 + swaUbatchCells)
	if got := m.ConstGB * gib; math.Abs(got-wantConst) > 1e-3 {
		t.Errorf("const %.0f B, want %.0f (39 f16 windows)", got, wantConst)
	}
}

func TestKvSwaType(t *testing.T) {
	with := fakeBackend(t, "-ctk", KvSwaFlagK, KvSwaFlagV)
	without := fakeBackend(t, "-ctk")
	swaMeta := glimmerAttnMeta()
	plain := Metadata{BlockCount: 32, HeadCountKv: 8, KeyLength: 128, ValueLength: 128}
	cases := []struct {
		name, exe string
		meta      Metadata
		pin, want string
	}{
		{"pinned", with, swaMeta, "f16", "f16"},
		{"case and space", with, swaMeta, " F16 ", "f16"},
		{"blank", with, swaMeta, "", ""},
		{"sentinel", with, swaMeta, "none", ""},
		{"unknown type", with, swaMeta, "q3_k", ""},
		{"no SWA layers", with, plain, "f16", ""},
		{"backend lacks the flag", without, swaMeta, "f16", ""},
	}
	for _, c := range cases {
		if got := kvSwaType(c.exe, c.meta, c.pin); got != c.want {
			t.Errorf("%s: kvSwaType = %q, want %q", c.name, got, c.want)
		}
	}
}

// Emitted exactly when kvSwaType says so, both sides from the one pin.
func TestBuildCmdLines_KvSwa(t *testing.T) {
	meta := glimmerAttnMeta()
	ov := &Override{KvSwa: "f16"}
	got := joinCmdMeta(Settings{ServerExe: fakeBackend(t, KvSwaFlagK, KvSwaFlagV)}, meta, ov)
	if !strings.Contains(got, "--cache-type-k-swa f16 --cache-type-v-swa f16") {
		t.Errorf("supported backend: no SWA cache flags in %q", got)
	}
	got = joinCmdMeta(Settings{ServerExe: fakeBackend(t, "-ctk")}, meta, ov)
	if strings.Contains(got, "-swa") {
		t.Errorf("unsupported backend still got the flag: %q", got)
	}
	got = joinCmdMeta(Settings{ServerExe: fakeBackend(t, KvSwaFlagK, KvSwaFlagV)}, meta, &Override{})
	if strings.Contains(got, "-swa") {
		t.Errorf("no pin still emitted the flag: %q", got)
	}
}

// The rdna-boosts shim is process-wide, so the all-SWA DFlash2 drafter's
// window runs at the pinned type too: priced at f16 it also needs no FA copy.
func TestDflashDraftCost_SwaTypeReachesDrafter(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Muse-Glimmer-1.5-30B-DFlash2-Q8_0.gguf")
	writeGgufKVs(t, p, glimmerDflash2KVs)
	md := mustMeta(t, p)
	q8Slope, q8Fixed := dflashDraftCost("draft-dflash", p, 1.1, "q8_0", "q8_0", "", 256)
	f16Slope, f16Fixed := dflashDraftCost("draft-dflash", p, 1.1, "q8_0", "q8_0", "f16", 256)
	if q8Slope != 0 || f16Slope != 0 {
		t.Fatalf("all-SWA drafter slopes %g / %g, want 0", q8Slope, f16Slope)
	}
	cells := 2048.0 + swaUbatchCells
	kvDelta := (GetKvCostModelSwa(md, "q8_0", "q8_0", "f16").ConstGB - GetKvCostModel(md, "q8_0", "q8_0").ConstGB) * gib
	faCopy := 8.0 * 256 * 2 * cells // the q8_0 window's f16 copy, gone at f16
	if got, want := (f16Fixed-q8Fixed)*gib, kvDelta-faCopy; math.Abs(got-want) > 1 {
		t.Errorf("f16 window vs q8_0: %+.0f B, want %+.0f (KV %+.0f, FA copy -%.0f)", got, want, kvDelta, faCopy)
	}
}

// A variant inherits the model's pin, pins its own, or drops it with "none";
// a model-level "none" is the same as blank.
func TestKvSwa_InheritAndNone(t *testing.T) {
	for _, c := range []struct{ model, variant, want string }{
		{"f16", "", "f16"},
		{"f16", "q8_0", "q8_0"},
		{"f16", "none", ""},
		{"", "f16", "f16"},
	} {
		eff := Override{KvSwa: c.model}
		mergeInheritStrings(&eff, &VariantSpec{KvSwa: c.variant})
		if eff.KvSwa != c.want {
			t.Errorf("model %q + variant %q = %q, want %q", c.model, c.variant, eff.KvSwa, c.want)
		}
	}
	ov := Override{KvSwa: "None"}
	NormalizeNone(&ov)
	if ov.KvSwa != "" {
		t.Errorf("model-level none left %q", ov.KvSwa)
	}
}

// Typed in custom args, the flag owns the knob (no double emit) and pins the
// sizer to the same type.
func TestKvSwa_CustomArgsPin(t *testing.T) {
	if p := PinsFromArgs("--cache-type-k-swa f16 --cache-type-v-swa f16"); p.KvSwa != "f16" || p.Empty() {
		t.Errorf("pins %+v, want KvSwa f16", p)
	}
	ov := &Override{KvSwa: "q8_0", CustomArgs: "--cache-type-k-swa f16"}
	cleared := ClearOwnedFieldsFromText(ov)
	if ov.KvSwa != "" || !strings.Contains(strings.Join(cleared, ","), "kvSwa") {
		t.Errorf("owned knob not cleared: KvSwa %q, cleared %v", ov.KvSwa, cleared)
	}
}
