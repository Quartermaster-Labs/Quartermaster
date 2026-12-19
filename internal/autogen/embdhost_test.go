package autogen

import "testing"

// Muse Glimmer 1.5 30B INT4 Q4_K: untied, a 0.705 GiB token_embd and an
// output.weight of the same size. On -ngl 99 llama.cpp put 14225.66 MiB on the
// GPU and 721.42 MiB (the token_embd) in ROCm_Host (2026-12-19).
var glimmerMeta = Metadata{
	Architecture: "muse-glimmer", BlockCount: 52,
	FileSizeGB: 14.609, IoWeightsGB: 1.409, TokenEmbdGB: 0.705,
}

func TestEmbdHostGB(t *testing.T) {
	if got := embdHostGB(glimmerMeta); !near(got, 0.705) {
		t.Errorf("untied: %.3f, want the token_embd 0.705", got)
	}
	tied := glimmerMeta
	tied.IoWeightsGB = tied.TokenEmbdGB // no output.weight: the GPU gets a copy as the head
	if got := embdHostGB(tied); got != 0 {
		t.Errorf("tied: %.3f, want 0", got)
	}
	unknown := glimmerMeta
	unknown.TokenEmbdGB, unknown.IoWeightsGB = 0, 0
	if got := embdHostGB(unknown); got != 0 {
		t.Errorf("unknown tensors: %.3f, want 0 (old whole-file costing)", got)
	}
	if got := gpuWeightsGB(glimmerMeta); !near(got, 14.609-0.705) {
		t.Errorf("gpuWeightsGB %.3f, want %.3f", got, 14.609-0.705)
	}
}

// A whole-model placement charges the file minus the host-held token_embd to
// VRAM and still nothing to RAM (PinnedHostGB excuses it); a partial one is
// unchanged, since token_embd was already in its io carve-out.
func TestDenseCost_WholeModelLeavesEmbdOnHost(t *testing.T) {
	const reserve = 2.5
	m := glimmerMeta
	for _, ngl := range []int{53, 99} {
		v, r := denseCost(m.FileSizeGB, m.IoWeightsGB, embdHostGB(m), reserve, ngl, 52)
		if !near(v, m.FileSizeGB-m.TokenEmbdGB+reserve) || r != 0 {
			t.Errorf("ngl %d: %.3f/%.3f, want %.3f/0", ngl, v, r, m.FileSizeGB-m.TokenEmbdGB+reserve)
		}
	}
	for _, ngl := range []int{0, 30, 52} {
		v0, r0 := denseCost(m.FileSizeGB, m.IoWeightsGB, 0, reserve, ngl, 52)
		v1, r1 := denseCost(m.FileSizeGB, m.IoWeightsGB, embdHostGB(m), reserve, ngl, 52)
		if !near(v0, v1) || !near(r0, r1) {
			t.Errorf("ngl %d: partial placement moved (%.3f/%.3f -> %.3f/%.3f)", ngl, v0, r0, v1, r1)
		}
	}
}

func TestGetLoadPlan_WholeModelExcludesEmbd(t *testing.T) {
	const kv, oh = 1.0, 3.5
	plan, err := GetLoadPlan(glimmerMeta, planOpt(20, 0, kv, oh))
	if err != nil {
		t.Fatal(err)
	}
	if plan.Ngl != 99 {
		t.Fatalf("-ngl %d, want 99", plan.Ngl)
	}
	if want := round(14.609-0.705+kv+oh, 2); !near(round(plan.EstVramGB, 2), want) {
		t.Errorf("est %.2f, want %.2f", plan.EstVramGB, want)
	}
	// The budget that only fits once the table is off the GPU now places whole.
	tight, err := GetLoadPlan(glimmerMeta, planOpt(14.609-0.705+kv+oh+0.01, 0, kv, oh))
	if err != nil {
		t.Fatal(err)
	}
	if tight.Ngl != 99 {
		t.Errorf("tight budget: -ngl %d, want 99", tight.Ngl)
	}
}

// An MoE's expert share is of every device-placeable byte, token_embd's too,
// so the table comes off the non-expert (GPU) side only.
func TestNonExpertGpuGB(t *testing.T) {
	m := glimmerMeta
	m.IsMoE = true
	if got, want := nonExpertGpuGB(m, 0.8), 14.609*0.2-0.705; !near(got, want) {
		t.Errorf("nonExpertGpuGB %.4f, want %.4f", got, want)
	}
	m.TokenEmbdGB, m.IoWeightsGB = 5, 6 // never negative
	if got := nonExpertGpuGB(m, 0.9); got != 0 {
		t.Errorf("clamp: %.3f, want 0", got)
	}
}
