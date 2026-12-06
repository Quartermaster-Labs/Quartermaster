package autogen

// moeub.go: on an MoE, the AUTO physical batch must never be what pushes
// expert layers to the CPU.
//
// effectiveUb hands every MoE -ub 1024, because with experts on the CPU a
// bigger micro-batch amortises the per-batch PCIe expert fetch (380 -> 647 t/s
// prefill going 512 -> 1024 on the 8GB rig). But the compute buffer scales
// with ub, and on a card where the model only just fits, the ~0.5 GB between
// 512 and 1024 is exactly the margin that spills a few expert layers. That is
// the wrong trade by a wide margin. Measured on Qwen4-35B-A3B UD-IQ4_XS (RX
// 7900 XTX, 10 slots x 10k, q8 KV, -b 2048, 2026-12-06), all experts on the
// GPU in both rows:
//
//	ub 1024: solo 88.5 t/s, x4 177.4, x10 182.6 agg, 10x8k prompts 3841 t/s
//	ub  512: solo 86.1 t/s, x4 170.7, x10 175.2 agg, 10x8k prompts 3087 t/s
//
// so ub 512 costs ~4% decode and ~20% batched prefill (~6% solo prefill),
// while spilling experts costs ~32% decode and ~65% prefill on the same model.
// Hence the rule: re-size at ub 512 only when the ub 1024 plan spills, and keep
// it only when that puts every expert back on the GPU. A fit that already holds
// keeps 1024.
//
// Only the AUTO ub is touched. A ub pinned by the model, a variant, or custom
// args is a measured decision and stays, as does a pinned placement.

// moeFallbackUb is the physical batch an MoE drops to before it spills experts.
const moeFallbackUb = 512

// ubShrinkable is the precondition shared by generate and the estimate preview:
// an MoE on the auto ub, the auto pick above the fallback, placement not
// pinned, KV on the GPU. ub is what effectiveUb resolved for this profile.
func ubShrinkable(meta Metadata, pinnedUb bool, ub int, placementPinned, kvOffGpu bool) bool {
	return meta.IsMoE && !pinnedUb && ub > moeFallbackUb && !placementPinned && !kvOffGpu
}
