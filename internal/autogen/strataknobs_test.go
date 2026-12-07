package autogen

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// qwen4Strata is the profiled model as discovery reads it from the recorded
// run config.
func qwen4Strata() StrataModel {
	return StrataModel{
		Name: "qwen4", File: "x.json", Family: "qwen4-35b-a3b", BaseModel: "UD-IQ4_XS",
		SizeBytes: 19922402432, RamKeepGiB: -1, HasPrefill: true, MTP: "D:/m/mtp-rt",
		Kv: "int8", Spec: 2, MaxContext: 32768, Prefill: "4096",
	}
}

// The parts sum to the total, and nothing is negative.
func strataSum(t *testing.T, r EstimateResult) {
	t.Helper()
	strataSumWith(t, r, strataProfiles["qwen4-35b-a3b/ud-iq4_xs"].fixedMiB)
}

func strataSumWith(t *testing.T, r EstimateResult, fixedMiB float64) {
	t.Helper()
	sum := fixedMiB / 1024
	for _, v := range []float64{r.KvReserveGB, r.DraftGB, r.ComputeBufGB, r.MmprojGB, r.ExpertCacheGB, r.PromptChunkGB} {
		if v < 0 {
			t.Fatalf("negative part in %+v", r)
		}
		sum += v
	}
	if math.Abs(sum-r.EstVramGB) > 0.03 {
		t.Fatalf("parts sum to %.2f, total %.2f: %+v", sum, r.EstVramGB, r)
	}
}

func TestStrataEstimate_Qwen4(t *testing.T) {
	m := qwen4Strata()
	// The live entry: 256K window, int8 KV, MTP head, auto:20480 chunks, a 21 GB
	// budget. KV = 262144 x 11840 B + 60 MiB = 3020 MiB, the head 1189 MiB, the
	// unreported buffers 2200 MiB; the cache takes the remaining 12361 MiB.
	sc := StrataBlock(m, &Override{Ctx: 262144})
	r := StrataEstimate(m, sc, 21)
	strataSum(t, r)
	if !r.Strata || !r.StrataProfiled || r.StrataKv != "int8" || r.Ctx != 262144 {
		t.Fatalf("labels: %+v", r)
	}
	for name, c := range map[string][2]float64{
		"kv":    {r.KvReserveGB, 3020.0 / 1024},
		"draft": {r.DraftGB, 1189.0 / 1024},
		"buf":   {r.ComputeBufGB, 2200.0 / 1024},
		"cache": {r.ExpertCacheGB + r.PromptChunkGB, 12361.0 / 1024},
		"total": {r.EstVramGB, 21},
	} {
		if math.Abs(c[0]-c[1]) > 0.02 {
			t.Errorf("%s = %.3f GB, want %.3f", name, c[0], c[1])
		}
	}
	// Past 128K cells Auto reads 20480-token chunks, which borrow
	// 273 + 0.265 x 20480 MiB of the cache.
	if sc.Prefill != strataPrefillLong {
		t.Errorf("prefill = %q, want %q", sc.Prefill, strataPrefillLong)
	}
	if want := (273 + 0.265*20480) / 1024; math.Abs(r.PromptChunkGB-want) > 0.02 {
		t.Errorf("prompt chunk = %.2f GB, want %.2f", r.PromptChunkGB, want)
	}
	if want := 7606; r.ExpertSlots < want-2 || r.ExpertSlots > want+2 {
		t.Errorf("slots = %d", r.ExpertSlots)
	}

	// fp16 KV and the MTP head both come out of the cache, not the total.
	fp16 := StrataEstimate(m, StrataBlock(m, &Override{Ctx: 262144, StrataKv: "fp16"}), 21)
	strataSum(t, fp16)
	if fp16.ExpertSlots >= r.ExpertSlots || fp16.EstVramGB != r.EstVramGB {
		t.Errorf("fp16: slots %d vs int8 %d, total %.2f vs %.2f", fp16.ExpertSlots, r.ExpertSlots, fp16.EstVramGB, r.EstVramGB)
	}
	noMtp := StrataEstimate(m, StrataBlock(m, &Override{Ctx: 262144, StrataMtp: StrataMtpOff}), 21)
	if noMtp.DraftGB != 0 || noMtp.ExpertSlots <= r.ExpertSlots {
		t.Errorf("MTP off: draft %.2f, slots %d vs %d", noMtp.DraftGB, noMtp.ExpertSlots, r.ExpertSlots)
	}

	// The GPU picture reader comes out of the cache too; the CPU one costs no VRAM.
	cpu := sc
	cpu.Mmproj = "p.gguf"
	if c := StrataEstimate(m, cpu, 21); c.MmprojGB != 0 || c.ExpertCacheGB != r.ExpertCacheGB {
		t.Errorf("CPU reader: mmproj %.2f, cache %.2f vs %.2f", c.MmprojGB, c.ExpertCacheGB, r.ExpertCacheGB)
	}
	gpu := cpu
	gpu.MmprojGpu = true
	g := StrataEstimate(m, gpu, 21)
	strataSum(t, g)
	if math.Abs(g.MmprojGB-1.5) > 0.01 || math.Abs((r.ExpertCacheGB-g.ExpertCacheGB)-1.5) > 0.02 || g.EstVramGB != r.EstVramGB {
		t.Errorf("GPU reader: mmproj %.2f, cache %.2f vs %.2f, total %.2f", g.MmprojGB, g.ExpertCacheGB, r.ExpertCacheGB, g.EstVramGB)
	}
}

func TestStrataEstimate_CacheCapAndDefaults(t *testing.T) {
	m := qwen4Strata()
	// A budget past every expert: the cache stops at 10240 slots and the total
	// comes in under the budget.
	r := StrataEstimate(m, StrataBlock(m, nil), 40)
	strataSum(t, r)
	if r.ExpertSlots != 10240 || r.EstVramGB >= 40 {
		t.Errorf("capped: slots %d, total %.2f", r.ExpertSlots, r.EstVramGB)
	}
	// No ctx in the block: the run config's own window.
	if r.Ctx != 32768 {
		t.Errorf("ctx = %d, want the run config's 32768", r.Ctx)
	}
	// A budget too small for the rest leaves no cache, never a negative one.
	if r := StrataEstimate(m, StrataBlock(m, nil), 4); r.ExpertCacheGB != 0 || r.PromptChunkGB != 0 {
		t.Errorf("tiny budget: %+v", r)
	}
}

func TestStrataEstimate_Unprofiled(t *testing.T) {
	m := StrataModel{File: "x.json", Family: "other", RamKeepGiB: -1}
	r := StrataEstimate(m, StrataBlock(m, nil), 21)
	if !r.Strata || r.StrataProfiled || r.EstVramGB != 21 || r.ExpertCacheGB != 0 || r.KvReserveGB != 0 {
		t.Errorf("unprofiled model was split: %+v", r)
	}
}

func TestStrataKnobErr(t *testing.T) {
	for _, ov := range []Override{
		{}, {StrataKv: "q4_0"}, {StrataMtp: "off"}, {StrataSpec: 4},
		{StrataPrefill: "auto"}, {StrataPrefill: "auto:65536"}, {StrataPrefill: "8192"}, {StrataRamKeepGiB: 12},
	} {
		if err := StrataKnobErr(ov); err != nil {
			t.Errorf("%+v refused: %v", ov, err)
		}
	}
	for _, ov := range []Override{
		{StrataKv: "q8_0"}, {StrataMtp: "on"}, {StrataSpec: 1}, {StrataSpec: 9},
		{StrataPrefill: "auto --x"}, {StrataPrefill: "-1"}, {StrataRamKeepGiB: -1},
	} {
		if StrataKnobErr(ov) == nil {
			t.Errorf("%+v accepted", ov)
		}
	}
}

// Auto's prompt chunk shrinks once the KV (window x slots) passes 128K cells:
// a long window has spent the expert cache a big chunk would borrow from.
func TestStrataBlock_PrefillByWindow(t *testing.T) {
	m := qwen4Strata() // the run config's own window: 32768
	for _, c := range []struct {
		ov   *Override
		want string
	}{
		{nil, strataPrefill},
		{&Override{Ctx: 131072}, strataPrefill},
		{&Override{Ctx: 131073}, strataPrefillLong},
		{&Override{Ctx: 262144}, strataPrefillLong},
		{&Override{Ctx: 65536, Parallel: 2}, strataPrefill},
		{&Override{Ctx: 65536, Parallel: 3}, strataPrefillLong},
		// An explicit chunk is never second-guessed.
		{&Override{Ctx: 262144, StrataPrefill: "auto:32768"}, "auto:32768"},
	} {
		if got := StrataBlock(m, c.ov).Prefill; got != c.want {
			t.Errorf("%+v: prefill = %q, want %q", c.ov, got, c.want)
		}
	}
	long := m
	long.MaxContext = 262144 // the run config's own window counts when the override sets none
	if got := StrataBlock(long, nil).Prefill; got != strataPrefillLong {
		t.Errorf("run config 256K: prefill = %q", got)
	}
	none := m
	none.HasPrefill = false // and a run config without --prefill is left alone
	if got := StrataBlock(none, &Override{Ctx: 262144}).Prefill; got != "" {
		t.Errorf("no --prefill: prefill = %q", got)
	}
}

func TestStrataBlock(t *testing.T) {
	m := qwen4Strata()
	auto := StrataBlock(m, nil)
	if auto.Prefill != strataPrefill || auto.MTP != "D:/m/mtp-rt" || auto.RamKeepGiB != strataRamKeepGiB ||
		auto.ReserveMiB != strataMinReserveMiB || auto.Kv != "" || auto.Spec != 0 || auto.MaxContext != 0 {
		t.Errorf("defaults: %+v", auto)
	}
	set := StrataBlock(m, &Override{Ctx: 65536, StrataKv: "fp16", StrataMtp: StrataMtpOff, StrataSpec: 4, StrataPrefill: "8192", StrataRamKeepGiB: 12})
	want := config.StrataConfig{Source: "x.json", ReserveMiB: strataMinReserveMiB, MaxContext: 65536, RamKeepGiB: 12, Prefill: "8192", Kv: "fp16", Spec: 4}
	if set != want {
		t.Errorf("knobs:\n got %+v\nwant %+v", set, want)
	}
	// A run config without --prefill gets one only when the knob asks.
	m.HasPrefill = false
	if sc := StrataBlock(m, nil); sc.Prefill != "" {
		t.Errorf("prefill invented: %q", sc.Prefill)
	}
}

// The knobs reach the generated block, and a run config reads back its own
// values for the editor's Auto labels.
func TestGenerate_StrataKnobs(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
	head := filepath.Join(dataDir, "gguf-src", "mtp-rt")
	if err := os.MkdirAll(head, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(head, strataMTPMarker), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dataDir, "install", "strata-demo.json")
	m, ok := ReadStrataModel(file)
	if !ok || m.Kv != "int8" || m.Spec != 2 || m.MaxContext != 32768 || m.Prefill != "4096" ||
		m.Family != "qwen4-35b-a3b" || m.BaseModel != "UD-IQ4_XS" || !StrataProfiled(m) {
		t.Fatalf("run config read as %+v", m)
	}
	gf := GenerateFile{Settings: strataSettings(t, launcher), Overrides: []Override{
		{Match: "*/strata-demo.json", StrataKv: "fp16", StrataMtp: StrataMtpOff, StrataSpec: 4, StrataPrefill: "auto:65536", StrataRamKeepGiB: 12},
	}}
	out, err := Generate(gf, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatalf("generated config does not load: %v\n%s", err, out)
	}
	sc := cfg.Models["strata-demo"].Strata
	if sc.Kv != "fp16" || sc.Spec != 4 || sc.MTP != "" || sc.Prefill != "auto:65536" || sc.RamKeepGiB != 12 {
		t.Errorf("knobs not emitted: %+v", sc)
	}

	// KV streaming at a 256K window: the block carries the window and estRamGB
	// grows by the pinned K/V.
	plain := cfg.Models["strata-demo"].EstRamGB
	gf.Overrides[0].Ctx, gf.Overrides[0].StrataKv, gf.Overrides[0].StrataKvResident = 262144, "", StrataKvResidentDefault
	out, err = Generate(gf, "test")
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err = config.LoadConfigFromReader(strings.NewReader(out)); err != nil {
		t.Fatal(err)
	}
	st := cfg.Models["strata-demo"]
	if st.Strata.KvResident != StrataKvResidentDefault || st.EstRamGB < plain+1 {
		t.Errorf("streaming: kvResident %d, estRam %.2f vs %.2f", st.Strata.KvResident, st.EstRamGB, plain)
	}
}

// The pack's chat template gives a Strata model its effort ladder, so the
// playground offers levels instead of on/off; a pack with no template
// advertises nothing. Each case gets its own fixture: template reads are
// memoized per path for the life of the process.
func TestGenerate_StrataEffortLadder(t *testing.T) {
	withCard(t, 24, true)
	ladder := func(tmpl string) []string {
		t.Helper()
		dataDir, launcher := strataFixture(t, map[string]string{"strata-demo.json": "demo"})
		if tmpl != "" {
			tok := filepath.Join(dataDir, "tokenizer")
			if err := os.MkdirAll(tok, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(tok, "chat_template.jinja"), []byte(tmpl), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := Generate(GenerateFile{Settings: strataSettings(t, launcher)}, "test")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := config.LoadConfigFromReader(strings.NewReader(out))
		if err != nil {
			t.Fatalf("generated config does not load: %v\n%s", err, out)
		}
		return cfg.Models["strata-demo"].Capabilities.ReasoningEffort
	}
	if got := ladder(""); len(got) != 0 {
		t.Errorf("ladder invented with no template: %v", got)
	}
	qwen4 := "{%- if reasoning_effort is not none and reasoning_effort not in ('xhigh', 'high', 'low', 'off') -%}{{- raise_exception('x') -}}{%- endif -%}"
	if got := ladder(qwen4); strings.Join(got, ",") != "xhigh,high,low" {
		t.Errorf("ladder = %v, want [xhigh high low]", got)
	}
}

// The n-gram residency knob: only disk and ram reach the block, and only a
// table that ends up in RAM (the knob's, else the run config's own --ple-io) is
// charged to the RAM estimate.
func TestStrata_PleIo(t *testing.T) {
	m := qwen4Strata()
	m.PleGB = 10.73
	if sc := StrataBlock(m, nil); sc.PleIo != "" {
		t.Errorf("Auto set --ple-io %q", sc.PleIo)
	}
	for in, want := range map[string]string{"disk": "disk", " RAM ": "ram", "vram": "", "": ""} {
		if sc := StrataBlock(m, &Override{NgramIo: in}); sc.PleIo != want {
			t.Errorf("ngramIo %q -> PleIo %q, want %q", in, sc.PleIo, want)
		}
	}
	base := StrataEstimate(m, StrataBlock(m, nil), 21).EstRamGB
	ram := StrataEstimate(m, StrataBlock(m, &Override{NgramIo: "ram"}), 21).EstRamGB
	if math.Abs(ram-base-10.73) > 0.01 {
		t.Errorf("ram-resident table charged %.2f, want 10.73 (base %.2f)", ram-base, base)
	}
	// The run config's own --ple-io ram counts on Auto, and disk overrides it.
	m.PleIo = "ram"
	if got := StrataEstimate(m, StrataBlock(m, nil), 21).EstRamGB; got != ram {
		t.Errorf("run config ram: %.2f, want %.2f", got, ram)
	}
	if got := StrataEstimate(m, StrataBlock(m, &Override{NgramIo: "disk"}), 21).EstRamGB; got != base {
		t.Errorf("disk over run config ram: %.2f, want %.2f", got, base)
	}
	// A variant's pick wins over the base's; a blank one inherits.
	b := Override{NgramIo: "ram"}
	if o := mergeStrataVariant(b, VariantSpec{Name: "v", NgramIo: "disk"}); o.NgramIo != "disk" {
		t.Errorf("variant disk -> %q", o.NgramIo)
	}
	if o := mergeStrataVariant(b, VariantSpec{Name: "v"}); o.NgramIo != "ram" {
		t.Errorf("blank variant -> %q, want inherited ram", o.NgramIo)
	}
}

// KV streaming keeps only the window's K/V on the card (plus the per-cell
// indexing, which does not stream), hands the freed VRAM to the expert cache,
// and moves the whole K/V into pinned RAM.
func TestStrataEstimate_KvStreaming(t *testing.T) {
	m := qwen4Strata()
	p := strataProfiles["qwen4-35b-a3b/ud-iq4_xs"]
	full := StrataEstimate(m, StrataBlock(m, &Override{Ctx: 262144}), 21)
	sc := StrataBlock(m, &Override{Ctx: 262144, StrataKvResident: StrataKvResidentDefault})
	if sc.KvResident != StrataKvResidentDefault {
		t.Fatalf("block kvResident = %d", sc.KvResident)
	}
	st := StrataEstimate(m, sc, 21)
	strataSum(t, st)
	if st.StrataKvResident != StrataKvResidentDefault || st.EstVramGB != full.EstVramGB {
		t.Fatalf("streamed: window %d, total %.2f vs %.2f", st.StrataKvResident, st.EstVramGB, full.EstVramGB)
	}
	if st.KvReserveGB >= full.KvReserveGB || st.ExpertSlots <= full.ExpertSlots {
		t.Errorf("streaming freed nothing: kv %.2f vs %.2f, slots %d vs %d", st.KvReserveGB, full.KvReserveGB, st.ExpertSlots, full.ExpertSlots)
	}
	// The pinned copy is the whole K/V: the full-VRAM reserve less the state.
	if want := full.KvReserveGB - p.stateMiB/1024; math.Abs(st.KvPinnedRamGB-want) > 0.02 {
		t.Errorf("pinned RAM %.2f GB for a %.2f GB K/V", st.KvPinnedRamGB, full.KvReserveGB)
	}
	if math.Abs(st.EstRamGB-(full.EstRamGB+st.KvPinnedRamGB)) > 0.02 {
		t.Errorf("estRam %.2f, want %.2f + %.2f pinned", st.EstRamGB, full.EstRamGB, st.KvPinnedRamGB)
	}

	// A context inside the window does not stream.
	small := StrataEstimate(m, StrataBlock(m, &Override{Ctx: 32768, StrataKvResident: StrataKvResidentDefault}), 21)
	if small.StrataKvResident != 0 || small.KvPinnedRamGB != 0 {
		t.Errorf("32K ctx streamed: %+v", small)
	}
	// The run config's own window applies when the override says nothing, and
	// -1 overrules it.
	m.KvResident = StrataKvResidentDefault
	if r := StrataEstimate(m, StrataBlock(m, &Override{Ctx: 262144}), 21); r.StrataKvResident != StrataKvResidentDefault {
		t.Errorf("run config's window ignored: %d", r.StrataKvResident)
	}
	if r := StrataEstimate(m, StrataBlock(m, &Override{Ctx: 262144, StrataKvResident: StrataKvStreamOff}), 21); r.StrataKvResident != 0 || r.KvPinnedRamGB != 0 {
		t.Errorf("off still streams: %+v", r)
	}
}

func TestStrataKnobErr_KvResident(t *testing.T) {
	for _, n := range []int{0, StrataKvStreamOff, StrataKvResidentMin, StrataKvResidentDefault, 1 << 20} {
		if err := StrataKnobErr(Override{StrataKvResident: n}); err != nil {
			t.Errorf("%d refused: %v", n, err)
		}
	}
	for _, n := range []int{-2, 1, StrataKvResidentMin - 1, 1<<24 + 1} {
		if StrataKnobErr(Override{StrataKvResident: n}) == nil {
			t.Errorf("%d accepted", n)
		}
	}
}

// A load recorded with a streamed K/V stays out of the fit; one whose context
// fit inside its window did not stream and counts.
func TestStrataFitLoads_SkipsStreamed(t *testing.T) {
	l := StrataLoad{Engine: "e", Slots: 100, CacheMiB: 1000, Ctx: 262144}
	streamed, inside := l, l
	streamed.KvResident = 32768
	inside.Ctx, inside.KvResident = 32768, 32768
	m := StrataModel{Loads: []StrataLoad{l, streamed, inside}}
	got := strataFitLoads(m)
	if len(got) != 2 {
		t.Fatalf("fit loads = %+v", got)
	}
	for _, g := range got {
		if g.KvResident > 0 && g.Ctx > g.KvResident {
			t.Errorf("streamed load in the fit: %+v", g)
		}
	}
	if strataLoadBlock(l).KvResident != StrataKvStreamOff || strataLoadBlock(streamed).KvResident != 32768 {
		t.Errorf("load blocks: %+v / %+v", strataLoadBlock(l), strataLoadBlock(streamed))
	}
}
