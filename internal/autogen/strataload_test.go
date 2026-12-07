package autogen

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseStrataLoadLog_Recorded(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "strata-load-0.1.74.log"))
	if err != nil {
		t.Fatal(err)
	}
	// Both line endings: the per-process log keeps whatever the engine wrote.
	for _, text := range []string{strings.ReplaceAll(string(raw), "\r\n", "\n"), strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n", "\r\n")} {
		l, ok := ParseStrataLoadLog(text)
		if !ok {
			t.Fatalf("not parsed: %+v", l)
		}
		want := StrataLoad{
			Engine: "0.1.74", Ctx: 32768, Kv: "int8", Prefill: 4096, ReserveMiB: 3012,
			FreeMiB: 19.19 * 1024, Slots: 9173, CacheMiB: 14.56 * 1024, MaxSlots: 10240,
			ChunkSlots: 837, EndFreeMiB: 3091,
		}
		if l != want {
			t.Errorf("parsed\n got %+v\nwant %+v", l, want)
		}
	}
}

// strataLogFor writes the log lines one load prints that the parser reads.
func strataLogFor(argv string, mtp bool, slots int) string {
	var b strings.Builder
	b.WriteString("[strata] 2026-12-05 14:03:59 engine started: E:\\S\\engine\\0.1.75.1-windows-x86_64-hip-rdna3\\strata.exe --serve " + argv + "\n")
	b.WriteString("strata generate: profile D:\\p.bin: 10240 ranked pairs, built for 10240 slots\n")
	if mtp {
		b.WriteString("strata mtp: draft layer loaded (native Q8_0/Q8_0), 930 MiB of VRAM (experts 816, dense 66), files read in 0.4 s\n")
	}
	b.WriteString("strata generate: expert cache auto: 18.27 GiB free, 1024 MiB reserved (+0 MiB for the draft head, +192 MiB for what is allocated after the cache) -> 9811 slots\n")
	if slots > 0 {
		b.WriteString("strata generate: expert cache " + strconv.Itoa(slots) + " slots, 15.57 GiB of VRAM; policy is\n")
	}
	return b.String()
}

// The engine's own log file from a live `strata serve` load (2026-12-05): MTP
// on, 262144 ctx, --prefill auto:32768, and the engine shrinking its first cache
// guess (8890 slots) to 7593. It opens on the previous run's last lines.
func TestParseStrataLoadLog_EngineLogFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "strata-load-0.1.74-mtp.log"))
	if err != nil {
		t.Fatal(err)
	}
	l, ok := ParseStrataLoadLog(string(raw))
	if !ok {
		t.Fatal("not parsed")
	}
	want := StrataLoad{Engine: "0.1.74", Ctx: 262144, Kv: "int8", MTP: true, Prefill: 32768,
		ReserveMiB: 1152, FreeMiB: 15.42 * 1024, Slots: 7593, CacheMiB: 12.05 * 1024,
		MaxSlots: 10240, MtpMiB: 1189, ChunkSlots: 5518, EndFreeMiB: 1252}
	if l != want {
		t.Fatalf("got  %+v\nwant %+v", l, want)
	}
}

// The 2026-12-05 live load: QM read 21719 MiB free, the floor is 1152, so a
// 21 GB budget fills 20.08 GB. The newest load's reading wins.
func TestStrataFillGB(t *testing.T) {
	at := time.Date(2026, 12, 5, 20, 8, 30, 0, time.UTC)
	m := StrataModel{Loads: []StrataLoad{
		{At: at.Add(-time.Hour), FreeAtSpawnMiB: 23000},
		{At: at, FreeAtSpawnMiB: 21719},
		{At: at.Add(time.Hour)}, // no spawn reading: ignored
	}}
	if got := StrataFillGB(m, 1152, 21); math.Abs(got-20.085) > 0.001 {
		t.Fatalf("fill = %.3f, want 20.085", got)
	}
	if got := StrataFillGB(m, 1152, 18); got != 18 {
		t.Fatalf("a budget the free VRAM covers: fill = %v, want 18", got)
	}
	if got := StrataFillGB(StrataModel{}, 1152, 21); got != 21 {
		t.Fatalf("no loads: fill = %v, want 21", got)
	}
}

func TestParseStrataLoadLog_NewestRunAndMtp(t *testing.T) {
	older := strataLogFor("--kv fp16 --max-context 65536 --vram-reserve-mib 2048", false, 8000)
	newer := strataLogFor("--prefill auto:32768 --kv int8 --max-context 32768 --vram-reserve-mib 1024 --spec 3 --mtp D:/m/mtp-rt --spec-min-p 0.5", true, 9811)
	l, ok := ParseStrataLoadLog(older + "noise\n" + newer)
	if !ok {
		t.Fatalf("not parsed: %+v", l)
	}
	// No session line yet: the version comes from the exe's folder.
	if l.Engine != "0.1.75.1" || l.Ctx != 32768 || l.Kv != "int8" || !l.MTP || l.MtpMiB != 930 ||
		l.Prefill != 32768 || l.ReserveMiB != 1024 || l.Slots != 9811 || l.EndFreeMiB != 0 {
		t.Errorf("parsed %+v", l)
	}
	// The newest run has not written its cache yet: nothing to record, even
	// though the older run in the same log had.
	if l, ok := ParseStrataLoadLog(older + newer[:strings.Index(newer, "strata generate: expert cache 9811")]); ok {
		t.Errorf("a load still starting parsed as %+v", l)
	}
	if _, ok := ParseStrataLoadLog("no engine here\n"); ok {
		t.Error("a log without a start line parsed")
	}
}

// qwen4Loads are the eleven-run research table (Qwen4-35B-A3B UD-IQ4_XS,
// Strata 0.1.74, 7900 XTX, 2026-12-05) minus the 256K run, whose slot count was
// only bracketed. QM's free reading at spawn was not logged then, so every run
// gets the same one: the box was idle between them.
func qwen4Loads() []StrataLoad {
	const free = 22800
	at := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	row := func(i int, ctx int, kv string, mtp float64, f float64, reserve, slots int, cache, end float64) StrataLoad {
		return StrataLoad{
			At: at.Add(time.Duration(i) * time.Minute), Engine: "0.1.74", Ctx: ctx, Kv: kv, MTP: mtp > 0, MtpMiB: mtp,
			ReserveMiB: reserve, FreeAtSpawnMiB: free, FreeMiB: f * 1024, Slots: slots, CacheMiB: cache * 1024,
			MaxSlots: 10240, EndFreeMiB: end, Prefill: 4096, ChunkSlots: 837,
		}
	}
	return []StrataLoad{
		row(0, 32768, "int8", 0, 19.19, 3012, 9169, 14.55, 3074),
		row(1, 32768, "int8", 0, 19.19, 2048, 9643, 15.30, 0),
		row(2, 32768, "int8", 930, 18.27, 3012, 8588, 13.63, 3071),
		row(3, 32768, "int8", 930, 18.27, 1024, 9811, 15.57, 1131),
		row(4, 32768, "fp16", 961, 17.93, 3012, 8369, 13.28, 3066),
		row(5, 32768, "fp16", 961, 17.93, 1024, 9588, 15.22, 1117),
		row(6, 32768, "fp16", 961, 17.93, 512, 9913, 15.73, 627),
		row(7, 65536, "int8", 967, 17.86, 1152, 9188, 14.58, 1270),
		row(8, 131072, "int8", 1041, 17.05, 1152, 8644, 13.72, 1297),
		row(9, 196608, "int8", 1115, 16.24, 1152, 8167, 12.96, 1242),
	}
}

// predictLoad is what StrataEstimate says load l should have written.
func predictLoad(m StrataModel, l StrataLoad) int {
	return StrataEstimate(m, strataLoadBlock(l), strataLoadBudgetGB(l)).ExpertSlots
}

// Fitted from every run, the profile reproduces each one's slot count.
func TestFitStrataProfile_ReproducesTable(t *testing.T) {
	m := qwen4Strata()
	m.Loads = qwen4Loads()
	p, ok := strataProfileFor(m)
	if !ok || p.source != StrataSourceMeasured || p.loads != len(m.Loads) {
		t.Fatalf("profile: ok %v, %+v", ok, p)
	}
	// The fitted constants land on the hand-fitted ones.
	for name, c := range map[string][3]float64{
		"slotMiB":  {p.slotMiB, 1.625, 0.002},
		"mtpBase":  {p.mtpBaseMiB, 893, 15},
		"kvExtra":  {p.kvExtraBytes, 1280, 400},
		"scratch":  {strataScratchAt(p.scratch, 32768), 1740, 10},
		"scratchL": {strataScratchAt(p.scratch, 131072), 2250, 15},
		"maxSlots": {float64(p.maxSlots), 10240, 0},
	} {
		if math.Abs(c[0]-c[1]) > c[2] {
			t.Errorf("%s = %.3f, want %.3f +- %.3f", name, c[0], c[1], c[2])
		}
	}
	for i, l := range m.Loads {
		if i == 1 {
			// The source data's outlier: 196 MiB more unreported buffers than every
			// other 32K run. The median keeps it from moving the fit.
			continue
		}
		if got := predictLoad(m, l); abs(got-l.Slots) > 20 {
			t.Errorf("ctx %d %s mtp %v reserve %d: predicted %d slots, logged %d", l.Ctx, l.Kv, l.MTP, l.ReserveMiB, got, l.Slots)
		}
	}
	if f := StrataFitInfo(m); f.Source != StrataSourceMeasured || f.Loads != 10 || f.Engine != "0.1.74" || f.LastSlots != 8167 {
		t.Errorf("fit info %+v", f)
	}
}

// One load is enough: the seed carries what it cannot measure (the indexer's
// per-token cost, the scratch at longer windows), and the prediction for a
// window it never saw stays close.
func TestFitStrataProfile_OneLoadWithSeed(t *testing.T) {
	m := qwen4Strata()
	all := qwen4Loads()
	m.Loads = all[3:4] // 32K int8 MTP, reserve 1024
	if got := predictLoad(m, all[3]); abs(got-all[3].Slots) > 10 {
		t.Errorf("own load: predicted %d, logged %d", got, all[3].Slots)
	}
	if got := predictLoad(m, all[8]); abs(got-all[8].Slots) > 60 {
		t.Errorf("128K: predicted %d, logged %d", got, all[8].Slots)
	}
}

// A model with no seed is unprofiled until a load, then fitted from it alone.
func TestFitStrataProfile_Unseeded(t *testing.T) {
	m := StrataModel{Name: "other", File: "x.json", Family: "other", BaseModel: "q4", RamKeepGiB: -1}
	l := qwen4Loads()[3]
	if StrataProfiled(m) {
		t.Fatal("profiled with no seed and no loads")
	}
	if f := StrataFitInfo(m); f.Source != "" {
		t.Errorf("fit info with nothing: %+v", f)
	}
	// A load without QM's spawn reading cannot place the weights.
	blind := l
	blind.FreeAtSpawnMiB = 0
	m.Loads = []StrataLoad{blind}
	if StrataProfiled(m) {
		t.Error("profiled from a load with no free-VRAM reading")
	}
	m.Loads = []StrataLoad{l}
	if !StrataProfiled(m) {
		t.Fatal("one load did not profile it")
	}
	if got := predictLoad(m, l); abs(got-l.Slots) > 10 {
		t.Errorf("predicted %d, logged %d", got, l.Slots)
	}
	r := StrataEstimate(m, strataLoadBlock(l), strataLoadBudgetGB(l))
	strataSumWith(t, r, mustProfile(t, m).fixedMiB)
	// The prompt chunk is proportional until a second length is measured.
	if want := 837 * 1.625; math.Abs(r.PromptChunkGB*1024-want) > 12 {
		t.Errorf("chunk = %.0f MiB, want %.0f", r.PromptChunkGB*1024, want)
	}
}

// Loads from an older engine, or from the pack before a rebuild, stop counting.
func TestStrataFitLoads_NewestEngineSamePack(t *testing.T) {
	m := qwen4Strata()
	all := qwen4Loads()
	old := all[0]
	old.Engine = "0.1.73"
	rebuilt := all[1]
	rebuilt.SizeBytes = 123
	m.Loads = []StrataLoad{old, rebuilt, all[2], all[3]}
	if got := strataFitLoads(m); len(got) != 2 || got[0].Slots != all[2].Slots {
		t.Errorf("fit loads: %+v", got)
	}
}

func TestRecordStrataLoad(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	m := qwen4Strata()
	all := qwen4Loads()
	first, err := RecordStrataLoad(gen, m, all[3])
	if err != nil {
		t.Fatal(err)
	}
	// The seed predicted the first load.
	if first.PredictedSlots == 0 || abs(first.PredictedSlots-all[3].Slots) > 60 || first.SizeBytes != m.SizeBytes {
		t.Errorf("first: %+v", first)
	}
	// The same launch shape again replaces it; a new one is added.
	again := all[3]
	again.At = again.At.Add(time.Hour)
	if _, err := RecordStrataLoad(gen, m, again); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordStrataLoad(gen, m, all[8]); err != nil {
		t.Fatal(err)
	}
	got := StrataLoadsFor(gen, m)
	if len(got) != 2 || !got[0].At.Equal(again.At) || got[1].Ctx != 131072 {
		t.Fatalf("stored: %+v", got)
	}
	// What the store holds is what the estimate is fitted from.
	m.Loads = got
	// The newest is the repeat, which the one-load fit before it predicted.
	if f := StrataFitInfo(m); f.Source != StrataSourceMeasured || f.Loads != 2 || f.LastSlots != 9811 || abs(f.LastPredicted-9811) > 5 {
		t.Errorf("fit info %+v", f)
	}
	// A corrupt store is started over, not a wedge.
	if err := os.WriteFile(StrataLoadsPath(gen), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordStrataLoad(gen, m, all[0]); err != nil {
		t.Fatal(err)
	}
	if got := StrataLoadsFor(gen, m); len(got) != 1 {
		t.Errorf("after a corrupt store: %+v", got)
	}
}

func mustProfile(t *testing.T, m StrataModel) strataProfile {
	t.Helper()
	p, ok := strataProfileFor(m)
	if !ok {
		t.Fatal("no profile")
	}
	return p
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func TestParseStrataLoadLog_KvResident(t *testing.T) {
	for _, c := range []struct {
		argv string
		want int
	}{
		{"--max-context 262144 --kv int8 --kv-resident 32768", 32768},
		{"--max-context 262144 --kv int8", 0},
	} {
		l, ok := ParseStrataLoadLog(strataLogFor(c.argv, false, 9000))
		if !ok || l.KvResident != c.want {
			t.Errorf("%q: kvResident %d (ok %v), want %d", c.argv, l.KvResident, ok, c.want)
		}
	}
}
