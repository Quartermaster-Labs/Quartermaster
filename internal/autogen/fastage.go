package autogen

// The rdna-boosts llama.cpp fork stages a quantized KV cache for flash
// attention: during prefill on RDNA3/RDNA4 it converts the K/V prefix an
// attention op reads to f16 in a device "staging arena" and runs the f16
// kernel over that, which beats dequantizing per tile. The arena is a raw
// allocation outside the compute-graph reserve (ggml-cuda/fattn-common.cuh:
// "the scratch is deliberately outside the compute-graph reserve"), grown on
// demand as the prefix deepens, and never shrunk. So nothing at load shows it,
// and the measured VRAM credit, taken after a shallow request, cannot see it
// either.
//
// Its size: one f16 copy of each staged operand's prefix, the widest
// attention layer's n_kv_heads x head_dim x 2 B per cell, capped per operand at
// GGML_CUDA_FA_STAGE_MAX_MB (default 512 MiB; 0 = unbounded; an operand over
// the cap is read natively instead). GGML_CUDA_FA_STAGE_CHUNK=<rows> bounds it
// to a ring of that many rows. On Windows every step of its growth ladder
// stays committed to the process (the fork's own comment, issue #138), so the
// footprint is a multiple of the final arena.
//
// Measured 2026-12-19, Muse Glimmer 1.5 30B on r563, q8_0, -c 409600 (2 KV
// heads x 128): a 320k-token prefill grew the process in three steps,
// +65 / +261 / +401 MiB. The last step is the final arena to the MiB
// (2 x 409600 x 256 x 2 B = 400 MiB) and the total is 1.82x it.
//
// QM ships it OFF (faStageDefaultEnv): the fork's own numbers are +1.3% pp at
// 32k and +4.5% at 150k (RDNA4), which on a 24 GB card is not worth the
// 0.7-0.9 GB of window it costs. Opt in by setting the variable on the backend
// row or the model (512 is the fork's default; 0 is unbounded).

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

const (
	// faStageMarker is the arena's own env switch. Its presence in the
	// backend's ggml library is how a staging build is recognised, whatever
	// the registry row is called.
	faStageMarker = "GGML_CUDA_FA_STAGE_MAX_MB"
	// faStageDefaultMiB is the fork's default per-operand cap.
	faStageDefaultMiB = 512
	// faStageRetainWindows is the measured committed footprint over the
	// final arena on WDDM (727 / 400 MiB on the Glimmer run above).
	faStageRetainWindows = 1.82
)

// faStageOff is the value that disables the arena: every operand is over a
// 1 MiB cap, so each reads natively. Not 0, which the fork reads as unbounded.
const faStageOff = faStageMarker + "=1"

// faStageDefaultEnv is the lowest env layer (launchEnv): the arena off for a
// build that has one, nothing for any other. Any row/model value replaces it.
func faStageDefaultEnv(exe string) []string {
	if !stagesFaArena(exe) {
		return nil
	}
	return []string{faStageOff}
}

var faStageScan sync.Map // exe path + dir stamp -> bool

// stagesFaArena reports whether the llama build at exe carries the staging
// arena: the marker string in the exe or in a ggml library beside it (the
// HIP backend is ggml-hip.dll on Windows). Memoized per exe and the sizes and
// mtimes of the files scanned, so a rebuilt backend is re-read.
func stagesFaArena(exe string) bool {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return false
	}
	dir := filepath.Dir(exe)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	var files []string
	var stamp strings.Builder
	stamp.WriteString(exe)
	base := strings.ToLower(filepath.Base(exe))
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		if e.IsDir() || (name != base && !strings.HasPrefix(name, "ggml") && !strings.HasPrefix(name, "libggml")) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, filepath.Join(dir, e.Name()))
		stamp.WriteString("|" + name + ":" + strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10))
	}
	key := stamp.String()
	if v, ok := faStageScan.Load(key); ok {
		return v.(bool)
	}
	found := false
	for _, f := range files {
		if fileContains(f, []byte(faStageMarker)) {
			found = true
			break
		}
	}
	faStageScan.Store(key, found)
	return found
}

// fileContains streams path looking for needle, carrying an overlap across
// chunk edges.
func fileContains(path string, needle []byte) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 4<<20)
	keep := len(needle) - 1
	carry := 0
	for {
		n, err := f.Read(buf[carry:])
		if n > 0 {
			if bytes.Contains(buf[:carry+n], needle) {
				return true
			}
			if carry+n > keep {
				copy(buf, buf[carry+n-keep:carry+n])
				carry = keep
			} else {
				carry += n
			}
		}
		if err == io.EOF || (err != nil && n == 0) {
			return false
		}
	}
}

// faStageCost is the staging arena as the sizer takes it: slopeGB per cell of
// the PER-SLOT window (already x slots, like the KV slope after the callers'
// scaling) until the arena reaches capGB, a constant from there on. Zeros when
// the build does not stage, the KV lives in RAM, or neither operand is
// quantized (an f16 cache needs no conversion).
//
// env is the launch environment (row + model); the per-operand cap and the
// chunked mode are read from it the way the fork reads them.
func faStageCost(exe string, env []string, meta Metadata, kvK, kvV string, kvInRam bool, slots int) (slopeGB, capGB float64) {
	if kvInRam || !stagesFaArena(exe) {
		return 0, 0
	}
	heads := meta.HeadCountKv
	for _, h := range meta.HeadCountKvArr {
		heads = max(heads, h)
	}
	if heads <= 0 {
		return 0, 0
	}
	opBytes := func(kv string, dim int64) float64 {
		// Only an F16 cache skips the conversion; bf16 is staged like a quant.
		if k := strings.ToLower(strings.TrimSpace(kv)); dim <= 0 || k == "" || k == "f16" {
			return 0
		}
		return float64(heads*dim) * 2
	}
	kCell, vCell := opBytes(kvK, meta.KeyLength), opBytes(kvV, meta.ValueLength)
	perCell := kCell + vCell
	if perCell == 0 {
		return 0, 0
	}
	capMiB := faStageDefaultMiB
	chunk := 0
	for _, kv := range env {
		name, val, _ := strings.Cut(kv, "=")
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			continue
		}
		switch strings.TrimSpace(name) {
		case "GGML_CUDA_FA_STAGE_MAX_MB":
			capMiB = n
		case "GGML_CUDA_FA_STAGE_CHUNK":
			chunk = n
		}
	}
	capBytes := -1.0 // unbounded
	if capMiB > 0 {
		c := float64(capMiB) * 1024 * 1024
		capBytes = 0
		for _, op := range []float64{kCell, vCell} {
			if op > 0 {
				capBytes += c
			}
		}
	}
	if chunk > 0 {
		ring := float64(chunk) * perCell
		if capBytes < 0 || ring < capBytes {
			capBytes = ring
		}
	}
	retain := 1.0
	if runtime.GOOS == "windows" {
		retain = faStageRetainWindows
	}
	slopeGB = perCell * float64(max(slots, 1)) * retain / gib
	if capBytes < 0 {
		return slopeGB, 0
	}
	return slopeGB, capBytes * retain / gib
}

// faStageGB is the arena at a sized window: the slope until the cap.
func faStageGB(slopeGB, capGB float64, ctx int) float64 {
	a := slopeGB * float64(ctx)
	if capGB > 0 {
		a = min(a, capGB)
	}
	return a
}
