package autogen

// pinnedbaseline.go learns, per model, how much host memory a HEALTHY load
// really pins, so the post-load demotion check (internal/server/vramdemotion.go)
// stops excusing system memory the process never pins on purpose.
//
// PinnedHostGB is a formula calibrated on Inkling and Qwen3.8, where the
// attention masks are pinned per slot (ctx x ub x 8 B) and dominate. On
// Qwen4-35B-A3B they are not: a healthy whole-GPU load pins ~368 MB at every
// window (the token embedding and little else), while the formula charges 1.2 to
// 2.5 GB. The check subtracts that charge from the process's shared usage, so a
// real 0.5 GB spill (2026-12-06, 2 x 64k: 898 MB shared, prefill 532 t/s
// instead of 3656) read "resident as planned". Over-excusing is not harmless:
// the spill it hid cost 7x prefill.
//
// What is learned is the shared MB of loads the check did NOT flag, filed by the
// formula's own figure for that load. Pinned memory only grows with the window
// and -ub, and the formula grows with them too, so it serves as a monotone index:
//
//   - a load whose formula figure is AT OR BELOW an observed one pins no more
//     than that observation did;
//   - above it, it pins at most the observation plus the formula's growth
//     between the two (the formula's slope is the steepest growth calibrated).
//
// The excuse is the smallest of those bounds and the formula itself. The
// minimum also means an unflagged spill that got recorded is outvoted by the
// next healthy load at the same or a larger figure, instead of poisoning the
// baseline. Only WHOLE-GPU loads are learned: a partial placement's host share
// is dominated by its CPU weights and has its own (deliberately generous) rule.
//
// Only loads checked after a DEEP request are learned (the server's
// demotionMinPromptTokens): pinned usage also grows with how much the first
// request touched, and the minimum would otherwise lock in the reading of a
// one-word warm-up (468 MB) under loads that run at 1.8 GB. Points learned
// before that rule carry no version and are dropped like a stale key.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	// PinnedBaselineName is the store, beside the generate file. Machine-written
	// only, like the VRAM credit store.
	PinnedBaselineName = "pinned-baseline.json"
	// pinnedBaselineMaxPoints caps one model's observations; the oldest go first.
	pinnedBaselineMaxPoints = 8
	// pinnedBaselineVersion is bumped when what a point means changes; an
	// entry of another version is discarded. 2: learned after a deep request.
	pinnedBaselineVersion = 2
)

// PinnedPoint is one healthy load: the formula's pinned figure for it and the
// shared MB it really held.
type PinnedPoint struct {
	FormulaGB  float64   `json:"formulaGB"`
	SharedMB   int       `json:"sharedMB"`
	MeasuredAt time.Time `json:"measuredAt"`
}

// PinnedBaseline is one model's learned observations. Key names the backend
// binary and the model file they were taken with; a new build or a re-downloaded
// file starts the model over.
type PinnedBaseline struct {
	Key     string        `json:"key"`
	Version int           `json:"version,omitempty"`
	Points  []PinnedPoint `json:"points"`
}

var pinnedBaselineMu sync.Mutex

// PinnedBaselinePath is the store for a generate file.
func PinnedBaselinePath(generatePath string) string {
	return filepath.Join(filepath.Dir(generatePath), PinnedBaselineName)
}

// PinnedBaselineKey identifies the inputs pinned memory depends on beyond the
// window: the server binary and the model file, by path, size and mtime. ""
// when either is unknown, which disables learning for that model.
func PinnedBaselineKey(exe, model string) string {
	if exe == "" || model == "" {
		return ""
	}
	h := sha256.New()
	for _, p := range []string{exe, model} {
		fmt.Fprintf(h, "%s\x00", filepath.ToSlash(p))
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(h, "%d\x00%d\x00", fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func loadPinnedBaselines(generatePath string) (map[string]PinnedBaseline, error) {
	b, err := os.ReadFile(PinnedBaselinePath(generatePath))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]PinnedBaseline{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]PinnedBaseline{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func savePinnedBaselines(generatePath string, m map[string]PinnedBaseline) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	p := PinnedBaselinePath(generatePath)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// PinnedExcuseMB is the host memory a whole-GPU load of model, whose formula
// pinned figure is formulaGB, may hold in shared usage without anything being
// demoted. ok is false when nothing usable was learned (no store, no entry, a
// stale key), and the caller keeps the formula.
func PinnedExcuseMB(generatePath, model, key string, formulaGB float64) (mb int, ok bool) {
	if key == "" {
		return 0, false
	}
	pinnedBaselineMu.Lock()
	m, err := loadPinnedBaselines(generatePath)
	pinnedBaselineMu.Unlock()
	if err != nil {
		return 0, false
	}
	e, had := m[model]
	if !had || e.Key != key || e.Version != pinnedBaselineVersion {
		return 0, false
	}
	return pinnedExcuse(e.Points, formulaGB)
}

// pinnedExcuse applies the monotone bound to the learned points.
func pinnedExcuse(points []PinnedPoint, formulaGB float64) (int, bool) {
	if len(points) == 0 {
		return 0, false
	}
	best := int(formulaGB * 1024)
	for _, p := range points {
		b := p.SharedMB
		if formulaGB > p.FormulaGB {
			b += int((formulaGB - p.FormulaGB) * 1024)
		}
		best = min(best, b)
	}
	return max(0, best), true
}

// RecordPinnedBaseline files a load the check did not flag. A point at the same
// formula figure keeps the smaller reading. Reports whether the store changed.
func RecordPinnedBaseline(generatePath, model, key string, formulaGB float64, sharedMB int) (bool, error) {
	if key == "" || model == "" || sharedMB <= 0 {
		return false, nil
	}
	pinnedBaselineMu.Lock()
	defer pinnedBaselineMu.Unlock()
	m, err := loadPinnedBaselines(generatePath)
	if err != nil {
		m = map[string]PinnedBaseline{} // start over rather than wedge on a corrupt file
	}
	e := m[model]
	if e.Key != key || e.Version != pinnedBaselineVersion {
		e = PinnedBaseline{Key: key, Version: pinnedBaselineVersion}
	}
	f := math.Round(formulaGB*100) / 100
	now := time.Now().UTC().Truncate(time.Second)
	found := false
	for i, p := range e.Points {
		if p.FormulaGB != f {
			continue
		}
		found = true
		if sharedMB >= p.SharedMB {
			return false, nil
		}
		e.Points[i] = PinnedPoint{FormulaGB: f, SharedMB: sharedMB, MeasuredAt: now}
	}
	if !found {
		e.Points = append(e.Points, PinnedPoint{FormulaGB: f, SharedMB: sharedMB, MeasuredAt: now})
		if len(e.Points) > pinnedBaselineMaxPoints {
			sort.SliceStable(e.Points, func(i, j int) bool { return e.Points[i].MeasuredAt.After(e.Points[j].MeasuredAt) })
			e.Points = e.Points[:pinnedBaselineMaxPoints]
		}
	}
	sort.SliceStable(e.Points, func(i, j int) bool { return e.Points[i].FormulaGB < e.Points[j].FormulaGB })
	m[model] = e
	return true, savePinnedBaselines(generatePath, m)
}
