package server

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/autogen"
)

func TestRamUseOf(t *testing.T) {
	meta := autogen.Metadata{BlockCount: 48, TokenEmbdGB: 0.7}
	whole := autogen.EstimateResult{Ctx: 131072, Ub: 512, Ngl: 99, KvReserveGB: 3.5}
	formula := autogen.PinnedHostGB(meta, whole.Ctx, whole.Ub, whole.Ngl)
	partial := whole
	partial.Ngl, partial.EstRamGB = 20, 9

	for _, tc := range []struct {
		name     string
		res      autogen.EstimateResult
		in       autogen.EstimateInput
		mmproj   float64
		learned  bool
		host     float64
		measured bool
		total    float64
	}{
		{"on the card whole", whole, autogen.EstimateInput{}, 0, false, formula, false, formula},
		{"measured before", whole, autogen.EstimateInput{}, 0, true, 1.5, true, 1.5},
		{"projector in RAM", whole, autogen.EstimateInput{}, 0.9, true, 1.5, true, 2.4},
		{"KV cache in RAM", whole, autogen.EstimateInput{KvInRam: true}, 0, true, formula, false, formula + 3.5},
		{"layers on the CPU", partial, autogen.EstimateInput{}, 0, true, autogen.PinnedHostGB(meta, 131072, 512, 20), false, 9 + autogen.PinnedHostGB(meta, 131072, 512, 20)},
		{"all on the CPU", autogen.EstimateResult{Ctx: 131072, EstRamGB: 18}, autogen.EstimateInput{CpuDevice: true}, 0.9, true, 0, false, 18.9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := ramUseOf(tc.res, tc.in, meta, tc.mmproj, 1536, tc.learned)
			if math.Abs(u.HostGB-tc.host) > 1e-9 || u.HostMeasured != tc.measured || math.Abs(u.TotalGB-tc.total) > 1e-9 {
				t.Errorf("host %.3f measured %v total %.3f, want %.3f %v %.3f", u.HostGB, u.HostMeasured, u.TotalGB, tc.host, tc.measured, tc.total)
			}
		})
	}
}

func TestFileGB(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mmproj.gguf")
	if err := os.WriteFile(p, make([]byte, 1<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := fileGB(p); got != 1.0/1024 {
		t.Errorf("fileGB = %v", got)
	}
	if fileGB("") != 0 || fileGB(p+".missing") != 0 {
		t.Error("a missing file has a size")
	}
}
