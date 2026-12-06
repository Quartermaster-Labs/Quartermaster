package autogen

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// moeMtpMeta is a Qwen4-35B-A3B-shaped hybrid MoE with a baked-in MTP head:
// the class the drafter-drop rule exists for.
func moeMtpMeta() Metadata {
	return Metadata{
		Architecture: "qwen35moe", BlockCount: 40, HeadCountKv: 2,
		KeyLength: 256, ValueLength: 256, FullAttnInterval: 4,
		FileSizeGB: 17.0, ContextLength: 262144,
		IsMoE: true, ExpertCount: 256, ExpertUsed: 8, ExpertWeightShare: 0.9,
		IsMTP: true, NextnLayers: 1,
		EmbeddingLength: 2048, VocabSize: 248320,
	}
}

func TestWithoutDraft(t *testing.T) {
	for in, want := range map[string]string{
		"draft-mtp+ngram-mod":    "ngram-mod",
		"draft-mtp":              "none",
		"draft-dflash":           "none",
		"ngram-mod+draft-dflash": "ngram-mod",
		"ngram-mod":              "ngram-mod",
	} {
		if got := withoutDraft(in); got != want {
			t.Errorf("withoutDraft(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKeepsExpertsHomePlan(t *testing.T) {
	s := Settings{DenseMinCtx: 32768}
	cases := []struct {
		name                                 string
		baseCtx, baseNgl, altCtx, altNgl, nc int
		want                                 bool
	}{
		{"experts home, same window", 65536, 41, 65536, 41, 0, true},
		{"experts home, window above floor", 65536, 41, 40960, 41, 0, true},
		{"window traded below floor", 65536, 41, 8192, 41, 0, false},
		{"base already below floor", 16384, 41, 16384, 41, 0, true},
		{"still spills", 65536, 41, 65536, 41, 2, false},
		{"fewer layers", 65536, 41, 65536, 30, 0, false},
	}
	for _, c := range cases {
		if got := keepsExpertsHomePlan(s, c.baseCtx, c.baseNgl, c.altCtx, c.altNgl, c.nc); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Sweep the budget across the band where the drafter decides the expert split:
// somewhere in it the auto plan must drop the drafter and put every expert on
// the GPU, and an explicitly chosen spec must never be touched.
func TestEstimatePlan_dropsAutoDrafterForExperts(t *testing.T) {
	meta := moeMtpMeta()
	dropped := false
	for target := 17.0; target <= 24.0; target += 0.05 {
		s := Settings{TargetVramGB: target, VramOverheadGB: 0.5, ComputeBufFactor: 1}
		s.applyDefaults()
		auto, err := EstimatePlan(s, meta, EstimateInput{Ctx: 65536, KvK: "q8_0", KvV: "q8_0"})
		if err != nil {
			t.Fatal(err)
		}
		// Ub pinned at the auto pick: the drafter rule runs before the ub rule
		// (moeub.go), so "did the drafter plan spill" is asked at ub 1024.
		chosen, err := EstimatePlan(s, meta, EstimateInput{Ctx: 65536, KvK: "q8_0", KvV: "q8_0", Spec: "draft-mtp+ngram-mod", Ub: 1024})
		if err != nil {
			t.Fatal(err)
		}
		if chosen.DraftDropped || chosen.Spec != "draft-mtp+ngram-mod" {
			t.Fatalf("target %.2f: an explicit spec was rewritten to %q", target, chosen.Spec)
		}
		if !auto.DraftDropped {
			continue
		}
		dropped = true
		if auto.Spec != "ngram-mod" || auto.NCpuMoe != 0 {
			t.Fatalf("target %.2f: dropped plan spec=%q n-cpu-moe=%d, want ngram-mod / 0", target, auto.Spec, auto.NCpuMoe)
		}
		if chosen.NCpuMoe == 0 {
			t.Fatalf("target %.2f: drafter dropped although the drafter plan kept every expert home", target)
		}
		if auto.DraftGB != 0 {
			t.Fatalf("target %.2f: dropped plan still charges %.2f GB of drafter", target, auto.DraftGB)
		}
	}
	if !dropped {
		t.Fatal("no budget in 17-24 GB dropped the auto drafter; the rule never fires")
	}
}

// A dense model keeps its drafter whatever it costs: MTP's decode win there can
// outweigh a CPU layer.
func TestEstimatePlan_denseKeepsDrafter(t *testing.T) {
	meta := qwen38MetaDims()
	for target := 6.0; target <= 14.0; target += 0.1 {
		s := Settings{TargetVramGB: target, VramOverheadGB: 0.5, ComputeBufFactor: 1}
		s.applyDefaults()
		res, err := EstimatePlan(s, meta, EstimateInput{Ctx: 65536, KvK: "q8_0", KvV: "q8_0"})
		if err != nil {
			t.Fatal(err)
		}
		if res.DraftDropped {
			t.Fatalf("target %.1f: dense model dropped its drafter", target)
		}
	}
}

var (
	specTypeRe  = regexp.MustCompile(`--spec-type (\S+)`)
	nCpuMoeRe   = regexp.MustCompile(`--n-cpu-moe (\d+)`)
	calibKeyRe  = regexp.MustCompile(`calibrationKey: "([0-9a-f]+)"`)
	modelNameRe = regexp.MustCompile(`(?m)^  "([^"]+)":\r?$`)
)

// End to end through the emitter: somewhere in the band the generated entry
// launches without the drafter, with every expert on the GPU, and says why.
func TestGenerate_dropsAutoDrafterForExperts(t *testing.T) {
	dir := t.TempDir()
	name := "MoeMtp-35B-A3B-IQ4_XS.gguf"
	writeStub(t, dir, name, 1_000_000)
	seedMetaCache(t, filepath.Join(dir, name), moeMtpMeta())

	for target := 17.0; target <= 24.0; target += 0.1 {
		gf := GenerateFile{Settings: Settings{ModelsRoot: dir, TargetVramGB: target, VramOverheadGB: 0.5}}
		gf.Settings.applyDefaults()
		out, err := Generate(gf, "T")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "the auto drafter was dropped") {
			continue
		}
		first := out[strings.Index(out, "the auto drafter was dropped"):]
		if m := specTypeRe.FindStringSubmatch(first); m == nil || m[1] != "ngram-mod" {
			t.Fatalf("target %.1f: dropped entry spec = %v, want ngram-mod:\n%s", target, m, first)
		}
		if m := nCpuMoeRe.FindStringSubmatch(first[:strings.Index(first, "ttl:")]); m != nil && m[1] != "0" {
			t.Fatalf("target %.1f: dropped entry still spills experts (--n-cpu-moe %s)", target, m[1])
		}
		if strings.Contains(first[:strings.Index(first, "ttl:")], "draft-mtp") {
			t.Fatalf("target %.1f: dropped entry still launches the drafter", target)
		}
		return
	}
	t.Fatal("no budget in 17-24 GB dropped the auto drafter in the generated config")
}
