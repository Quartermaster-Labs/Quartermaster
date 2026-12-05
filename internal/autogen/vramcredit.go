package autogen

// vramcredit.go closes the loop between the VRAM estimate and what a load
// really holds. The estimate is a model: compute buffer, drafter graph,
// checkpoints, runtime constant, each priced from formulas that run high on
// some builds and arches. A high estimate costs real speed on a tight card,
// because generate spills expert layers (or a dense layer) to cover memory the
// process never allocates: Qwen4-35B-A3B was baked at --n-cpu-moe 4 against an
// estimate 0.9 GB above its measured footprint, and ran -20% decode for it.
//
// The post-load VRAM check (internal/server/vramdemotion.go) already measures
// every llama load's dedicated VRAM. This file turns that measurement into a
// per-model CREDIT: how far the estimate is known to overshoot, kept beside the
// sidecar and fed back into the next generate. It is two-way: a later load that
// measures less overshoot lowers the credit, and a load that was DEMOTED into
// system memory wipes it, so a credit can never keep a model over the line.
//
// The credit is applied as negative per-profile overhead, in generate AND in
// the spawn guard. Generate has to apply it, because the guard only ever
// offloads MORE than the baked plan and so can never undo a spill generate
// baked. The guard has to apply the same credit, or it would re-place the
// credited plan against the uncredited estimate and spill it right back.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	// CalibrationName is the credit store, beside the generate file and its
	// sidecar. Machine-written only: it describes this box's measurements, not
	// a preference, so it is kept out of the sidecar the UI edits.
	CalibrationName = "vram-calibration.json"

	// vramCreditStepGB quantizes a credit, and is also the hysteresis: a new
	// measurement must move the raw overshoot by at least this much before the
	// stored credit changes. Every change regenerates the config, and the
	// per-process counters wobble by tens of MB from load to load.
	vramCreditStepGB = 0.25
	// vramCreditMaxGB caps one model's credit. A larger gap means the estimate
	// is wrong in a way worth fixing in the formulas, not papering over, and
	// the cap bounds the damage if a measurement ever caught a footprint that
	// was not fully committed yet.
	vramCreditMaxGB = 1.5
	// vramCreditSlackGB is left unclaimed on top of vramOverheadGB. The check
	// runs once, after the first generating request; anything committed later
	// in the process's life (a longer prompt's graph reuse, driver-side growth)
	// is not in that reading.
	vramCreditSlackGB = 0.25
)

// VramCredit is one model's stored calibration.
type VramCredit struct {
	// Key is the calibrationKey of the inputs the measurement was taken under.
	// A credit whose key no longer matches (new backend build, new tuning, new
	// model file, new generator version) is ignored and overwritten.
	Key string `json:"key"`
	// GB is the credit: VRAM the estimate overshoots by, beyond the headroom
	// and slack, in vramCreditStepGB steps.
	GB float64 `json:"gb"`
	// Evidence, for a human reading the file: the uncredited estimate and the
	// dedicated VRAM the load measured.
	EstGB      float64   `json:"estGB,omitempty"`
	VramMB     int       `json:"vramMB,omitempty"`
	MeasuredAt time.Time `json:"measuredAt"`
}

// CalibrationPath is the credit store for a generate file.
func CalibrationPath(generatePath string) string {
	return filepath.Join(filepath.Dir(generatePath), CalibrationName)
}

// vramCreditMu serializes read-modify-write of the store within this process.
var vramCreditMu sync.Mutex

// LoadVramCredits reads the store. An absent file is no credits. A corrupt one
// is also no credits, returned with the error so a caller can log it: a credit
// is an optimization, and a bad file must never block config generation.
func LoadVramCredits(generatePath string) (map[string]VramCredit, error) {
	data, err := os.ReadFile(CalibrationPath(generatePath))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var m map[string]VramCredit
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", CalibrationName, err)
	}
	return m, nil
}

func saveVramCredits(generatePath string, m map[string]VramCredit) error {
	path := CalibrationPath(generatePath)
	if len(m) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// RawVramCredit is the unquantized overshoot one load measured: the
// uncredited estimate, minus the safety headroom the estimate deliberately
// carries (the process never allocates it), minus the slack, minus what the
// process really holds. Negative when the estimate ran LOW.
func RawVramCredit(rawEstGB, headroomGB float64, dedicatedMB int) float64 {
	return rawEstGB - headroomGB - vramCreditSlackGB - float64(dedicatedMB)/1024
}

// quantizeVramCredit clamps a raw overshoot to [0, max] and floors it to a step.
func quantizeVramCredit(raw float64) float64 {
	if raw <= 0 {
		return 0
	}
	return min(math.Floor(raw/vramCreditStepGB)*vramCreditStepGB, vramCreditMaxGB)
}

// VramCreditMeasurement is one post-load reading, as UpdateVramCredit takes it.
type VramCreditMeasurement struct {
	Model    string
	Key      string
	RawEstGB float64 // the estimate WITHOUT any credit applied
	Headroom float64 // vramOverheadGB the estimate carries
	VramMB   int     // the process's dedicated VRAM
	Demoted  bool    // the check found part of the load in system memory
}

// UpdateVramCredit files a measurement and reports the credit before and after.
// changed is true only when the stored credit moved, which is the caller's cue
// to regenerate. A demotion wipes the credit; otherwise the credit follows the
// measurement, held still until the raw overshoot moves by a full step.
func UpdateVramCredit(generatePath string, ms VramCreditMeasurement) (prev, next float64, changed bool, err error) {
	if ms.Key == "" || ms.Model == "" {
		return 0, 0, false, nil
	}
	vramCreditMu.Lock()
	defer vramCreditMu.Unlock()
	m, err := LoadVramCredits(generatePath)
	if err != nil {
		m = nil // start over rather than wedge on a corrupt file
	}
	if m == nil {
		m = map[string]VramCredit{}
	}
	cur, had := m[ms.Model]
	if had && cur.Key == ms.Key {
		prev = cur.GB
	}
	next = prev
	switch {
	case ms.Demoted:
		next = 0
	default:
		raw := RawVramCredit(ms.RawEstGB, ms.Headroom, ms.VramMB)
		if math.Abs(raw-prev) >= vramCreditStepGB {
			next = quantizeVramCredit(raw)
		}
	}
	// A stale entry (old key) is dropped whatever the reading says.
	stale := had && cur.Key != ms.Key
	if next == prev && !stale {
		return prev, next, false, nil
	}
	if next == 0 {
		delete(m, ms.Model)
	} else {
		m[ms.Model] = VramCredit{
			Key: ms.Key, GB: next,
			EstGB: math.Round(ms.RawEstGB*100) / 100, VramMB: ms.VramMB,
			MeasuredAt: time.Now().UTC().Truncate(time.Second),
		}
	}
	if err := saveVramCredits(generatePath, m); err != nil {
		return prev, prev, false, err
	}
	return prev, next, next != prev, nil
}

// vramCreditFor is the credit generate applies to profile name under key: the
// stored one when its key matches, else 0.
func (s Settings) vramCreditFor(name, key string) float64 {
	if key == "" {
		return 0
	}
	if c, ok := s.vramCredits[name]; ok && c.Key == key {
		return c.GB
	}
	return 0
}

// vramCreditHashInput folds the credits into the inputs hash, so a credit that
// changes regenerates the config. Only what generate reads (model, key, GB),
// in a stable order: the evidence fields never cause a regen.
func vramCreditHashInput(m map[string]VramCredit) []byte {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []byte
	for _, n := range names {
		out = fmt.Appendf(out, "%s\x00%s\x00%g\x00", n, m[n].Key, m[n].GB)
	}
	return out
}

// calibrationKey names the inputs a profile's estimate error depends on: the
// generator version (the formulas), the backend binary (its buffer sizes), the
// model file, the compute-buffer factor, the model's whole override (every
// pin and variant) and the profile name (tier, variant, vision twin). The
// budget is deliberately NOT in it: autoVram re-reads it each boot, and the
// overshoot is a property of the estimate, not of how much card was free.
func calibrationKey(s Settings, row GgufRow, ov *Override, profName string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", genVersion, profName)
	for _, p := range []string{s.ServerExe, row.FullPath} {
		fmt.Fprintf(h, "%s\x00", filepath.ToSlash(p))
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(h, "%d\x00%d\x00", fi.Size(), fi.ModTime().UnixNano())
		}
	}
	fmt.Fprintf(h, "%g\x00", s.ComputeBufFactor)
	if ov != nil {
		if b, err := json.Marshal(ov); err == nil {
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
