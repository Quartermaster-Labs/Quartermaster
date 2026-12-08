package server

import "testing"

func TestServer_idleFloorSample(t *testing.T) {
	cases := []struct {
		name        string
		used, stray int64
		want        int64
		wantOK      bool
	}{
		{"no stray", 1729, 0, 1729, true},
		// The 2026-12-08 reading: an outside llama-server held 21025 MB of a
		// 22926 MB adapter reading; the desktop's share is the rest.
		{"stray subtracted", 22926, 21025, 1901, true},
		{"stray covers the reading", 20000, 21025, 0, false},
		{"nothing used", 0, 0, 0, false},
	}
	for _, c := range cases {
		got, ok := idleFloorSample(c.used, c.stray)
		if got != c.want && c.wantOK || ok != c.wantOK {
			t.Errorf("%s: idleFloorSample(%d, %d) = %d, %v; want %d, %v", c.name, c.used, c.stray, got, ok, c.want, c.wantOK)
		}
	}
}

func TestServer_liveShortGB(t *testing.T) {
	// 2026-12-08: a 20.6 GB model, 22.3 GB of card room, another session's
	// llama-server holding 21025 MB. Free is ~1.8 GB, short by ~18.8.
	short, free := liveShortGB(20.6, 22.3, 21025)
	if free < 1.7 || free > 1.9 || short < 18.7 || short > 18.9 {
		t.Errorf("stray holding the card: short %.2f free %.2f", short, free)
	}
	// Nothing else on the card: fits.
	if short, free := liveShortGB(20.6, 22.3, 0); short != 0 || free != 22.3 {
		t.Errorf("idle card: short %.2f free %.2f", short, free)
	}
	// Within the slack: not reported.
	if short, _ := liveShortGB(20.6, 22.3, 1800); short != 0 {
		t.Errorf("0.1 GB over is inside the slack, got short %.2f", short)
	}
	// Others hold more than the room: free clamps to 0.
	if short, free := liveShortGB(5, 22.3, 30000); free != 0 || short != 5 {
		t.Errorf("over-full card: short %.2f free %.2f", short, free)
	}
}
