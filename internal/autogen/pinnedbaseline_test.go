package autogen

import (
	"os"
	"path/filepath"
	"testing"
)

// The Qwen4-35B-A3B loads of 2026-12-06: the formula charged 2.5 GB pinned at
// 1 x 128k and 1.2 GB at 2 x 48k, the process held ~350-370 MB either way.
func TestPinnedBaseline_LearnsMinimumAndBoundsByFormula(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	const m, key = "qwen4", "k1"

	if _, ok := PinnedExcuseMB(gen, m, key, 1.5); ok {
		t.Fatal("excuse before anything was learned")
	}
	for _, r := range []struct {
		f  float64
		mb int
	}{{2.5, 399}, {2.5, 368}, {2.5, 380}} {
		if _, err := RecordPinnedBaseline(gen, m, key, r.f, r.mb); err != nil {
			t.Fatal(err)
		}
	}
	// 2 x 64k (formula 1.5) sits below the 2.5 observation: it pins no more.
	if mb, ok := PinnedExcuseMB(gen, m, key, 1.5); !ok || mb != 368 {
		t.Fatalf("excuse at 1.5 = %d, %v; want 368 (min reading at 2.5)", mb, ok)
	}
	// Above every observation: the reading plus the formula's growth, never
	// more than the formula itself.
	if mb, _ := PinnedExcuseMB(gen, m, key, 3.0); mb != 368+512 {
		t.Fatalf("excuse at 3.0 = %d, want %d", mb, 368+512)
	}
	if mb, _ := PinnedExcuseMB(gen, m, key, 0.2); mb != 204 {
		t.Fatalf("excuse at 0.2 = %d, want the formula 204", mb)
	}
	// Another key (new backend build): nothing learned for it.
	if _, ok := PinnedExcuseMB(gen, m, "k2", 1.5); ok {
		t.Fatal("stale key still excused")
	}
	// Recording under the new key starts the model over.
	if _, err := RecordPinnedBaseline(gen, m, "k2", 1.2, 900); err != nil {
		t.Fatal(err)
	}
	if mb, ok := PinnedExcuseMB(gen, m, "k2", 1.2); !ok || mb != 900 {
		t.Fatalf("new key excuse = %d, %v; want 900", mb, ok)
	}
	if _, ok := PinnedExcuseMB(gen, m, key, 1.2); ok {
		t.Fatal("old key survived a key change")
	}
}

// An unflagged spill recorded as a baseline is outvoted by the next healthy
// load at the same or a larger formula figure.
func TestPinnedBaseline_SpillOutvoted(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	_, _ = RecordPinnedBaseline(gen, "m", "k", 1.5, 898)
	if mb, _ := PinnedExcuseMB(gen, "m", "k", 1.5); mb != 898 {
		t.Fatalf("got %d", mb)
	}
	_, _ = RecordPinnedBaseline(gen, "m", "k", 2.5, 368)
	if mb, _ := PinnedExcuseMB(gen, "m", "k", 1.5); mb != 368 {
		t.Fatalf("spill not outvoted: %d", mb)
	}
}

func TestPinnedBaseline_CapsPoints(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	for i := range pinnedBaselineMaxPoints + 3 {
		if _, err := RecordPinnedBaseline(gen, "m", "k", float64(i)/10, 400+i); err != nil {
			t.Fatal(err)
		}
	}
	all, err := loadPinnedBaselines(gen)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(all["m"].Points); n != pinnedBaselineMaxPoints {
		t.Fatalf("kept %d points, want %d", n, pinnedBaselineMaxPoints)
	}
}

func TestPinnedBaseline_NoKeyNoLearning(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	if changed, _ := RecordPinnedBaseline(gen, "m", "", 1, 400); changed {
		t.Fatal("learned without a key")
	}
	if PinnedBaselineKey("", "x.gguf") != "" || PinnedBaselineKey("srv", "") != "" {
		t.Fatal("key from a missing part")
	}
}

// A store written before the deep-request rule holds shallow readings (the IQ3
// 2-slot's 373 to 469 MB after "hi", against 1.8 GB at work). It must read as
// nothing learned, and the next record must replace it, not merge into it: the
// minimum would keep the shallow point forever.
func TestPinnedBaseline_UnversionedStoreDiscarded(t *testing.T) {
	gen := filepath.Join(t.TempDir(), "generate.yaml")
	old := `{"m": {"key": "k", "points": [{"formulaGB": 1.71, "sharedMB": 373, "measuredAt": "2026-12-07T14:37:21Z"}]}}`
	if err := os.WriteFile(PinnedBaselinePath(gen), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := PinnedExcuseMB(gen, "m", "k", 1.71); ok {
		t.Fatal("pre-rule points still excused")
	}
	if _, err := RecordPinnedBaseline(gen, "m", "k", 1.71, 1500); err != nil {
		t.Fatal(err)
	}
	if mb, ok := PinnedExcuseMB(gen, "m", "k", 1.71); !ok || mb != 1500 {
		t.Fatalf("excuse = %d, %v; want the new 1500 reading alone", mb, ok)
	}
}
