package autogen

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuantizeVramCredit(t *testing.T) {
	for raw, want := range map[float64]float64{
		-0.4: 0, 0: 0, 0.2: 0, 0.25: 0.25, 0.6: 0.5, 0.99: 0.75, 1.3: 1.25, 4: vramCreditMaxGB,
	} {
		if got := quantizeVramCredit(raw); math.Abs(got-want) > 1e-9 {
			t.Errorf("quantize(%g) = %g, want %g", raw, got, want)
		}
	}
}

// The Qwen4-35B -32k entry: est 22.8 GB, 20.98 GB measured (21483 MB), 0.5
// headroom. 22.8 - 0.5 - 0.25 - 20.98 = 1.07 -> a 1.0 GB credit.
func TestRawVramCredit_measuredEntry(t *testing.T) {
	raw := RawVramCredit(22.8, 0.5, 21483)
	if got := quantizeVramCredit(raw); got != 1.0 {
		t.Fatalf("raw %.3f -> %g, want 1.0", raw, got)
	}
	// The main entry, measured live on 2026-12-05: est 22.6 vs 21729 MB (21.22
	// GB). 22.6 - 0.5 - 0.25 - 21.22 = 0.63 -> 0.5.
	if got := quantizeVramCredit(RawVramCredit(22.6, 0.5, 21729)); got != 0.5 {
		t.Fatalf("main entry credit = %g, want 0.5", got)
	}
	// An estimate within headroom + slack of the measurement earns nothing.
	if got := quantizeVramCredit(RawVramCredit(22.6, 0.5, 22252)); got != 0 {
		t.Fatalf("close estimate credit = %g, want 0", got)
	}
}

func TestUpdateVramCredit_lifecycle(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	ms := VramCreditMeasurement{Model: "m", Key: "k1", RawEstGB: 22.8, Headroom: 0.5, VramMB: 21483}

	prev, next, changed, err := UpdateVramCredit(gen, ms)
	if err != nil || !changed || prev != 0 || next != 1.0 {
		t.Fatalf("first measurement: %g -> %g changed=%v err=%v, want 0 -> 1 changed", prev, next, changed, err)
	}

	// Load-to-load wobble under a step: held.
	ms.VramMB += 150
	if _, next, changed, _ = UpdateVramCredit(gen, ms); changed || next != 1.0 {
		t.Fatalf("wobble moved the credit to %g", next)
	}

	// The estimate now runs close: the credit comes down (two-way).
	ms.VramMB = 21483 + 600
	if _, next, changed, _ = UpdateVramCredit(gen, ms); !changed || next != 0.25 {
		t.Fatalf("lower overshoot: credit %g changed=%v, want 0.25", next, changed)
	}

	// A demoted load wipes it, and an empty store leaves no file behind.
	ms.Demoted = true
	if _, next, changed, _ = UpdateVramCredit(gen, ms); !changed || next != 0 {
		t.Fatalf("demotion: credit %g changed=%v, want wiped", next, changed)
	}
	if _, err := os.Stat(CalibrationPath(gen)); !os.IsNotExist(err) {
		t.Fatalf("empty store should remove the file, stat err=%v", err)
	}

	// A new key starts from zero, whatever the old key held.
	ms.Demoted, ms.VramMB = false, 21483
	UpdateVramCredit(gen, ms)
	ms.Key = "k2"
	ms.VramMB = 22600 // no overshoot under the new inputs
	if prev, next, _, _ := UpdateVramCredit(gen, ms); prev != 0 || next != 0 {
		t.Fatalf("new key: %g -> %g, want 0 -> 0", prev, next)
	}
	m, _ := LoadVramCredits(gen)
	if _, ok := m["m"]; ok {
		t.Fatalf("stale k1 entry survived a k2 measurement: %+v", m)
	}
}

func TestLoadVramCredits_corrupt(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	if err := os.WriteFile(CalibrationPath(gen), []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m, err := LoadVramCredits(gen); err == nil || m != nil {
		t.Fatalf("corrupt file: m=%v err=%v, want nil + error", m, err)
	}
	// A measurement starts over rather than wedging on it.
	if _, next, _, err := UpdateVramCredit(gen, VramCreditMeasurement{Model: "m", Key: "k", RawEstGB: 22.8, Headroom: 0.5, VramMB: 21483}); err != nil || next != 1.0 {
		t.Fatalf("update over corrupt file: next=%g err=%v", next, err)
	}
}

// Only what generate reads may move the hash: the evidence fields never do.
func TestVramCreditHashInput(t *testing.T) {
	a := map[string]VramCredit{"x": {Key: "k", GB: 0.5, VramMB: 1}, "a": {Key: "j", GB: 1}}
	b := map[string]VramCredit{"a": {Key: "j", GB: 1, EstGB: 9}, "x": {Key: "k", GB: 0.5, VramMB: 2}}
	if string(vramCreditHashInput(a)) != string(vramCreditHashInput(b)) {
		t.Fatal("evidence fields or map order changed the hash input")
	}
	b["x"] = VramCredit{Key: "k", GB: 0.75}
	if string(vramCreditHashInput(a)) == string(vramCreditHashInput(b)) {
		t.Fatal("a credit change did not change the hash input")
	}
}

// End to end: a credit filed under the entry's own key lowers the estimate it
// is generated with and is echoed in the entry; one under another key is not.
func TestGenerate_appliesVramCreditOnlyUnderItsKey(t *testing.T) {
	dir := t.TempDir()
	name := "MoeMtp-35B-A3B-IQ4_XS.gguf"
	writeStub(t, dir, name, 1_000_000)
	seedMetaCache(t, filepath.Join(dir, name), moeMtpMeta())

	gen := func(credits map[string]VramCredit) string {
		t.Helper()
		gf := GenerateFile{Settings: Settings{ModelsRoot: dir, TargetVramGB: 40, VramOverheadGB: 0.5}}
		gf.Settings.applyDefaults()
		gf.Settings.vramCredits = credits
		out, err := Generate(gf, "T")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	base := gen(nil)
	key := calibKeyRe.FindStringSubmatch(base)
	model := modelNameRe.FindStringSubmatch(base)
	if key == nil || model == nil {
		t.Fatalf("no calibrationKey / model name in:\n%s", base)
	}
	if strings.Contains(base, "vramCreditGB:") {
		t.Fatal("uncredited entry emitted a credit")
	}

	credited := gen(map[string]VramCredit{model[1]: {Key: key[1], GB: 1.0}})
	if !strings.Contains(credited, "vramCreditGB: 1\n") {
		t.Fatalf("credit not echoed:\n%s", credited)
	}
	if b, c := firstEstVram(t, base), firstEstVram(t, credited); math.Abs((b-c)-1.0) > 0.011 {
		t.Fatalf("estVramGB %.2f -> %.2f, want 1.0 lower at the same placement", b, c)
	}

	if other := gen(map[string]VramCredit{model[1]: {Key: "deadbeef", GB: 1.0}}); other != base {
		t.Fatal("a credit under a stale key changed the config")
	}
}
