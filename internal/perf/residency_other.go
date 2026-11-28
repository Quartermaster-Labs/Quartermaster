//go:build !windows

package perf

import "context"

// ReadResidency has no source outside Windows: the adapter-vs-process gap it
// logs is a WDDM question (see ResidencySnapshot).
func ReadResidency(ctx context.Context, topN int) (ResidencySnapshot, bool) {
	return ResidencySnapshot{}, false
}
