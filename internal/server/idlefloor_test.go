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
