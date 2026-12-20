package autogen

// dflashdraft.go prices a separate DFlash-family drafter (DFlash, DSpark) by its
// own gguf dims instead of by its file size.
//
// The drafter runs in a second llama_context that inherits the target's n_ctx
// and n_ubatch (common_base_params_to_speculative), so most of what it costs
// grows with the window, not with its 0.4 GB of weights. Measured on Inkling 2
// Mini + its DSpark drafter (ROCm b1391, RX 7900 XTX, -c 180224 -ub 1024, q8_0
// KV, FA on): the pair held 20.88 GB dedicated + 5.27 GB shared, against 20.31 +
// 1.66 for the target alone, so the drafter's real cost was ~4.1 GB. The plan
// had charged it 0.58 GB (weights + a flat 0.1 pad), and the ~3.5 GB difference
// was driven out to system RAM by WDDM.
//
// The pieces, all per cell of the -c pool except the weights:
//
//   - its own KV. iSWA when the gguf sets sliding_window: only the
//     full-attention layers scale with ctx (DSpark: 1 of 3), the SWA layers hold
//     n_swa + n_ubatch cells. GetKvCostModel already prices that.
//   - the FA conversion buffer. With a quantized KV the flash-attention path
//     converts one layer's K and V to f16 for the whole window before the
//     kernel runs: n_kv_heads x (k_len + v_len) x 2 bytes per cell. It is absent
//     with an f16 cache (llama-fit-params on the target: the device compute
//     buffer is ctx-flat at f16 and grows 4096 B/cell at q8_0).
//   - the attention masks: 6 bytes per cell per ubatch token on the device
//     (three f16 ctx x ub masks), and the same again in pinned host memory
//     (ROCm_Host). Fitted on the target at ub 256 / 512 / 1024 across two
//     windows: device slope 4096 + 6 x ub B/cell, host slope 6 x ub B/cell, to
//     the MiB.
//   - except on an all-SWA drafter (DFlash2): with no full-attention layer the
//     conversion buffer and the masks only span the window cache, so they are
//     a constant, not a slope (see dflashDraftCost).
//   - the target-features buffer: the drafter conditions on hidden states of
//     dflash.target_layers, which llama.cpp captures into one n_batch x n_embd
//     f32 device buffer per listed layer ("layer input buffer size = 72.00 MiB
//     (4 layers)" for DSpark at -b 2048). Ctx-independent.
//
// Verified against llama-server -lv 10 on the 2026-11-29 load (-c 114688, draft
// ub 256): drafter weights 469 MiB, its KV 238 + 6.4 MiB, the features buffer
// 72 MiB, and the process held 21375 MiB of VRAM against a 20.8 GB plan. The
// ~90 MiB left over was this buffer (unpriced then) and the target's compute
// buffer growing 18 MiB once the drafter attaches.
//
// The masks are why the draft ubatch matters. The injection pass walks the
// target's features in draft-ubatch chunks (speculative.cpp), so a smaller one
// is a supported mode, and llama-server's own help for --spec-draft-n-ubatch
// says to lower it to spare VRAM. At 180k, 256 instead of 1024 drops the masks
// from ~2.1 GB (device + host) to ~0.5 GB. A drafter is a few layers against
// the target's dozens, so the extra passes are a small share of a prefill.

import "strings"

const (
	// dflashDraftUbatch is the draft context's -ub when the backend lets us set
	// it apart from the target's.
	dflashDraftUbatch = 256
	// dflashBlockFloor is the smallest per-slot draft ubatch emitted: a draft
	// block (n_max + 1 tokens, DSpark's block_size is 8) has to decode in one
	// pass, so the floor carries margin over both.
	dflashBlockFloor = 16
	// dflashMaskBytes is the measured mask cost per cell per ubatch token, on
	// the device and again in pinned host memory.
	dflashMaskBytes = 6.0
	// draftUbatchFlag is llama-server's spelling. Builds before it existed size
	// the draft context at the target's -ub, and say so in --help by omission.
	draftUbatchFlag = "--spec-draft-n-ubatch"
	// dflashFeatureBatch is the -b the features buffer is sized at: the
	// emitter's default batch. A pinned larger -b grows it in proportion.
	dflashFeatureBatch = 2048
)

// backendHasFlag reports whether exe's --help advertises flag. A failed probe
// (no binary, no usable --help) is "no": the emitter then leaves the flag out,
// which every build accepts.
func backendHasFlag(exe, flag string) bool {
	flags, err := BackendFlags(exe)
	if err != nil {
		return false
	}
	for _, f := range flags {
		if f == flag {
			return true
		}
	}
	return false
}

// dsparkDraftNMax is the default draft length for a DSpark drafter. Own sweep,
// 2026-11-29: Inkling 2 Mini UD-IQ4_XS + its DSpark Q8_0 head, ROCm b1391, 3
// prompts (code, explanation, chat) x 2 samplers (t1.0, t0.7/p0.95) x 2 reps,
// decode geo-mean against the same model with no drafter: n=2 1.14x, 3 1.09x,
// 4 1.01x, 5 0.94x. n=2 won 5 of the 6 cells. Positions past the first are
// rarely accepted (1.6-1.9 tokens per verify step at n=2, only ~2.0 at n=5),
// while each extra one costs a verify token through a 128-expert MoE, which
// reads fresh expert weights for every token it checks. One target measured:
// a dense DSpark target may want longer drafts.
const dsparkDraftNMax = 2

// specDraftNMax is the --spec-draft-n-max a launch runs with: the override's,
// else dsparkDraftNMax for a DSpark drafter, 5 for other DFlash drafters (they
// propose a whole block per pass) and 2 for MTP. draftPath is the paired draft
// gguf, read only to tell DSpark from the other DFlash variants.
func specDraftNMax(spec, draftPath string, ov *Override) int {
	if ov != nil && ov.SpecDraftNMax > 0 {
		return ov.SpecDraftNMax
	}
	if specHas(spec, "draft-dflash") {
		if dflashVariant(draftPath) == "dspark" {
			return dsparkDraftNMax
		}
		return 5
	}
	return 2
}

// dflashVariant is the paired drafter's DFlash-family variant (Metadata.
// DflashVariant), "" with no drafter or an unreadable one.
func dflashVariant(draftPath string) string {
	if strings.TrimSpace(draftPath) == "" {
		return ""
	}
	dm, err := ReadGgufMetadataCached(draftPath)
	if err != nil {
		return ""
	}
	return dm.DflashVariant
}

// autoDraftUb is the --spec-draft-n-ubatch the emitter writes, or 0 for none:
// not a DFlash chain, a backend without the flag, or a target ubatch already at
// or below what we would pick (nothing to save, so nothing to say).
func autoDraftUb(exe, spec string, ub, slots, nmax int) int {
	if !specHas(spec, "draft-dflash") || ub <= 0 {
		return 0
	}
	dub := max(dflashDraftUbatch, max(slots, 1)*max(nmax+1, dflashBlockFloor))
	if dub >= ub || !backendHasFlag(exe, draftUbatchFlag) {
		return 0
	}
	return dub
}

// effectiveDraftUb is the ubatch the draft context really runs at: a pinned
// --spec-draft-n-ubatch, else what the emitter writes, else llama's default,
// the target's own ub. A negative pin is "the argv has no such flag": a caller
// decoding a launched command knows llama runs the target's ub there, whatever
// the emitter would pick today.
func effectiveDraftUb(exe, spec string, pinned, ub, slots, nmax int) int {
	if pinned > 0 {
		return pinned
	}
	if pinned < 0 {
		return ub
	}
	if d := autoDraftUb(exe, spec, ub, slots, nmax); d > 0 {
		return d
	}
	return ub
}

// dflashDraftCost prices a separate DFlash drafter from its own gguf. slopeGB is
// VRAM per cell of the -c pool (callers multiply by the slot count, as they do
// for the main KV), constGB is the ctx-independent VRAM beyond its weights
// (SWA windows, activations). The masks' pinned host copy costs no VRAM and is
// not charged here.
//
// swa is the SWA-layer cache type the launch pins (kvSwaType, "" = follow
// kvK/kvV). The rdna-boosts shim behind --cache-type-k-swa is process-wide, so
// it reaches the drafter's iSWA cache too and the drafter is priced at it.
// Upstream's #35154 keeps the drafter on -ctkd; once QM runs that, this
// over-prices a q8_0 drafter's 5-layer window by a few MiB, the safe side.
//
// Zeros when no DFlash drafter loads, or when its gguf cannot be read: the
// flat weights + pad in draftOverheadGB is then the whole charge, as before.
func dflashDraftCost(spec, draftPath string, draftSizeGB float64, kvK, kvV, swa string, dub int) (slopeGB, constGB float64) {
	if !specHas(spec, "draft-dflash") || draftSizeGB <= 0 || strings.TrimSpace(draftPath) == "" || dub <= 0 {
		return 0, 0
	}
	dm, err := ReadGgufMetadataCached(draftPath)
	if err != nil {
		return 0, 0
	}
	kv := GetKvCostModelSwa(dm, kvK, kvV, swa)
	if !kv.OK {
		return 0, 0
	}
	nkv := float64(dm.HeadCountKv)
	for _, h := range dm.HeadCountKvArr {
		nkv = max(nkv, float64(h))
	}
	// FA's f16 copy of a quantized cache, per cell; an f16 cache needs none.
	convOf := func(k, v string) float64 {
		c := 0.0
		if kvByteWidth(k) != 2 {
			c += nkv * float64(dm.KeyLength) * 2
		}
		if kvByteWidth(v) != 2 {
			c += nkv * float64(dm.ValueLength) * 2
		}
		return c
	}
	conv := convOf(kvK, kvV)
	masks := dflashMaskBytes * float64(dub)
	acts := float64(dub) * float64(dm.EmbeddingLength) * computeActCopies * 4
	// The features are the TARGET's hidden states; DFlash drafters are built at
	// the target's width, so the drafter's own embd stands in for it.
	feats := float64(dm.DflashTargetLayers) * dflashFeatureBatch * float64(dm.EmbeddingLength) * 4
	if kv.GlobalLayers == 0 && kv.LocalLayers > 0 && dm.SlidingWindow > 0 {
		// Every drafter layer is sliding-window (DFlash2: Muse Glimmer 1.5's
		// 5 layers at a 2048 window). Its only KV is the iSWA window cache, so
		// the FA conversion and the masks span that cache's n_swa + ubatch
		// cells, not the -c pool. Measured 2026-12-19, Glimmer 30B + its
		// DFlash2 head on r563 (q8_0, draft ub 256): -c 282624 -> 409600 grew
		// the process 873 MiB, the target's global-layer KV alone (6.9 KB a
		// cell), where the per-cell charge had added another 5.6 KB a cell.
		cells := float64(dm.SlidingWindow) + float64(max(dub, swaUbatchCells))
		if swa != "" {
			conv = convOf(swa, swa) // the only cache here is the SWA one
		}
		return kv.SlopeGB, kv.ConstGB + (acts+feats+(conv+masks)*cells)/gib
	}
	return kv.SlopeGB + (conv+masks)/gib, kv.ConstGB + (acts+feats)/gib
}
