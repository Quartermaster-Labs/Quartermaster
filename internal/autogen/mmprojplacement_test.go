package autogen

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hybridRow is a small dense model with a projector, fully on the GPU.
func hybridRow(t *testing.T) (GgufRow, Metadata, string) {
	t.Helper()
	dir := t.TempDir()
	writeStub(t, dir, "m.gguf", 1024)
	writeStub(t, dir, "mmproj.gguf", 1<<30)
	meta := Metadata{Architecture: "llama", BlockCount: 32, HeadCountKv: 8,
		KeyLength: 128, ValueLength: 128, FileSizeGB: 4, ContextLength: 8192}
	mm := filepath.Join(dir, "mmproj.gguf")
	row := GgufRow{ID: "m", FullPath: filepath.Join(dir, "m.gguf"), MmprojPath: mm, MmprojSizeGB: 1}
	return row, meta, mm
}

// emitHybrid emits every profile of the model and returns its YAML blocks by id.
func emitHybrid(t *testing.T, exe string, ov Override, logf func(string)) map[string]string {
	t.Helper()
	row, meta, _ := hybridRow(t)
	cacheMeta(t, row.FullPath, meta)
	s := Settings{ServerExe: exe, TargetVramGB: 40, VramOverheadGB: 1, ComputeBufFactor: 1, VisionOverheadGB: 1}
	s.applyDefaults()
	s.ServerExe, s.logf = exe, logf
	var b strings.Builder
	var emitted []string
	if err := emitModel(&b, s, GenerateFile{Settings: s}, row, &ov, "m", &emitted, &coexistSets{}); err != nil {
		t.Fatal(err)
	}
	return blocksFor(b.String(), row.FullPath)
}

// cacheMeta seeds ReadGgufMetadataCached for a stub file.
func cacheMeta(t *testing.T, path string, meta Metadata) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	metaCacheMu.Lock()
	metaCache[filepath.ToSlash(path)] = cachedMeta{size: fi.Size(), mtime: fi.ModTime().UnixNano(), meta: meta}
	metaCacheMu.Unlock()
}

func checkPlacement(t *testing.T, block, want string) {
	t.Helper()
	if !strings.Contains(block, "--mmproj ") {
		t.Fatalf("%s: block loads no projector: %q", want, block)
	}
	for flag, n := range map[string]int{
		"--mmproj-offload":      map[string]int{"hybrid": 1}[want],
		"--mmproj-host-weights": map[string]int{"hybrid": 1}[want],
		"--no-mmproj-offload":   map[string]int{"ram": 1}[want],
	} {
		if got := strings.Count(block, flag); got != n {
			t.Errorf("%s: %d x %s, want %d\n%s", want, got, flag, n, block)
		}
	}
}

func TestAutogen_MmprojHybridEmission(t *testing.T) {
	with := fakeBackend(t, "--mmproj-offload", MmprojHostWeightsFlag)

	got := emitHybrid(t, with, Override{Mmproj: "hybrid"}, nil)
	checkPlacement(t, got["m"], "hybrid")
	// The model-wide pin does not reach the twin, which keeps its GPU default.
	checkPlacement(t, got["m-vision"], "gpu")

	got = emitHybrid(t, with, Override{Variants: []VariantSpec{
		{Name: "vision", Mmproj: "hybrid"},
		{Name: "shots", Mmproj: "Hybrid"},
	}}, nil)
	checkPlacement(t, got["m"], "ram")
	checkPlacement(t, got["m-vision"], "hybrid")
	checkPlacement(t, got["m-shots"], "hybrid")
}

func TestAutogen_MmprojHybridUnsupportedFallsBackToRam(t *testing.T) {
	ov := Override{Mmproj: "hybrid", Variants: []VariantSpec{{Name: "vision", Mmproj: "hybrid"}}}
	for name, exe := range map[string]string{
		"flag not listed": fakeBackend(t, "--mmproj-offload"),
		"help unreadable": filepath.Join(t.TempDir(), "missing-llama-server"),
	} {
		var lines []string
		got := emitHybrid(t, exe, ov, func(l string) { lines = append(lines, l) })
		t.Run(name, func(t *testing.T) {
			checkPlacement(t, got["m"], "ram")
			checkPlacement(t, got["m-vision"], "ram")
			if len(lines) != 1 || !strings.Contains(lines[0], MmprojHostWeightsFlag) {
				t.Errorf("want one warning naming the flag, got %q", lines)
			}
		})
	}
}

// Flags typed by hand size and emit as hybrid, with no duplicate or opposite
// generated flag beside them.
func TestAutogen_MmprojHybridCustomArgs(t *testing.T) {
	with := fakeBackend(t, "--mmproj-offload", MmprojHostWeightsFlag)
	hand := "--mmproj-offload --mmproj-host-weights"
	for _, pin := range []string{"", "ram", "gpu", "hybrid"} {
		got := emitHybrid(t, with, Override{Mmproj: pin, ExtraArgs: hand}, nil)
		checkPlacement(t, got["m"], "hybrid")
		checkPlacement(t, got["m-vision"], "hybrid")
	}
	got := emitHybrid(t, with, Override{Mmproj: "hybrid", CustomArgs: "--no-mmproj-offload"}, nil)
	if strings.Contains(got["m"], "--mmproj-offload") || strings.Count(got["m"], "--no-mmproj-offload") != 1 {
		t.Errorf("custom --no-mmproj-offload must be the only offload flag:\n%s", got["m"])
	}

	ov := Override{Mmproj: "hybrid", CustomArgs: hand}
	ClearOwnedFieldsFromText(&ov)
	if ov.Mmproj != "hybrid" {
		t.Errorf("save cleared the hybrid pin: %q", ov.Mmproj)
	}
}

// Without hybrid, a backend that has the flag emits what one without it does.
func TestAutogen_MmprojDefaultUnchanged(t *testing.T) {
	with := fakeBackend(t, "--mmproj-offload", MmprojHostWeightsFlag)
	without := fakeBackend(t)
	for _, pin := range []string{"", "ram", "gpu"} {
		for _, exe := range []string{with, without} {
			got := emitHybrid(t, exe, Override{Mmproj: pin}, nil)
			want := pin
			if want == "" {
				want = "ram"
			}
			checkPlacement(t, got["m"], want)
			checkPlacement(t, got["m-vision"], "gpu")
		}
	}
}

func TestAutogen_MmprojPlacement(t *testing.T) {
	for _, c := range []struct{ base, args, want string }{
		{"gpu", "", "gpu"},
		{"gpu", "--no-mmproj-offload", "ram"},
		{"gpu", "--mmproj-offload --mmproj-host-weights", "hybrid"},
		{"gpu", "--no-mmproj-offload --mmproj-offload --mmproj-host-weights", "hybrid"},
		{"gpu", "--mmproj-host-weights --no-mmproj-offload", "ram"},
		{"ram", "--mmproj-host-weights", "ram"},
		{"hybrid", "", "hybrid"},
	} {
		if got := MmprojPlacement(c.base, strings.Fields(c.args)); got != c.want {
			t.Errorf("MmprojPlacement(%q, %q) = %q, want %q", c.base, c.args, got, c.want)
		}
	}
}

// The spawn guard prices the three placements from the argv: hybrid between ram
// and gpu in VRAM, and alone in adding the weights to pinned host memory.
func TestAutogen_MmprojHybridGuard(t *testing.T) {
	row, meta, mm := hybridRow(t)
	cacheMeta(t, row.FullPath, meta)
	s := Settings{TargetVramGB: 40, VramOverheadGB: 1, ComputeBufFactor: 1, VisionOverheadGB: 1}
	place := func(flags ...string) PlacedEstimate {
		args := append([]string{"llama-server", "-m", row.FullPath, "-ngl", "99", "-c", "4096", "--mmproj", mm}, flags...)
		_, est, err := LiveOffloadPlan(s, args, 40, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		return est
	}
	ram := place("--no-mmproj-offload")
	gpu := place()
	hybrid := place("--mmproj-offload", "--mmproj-host-weights")
	hand := place("--no-mmproj-offload", "--mmproj-offload", "--mmproj-host-weights")
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.02 }
	if !near(gpu.VramGB-ram.VramGB, 2) { // 1 GiB of weights + 1 GB reserve
		t.Errorf("gpu charge = %.3f, want 2", gpu.VramGB-ram.VramGB)
	}
	if !near(hybrid.VramGB-ram.VramGB, mmprojHybridGB) || hand.VramGB != hybrid.VramGB {
		t.Errorf("hybrid charge = %.3f (hand %.3f), want %.3f", hybrid.VramGB-ram.VramGB, hand.VramGB-ram.VramGB, mmprojHybridGB)
	}
	if !near(hybrid.PinnedGB-ram.PinnedGB, 1) || gpu.PinnedGB != ram.PinnedGB {
		t.Errorf("pinned ram/gpu/hybrid = %.3f/%.3f/%.3f, want hybrid +1", ram.PinnedGB, gpu.PinnedGB, hybrid.PinnedGB)
	}
}
