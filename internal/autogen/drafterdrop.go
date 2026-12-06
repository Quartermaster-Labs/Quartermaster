package autogen

import "strings"

// drafterdrop.go: on an MoE, the AUTO drafter must never be what pushes expert
// layers to the CPU.
//
// effectiveSpec hands every MTP-capable model draft-mtp+ngram-mod, and the
// drafter is not free: its compute pad, its own graph at the target's -ub and
// its own KV over the whole window. On a card where the model only just fits,
// that is exactly the margin that spills a few expert layers (--n-cpu-moe),
// and each CPU expert layer costs every token, prefill included. Measured on
// Qwen4-35B-A3B (RX 7900 XTX, 2026-12-05): all experts on the GPU without MTP
// ran ~4000 t/s prefill and 115-120 t/s decode; MTP at --n-cpu-moe 4 lost 23%
// of prefill to the drafter on HIP and gave back most of its decode gain to
// the spilled experts.
//
// Dense models are out of scope: there MTP is worth up to 1.59x decode (spec
// depth 2 on the 27B), which can outweigh a CPU layer, and a dense spill is a
// whole layer with its KV rather than an expert block.
//
// Only the AUTO spec is touched. A spec the user chose (model-wide or per
// variant) is a measured decision and stays, as does a placement they pinned.

// drafterDroppable is the precondition shared by generate and the estimate
// preview: an MoE on the auto spec, placement not pinned, KV on the GPU.
func drafterDroppable(meta Metadata, explicitSpec string, placementPinned, kvOffGpu bool) bool {
	return meta.IsMoE && explicitSpec == "" && !placementPinned && !kvOffGpu
}

// specHasDraft reports whether a spec chain loads a drafter (MTP or DFlash).
func specHasDraft(spec string) bool { return specDraftKind(spec) != "" }

// withoutDraft drops every drafter from a spec chain and keeps the model-less
// parts (ngram-mod costs no VRAM). A chain that was only a drafter becomes
// "none", never "": an empty spec means AUTO to the emitter, which would put
// the drafter straight back.
func withoutDraft(spec string) string {
	var keep []string
	for _, p := range strings.Split(spec, "+") {
		if p != "" && !strings.HasPrefix(p, "draft-") {
			keep = append(keep, p)
		}
	}
	if len(keep) == 0 {
		return "none"
	}
	return strings.Join(keep, "+")
}

// keepsExpertsHomePlan decides whether a re-size that frees VRAM for the
// experts (the drafter-less one here, the smaller -ub in moeub.go) is the better
// plan: every expert on the GPU, no fewer layers there than before, and a
// window no smaller than the sizer's own floor. Dropping the drafter can move
// an MoE into sizeProfile's "weights fit" branch, which fills only what is
// left and can land on a tiny window; trading the window away for the experts
// is not what this rule is for.
func keepsExpertsHomePlan(s Settings, baseCtx, baseNgl, altCtx, altNgl, altNcpuMoe int) bool {
	return altNcpuMoe == 0 && altNgl >= baseNgl && altCtx >= min(baseCtx, s.DenseMinCtx)
}
