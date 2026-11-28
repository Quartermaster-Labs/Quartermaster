package autogen

import (
	"math"
	"testing"
)

func TestPinnedHostGB(t *testing.T) {
	meta := Metadata{BlockCount: 64, TokenEmbdGB: 0.5}
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }

	// Whole-model: embedding + masks + remainder. 131072 x 512 x 8 B = 0.5 GiB.
	if got, want := PinnedHostGB(meta, 131072, 512, 99), 0.5+0.5+pinnedBaseGB; !near(got, want) {
		t.Errorf("whole-model = %v, want %v", got, want)
	}
	// No -ub in the argv runs llama's default, not 0.
	if got, want := PinnedHostGB(meta, 131072, 0, 99), PinnedHostGB(meta, 131072, llamaDefaultUb, 99); !near(got, want) {
		t.Errorf("ub 0 = %v, want the default-ub figure %v", got, want)
	}
	// Partial dense: the embedding is already in EstRamGB (denseCost).
	if got, want := PinnedHostGB(meta, 131072, 512, 64), 0.5+pinnedBaseGB; !near(got, want) {
		t.Errorf("partial = %v, want %v (no embedding)", got, want)
	}
	// The masks scale with the window and the batch.
	if a, b := PinnedHostGB(meta, 65536, 1024, 99), PinnedHostGB(meta, 131072, 1024, 99); !near(b-a, 0.5) {
		t.Errorf("doubling 64k at -ub 1024 added %v GB, want 0.5", b-a)
	}
}
