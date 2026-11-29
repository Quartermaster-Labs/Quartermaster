//go:build !windows

package perf

import "context"

// ReadResidency has no source outside Windows: the counters it reads are
// WDDM's (see ResidencySnapshot).
func ReadResidency(ctx context.Context, topN int) (ResidencySnapshot, bool) {
	return ResidencySnapshot{}, false
}
