package autogen

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// moePlainMeta is moeMtpMeta without the MTP head, so the drafter rule cannot
// fire and the ub rule is the only thing that can bring experts home.
func moePlainMeta() Metadata {
	m := moeMtpMeta()
	m.IsMTP, m.NextnLayers = false, 0
	return m
}

func TestUbShrinkable(t *testing.T) {
	moe, dense := moePlainMeta(), qwen38MetaDims()
	cases := []struct {
		name                      string
		meta                      Metadata
		pinned                    bool
		ub                        int
		placementPinned, kvOffGpu bool
		want                      bool
	}{
		{"moe auto 1024", moe, false, 1024, false, false, true},
		{"moe pinned ub", moe, true, 1024, false, false, false},
		{"moe already 512", moe, false, 512, false, false, false},
		{"moe placement pinned", moe, false, 1024, true, false, false},
		{"moe kv in ram", moe, false, 1024, false, true, false},
		{"dense", dense, false, 1024, false, false, false},
	}
	for _, c := range cases {
		if got := ubShrinkable(c.meta, c.pinned, c.ub, c.placementPinned, c.kvOffGpu); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Sweep the budget across the band where the compute buffer decides the expert
// split: somewhere in it the auto plan must drop to ub 512 with every expert on
// the GPU, only where ub 1024 would have spilled, and a pinned ub must never be
// touched.
func TestEstimatePlan_shrinksAutoUbForExperts(t *testing.T) {
	meta := moePlainMeta()
	shrunk := false
	for target := 17.0; target <= 24.0; target += 0.05 {
		s := Settings{TargetVramGB: target, VramOverheadGB: 0.5, ComputeBufFactor: 1}
		s.applyDefaults()
		in := EstimateInput{Ctx: 65536, KvK: "q8_0", KvV: "q8_0"}
		auto, err := EstimatePlan(s, meta, in)
		if err != nil {
			t.Fatal(err)
		}
		in.Ub = 1024
		pinned, err := EstimatePlan(s, meta, in)
		if err != nil {
			t.Fatal(err)
		}
		if pinned.UbShrunk || pinned.Ub != 1024 {
			t.Fatalf("target %.2f: a pinned ub was rewritten to %d", target, pinned.Ub)
		}
		if !auto.UbShrunk {
			if auto.Ub != 1024 {
				t.Fatalf("target %.2f: auto ub %d without the shrink flag", target, auto.Ub)
			}
			continue
		}
		shrunk = true
		if auto.Ub != moeFallbackUb || auto.NCpuMoe != 0 {
			t.Fatalf("target %.2f: shrunk plan ub=%d n-cpu-moe=%d, want %d / 0", target, auto.Ub, auto.NCpuMoe, moeFallbackUb)
		}
		if pinned.NCpuMoe == 0 {
			t.Fatalf("target %.2f: ub shrunk although ub 1024 kept every expert home", target)
		}
		if auto.ComputeBufGB >= pinned.ComputeBufGB {
			t.Fatalf("target %.2f: shrunk plan charges %.2f GB compute buffer, not less than %.2f", target, auto.ComputeBufGB, pinned.ComputeBufGB)
		}
	}
	if !shrunk {
		t.Fatal("no budget in 17-24 GB shrank the auto ub; the rule never fires")
	}
}

// On an MTP model the drafter rule runs first, and the ub rule must still be
// able to finish the job on the drafter-less plan.
func TestEstimatePlan_ubRuleAfterDrafterRule(t *testing.T) {
	meta := moeMtpMeta()
	for target := 17.0; target <= 24.0; target += 0.05 {
		s := Settings{TargetVramGB: target, VramOverheadGB: 0.5, ComputeBufFactor: 1}
		s.applyDefaults()
		res, err := EstimatePlan(s, meta, EstimateInput{Ctx: 65536, KvK: "q8_0", KvV: "q8_0"})
		if err != nil {
			t.Fatal(err)
		}
		if res.UbShrunk && res.NCpuMoe != 0 {
			t.Fatalf("target %.2f: shrunk plan still spills %d expert layers", target, res.NCpuMoe)
		}
		if res.UbShrunk && res.DraftDropped && res.Spec != "ngram-mod" {
			t.Fatalf("target %.2f: both rules fired but spec is %q", target, res.Spec)
		}
	}
}

func TestEstimatePlan_denseKeepsUb(t *testing.T) {
	meta := qwen38MetaDims()
	for target := 6.0; target <= 14.0; target += 0.1 {
		s := Settings{TargetVramGB: target, VramOverheadGB: 0.5, ComputeBufFactor: 1}
		s.applyDefaults()
		res, err := EstimatePlan(s, meta, EstimateInput{Ctx: 65536, KvK: "q8_0", KvV: "q8_0"})
		if err != nil {
			t.Fatal(err)
		}
		if res.UbShrunk {
			t.Fatalf("target %.1f: dense model had its ub shrunk", target)
		}
	}
}

var ubFlagRe = regexp.MustCompile(`-ub (\d+)`)

// End to end through the emitter: somewhere in the band the generated entry
// launches at -ub 512 with every expert on the GPU, and says why.
func TestGenerate_shrinksAutoUbForExperts(t *testing.T) {
	dir := t.TempDir()
	name := "MoePlain-35B-A3B-IQ4_XS.gguf"
	writeStub(t, dir, name, 1_000_000)
	seedMetaCache(t, filepath.Join(dir, name), moePlainMeta())

	for target := 17.0; target <= 24.0; target += 0.1 {
		gf := GenerateFile{Settings: Settings{ModelsRoot: dir, TargetVramGB: target, VramOverheadGB: 0.5}}
		gf.Settings.applyDefaults()
		out, err := Generate(gf, "T")
		if err != nil {
			t.Fatal(err)
		}
		const marker = "the auto ub pushed expert layers"
		if !strings.Contains(out, marker) {
			continue
		}
		first := out[strings.Index(out, marker):]
		cmd := first[:strings.Index(first, "ttl:")]
		if m := ubFlagRe.FindStringSubmatch(cmd); m == nil || m[1] != "512" {
			t.Fatalf("target %.1f: shrunk entry -ub = %v, want 512:\n%s", target, m, cmd)
		}
		if m := nCpuMoeRe.FindStringSubmatch(cmd); m != nil && m[1] != "0" {
			t.Fatalf("target %.1f: shrunk entry still spills experts (--n-cpu-moe %s)", target, m[1])
		}
		return
	}
	t.Fatal("no budget in 17-24 GB shrank the auto ub in the generated config")
}
