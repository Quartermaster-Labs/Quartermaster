package autogen

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// qwen4Seeded is a Strata model the built-in Qwen4 seed prices, with no gguf to
// read and no loads, so the estimate is the seed's alone.
func qwen4Seeded() StrataModel {
	return StrataModel{Name: "q", Family: "qwen4-35b-a3b", BaseModel: "UD-IQ4_XS", RamKeepGiB: -1}
}

// The window is the model's, not the largest one measured: Qwen4's gguf says
// 1M and Strata's own fitter allows it for a gguf quant.
func TestStrataTrainedCtx_Qwen4Is1M(t *testing.T) {
	if got := StrataTrainedCtx(qwen4Seeded()); got != 1048576 {
		t.Fatalf("trained ctx = %d, want 1048576", got)
	}
}

// Each batch slot is a session beside the solo one, sized to the window. The
// per-slot charge must match what the engine logged for these launches
// ("--batch: N slot sessions on CUDA0 (X GiB each)", engine 0.1.75.1, int8),
// and it must come out of the expert cache, not out of thin air.
func TestStrataEstimate_ChargesBatchSessions(t *testing.T) {
	m := qwen4Seeded()
	for _, c := range []struct {
		ctx, batch int
		logged     float64 // GiB per slot session
	}{
		{131072, 2, 1.55},
		{16384, 4, 0.25},
		{10240, 10, 0.18},
	} {
		solo := StrataEstimate(m, config.StrataConfig{MaxContext: c.ctx, Kv: "int8"}, 21)
		batched := StrataEstimate(m, config.StrataConfig{MaxContext: c.ctx, Kv: "int8", Parallel: c.batch}, 21)
		per := (batched.KvReserveGB - solo.KvReserveGB) / float64(c.batch)
		if math.Abs(per-c.logged) > math.Max(0.02, 0.05*c.logged) {
			t.Errorf("%dx%d: %.3f GiB per slot, engine logged %.2f", c.batch, c.ctx, per, c.logged)
		}
		if batched.StrataBatch != c.batch || solo.StrataBatch != 0 {
			t.Errorf("%dx%d: strataBatch = %d / %d", c.batch, c.ctx, batched.StrataBatch, solo.StrataBatch)
		}
		if batched.ExpertSlots >= solo.ExpertSlots {
			t.Errorf("%dx%d: cache did not shrink (%d slots vs %d solo)", c.batch, c.ctx, batched.ExpertSlots, solo.ExpertSlots)
		}
		// The cache is elastic: the slots come out of it, so the total can rise
		// to the fill (when the solo cache already held every expert) but never
		// past it.
		if batched.EstVramGB > 21.02 || batched.EstVramGB < solo.EstVramGB-0.02 {
			t.Errorf("%dx%d: total %.2f -> %.2f, want within the 21 GB fill", c.batch, c.ctx, solo.EstVramGB, batched.EstVramGB)
		}
	}
}

func TestStrataBlock_Parallel(t *testing.T) {
	m := qwen4Seeded()
	m.Parallel = 10
	for _, c := range []struct {
		name string
		ov   *Override
		want int
	}{
		{"auto keeps the run config's", nil, 10},
		{"override wins", &Override{Parallel: 4}, 4},
		{"1 forces solo", &Override{Parallel: 1}, 0},
	} {
		if got := StrataBlock(m, c.ov).Parallel; got != c.want {
			t.Errorf("%s: parallel = %d, want %d", c.name, got, c.want)
		}
	}
	m.Parallel = 0
	if got := StrataBlock(m, &Override{Parallel: 3}).Parallel; got != 3 {
		t.Errorf("solo run config, override 3: parallel = %d", got)
	}
}

func TestStrataKnobErr_ParallelAndVariants(t *testing.T) {
	if err := StrataKnobErr(Override{Parallel: StrataMaxParallel}); err != nil {
		t.Errorf("max slots refused: %v", err)
	}
	if err := StrataKnobErr(Override{Parallel: StrataMaxParallel + 1}); err == nil {
		t.Error("slots past the engine's range accepted")
	}
	if err := StrataKnobErr(Override{Variants: []VariantSpec{{Name: "x", StrataKv: "fp4"}}}); err == nil || !strings.Contains(err.Error(), `"x"`) {
		t.Errorf("a variant's bad KV type: %v", err)
	}
}

// A batched load's slot sessions sit between the budget and the cache, so a fit
// that took it as solo would read them as scratch. It is parsed and kept out.
func TestStrataLoads_BatchedKeptOutOfTheFit(t *testing.T) {
	log := "[strata] engine started: C:\\s\\0.1.75.1-windows\\strata.exe --serve --kv int8 --max-context 10240 --vram-reserve-mib 1152 --batch 10\n" +
		"expert cache auto: 18.38 GiB free, 1152 MiB reserved\n" +
		"expert cache 8541 slots, 13.55 GiB of VRAM\n"
	l, ok := ParseStrataLoadLog(log)
	if !ok || l.Batch != 10 {
		t.Fatalf("parsed batch = %d (ok %v), want 10", l.Batch, ok)
	}
	now := time.Now()
	solo := StrataLoad{At: now.Add(-time.Hour), Engine: "0.1.75.1", Ctx: 262144, Kv: "int8", Slots: 7724, CacheMiB: 12554, FreeMiB: 15790, ReserveMiB: 1152}
	l.At, l.Engine = now, "0.1.75.1"
	m := qwen4Seeded()
	m.Loads = []StrataLoad{solo, l}
	got := strataFitLoads(m)
	if len(got) != 1 || got[0].Batch != 0 {
		t.Fatalf("fit loads = %+v, want only the solo one", got)
	}
	if strataSameShape(solo, StrataLoad{Engine: solo.Engine, Ctx: solo.Ctx, Kv: solo.Kv, Batch: 2}) {
		t.Error("a batched load would replace the solo one of the same window")
	}
}

func TestMergeStrataVariant(t *testing.T) {
	on := true
	base := Override{Ctx: 262144, Parallel: 0, StrataKv: "int8", StrataPrefill: "auto:32768", CustomArgs: "--log-level debug", Env: "A=1",
		Unlisted: true, Variants: []VariantSpec{{Name: "fleet"}}}
	v := VariantSpec{Name: "fleet", Ctx: 10240, Parallel: 10, StrataMtp: StrataMtpOff, SlotCache: &on, Env: "B=2"}
	got := mergeStrataVariant(base, v)
	if got.Ctx != 10240 || got.Parallel != 10 || got.StrataMtp != StrataMtpOff {
		t.Errorf("variant's own knobs lost: %+v", got)
	}
	if got.StrataKv != "int8" || got.StrataPrefill != "auto:32768" || got.CustomArgs != "--log-level debug" {
		t.Errorf("blank knobs did not inherit: %+v", got)
	}
	if got.Env != "A=1\nB=2" || got.SlotCache == nil || !*got.SlotCache {
		t.Errorf("env %q slotCache %v", got.Env, got.SlotCache)
	}
	if got.Unlisted || got.Variants != nil {
		t.Errorf("unlisted %v / variants %v leaked from the base", got.Unlisted, got.Variants)
	}
	if n := mergeStrataVariant(base, VariantSpec{Name: "n", CustomArgs: NoneSentinel}); n.CustomArgs != "" {
		t.Errorf("none did not drop the custom args: %q", n.CustomArgs)
	}
	off := base
	off.CustomArgsOff = true
	if n := mergeStrataVariant(off, VariantSpec{Name: "n"}); n.CustomArgsText() != "" {
		t.Errorf("a switched-off model's args reached its variant: %q", n.CustomArgsText())
	}
	if n := mergeStrataVariant(off, VariantSpec{Name: "n", CustomArgs: "--own"}); n.CustomArgsText() != "--own" {
		t.Errorf("the model's off switch dropped the variant's own args: %q", n.CustomArgsText())
	}
}

// A Strata model's named variants are served as their own ids over the same
// run config, each with its merged launch shape.
func TestGenerate_StrataVariants(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	file := filepath.Join(dataDir, "install", "strata-demo.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// The run config is batched itself; the default keeps that, the variant
	// asks for one at a time.
	if err := os.WriteFile(file, []byte(strings.Replace(string(raw), "{", `{"parallel": 4,`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	s := strataSettings(t, launcher)
	gf := GenerateFile{Settings: s, Overrides: []Override{{
		Match: "*/strata-demo.json", Ctx: 65536, StrataKv: "int8",
		Variants: []VariantSpec{
			{Name: "long", Ctx: 1048576, Parallel: 1, Unlisted: true},
			{Name: "fleet", Ctx: 10240, Parallel: 10, StrataKv: "fp8"},
			{Name: "  "},
		},
	}}}
	out, err := Generate(gf, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatalf("generated config does not load: %v\n%s", err, out)
	}
	want := map[string]struct {
		ctx, par int
		kv       string
		unlisted bool
	}{
		"strata-demo":       {65536, 4, "int8", false},
		"strata-demo-long":  {1048576, 0, "int8", true},
		"strata-demo-fleet": {10240, 10, "fp8", false},
	}
	for id, w := range want {
		mc, ok := cfg.Models[id]
		if !ok {
			t.Errorf("%s not emitted", id)
			continue
		}
		sc := mc.Strata
		if sc.MaxContext != w.ctx || sc.Parallel != w.par || sc.Kv != w.kv || mc.Unlisted != w.unlisted {
			t.Errorf("%s: ctx %d parallel %d kv %q unlisted %v, want %+v", id, sc.MaxContext, sc.Parallel, sc.Kv, mc.Unlisted, w)
		}
		if filepath.Base(sc.Source) != "strata-demo.json" {
			t.Errorf("%s: source %q", id, sc.Source)
		}
	}
	if n := strings.Count(out, "strata: \n") + strings.Count(out, "    strata:\n"); n != 3 {
		t.Errorf("%d strata blocks, want 3 (a blank variant name is skipped)", n)
	}
}

func TestStrataBackendID(t *testing.T) {
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	s := strataSettings(t, launcher)
	if got := StrataBackendID(s, filepath.ToSlash(filepath.Join(dataDir, "install", "strata-demo.json"))); got != "strata" {
		t.Errorf("backend id = %q, want strata", got)
	}
	if got := StrataBackendID(s, filepath.Join(dataDir, "install", "strata-other.json")); got != "" {
		t.Errorf("unknown run config matched %q", got)
	}
}
