package autogen

// strataload.go learns a Strata model's VRAM profile (strataProfile) from its
// own loads, so a model QM has no built-in table for still gets the split VRAM
// bar after it has been loaded once. See strata.md ("Learned profiles").
//
// Each load logs what the engine did with the VRAM it was given: how much was
// free once the weights, KV and MTP head were up ("expert cache auto: N GiB
// free"), how many expert slots it then wrote, what the head took, what a
// prompt chunk borrows and what stayed free at the end. With QM's own free-VRAM
// reading at spawn, those figures pin every constant the estimate needs:
//
//	weights+KV+head = free at spawn - engine free      (fixedMiB, kvExtraBytes)
//	scratch         = engine free - reserve - cache    (scratch points)
//
// The rest comes from the gguf without a load: the fp16 KV per token, the
// recurrent state and the attention layer count (the MTP head's KV share). The
// KV ratio between --kv types is the engine's storage format, not a property of
// the model. A built-in profile (strataProfiles) is a seed: a fitted value
// replaces it, an unmeasured one falls back to it.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// StrataLoadsName is the measurement store, beside the generate file. Machine
// written, like CalibrationName: it records this box's loads, not a preference.
const StrataLoadsName = "strata-loads.json"

// strataLoadsPerModel caps one model's history. Loads that repeat a launch
// shape replace each other, so the cap only bites on a long knob sweep.
const strataLoadsPerModel = 24

const strataMiB = 1024 * 1024

// strataKvRatio is each --kv type's per-token KV cost relative to fp16: int8
// and fp8 store a byte per value plus a scale per 32 values, k8v4 a byte for
// keys and a nibble for values, q4_0 a nibble plus a scale per 32.
var strataKvRatio = map[string]float64{"fp16": 1, "int8": 33.0 / 64, "fp8": 33.0 / 64, "k8v4": 51.0 / 128, "q4_0": 9.0 / 32}

// strataDefaultScratchMiB is the engine's unreported buffers when no load has
// measured them (Qwen4-35B-A3B's figure at a 32K window).
const strataDefaultScratchMiB = 1740

// strataEndMarginMiB is how far above its reserve the engine typically ends
// (60-300 MiB measured). Used only to read the scratch off a load whose cache
// was capped by the expert count, where the reserve did not bind.
const strataEndMarginMiB = 150

// StrataLoad is one load's measurement: the launch shape, what QM saw at spawn
// and what the engine logged.
type StrataLoad struct {
	At time.Time `json:"at"`
	// Engine is the engine version ("0.1.74"); only the newest one is fitted.
	Engine string `json:"engine,omitempty"`
	// SizeBytes is the run config's custom_bytes when recorded: a rebuilt pack is
	// a different model, so its old loads stop counting.
	SizeBytes int64 `json:"sizeBytes,omitempty"`
	// The launch shape, from the engine's own argv.
	Ctx        int    `json:"ctx"`
	Kv         string `json:"kv,omitempty"`
	MTP        bool   `json:"mtp,omitempty"`
	Prefill    int    `json:"prefill,omitempty"`
	ReserveMiB int    `json:"reserveMiB"`
	// Batch is the engine's --batch slot count, 0 for one at a time. A batched
	// load's slot sessions sit between the budget and the cache, so it is kept
	// out of the fit (strataFitLoads).
	Batch int `json:"batch,omitempty"`
	// KvResident is the engine's --kv-resident, 0 when it had none. A load that
	// streamed its K/V (a context past the window) is kept out of the fit too:
	// its KV term is a different line from the one the fit solves.
	KvResident int `json:"kvResident,omitempty"`
	// FreeAtSpawnMiB is QM's free-VRAM reading when it spawned the engine, 0
	// when it had none (then the load fits only the scratch and the slot size).
	FreeAtSpawnMiB float64 `json:"freeAtSpawnMiB,omitempty"`
	// FreeMiB is the engine's free VRAM before the expert cache, Slots and
	// CacheMiB the cache it wrote, MaxSlots every ranked expert.
	FreeMiB  float64 `json:"freeMiB"`
	Slots    int     `json:"slots"`
	CacheMiB float64 `json:"cacheMiB"`
	MaxSlots int     `json:"maxSlots,omitempty"`
	// MtpMiB is the head's VRAM (weights and KV), ChunkSlots the slots a prompt
	// chunk borrows, EndFreeMiB what stayed free with everything loaded.
	MtpMiB     float64 `json:"mtpMiB,omitempty"`
	ChunkSlots int     `json:"chunkSlots,omitempty"`
	EndFreeMiB float64 `json:"endFreeMiB,omitempty"`
	// PredictedSlots is what the profile QM had BEFORE this load predicted for
	// it, 0 when it had none: the editor shows it beside Slots as a self-check.
	PredictedSlots int `json:"predictedSlots,omitempty"`
}

var (
	strataStartedRe = regexp.MustCompile(`engine started: (.*)`)
	strataSessionRe = regexp.MustCompile(`session is up \(engine ([^)\s]+)\)`)
	strataVersionRe = regexp.MustCompile(`[0-9]+(?:\.[0-9]+){2,3}`) // 0.1.74, 0.1.75.1
	strataAutoRe    = regexp.MustCompile(`expert cache auto: ([0-9.]+) GiB free, ([0-9]+) MiB reserved`)
	strataCacheRe   = regexp.MustCompile(`expert cache ([0-9]+) slots, ([0-9.]+) GiB of VRAM`)
	strataPairsRe   = regexp.MustCompile(`: ([0-9]+) ranked pairs`)
	strataMtpLineRe = regexp.MustCompile(`draft layer loaded.*?([0-9.]+) MiB of VRAM`)
	strataChunkRe   = regexp.MustCompile(`prompt path borrows ([0-9]+) \S+ cache slots`)
	strataEndFreeRe = regexp.MustCompile(`([0-9.]+) MiB of VRAM free with everything loaded`)
	strataMtpFlagRe = regexp.MustCompile(`(?:^|\s)--mtp(?:\s|=|$)`)
)

// strataLineFlag reads `--flag v` / `--flag=v` from a logged argv line.
func strataLineFlag(line, flag string) string {
	re := regexp.MustCompile(`(?:^|\s)` + regexp.QuoteMeta(flag) + `(?:\s+|=)(\S+)`)
	if m := re.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
}

// ParseStrataLoadLog reads the newest load from a Strata process's log (the
// text after its last "engine started:" line, since QM's per-model log spans
// respawns). ok is false until the engine has logged its expert cache. A load
// that is still starting parses with EndFreeMiB 0; the caller waits for it.
func ParseStrataLoadLog(text string) (StrataLoad, bool) {
	lines := strings.Split(text, "\n")
	start := -1
	for i, ln := range lines {
		if strings.Contains(ln, "engine started:") {
			start = i
		}
	}
	if start < 0 {
		return StrataLoad{}, false
	}
	var l StrataLoad
	argv := strataStartedRe.FindStringSubmatch(strings.TrimRight(lines[start], "\r"))[1]
	l.Ctx, _ = strconv.Atoi(strataLineFlag(argv, "--max-context"))
	l.Kv = strataLineFlag(argv, "--kv")
	l.MTP = strataMtpFlagRe.MatchString(argv)
	l.Prefill = strataPrefillTokens(strataLineFlag(argv, "--prefill"))
	l.ReserveMiB, _ = strconv.Atoi(strataLineFlag(argv, "--vram-reserve-mib"))
	for _, f := range []string{"--batch", "--slots"} {
		if n, err := strconv.Atoi(strataLineFlag(argv, f)); err == nil && n > 1 {
			l.Batch = n
		}
	}
	l.KvResident, _ = strconv.Atoi(strataLineFlag(argv, "--kv-resident"))
	// The exe sits in a folder named for its version; the session line, when it
	// has come, says so outright.
	if exe, _, _ := strings.Cut(argv, " --"); exe != "" {
		l.Engine = strataVersionRe.FindString(exe)
	}
	f := func(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
	for _, ln := range lines[start+1:] {
		ln = strings.TrimRight(ln, "\r")
		if m := strataSessionRe.FindStringSubmatch(ln); m != nil {
			l.Engine = m[1]
		}
		if m := strataAutoRe.FindStringSubmatch(ln); m != nil {
			l.FreeMiB = f(m[1]) * 1024
			if r, err := strconv.Atoi(m[2]); err == nil {
				l.ReserveMiB = r
			}
		}
		// The last one wins: a cache the engine had to shrink logs its final size.
		if m := strataCacheRe.FindStringSubmatch(ln); m != nil {
			l.Slots, _ = strconv.Atoi(m[1])
			l.CacheMiB = f(m[2]) * 1024
		}
		if m := strataPairsRe.FindStringSubmatch(ln); m != nil {
			l.MaxSlots, _ = strconv.Atoi(m[1])
		}
		if m := strataMtpLineRe.FindStringSubmatch(ln); m != nil {
			l.MtpMiB = f(m[1])
		}
		if m := strataChunkRe.FindStringSubmatch(ln); m != nil {
			l.ChunkSlots, _ = strconv.Atoi(m[1])
		}
		if m := strataEndFreeRe.FindStringSubmatch(ln); m != nil {
			l.EndFreeMiB = f(m[1])
		}
	}
	return l, l.Ctx > 0 && l.FreeMiB > 0 && l.Slots > 0 && l.CacheMiB > 0
}

// StrataLoadsPath is the measurement store for a generate file.
func StrataLoadsPath(generatePath string) string {
	return filepath.Join(filepath.Dir(generatePath), StrataLoadsName)
}

var strataLoadsMu sync.Mutex

// strataLoadKey files a model's loads under the id Strata serves it as.
func strataLoadKey(m StrataModel) string {
	if k := strings.ToLower(strings.TrimSpace(m.Name)); k != "" {
		return k
	}
	return strings.ToLower(filepath.ToSlash(m.File))
}

// LoadStrataLoads reads the store. An absent file is no loads; a corrupt one is
// also no loads, returned with the error so a caller can log it.
func LoadStrataLoads(generatePath string) (map[string][]StrataLoad, error) {
	data, err := os.ReadFile(StrataLoadsPath(generatePath))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var m map[string][]StrataLoad
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", StrataLoadsName, err)
	}
	return m, nil
}

// StrataLoadsFor is m's recorded loads, oldest first.
func StrataLoadsFor(generatePath string, m StrataModel) []StrataLoad {
	all, _ := LoadStrataLoads(generatePath)
	return all[strataLoadKey(m)]
}

// strataLoadBlock is the block a load launched with, as StrataEstimate takes it.
func strataLoadBlock(l StrataLoad) config.StrataConfig {
	sc := config.StrataConfig{MaxContext: l.Ctx, Kv: l.Kv, Parallel: l.Batch, KvResident: l.KvResident}
	if sc.KvResident <= 0 {
		// Recorded with the whole K/V in VRAM: say so, so a run config that
		// streams does not reprice the load.
		sc.KvResident = -1
	}
	if l.Prefill > 0 {
		sc.Prefill = strconv.Itoa(l.Prefill)
	}
	if l.MTP {
		sc.MTP = "on"
	}
	return sc
}

// StrataFillGB is how much of budgetGB the engine will actually fill. The spawn
// reserves max(floor, free - budget) (server strataLiveReserveMiB), so the
// engine gets min(budget, free at spawn - floor): when the desktop already holds
// more than the card's total minus the budget, the floor wins and part of the
// budget is never used. The free reading is the newest recorded load's, since
// what the card has free once QM has evicted for the model belongs to the box,
// not to the launch shape. With no load that has one, budgetGB.
//
// The editor's estimate needs this and the self-check does not: a recorded load
// already carries its exact budget (strataLoadBudgetGB).
func StrataFillGB(m StrataModel, floorMiB int, budgetGB float64) float64 {
	var newest *StrataLoad
	for i := range m.Loads {
		if l := &m.Loads[i]; l.FreeAtSpawnMiB > 0 && (newest == nil || l.At.After(newest.At)) {
			newest = l
		}
	}
	if newest == nil || floorMiB <= 0 {
		return budgetGB
	}
	return math.Min(budgetGB, (newest.FreeAtSpawnMiB-float64(floorMiB))/1024)
}

// strataLoadBudgetGB is the VRAM the engine was left to fill on that load.
func strataLoadBudgetGB(l StrataLoad) float64 {
	return (l.FreeAtSpawnMiB - float64(l.ReserveMiB)) / 1024
}

// strataSameShape is whether two loads launched the same way, so the newer
// replaces the older in the store rather than weighting the fit twice.
func strataSameShape(a, b StrataLoad) bool {
	return a.Engine == b.Engine && a.SizeBytes == b.SizeBytes && a.Ctx == b.Ctx &&
		a.Kv == b.Kv && a.MTP == b.MTP && a.Prefill == b.Prefill && a.Batch == b.Batch &&
		a.KvResident == b.KvResident
}

// RecordStrataLoad files a load for m (whose Loads are ignored: the store is
// read fresh) and returns it with PredictedSlots filled from the profile QM had
// before it, so the caller can log how far off that was.
func RecordStrataLoad(generatePath string, m StrataModel, l StrataLoad) (StrataLoad, error) {
	strataLoadsMu.Lock()
	defer strataLoadsMu.Unlock()
	all, err := LoadStrataLoads(generatePath)
	if err != nil || all == nil {
		all = map[string][]StrataLoad{} // start over rather than wedge on a corrupt file
	}
	key := strataLoadKey(m)
	if l.At.IsZero() {
		l.At = time.Now().UTC().Truncate(time.Second)
	}
	l.SizeBytes = m.SizeBytes
	m.Loads = all[key]
	if l.FreeAtSpawnMiB > 0 {
		if r := StrataEstimate(m, strataLoadBlock(l), strataLoadBudgetGB(l)); r.StrataProfiled {
			l.PredictedSlots = r.ExpertSlots
		}
	}
	kept := slices.DeleteFunc(slices.Clone(all[key]), func(o StrataLoad) bool { return strataSameShape(o, l) })
	kept = append(kept, l)
	if len(kept) > strataLoadsPerModel {
		kept = kept[len(kept)-strataLoadsPerModel:]
	}
	all[key] = kept
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return l, err
	}
	path := StrataLoadsPath(generatePath)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return l, err
	}
	return l, os.Rename(tmp, path)
}

// strataFitLoads is the loads a fit may use: those of the engine version the
// newest load ran (an engine update re-prices its buffers), from this pack, run
// one request at a time. A batched load's slot sessions would read as scratch;
// the estimate charges them from the solo KV model instead.
func strataFitLoads(m StrataModel) []StrataLoad {
	if len(m.Loads) == 0 {
		return nil
	}
	newest := m.Loads[0]
	for _, l := range m.Loads[1:] {
		if !l.At.Before(newest.At) {
			newest = l
		}
	}
	var out []StrataLoad
	for _, l := range m.Loads {
		if l.Engine != newest.Engine || l.Slots <= 0 || l.CacheMiB <= 0 || l.Ctx <= 0 || l.Batch > 1 ||
			(l.KvResident > 0 && l.Ctx > l.KvResident) {
			continue
		}
		if m.SizeBytes > 0 && l.SizeBytes > 0 && l.SizeBytes != m.SizeBytes {
			continue
		}
		out = append(out, l)
	}
	return out
}

// strataFitLine fits y = a + b*x by least squares when x takes two or more
// values; otherwise it holds the slope at slope0. A negative slope is
// unphysical here (every cost grows with the window), so it is held at 0.
func strataFitLine(xs, ys []float64, slope0 float64) (a, b float64) {
	n := float64(len(xs))
	var sx, sy, sxx, sxy float64
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
	}
	b = slope0
	if d := n*sxx - sx*sx; d > 1e-9*n*sxx {
		b = math.Max(0, (n*sxy-sx*sy)/d)
	}
	return (sy - b*sx) / n, b
}

// strataScratchAt is the unreported buffers at ctx: linear between the
// measured windows, flat beyond the first and last.
func strataScratchAt(pts []strataPoint, ctx float64) float64 {
	if len(pts) == 0 {
		return strataDefaultScratchMiB
	}
	if ctx <= pts[0].ctx {
		return pts[0].mib
	}
	for i := 1; i < len(pts); i++ {
		if ctx <= pts[i].ctx {
			lo, hi := pts[i-1], pts[i]
			return lo.mib + (hi.mib-lo.mib)*(ctx-lo.ctx)/(hi.ctx-lo.ctx)
		}
	}
	return pts[len(pts)-1].mib
}

// fitStrataProfile builds m's profile from its loads on top of base (the
// built-in seed, or zero when there is none). ok is false when the loads give
// no way to place the fixed weights and no seed has them either.
func fitStrataProfile(m StrataModel, base strataProfile, seeded bool, loads []StrataLoad) (strataProfile, bool) {
	p := base
	p.source = StrataSourceMeasured
	p.loads = len(loads)
	p.kvBytes = map[string]float64{}
	for k, v := range base.kvBytes {
		p.kvBytes[k] = v
	}
	// What the gguf says needs no load at all.
	if m.Native != "" {
		if meta, err := ReadGgufMetadataCached(m.Native); err == nil {
			if km := GetKvCostModel(meta, "f16", "f16"); km.OK && km.SlopeGB > 0 {
				for t, r := range strataKvRatio {
					p.kvBytes[t] = km.SlopeGB * gib * r
				}
				p.stateMiB = km.ConstGB * 1024
				if km.GlobalLayers > 0 {
					p.mtpShare = 1 / float64(km.GlobalLayers)
				}
			}
			// The gguf's window wins over a seed's: a seed records what was
			// measured, which is not the model's limit (Qwen4 was seeded at the
			// 256K it was benched at; its gguf says 1M).
			if meta.ContextLength > 0 {
				p.trainedCtx = int(meta.ContextLength)
			}
			if meta.ExpertCount > 0 && meta.BlockCount > 0 {
				p.maxSlots = int(meta.ExpertCount * meta.BlockCount)
			}
		}
	}
	kvOf := func(l StrataLoad) float64 {
		if b, ok := p.kvBytes[l.Kv]; ok {
			return b
		}
		return p.kvBytes["int8"] // StrataEstimate's own fallback
	}
	var slotSum float64
	for _, l := range loads {
		slotSum += l.CacheMiB / float64(l.Slots)
		// The engine's ranked pairs: every expert it could cache.
		if l.MaxSlots > 0 {
			p.maxSlots = l.MaxSlots
		}
	}
	p.slotMiB = slotSum / float64(len(loads))

	// The MTP head: weights plus one attention layer's KV, logged outright.
	var xs, ys []float64
	for _, l := range loads {
		if l.MTP && l.MtpMiB > 0 {
			c := float64(l.Ctx)
			xs, ys = append(xs, c), append(ys, l.MtpMiB-c*kvOf(l)*p.mtpShare/strataMiB)
		}
	}
	switch {
	case len(xs) > 0:
		a, b := strataFitLine(xs, ys, p.mtpExtraBytes/strataMiB)
		p.mtpBaseMiB, p.mtpExtraBytes = a, b*strataMiB
	case !seeded && m.MTP != "":
		// Never loaded with the head: its files are the bulk of what it takes.
		p.mtpBaseMiB = dirSizeGB(m.MTP) * 1024
	}

	// Everything resident before the cache: the free VRAM it took.
	xs, ys = nil, nil
	for _, l := range loads {
		if l.FreeAtSpawnMiB <= 0 {
			continue
		}
		c := float64(l.Ctx)
		mtp := 0.0
		if l.MTP {
			mtp = l.MtpMiB
			if mtp <= 0 {
				mtp = p.mtpBaseMiB + c*(kvOf(l)*p.mtpShare+p.mtpExtraBytes)/strataMiB
			}
		}
		xs = append(xs, c)
		ys = append(ys, l.FreeAtSpawnMiB-l.FreeMiB-c*kvOf(l)/strataMiB-p.stateMiB-mtp)
	}
	if len(xs) == 0 && !seeded {
		return strataProfile{}, false
	}
	if len(xs) > 0 {
		a, b := strataFitLine(xs, ys, p.kvExtraBytes/strataMiB)
		p.fixedMiB, p.kvExtraBytes = a, b*strataMiB
	}

	// The unreported buffers: what the engine kept back beyond its reserve.
	byCtx := map[int][]float64{}
	for _, l := range loads {
		var x float64
		switch {
		case p.maxSlots > 0 && l.Slots >= p.maxSlots:
			// Every expert fit, so the reserve did not bind: read it off the end.
			if l.EndFreeMiB <= 0 {
				continue
			}
			x = l.FreeMiB - l.CacheMiB - l.EndFreeMiB + strataEndMarginMiB
		default:
			x = l.FreeMiB - float64(l.ReserveMiB) - l.CacheMiB
		}
		byCtx[l.Ctx] = append(byCtx[l.Ctx], x)
	}
	if len(byCtx) > 0 {
		var pts []strataPoint
		for c, v := range byCtx {
			// The median: one load that met a VRAM neighbour (a desktop app
			// growing mid-load) must not move the window's figure.
			slices.Sort(v)
			med := v[len(v)/2]
			if len(v)%2 == 0 {
				med = (v[len(v)/2-1] + med) / 2
			}
			pts = append(pts, strataPoint{ctx: float64(c), mib: med})
		}
		slices.SortFunc(pts, func(a, b strataPoint) int { return int(a.ctx - b.ctx) })
		// A seed still describes the windows no load has measured.
		lo, hi := pts[0].ctx, pts[len(pts)-1].ctx
		for _, sp := range base.scratch {
			if sp.ctx < lo || sp.ctx > hi {
				pts = append(pts, sp)
			}
		}
		slices.SortFunc(pts, func(a, b strataPoint) int { return int(a.ctx - b.ctx) })
		p.scratch = pts
	}

	// A prompt chunk's borrowed slots, against its length.
	xs, ys = nil, nil
	for _, l := range loads {
		if l.ChunkSlots > 0 && l.Prefill > 0 {
			xs = append(xs, float64(min(l.Prefill, l.Ctx)))
			ys = append(ys, float64(l.ChunkSlots)*p.slotMiB)
		}
	}
	if len(xs) > 0 {
		if seeded {
			p.chunkBaseMiB, p.chunkMiBPerToken = strataFitLine(xs, ys, base.chunkMiBPerToken)
		} else {
			// No seed to borrow a slope from: through the origin until a second
			// chunk length is measured.
			var r float64
			for i := range xs {
				r += ys[i] / xs[i]
			}
			p.chunkBaseMiB, p.chunkMiBPerToken = strataFitLine(xs, ys, r/float64(len(xs)))
		}
	}
	return p, p.slotMiB > 0
}

// StrataSourceMeasured / StrataSourceBuiltin say where a profile came from.
const (
	StrataSourceMeasured = "measured"
	StrataSourceBuiltin  = "builtin"
)

// StrataFit describes the profile behind a model's estimate, for the editor.
type StrataFit struct {
	// Source is StrataSourceMeasured, StrataSourceBuiltin or "" (none).
	Source string `json:"source,omitempty"`
	// Loads is how many loads the fit used, Engine their engine version.
	Loads  int    `json:"loads,omitempty"`
	Engine string `json:"engine,omitempty"`
	// LastSlots / LastPredicted are the newest load's expert slots and what QM
	// predicted for it beforehand (0 when it had no profile yet).
	LastSlots     int       `json:"lastSlots,omitempty"`
	LastPredicted int       `json:"lastPredicted,omitempty"`
	LastAt        time.Time `json:"lastAt,omitzero"`
}

// StrataFitInfo is where m's VRAM model comes from and how its last load
// compared with the prediction.
func StrataFitInfo(m StrataModel) StrataFit {
	p, ok := strataProfileFor(m)
	if !ok {
		return StrataFit{}
	}
	f := StrataFit{Source: p.source, Loads: p.loads}
	if loads := strataFitLoads(m); len(loads) > 0 {
		last := loads[len(loads)-1]
		for _, l := range loads {
			if l.At.After(last.At) {
				last = l
			}
		}
		f.Engine, f.LastSlots, f.LastPredicted, f.LastAt = last.Engine, last.Slots, last.PredictedSlots, last.At
	}
	return f
}
