package autogen

// A healthy llama-server pins some host memory that no placement put there on
// purpose, and WDDM reports pinned host memory as the process's SHARED usage,
// the same counter a demotion into system memory shows up in. The post-load
// demotion check (internal/server/vramdemotion.go) has to net this out or it
// reads every load as demoted. It is not a property of one machine: it is three
// things llama.cpp does on every box, two of them sized by the model and the
// launch.
//
//  1. token_embd.weight. llama.cpp keeps the input embedding on the CPU on every
//     placement (it is a row lookup, not a matmul) and, with no mmap
//     (--load-mode none), in a pinned host buffer. A whole-model placement's
//     estimate leaves it out of VRAM (embdHostGB) and out of EstRamGB, so this
//     is the one place it is counted. A tied model keeps a second copy on the
//     GPU as its output head, which the estimate does charge, and this one.
//  2. Attention masks. They are graph inputs, built on the CPU in the host
//     compute buffer and copied up: f16, n_ctx x n_ubatch each, so they grow
//     with the window and the physical batch.
//  3. A runtime remainder (logits output buffer, token/position inputs, the
//     backend's own pins) of roughly constant size.
//
// Measured on an RX 7900 XTX, ROCm b1391, 2026-11-28, healthy loads whose
// decode and prefill benchmarked normal:
//
//	Inkling 2 Mini, embd 469 MB, -ub 1024:  64k -> 982 MB shared, 208k -> 1846 MB
//
// The 864 MB between the two is 6 bytes per ctx token per ubatch token (three
// f16 masks), which leaves the same ~129 MB remainder at both windows. Qwen3.8
// 27B quants (-ub 512, with an MTP drafter's own context) land at 6 to 9 bytes:
// 810 to 1004 MB at 94k to 115k with a 388 MB embedding, 1230 to 1314 MB at
// 102k to 131k with a 644 MB one. How many masks there are depends on the
// architecture (SWA layers, a drafter context), which the sizer does not model,
// so pinnedMaskBytes takes the high end. Erring high never invents a demotion,
// but it is NOT harmless: on Qwen4-35B-A3B the masks are not pinned at all
// (~368 MB at every window against 1.2 to 2.5 GB charged), and the excess hid a
// 0.5 GB spill that cost 7x prefill (2026-12-06). So once a model has a healthy
// whole-GPU load on record, the check uses what it measured instead of this
// formula (pinnedbaseline.go), and this stays the bound for a model it has not
// seen yet.
const (
	// pinnedMaskBytes is the host bytes per ctx token per ubatch token: four
	// f16 masks, the measured high end.
	pinnedMaskBytes = 8
	// pinnedBaseGB is the remainder (3. above).
	pinnedBaseGB = 128.0 / 1024
)

// PinnedHostGB is the host memory a healthy load of meta pins beyond what its
// placement deliberately left in host memory (EstRamGB), at a PER-SLOT window
// of ctx tokens, physical batch ub (0 = llama's default, llamaDefaultUb) and
// -ngl ngl. A partial dense placement (ngl <= block_count) already carries
// token_embd in EstRamGB (denseCost), so it is only added for a whole-model one.
//
// Per slot, not the total -c: without --kv-unified (which QM never emits) each
// slot is its own KV stream, and llama.cpp builds the mask as n_kv x
// n_tokens/n_stream x n_stream with n_kv the per-stream window, so the masks
// cost ctx x ub whatever the slot count. The total doubled the charge at
// --parallel 2: a Qwen4-35B-A3B at 2 x 128k was excused 4.5 GB of "pinned"
// memory, and its 3 GB spill read as resident as planned.
func PinnedHostGB(meta Metadata, ctx, ub, ngl int) float64 {
	if ub <= 0 {
		ub = llamaDefaultUb
	}
	gb := pinnedBaseGB + float64(max(ctx, 0))*float64(ub)*pinnedMaskBytes/gib
	if ngl > int(meta.BlockCount) {
		gb += max(meta.TokenEmbdGB, 0)
	}
	return gb
}
