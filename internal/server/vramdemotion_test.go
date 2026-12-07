package server

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
)

// The two loads measured on 2026-11-19 (27B, est 19.52 GB): the demoted one and
// the healthy one after a reboot, plus the over-estimate case that must not
// look like a demotion.
func TestDemotion_DemotedMB(t *testing.T) {
	cases := []struct {
		name     string
		est, ram float64
		ded, sh  int
		want     int
		reported bool
	}{
		{"demoted at load", 19.52, 0, 18063, 2765, 1925, true},
		{"healthy: estimate a little high, under the floor", 19.52, 0, 19808, 922, 180, false},
		{"estimate too high, nothing in shared", 12.0, 0, 1200, 300, 300, false},
		{"loaded MORE than estimated", 10.0, 0, 11000, 900, 0, false},
		// 2026-11-20, dense 27B q4_k_p partially offloaded: shared is the
		// baseline plus the CPU layers' pinned weights, not a demotion. Before
		// the host share was netted out these read 2025/1901/1993 MB demoted.
		{"partial -ngl 56: CPU layers in shared", 18.3, 3.0, 16714, 3344, 272, false},
		{"partial -ngl 50: CPU layers in shared", 16.3, 5.0, 14790, 4760, 0, false},
		{"partial -ngl 52: CPU layers in shared", 16.9, 4.34, 15313, 4290, 0, false},
		// A real demotion on a partial load still shows past the planned share.
		{"partial load, also demoted", 16.0, 2.0, 14000, 4100, 2052, true},
	}
	for _, c := range cases {
		got := demotedMB(c.est, c.ram, c.ded, c.sh)
		if got != c.want {
			t.Errorf("%s: demotedMB = %d, want %d", c.name, got, c.want)
		}
		if (got >= demotionFloorMB) != c.reported {
			t.Errorf("%s: reported = %v, want %v", c.name, got >= demotionFloorMB, c.reported)
		}
	}
}

// Every load the check flagged on an RX 7900 XTX between 2026-11-23 and 11-28,
// plus the healthy Inkling at 208k that passed by 62 MB. All were whole-model
// placements (-ngl 99, nothing in host by plan). Only the Inkling at 192k was a
// real spill (prefill measured slow); the rest benchmarked at full speed, and
// their shared usage is token_embd plus the host-side attention masks.
func TestDemotion_PinnedHostShareIsNotADemotion(t *testing.T) {
	const gib = 1024.0
	inkling := autogen.Metadata{BlockCount: 24, TokenEmbdGB: 469 / gib}
	gsq := autogen.Metadata{BlockCount: 64, TokenEmbdGB: 388 / gib}
	swift := autogen.Metadata{BlockCount: 64, TokenEmbdGB: 644 / gib}
	// Qwen4-35B-A3B, -ub 2048, 2026-12-06. ctx is the PER-SLOT window: the 2 x
	// 128k load spilled 3 GB (decode -22%), and charging its masks at the 256k
	// total excused 4.5 GB as pinned, so it read as resident as planned.
	qwen4 := autogen.Metadata{BlockCount: 40, TokenEmbdGB: 384 / gib}
	cases := []struct {
		name     string
		meta     autogen.Metadata
		ctx, ub  int
		est      float64
		ded, sh  int
		reported bool
	}{
		{"inkling 192k: real spill", inkling, 192512, 1024, 20.6, 18332, 3906, true},
		{"inkling 64k", inkling, 65536, 1024, 18.6, 17156, 982, false},
		{"inkling 208k", inkling, 212992, 1024, 21.0, 21054, 1846, false},
		{"swift 128k", swift, 131072, 512, 21.9, 21581, 1314, false},
		{"swift 100k", swift, 102400, 512, 20.9, 20287, 1230, false},
		{"gsq 112k", gsq, 114688, 512, 18.2, 17762, 1003, false},
		{"gsq 112k again", gsq, 114688, 512, 18.2, 17948, 1004, false},
		{"gsq 108k", gsq, 110592, 512, 18.1, 18024, 992, false},
		{"gsq 104k", gsq, 106496, 512, 18.0, 17392, 980, false},
		{"gsq 92k", gsq, 94208, 512, 17.5, 17246, 810, false},
		{"qwen4 2x128k: real spill", qwen4, 131072, 2048, 23.9, 20625, 3090, true},
		{"qwen4 1x128k", qwen4, 131072, 2048, 22.6, 21445, 368, false},
		{"qwen4 1x128k est 22.1", qwen4, 131072, 2048, 22.1, 21741, 399, false},
	}
	for _, c := range cases {
		host := autogen.PinnedHostGB(c.meta, c.ctx, c.ub, 99)
		got := demotedMB(c.est, host, c.ded, c.sh)
		if (got >= demotionFloorMB) != c.reported {
			t.Errorf("%s: demotedMB = %d (pinned %.2f GB), reported = %v, want %v", c.name, got, host, got >= demotionFloorMB, c.reported)
		}
	}
	// The spill is still sized near what it was, so the next load holds back
	// enough: 2762 MB short, ~1.8 GB past the pinned share.
	if got := demotedMB(20.6, autogen.PinnedHostGB(inkling, 192512, 1024, 99), 18332, 3906); got < 1700 {
		t.Errorf("real spill sized %d MB, want >= 1700", got)
	}
}

// A pinned placement with a chosen window launches as written whatever the
// guard thinks, so its demotion is reported but holds nothing back: the
// editor would otherwise promise a smaller next launch that never comes.
func TestDemotion_FixedPlanEarnsNoPenalty(t *testing.T) {
	d := newDemotionTracker()
	const m = "qwen4"
	d.planned(m, 24.1, 0, 2.5, 21.6, true, "")
	if !d.measured(m, 600) {
		t.Error("a demotion must report a visible change")
	}
	if got := d.liveMB(m); got != 600 {
		t.Errorf("liveMB = %d, want 600", got)
	}
	if p := d.penaltyGB(m, 21.6); p != 0 {
		t.Errorf("fixed plan earned penalty %.2f, want 0", p)
	}
	if !d.liveFixed(m) {
		t.Error("liveFixed = false, want the card told a reload cannot help")
	}
	if !strings.Contains(demotionAdvice(true), "pinned") || strings.Contains(demotionAdvice(true), "holds back") {
		t.Errorf("fixed advice = %q, want the knobs, not a hold-back", demotionAdvice(true))
	}
}

func TestDemotion_PenaltyAccumulatesAndRetires(t *testing.T) {
	d := newDemotionTracker()
	const m = "qwen"

	d.planned(m, 19.5, 0, 0, 20.6, false, "")
	if d.measured(m, 0) {
		t.Error("a clean first load changed nothing visible, want changed=false")
	}
	if p := d.penaltyGB(m, 20.6); p != 0 {
		t.Fatalf("clean load left penalty %.2f, want 0", p)
	}

	d.planned(m, 19.5, 0, 0, 20.6, false, "")
	if !d.measured(m, 1024) {
		t.Error("a demotion must report a visible change")
	}
	if got := d.liveMB(m); got != 1024 {
		t.Errorf("liveMB = %d, want 1024", got)
	}
	if p := d.penaltyGB(m, 20.6); p != 1 {
		t.Fatalf("penalty = %.2f, want 1.0", p)
	}

	// The held-back reload demoted again: hold back more, not the same.
	d.planned(m, 18.5, 0, 0, 20.6, false, "")
	d.measured(m, 512)
	if p := d.penaltyGB(m, 20.6); p != 1.5 {
		t.Fatalf("penalty after a second demotion = %.2f, want 1.5", p)
	}

	if !d.stopped(m) || d.liveMB(m) != 0 {
		t.Error("stop must clear the running figure")
	}
	if p := d.penaltyGB(m, 21.0); p != 1.5 {
		t.Errorf("penalty must survive a stop and a small rise in free; got %.2f", p)
	}
	// Free rose by at least the held-back amount: whatever pinned it is gone.
	if p := d.penaltyGB(m, 22.1); p != 0 {
		t.Errorf("penalty must retire once free rises by its size; got %.2f", p)
	}
	if p := d.penaltyGB(m, 20.6); p != 0 {
		t.Errorf("a retired penalty must stay retired; got %.2f", p)
	}
}

// A process is checked once, on its first generating request; a stop before
// that request cancels the check.
func TestDemotion_ArmTakeOnce(t *testing.T) {
	d := newDemotionTracker()
	if d.take("m") {
		t.Error("never-ready model must not be checked")
	}
	d.arm("m")
	if !d.take("m") {
		t.Error("first request after ready must run the check")
	}
	if d.take("m") {
		t.Error("second request must not run it again")
	}
	d.arm("m")
	d.stopped("m")
	if d.take("m") {
		t.Error("a stop must cancel an owed check")
	}
}

// Every reader used outside WireDynamicOffload must cope with no tracker.
func TestDemotion_NilSafe(t *testing.T) {
	var d *demotionTracker
	d.planned("m", 1, 0, 0, 1, false, "")
	if gb, _ := d.heldBack("m", 1, true); gb != 0 {
		t.Error("nil tracker must hold nothing back")
	}
	if d.penaltyGB("m", 1) != 0 || d.liveMB("m") != 0 || d.stopped("m") {
		t.Error("nil tracker must read as empty")
	}
}

// heldBack is what the config editor previews: the same answer penaltyGB gives
// the next spawn, without retiring the penalty as a side effect of a GET.
func TestDemotion_HeldBackPeeksWithoutRetiring(t *testing.T) {
	d := newDemotionTracker()
	const m = "inkling"
	if gb, _ := d.heldBack(m, 21.9, true); gb != 0 {
		t.Fatalf("no demotion yet, held back %.2f", gb)
	}
	d.planned(m, 21.5, 0, 0, 21.8, false, "")
	d.measured(m, 2765)
	gb, at := d.heldBack(m, 21.9, true)
	if gb < 2.69 || gb > 2.71 || at != 21.8 {
		t.Fatalf("heldBack = (%.2f, %.1f), want (2.70, 21.8)", gb, at)
	}
	// A reading that would retire it reports nothing, but leaves it in place
	// for penaltyGB to retire at the real spawn.
	if gb, _ := d.heldBack(m, 24.6, true); gb != 0 {
		t.Errorf("a retiring reading must preview no hold-back, got %.2f", gb)
	}
	if gb, _ := d.heldBack(m, 21.9, true); gb == 0 {
		t.Error("heldBack retired the penalty")
	}
	// No telemetry: the penalty cannot be judged retired, so it still applies.
	if gb, _ := d.heldBack(m, 0, false); gb == 0 {
		t.Error("no free reading must not hide the penalty")
	}
}

// The calibration rides on the plan planned recorded, and is replaced with it:
// a respawn of an entry without a key must not inherit the old key.
func TestDemotion_CalibrateAttachesToThePlan(t *testing.T) {
	d := newDemotionTracker()
	d.calibrate("m", "k", 1, 0.5) // no plan yet: nothing to attach to
	if _, ok := d.plan("m"); ok {
		t.Fatal("calibrate created a plan")
	}
	d.planned("m", 21.8, 0, 0, 22.1, false, "")
	d.calibrate("m", "k", 1, 0.5)
	p, _ := d.plan("m")
	if p.calibKey != "k" || p.creditGB != 1 || p.headroomGB != 0.5 || p.vramGB != 21.8 {
		t.Fatalf("plan = %+v", p)
	}
	d.planned("m", 21.8, 0, 0, 22.1, false, "")
	if p, _ := d.plan("m"); p.calibKey != "" {
		t.Fatalf("a new spawn kept the old calibration: %+v", p)
	}
	var nilD *demotionTracker
	nilD.calibrate("m", "k", 1, 0.5)
}

// The editor warns when a plan runs past the card itself, measured on the
// Qwen4-35B-A3B that spilled 3 GB at a pinned 2 x 128k: 24516 MB card, 2307 MB
// idle floor, 0.5 GB headroom, 0.75 GB credit. The healthy 1 x 128k stays quiet
// although it is 1.6 GB over its 21 GB targetVramGB.
func TestOverCardGB(t *testing.T) {
	if over, room := overCardGB(22.6, 0.5, 0.75, 24516, 2307); over != 0 || room < 21.6 || room > 21.7 {
		t.Errorf("1 x 128k: over %.2f room %.2f, want 0 over ~21.7", over, room)
	}
	if over, _ := overCardGB(24.12, 0.5, 0.75, 24516, 2307); over < 1 || over > 1.3 {
		t.Errorf("2 x 128k: over %.2f, want ~1.2", over)
	}
	if over, room := overCardGB(30, 0.5, 0, 24516, 0); over != 0 || room != 0 {
		t.Errorf("no idle floor yet: over %.2f room %.2f, want 0 0", over, room)
	}
}

// The spill the formula hid (2026-12-06, Qwen4 2 x 64k): 21011 MB in VRAM,
// 898 MB shared against a 22.8 GB estimate and 1.5 GB of formula pinning read
// "resident as planned". With the 368 MB a healthy load of the model pins
// learned, the same reading flags 530 MB; the healthy loads stay quiet.
func TestDemotion_LearnedPinnedBaselineCatchesHiddenSpill(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	s := &Server{autogen: &AutogenAdmin{GeneratePath: gen}}
	plan := spawnPlan{vramGB: 22.8, pinnedGB: 1.5, baselineKey: "k"}

	pinned, floor, learned := s.pinnedExcuse("qwen4", plan)
	if learned || floor != demotionFloorMB {
		t.Fatalf("learned before any load: %v %v", pinned, learned)
	}
	if mb := demotedMB(plan.vramGB, plan.ramGB+pinned, 21011, 898); mb >= floor {
		t.Fatalf("formula should hide this spill (that is the bug), got %d", mb)
	}

	// A healthy 1 x 128k load (formula 2.5 GB) is learned.
	s.recordPinnedBaseline("qwen4", spawnPlan{vramGB: 22.6, pinnedGB: 2.5, baselineKey: "k"}, 368)

	pinned, floor, learned = s.pinnedExcuse("qwen4", plan)
	if !learned || floor != demotionLearnedFloorMB {
		t.Fatalf("baseline not used: %v %v %v", pinned, floor, learned)
	}
	if mb := demotedMB(plan.vramGB, plan.ramGB+pinned, 21011, 898); mb != 530 {
		t.Fatalf("spill = %d MB, want 530", mb)
	}
	// 2 x 48k healthy (formula 1.2): 367 MB shared stays under the floor.
	p48 := spawnPlan{vramGB: 22.5, pinnedGB: 1.2, baselineKey: "k"}
	pinned, floor, _ = s.pinnedExcuse("qwen4", p48)
	if mb := demotedMB(p48.vramGB, pinned, 21067, 367); mb >= floor {
		t.Fatalf("healthy 2 x 48k flagged: %d", mb)
	}
	// A partial placement never uses (or feeds) the baseline.
	part := spawnPlan{vramGB: 20, ramGB: 3, pinnedGB: 1.5, baselineKey: "k"}
	if _, _, learned := s.pinnedExcuse("qwen4", part); learned {
		t.Fatal("partial load used the whole-GPU baseline")
	}
}

// The check waits for a request that processed a real prompt: a warm-up "hi"
// leaves a shallow footprint (468 MB shared on the IQ3 2-slot, against 1.8 GB
// after a 25k-token turn), and a turn served from cache touched little more.
func TestDemotion_OnlyDeepRequestsTrigger(t *testing.T) {
	for _, c := range []struct {
		tok  TokenMetrics
		want bool
	}{
		{TokenMetrics{InputTokens: 23, OutputTokens: 40}, false},
		{TokenMetrics{InputTokens: 900, CachedTokens: 80000, OutputTokens: 300}, false},
		{TokenMetrics{InputTokens: demotionMinPromptTokens}, true},
		{TokenMetrics{InputTokens: 25000, OutputTokens: 1}, true},
	} {
		if got := deepEnoughForDemotionCheck(c.tok); got != c.want {
			t.Errorf("%+v: got %v, want %v", c.tok, got, c.want)
		}
	}
}
