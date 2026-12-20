# autogen — VRAM sizing & load-plan math

How a model's `-ngl` / `--n-cpu-moe` / ctx / KV quant / checkpoint numbers are
derived. Read this before touching `plan.go`, `kvcost.go`, `generate_sizing.go`
or any `estVramGB` producer. Spawn-time re-sizing lives in
[`liveoffload.md`](liveoffload.md).

## Multiple GPUs

`gpuset.go`. Every eligible adapter is POOLED into one budget, and the model is split across
them with `-sm layer --main-gpu N --tensor-split a,b`. Before issue #4 the sizer picked the
largest adapter and left the rest of the box idle: a 12 GB + 16 GB pair budgeted 16.

Pooling on its own is a bug, not a feature. With `-sm layer` llama.cpp divides layers **and
their KV** by the tensor-split ratio, but the fixed costs (logits/output buffer, CUDA runtime
context) live on `--main-gpu` alone. A naive "12 + 16 = 28 GB" therefore OOMs the small card
while the sizer reports a comfortable fit. The formulation that holds:

```
splittable_i <= FreeGB_i - fixed_i          # per device
ratio_i       = (FreeGB_i - fixed_i) / sum_j(FreeGB_j - fixed_j)
```

Under that ratio every per-device constraint binds at the same moment, so the pooled budget
`sum(FreeGB)` is exactly reachable **provided the fixed costs are charged as overhead**. The
existing scalar sizer already does that (`prof.Overhead`), so no vector solver is needed: the
main device's whole `Overhead` and one `computeCudaCtxGB` per extra device
(`ExtraDeviceOverheadGB`) go in, and `TensorSplit` reads the finished `Overhead` back out.

Three details that are easy to get wrong:

- **Order.** `prof.TensorSplit` must be computed AFTER the compute buffer is folded into
  `Overhead`, or the main device is under-charged.
- **Device ordinals.** nvidia-smi enumerates by PCI bus id; the CUDA runtime defaults to
  `CUDA_DEVICE_ORDER=FASTEST_FIRST`. On a mismatched pair those disagree and the split lands on
  the wrong cards silently, so `emitProfile` emits `env: - "CUDA_DEVICE_ORDER=PCI_BUS_ID"`
  alongside the flags.
- **Eligibility.** An adapter under `minGpuVramGB` (default 3) is dropped. The floor is applied
  to the device's total **after** the shared system-memory pool is folded in, and only a device
  that looks integrated (an APU) has that pool counted at all (`settings.sharedMemory`, default
  `auto`) — a discrete card's host aperture is slower than its own VRAM, so it is never budget.
  "Looks integrated" is decided in this order: `perf.GpuStat.Integrated`, which is the kernel's
  KFD verdict (an APU `gfx_target_version`) and the only signal that separates a Strix Halo's
  16 GB carve-out from a card when the reader gives no usable name; the name (`isAPUName`:
  `ryzen`, `athlon`, `radeon graphics`, or "Radeon" directly followed by an M/S model number such
  as `610M` or `8060S`); then dedicated ≤ 8 GB with shared ≥ 3× dedicated.
  Without this an APU's 2 GB BIOS carve-out sat under the floor and the only GPU in the machine
  was invisible to every budget (issue #37). Whether an integrated GPU may be a *split target*
  beside a real card is a separate, default-off knob (`poolIntegratedGpu`): an APU with no other
  GPU gets the whole budget regardless.

`multiGpu: false` collapses everything (budget, split, guard, wizard seed) back to the single
device `MainIndex` picks, which is the pre-issue-#4 behaviour.

## Compute buffer

**Modeled, not a flat fudge.** `computeBufferGB` (`generate_sizing.go`) =
`runtimeCtxGB()` + `computeGraphGB()`, scaled by `settings.computeBufFactor`.
Replaced a flat `ubSoloOh=0.17` that undercounted by >1 GB on large-vocab models
and drove VRAM spillover.

- **`computeGraphGB` is per-CONTEXT**: logits (`VocabSize*min(ub,computeLogitsTokens)*4`)
  + activations (`ub*EmbeddingLength*~8*4`). Split out because a second
  `llama_context` over the same model (the baked-in MTP drafter) allocates its
  own graph, see the drafter section below.
- **`runtimeCtxGB` is per-PROCESS**, charged once per llama-server whatever the
  context count. Three values, because the three GPU runtimes reserve three
  different amounts:

  | Runtime | Constant | GB | Decided by |
  |---|---|---|---|
  | CUDA | `computeCudaCtxGB` | 0.3 | GPU vendor (`usingCudaGPU`, NVIDIA in the adapter name) |
  | Vulkan | `computeVulkanCtxGB` | 0.4 | non-CUDA default |
  | ROCm / HIP | `computeRocmCtxGB` | 0.8 | backend BINARY path (`usingRocmBackend`) |

  The non-CUDA figure used to be **0**, on the reasoning that a CUDA number would
  not transfer. It transfers and then some.

  **ROCm-vs-Vulkan cannot be read off the GPU**, which is why this is the one
  sizing input keyed to the executable rather than to telemetry: the same RX 7900
  XTX runs either build, and they differ by 0.4 GB. `NoteBackendRuntime`
  (`vram.go`) classifies `settings.serverExe` by path marker (`rocm`, `hipblas`,
  a delimited `hip`) and is called from `LoadGenerateFile`, the choke point every
  sizing path shares, so emit / editor preview / spawn guard never disagree. A
  path that names no runtime leaves the previous verdict standing — a bare
  `llama-server.exe` is not evidence of Vulkan — and Vulkan is the non-CUDA
  default because it is both the installer's pick for a discrete GPU and the
  cheaper of the two, so an unreadable path can never silently inflate the fleet.

  Provenance, one PEAK measurement each on the same RX 7900 XTX (dedicated +
  shared, mid-generation):

  - **Vulkan 0.4** — b10405-vulkan, Qwen3.6-27B UD-Q4_K_XL, ctx 102400, `-ngl 99`:
    20.27 GB dedicated + 2.11 GB shared = 22.38 GB real vs a ~22.4 GB estimate
    already charging 0.4. Residual ~0.
  - **ROCm 0.8** — lemonade b1328-llama-windows-rocm-gfx110x, Qwen3.8-27B-GSQ-RCO
    IQ3_S + baked MTP, ctx 151552, `-ngl 99`: ~0.4 GB *over* a 19.12 GB estimate
    that already charged 0.4.

  The mechanism is why this is a model and not a fudge: hipBLASLt/rocBLAS page
  Tensile kernel code objects for the target arch into VRAM and Vulkan has no
  equivalent. They load **lazily, on the first real GEMM**, which also explains
  why the older ROCm numbers that produced the original 0.4 came in low — they
  were taken on an idle process. The PEAK warning below applies to this
  constant's own derivation, not just to the graph term.

  Each side is n=1. A third data point on either runtime should move the number
  rather than be explained away.

- **`computeLogitsTokens` is 1024, not 256.** llama.cpp sizes the output *tensor*
  by `n_outputs`, but the measured CUDA compute buffer still grows with the
  physical batch (output projection / cuBLAS workspace tiled over the ubatch). At
  256 the estimate was nearly ub-blind (+31 MB going 512→1024), so the sizer never
  charged the extra ub cost and over-committed — ~0.5 GB spill on Qwen3.6-35B-A3B/8 GB.
  1024 (== the common max ub) reproduces the measured +0.5 GB.
- **`VocabSize`** comes from `token_embd.weight`/`output.weight` tensor elems ÷
  `EmbeddingLength` (`gguf.go`); 0 dims → flat `computeFallbackGB`.
- **`DetectGpuCompute` must run before anything sizes a model** — hence its
  unconditional call in `cmd/quartermaster/quartermaster.go`. It used to sit inside the `-generate`
  branch, so a serve-only start sized a Vulkan box as CUDA.
- `effectiveUb` is shared by sizer and emit, so the charged ub matches the emitted `-ub`.

### Measure at PEAK or you will "prove" it is fat and plan into a spill

The model is CUDA-shaped, so scaling `computeBufFactor` down on Vulkan/ROCm looks
obviously right — it is a trap. An idle llama-server (loaded, one short prompt) holds
~1.9 GB less than the same process mid-generation: `--ctx-checkpoints` copies
(~0.18 GB each, 2 live), the exercised compute buffer, and the MTP draft context only
appear under a real prompt.

Measured, RX 7900 XTX (b10405-vulkan, Qwen3.6-27B UD-Q4_K_XL, vocab 248320 /
embd 5120 / ub 1024 / ctx 102400, `-ngl 99`): **idle** 20.51 GB dedicated (vs
20.37 GB modeled weights+KV+draft — making the 1.10 GB compute term look ~1.6 GB
over-charged) but **generating** 20.27 GB dedicated **+ 2.11 GB shared** = 22.38 GB
real, against a ~22.4 GB estimate. The estimate was right; the idle comparison was not.

This build prints no `compute buffer size` line at any verbosity, so per-process PDH
counters (`\GPU Process Memory(*)\Dedicated Usage` **and** `Shared Usage`) are the only
measurement — reading dedicated alone hides a spill completely, since demoted bytes
leave that counter.

### Windows over-commit degrades silently instead of failing

WDDM demotes allocations to system memory when a process exceeds its per-process budget
(below physical, and shrinking under pressure from other apps), so the adapter gauge
plateaus *under* the cap while the overflow moves to shared — 21.88/23.98 GB dedicated
while llama held 2.11 GB shared. Symptom: ~12× prefill collapse (644 t/s at `-ngl 64` →
53 t/s at `-ngl 99`, same model and build) plus desktop stutter as `dwm` gets evicted
(0.66 GB shared).

Consequences for the sizer: **fitting every layer is not the goal** — 64 layers with
~0.8 GB slack beats 65 layers with none by 12× — and the reachable ceiling is meaningfully
below physical, so a plan targeting ~100% of live free VRAM lands on the wrong side of the
line whenever desktop usage drifts a few hundred MB.

## Batch flags (`-ub` / `-b` / `--n-cpu-moe`)

Bench-validated, not folklore (Qwen3.5-35B-A3B IQ4_XS, 8 GB/32 GB rig):

- **`-ub` is prefill-only** (decode flat) and, *on MoE with CPU expert offload*, scales
  monotonically with **no plateau through 1024** — "smaller ub is faster" is false there.
  A bigger micro-batch amortises the per-batch PCIe expert fetch (**380 → 647 t/s** going
  512 → 1024 at `b=2048`). `computeBufferGB` charges its ~1 GB so the sizer won't
  over-allocate ctx and spill.
- **The dense default is 512, not 1024** (`effectiveUb` keys on `meta.IsMoE`). A
  fully-GPU-resident dense model has no expert fetch to amortise, so the bigger batch buys
  nothing: on a 7900 XTX with Qwen3.8-27B-UD-Q4_K_XL at `b=2048`, pp2048 measured
  **682 / 679 / 667 t/s at ub 512 / 1024 / 2048** — flat-to-inverted, 512 ~2% ahead at
  every depth (d0 682 vs 667, d16k 543 vs 532, d65k 335 vs 327). Because
  `computeLogitsTokens` caps the vocab-scaled term at exactly 1024, halving ub halves both
  that term and activations: **~0.37 GB back** on a 27B/151k-vocab model, better spent as
  ctx. A fully-resident *MoE* keeps 1024. Measured since (Qwen4-35B-A3B UD-IQ4_XS, 7900 XTX,
  2026-12-05, every expert on the GPU): **ub 2048 is +3-4% prefill over 1024, decode flat**,
  for a bigger compute buffer. Recorded only; the default did not move, because on a card
  where the MoE only just fits that buffer is what spills an expert layer.
- **But 1024 never costs an expert layer** (`moeub.go`). When the auto-ub plan puts
  experts on the CPU, the sizer re-prices compute buffer, MTP graph and DFlash draft context
  at **ub 512** and keeps that plan if every expert comes home (`keepsExpertsHomePlan`, the
  drafter rule's test, which runs first). Same model, 10 slots x 10k, q8 KV, `-b 2048`, all
  experts on the GPU (2026-12-06): ub 1024 = 88.5 solo / 177.4 x4 / 182.6 x10 t/s decode,
  3841 t/s for 10x8k prompts; ub 512 = 86.1 / 170.7 / 175.2, 3087. So 512 costs ~4% decode
  and ~20% batched prefill, against ~32% decode and ~65% prefill for spilled experts. A
  pinned ub (model, variant, custom args) or pinned placement is left alone. The emitted
  entry carries `# ub 512: the auto ub pushed expert layers to the CPU`.
- **`-b` is decoupled from `-ub`, fixed at 2048** (clamped `>=ub`, `<=ctx`). A logical
  batch above the physical one pipelines more micro-batches per `decode()`, overlapping
  CPU expert-fetch with GPU compute: **+20–38% prefill, plateau at 2048, zero extra VRAM**
  (the compute buffer is sized by ub only). Previously `-b == -ub`.
- The real decode lever is neither: the emitted MoE placement (`-ngl 99 --n-cpu-moe N`) is
  **~2× the decode of pure layer-offload** (`-ngl 12`).

## MoE expert share

**Two share tables.** `plan.go` has `moeExpertShare` (planner); `generate.go` has
`genMoeShare` (generation-side ctx sizing + `forceLowActiveMoE`), which adds `qwen35moe`.
Both are only a *fallback*: `effectiveShare` prefers the exact `Metadata.ExpertWeightShare`
derived from the tensor section, using the arch table only when that is 0.

`plan.go`'s `densePlacement` **intentionally diverges** from the PowerShell original
(it fixes a per-layer KV-reserve bug) — see the comment at `plan.go`.

**A partial dense placement does not carry the io weights.** `token_embd.weight` and
`output.weight` belong to no block: llama.cpp keeps the embedding on the CPU always and moves
the output head to the GPU only when `-ngl` exceeds `block_count`. So for `-ngl <= blocks`,
`denseCost` (shared by `densePlacement` and `estForOffload`) spreads only
`FileSizeGB - IoWeightsGB` across the blocks and books the io pair as host RAM. On the 248k-vocab
27B the pair is 1.64 GB, and charging it as a share of the file put three measured loads
(`-ngl 56/50/52`) ~1.9 GB over their real dedicated VRAM, so the spawn guard spilled layers
that fit. `-ngl > blocks` (whole model) keeps whole-file costing because its ctx constants were
calibrated at `-ngl 99`, and `densePlacement` takes that last step only where the whole-file
rule allows it. `IoWeightsGB == 0` (unsized) reproduces the old costing exactly.

## KV quant

**Defaults to `f16`, steps down only under VRAM pressure.** `defaultKvQuant` (`kvcost.go`)
is the single default picker used by `emitModel`, `EstimatePlan` and `RenderSoloCmd` (that
last one used to hardcode `q8_0` with no MoE branch, so the editor previewed a KV type the
config never emitted).

- Auto = `f16` for every arch; `q8_0` only when `f16` can't reach `denseMinCtx` inside the
  model's budget. A quantized KV's cost shows up in long-context recall and multi-turn tool
  use well before perplexity moves, so a shrunken window is the lesser loss.
- `settings.kvQuant` pins one type fleet-wide and skips the decision.
- **`bf16` is never the auto pick**: same 2 bytes as `f16` but spends mantissa bits on
  exponent range K/V activations don't need, and `f16` is the native flash-attention path.
- Validation is `ValidKvPair`: llama's `kv_cache_types` (`f32 f16 bf16 q8_0 q5_1 q5_0 q4_1
  q4_0 iq4_nl`), K and V matched. Anything else — including a typo —
  resets to the default rather than being emitted and killing the spawn. A per-model/variant
  override only takes effect if it is itself valid and matched.
- **`iq4_nl` is a per-model pin only**, refused as a `settings.kvQuant` fleet pin: upstream
  compiles no GPU flash-attention kernel for it (attention falls to the CPU), the rdna-boosts
  build with `GGML_CUDA_FA_QUANTS=...;iq4_nl-iq4_nl` does.
- **`kvSwa`** (`Override`/`VariantSpec`, `--cache-type-k-swa X --cache-type-v-swa X`) gives the
  sliding-window layers their own type. `kvSwaType` is the one gate for emission AND pricing:
  a known type, a model with SWA layers, and a backend whose `--help` lists the flag (upstream
  PR #35154, open 2026-12; QM's rdna-boosts r563 carries a same-spelling shim). It moves only
  `ConstGB` (`GetKvCostModelSwa`). Why it exists: on Muse Glimmer 1.5 (39 SWA / 13 global
  layers) ~80% of a 4-bit KV's error came from the SWA layers. iq4_nl on all 52 layers was
  mean KLD 0.0129 vs f16; iq4_nl global + f16 SWA was 0.0027, the same as the q4_1 recipe
  Meta trained for (0.0027), for ~100 MB of f16 windows. The shim is process-wide, so the
  DFlash drafter's SWA cache is priced at the pin too (upstream keeps it on `-ctkd`: a few
  MiB conservative once QM runs that).

`GetKvCostModel` gives KV size as `Slope*ctx + Const` GB, SWA/hybrid-SSM aware; `Const` is 0
for plain attention. `GetDenseCtx` is the speed-first dense context picker (avoid offloading
just to grow ctx).

**KV is counted per cache SLOT, not per physical layer.** A looped model (`inkling2_loop`:
`loop.start/end/count` = 6/18/3) re-runs layers `[start,end)` `count` times, and llama.cpp gives
every visit its own KV: `Metadata.KvSlots()` = `BlockCount + (count-1)*(end-start)` (24 -> 48),
`PhysLayer(slot)` maps a visit back to its layer for the SWA/full test. Counting physical layers
under-sized Inkling 2 Mini's KV by ~2x. Verified against `llama-fit-params -lv 10` (816 MiB full +
170 MiB SWA at 49k q8_0, `inkling2_test.go`). Partial offload is still priced per physical layer.

- `attention.sliding_window_pattern` comes in two shapes: a uint32 period (old gemma3) or a
  **bool array, one per layer, true = SWA** (gemma 4, inkling). The array wins when its length
  matches `BlockCount`; otherwise the period/every-6th default applies. Gemma-4-E2B was mis-read
  as 5 full / 30 SWA before; the array says 7/28.
- An SWA layer holds `n_swa + n_ubatch` cells, not `n_swa` (measured: 2048 at window 1024,
  ub 1024). `swaUbatchCells` charges the 1024 MoE ub ceiling everywhere: conservative for dense.
- Not modelled: inkling's short-conv recurrent state (~7 MiB, negligible), and the FA
  indexed-bias requirement. A llama.cpp without the backend's indexed-bias kernel (HIP before
  2a33525 / b1391, Vulkan before f89a243) falls back to a dense f32 bias mask of
  ~198 B x n_ctx x n_ubatch (9.9 GiB at 49k) that no estimate here accounts for.

## Context checkpoints

**Checkpoints reserve VRAM and shrink ctx.** Beyond emitting the `--ctx-checkpoints` count,
`checkpointReserveGB` (`generate_sizing.go`) reserves VRAM for them inside `sizeProfile`
(split across GPU/CPU KV reserve at partial offload), so a model with checkpoints gets a
smaller usable ctx — asserted by `checkpoint_test.go`. Cost is `n * (kvConstGB + perTokGB*step)`:
**`kvConstGB` is paid per snapshot**, which is why SWA (gemma) is the expensive case and
recurrent/plain (`kvConstGB` ~0) is nearly free.

**Count and spacing are tuned together.** Because the const term is per-snapshot but the
spacing term is not, rewind coverage is bought with a **wider `--checkpoint-min-step`, not
more snapshots**:

- `defaultCheckpointMinStep` emits `-cms 1024` for SWA (`swaCheckpointMinStep`), keeps
  llama's 256 elsewhere; emitted only when it differs from llama's default.
- `defaultCtxCheckpoints`: SWA 3 (was 6 — 6 × the whole window state reserved GBs on
  gemma-class models and crowded out ctx), plain attention 3 at default spacing.
- **Recurrent/hybrid emit 2** (`meta.FullAttnInterval > 0` — GatedDeltaNet/SSM, e.g. Qwen3.6).
  Was `0` (checkpoint restore landed at the wrong position → `non-consecutive token position`
  spam + full reprocess, llama.cpp #21831) but **fixed in the current build** (genVersion v18,
  2026-07-17): verified on qwen3.6-27b — after clobbering the slot with a divergent prompt,
  returning to a prior 3524-tok prompt restored 3520 tok from a checkpoint (4 reprocessed),
  zero spam; ckpt=0 fully reprocessed. Hybrid KV is cheap (~1/4 layers full-attn) so 2 is
  nearly free.
- The **emitted flag and the charged reserve share one resolver** (`effectiveCheckpointMinStep`)
  via `profile.CheckpointMinStep`, so they can't drift. A pinned `Override.CheckpointMinStep` /
  `VariantSpec.CheckpointMinStep` still wins (variants **inherit** the model-wide spacing,
  matching the effOv merge at emit — unlike `ctxCheckpoints`, which is standalone per variant).
  `LiveOffloadArgs` and the config-editor estimate both parse `-cms`.

This is the **in-RAM same-process** checkpoint path, separate from the server's slot-cache **disk**
path. On hybrids the disk path's *exact* save/restore works (measured 2026-08-19: 32,032 of 32,057
tokens reused across a process restart, prefill 60.6s → 0.35s); only its *partial-prefix seeding*
stays gated — see `internal/server/slotcache.md` (`seedSkip`). Repro is `kvcache_probe.py append`,
not `swap` (`swap` resends an identical prompt, which needs a rewind and always looks like a miss
on these archs).

## Speculative decoding / drafters

**DFlash drafters auto-detect and link like MTP sidecars, but DFlash is never auto-selected.**

- `discover.go`'s `dflashFileRe` matches "dflash" anywhere in a filename (publishers use it
  as an infix, unlike MTP's `mtp-` prefix) and pairs it to the same-dir target via
  `GgufRow.DraftPath`/`DraftKind`/`DraftSizeGB` — same `draftByDir` pass as MTP, different
  regex + kind.
- The header is the real signal: any gguf with `general.architecture=dflash` is a drafter
  (`isDflashDraft`), whatever its name, and is never served standalone. That covers **DSpark**
  (`dspark-Inkling-2-Mini-*.gguf`, also matched by the regex), which is kind `dflash` on purpose:
  upstream `--spec-type draft-dflash` reads the variant (dflash/dflash2/dspark) from the draft
  file and builds the matching implementation, so no separate spec kind is needed. The variant is
  still read (`Metadata.DflashVariant`, from the tensor table the way llama.cpp decides it:
  `markov_w1` = dspark, `selector_hidden` = dflash2, a `lilicorr.hidden_size` key = lilicorr) and
  served as `draftVariant`, so the editor's chip says `draft-dflash (DSpark)`: a bare
  `draft-dflash` chip read as "my DSpark file is missing".
- `effectiveSpec` defaults to the free baked-MTP head chained with model-less ngram
  (`meta.IsMTP` → `draft-mtp+ngram-mod`, benched better than mtp alone), else plain `ngram-mod`.
- **On an MoE the AUTO drafter must never cost expert layers** (`drafterdrop.go`). When the
  sized plan has `--n-cpu-moe > 0` and a drafter in its auto spec, generate (and
  `EstimatePlan`, for the preview) re-sizes with the drafter's pad, graph, KV slope and
  DFlash fixed cost removed, and adopts that plan when every expert lands on the GPU with no
  fewer layers and a window no smaller than `min(base, denseMinCtx)`. The profile then emits
  `prof.Spec` = the chain minus its drafters (`ngram-mod`, or `none` when nothing is left;
  never `""`, which means AUTO and would bring the drafter back) plus a `# spec ...: the auto
  drafter was dropped` comment. Measured on Qwen4-35B-A3B (2026-12-05): all experts home
  without MTP = ~4000 t/s prefill / 115-120 decode; MTP at `--n-cpu-moe 4` lost 23% prefill
  on HIP and most of its decode gain. Out of scope: dense models (MTP is up to 1.59x decode
  there), a spec the user chose, a pinned placement, KV in RAM, `device: cpu`. **Generate
  only**: the spawn guard re-places the argv's own spec and never drops a drafter, so a
  card that got tighter since generate still spills with the drafter on.
- A paired DFlash file takes effect **only** via an explicit `spec: draft-dflash` override.
  It used to auto-default when decode was GPU-bound (+17% on a short flat-prompt MoE bench),
  but real multi-turn use at the 100k tier craters: DFlash's resident draft weights *and* its
  own full-context KV compound against a tight budget as the session grows, hitting an
  oversubscription cliff mtp can't (mtp has no separate weights or KV). Still a legitimate
  opt-in for short-lived/fresh-context work.
- `buildCmdLines` emits `-md`/`-ngld 99` and defaults `--spec-draft-n-max` to **5** for dflash
  (n-max sweep on Qwen3.6-35B-A3B: ~15% reasoning tg over n=3/4, ties n=6) vs **2** for MTP,
  and **2** for a DSpark drafter (`dsparkDraftNMax`, keyed on `Metadata.DflashVariant`):
  on Inkling 2 Mini n=2/3/4/5 measured 1.14x/1.09x/1.01x/0.94x decode vs no drafter,
  because positions past the first are rarely accepted and each one is a verify token
  through a 128-expert MoE. `SpecDraftNMax` overrides all of them.
- **Never opt in on dense/CPU-bound models:** on Dense-27B it merely ties mtp on decode, costs
  1.43 GB resident, and the draft's own prefill craters pp by −55%.
- Any separate draft file is charged via `draftOverheadGB` = real on-disk size + 0.1 GB pad.
- A **separate DFlash drafter** (DFlash, DSpark) is ALSO priced from its own gguf dims
  (`dflashdraft.go`: `dflashDraftCost`), because its draft context inherits
  the target's `n_ctx` and `n_ubatch` and most of its cost grows with the window. Per cell of
  the `-c` pool: its own iSWA KV (`GetKvCostModel` on the drafter), the FA path's f16 copy of
  one layer's K and V when the cache is quantized (`n_kv x (k+v) x 2`, absent at f16), and
  **6 B x draft-ub** of attention masks on the device, plus the same again in pinned host
  memory (not charged, it is not VRAM). The slope joins `profile.DraftSlopeGB`; SWA windows
  and activations are a constant. Fitted with llama-fit-params on Inkling 2 Mini at ub
  256/512/1024 across two windows (device slope `4096 + 6 x ub`, host `6 x ub`, to the MiB)
  and checked against a real load: Inkling + DSpark at 180k/ub 1024/q8_0 held 4.19 GB more
  than Inkling alone, against 0.58 GB charged. The ~3.5 GB gap went to WDDM shared memory.
  The constant also carries the **target-features buffer**: one `-b x n_embd` f32 device
  buffer per `dflash.target_layers` entry (`Metadata.DflashTargetLayers`; 72 MiB for DSpark).
  Verified with `-lv 10` on a real load (-c 114688, draft ub 256): 21375 MiB resident
  against a 20.8 GB plan, the ~90 MiB gap being that buffer plus 18 MiB of target compute.
- **Except an all-SWA drafter** (DFlash2, e.g. Muse Glimmer 1.5's 5 layers at a 2048
  window): with no full-attention layer its only KV is the window cache, so the FA copy and
  the masks span `n_swa + max(draft ub, 1024)` cells and join the constant; the slope is 0.
  Measured on r563 (q8_0, draft ub 256): -c 282624 -> 409600 grew the process 873 MiB, the
  target's global-layer KV alone (6.9 KB/cell), and a 340k-deep prefill held VRAM flat after
  one graph realloc. The per-cell charge had added 5.6 KB/cell, ~2.2 GB at 409600.
- So `buildCmdLines` emits **`--spec-draft-n-ubatch 256`** for a DFlash chain when the
  backend's `--help` advertises it (`autoDraftUb`, gated on `BackendFlags`; floor
  `slots x max(n_max+1, 16)`, omitted when the target ub is already that small). At 180k it
  spares 0.77 GiB of device masks and as much host. The injection pass walks target features
  in draft-ub chunks, so this is a supported mode, not a hack. Sizing reads the same pick via
  `effectiveDraftUb`; a custom `--spec-draft-n-ubatch` is a pin (`Pins.DraftUb`), and a
  decoded argv without the flag sizes at its own `-ub` (`DraftUb: -1`).
- A **baked-in MTP nextn layer** (no file) is charged in three parts: its own compute
  **graph** (`mtpDraftComputeGB`, = `computeGraphGB` at the same ub, since the draft
  context inherits `params_base` and so projects over the same vocabulary at the same
  physical batch: on Qwen3.8-27B that logits term alone is 0.47 GiB of a 0.55 GiB
  buffer), a flat `mtpDraftPadGB` (0.15 GB, now only the second context's non-graph
  allocations: its scheduler and state buffers), plus a **ctx-scaled KV slope**,
  `mtpDraftSlopeGB` =
  `nextn_predict_layers x n_kv_heads x (k_len*bK + v_len*bV)`, carried in
  `profile.DraftSlopeGB` and added to the per-token slope the sizer solves ctx against.
  llama-server does not run the nextn head inside the main context: it builds a **second
  `llama_context` over the same model** at the target's full `n_ctx`, filtered to the nextn
  layers, so the drafter's KV grows with the window. The old flat 0.34 GB was ~3x too fat at
  32k and half the real cost at 160k (Qwen3.8-27B: 1 nextn layer, 0.61 GB of f16 KV at
  159744). The graph charge replaced `mtpDraftPadGB` carrying all of it, which was ~4x
  short: Qwen3.8-27B at ctx 114688 measured 15.82 GiB per-process against 13.95 GiB of
  modeled components. It rides in `EstimateResult.DraftGB`, not `ComputeBufGB`, and is
  skipped for a separate draft gguf (already priced by its weights) or when the gguf
  carries no vocab/embd dims (pad only, as `computeBufferGB` falls back to
  `computeFallbackGB`).
- That second context takes its cache type from `-ctkd`/`-ctvd`, which llama defaults to
  **f16 regardless of `-ctk`**. `buildCmdLines` therefore emits both for ANY active draft
  spec (not just when a `-md` file is attached), defaulted to the model's own `-ctk`/`-ctv`,
  which halves the drafter's KV on a q8_0 model. `Override.KvKDraft/KvVDraft` still win.

## RoPE scaling

**The only thing that lifts the trained-ctx ceiling, and it derives its own factor.** Every
sizing path goes through `ropeCeiling(meta, ov.RopeScaling, ov.Ctx)` (`rope.go`):
`""`/`"none"` clamp to the trained length (a bigger window over untrained positions is
garbage, not more context); `linear`/`yarn` raise the ceiling to the requested ctx bounded by
`maxRopeFactor` (8×).

Four call sites: `generate.go` per model **and** per profile (a variant can enable it alone),
`generate_cmd.go` preview, `estimate.go` — plus `EstimateInput.RopeScaling`, so the cogwheel
preview and the spawn-time `LiveOffloadArgs` re-sizer size the same window the launch gets.

`buildCmdLines` also emits a **derived** `--rope-scale` = `ropeFactor(meta, ctx)` (ratio
rounded UP to a half step) whenever a scaling type is set with no explicit factor — a bare
`--rope-scaling yarn` leaves llama.cpp on the gguf's own factor (1.0 unless the publisher
fine-tuned for extension), i.e. the flag is on and does nothing. An explicit `ropeScale`
always wins.

## Pinned custom launch arguments

A model's custom launch arguments are constraints on the plan, not only on the argv
(`pins.go`; design in [`../ui-svelte/launch-args.md`](../ui-svelte/launch-args.md)). `PinsFromArgs`
reads the flags the sizer models (`-c`, `-ngl`/`--n-cpu-moe`, `-ctk`/`-ctv`, `--no-kv-offload`,
`--parallel`, `-ub`, `--spec-type`, `--rope-scaling`, `--ctx-checkpoints`, `-cms`), and `emitModel`,
`RenderSoloCmdLayers` and `EstimatePlan` fold them in. The emitted occurrence of each flag then says
the same thing as the text that replaces it, and `estVramGB`/`estRamGB` describe the launch that
actually runs. Two conventions matter:

- `-c` is the shared POOL. `profile.Ctx` is the per-slot window, so a pin divides by `--parallel`
  (`buildCmdLines` multiplies it back out), and `EstimateInput.Parallel` makes the preview charge
  every slot's share of the KV.
- A pinned window is used EXACTLY (`profile.CtxExact`, `EstimateInput.CtxExact`): no `RoundedCtx`
  floor to a 4096 multiple, the way an auto pick is rounded, and no shrink to the RAM budget in the
  KV-in-RAM branch (the plan reports the overflow instead).
- An explicit unpinned window (override / variant / tier `ctx`) is exact too when it fits (v148):
  only the sizer's OWN picks and a window it had to cut for VRAM land on a 4096 multiple. The old
  floor turned a fleet of 13 slots x 10080 (a 128k pool) into 13 x 8192.

Unmodeled flags (samplers, `-cram`, ...) still win at spawn and do not move the plan.

## FA staging arena (`fastage.go`)

The rdna-boosts fork converts a quantized K/V prefix to f16 before a prefill FA op on
RDNA3/4 (`ggml-cuda/fattn-common.cuh`), into a device arena **outside the compute-graph
reserve**: nothing at load shows it, it grows as a prompt deepens, and it never shrinks. On
Windows every step of its growth ladder stays committed (the fork's issue #138).

- **Detected**, not configured: the `GGML_CUDA_FA_STAGE_MAX_MB` string in the exe or a
  `ggml*`/`libggml*` file beside it (on Windows it lives in `ggml-hip.dll`, 252 MB, scanned
  once per size+mtime). A stock build has no arena and prices nothing.
- **Size**: per staged operand (K, V; an `f16` side is not staged, `bf16` is) the widest
  attention layer's `n_kv_heads x head_dim x 2 B` per cell, x slots, up to
  `GGML_CUDA_FA_STAGE_MAX_MB` (default 512 MiB, `0` = unbounded) per operand;
  `GGML_CUDA_FA_STAGE_CHUNK=<rows>` caps it at a ring of that many rows. The env is the one
  the process launches with (row + model + variant; at spawn, the entry's `env:`).
- **OFF by default (v163)**: `launchEnv` puts `GGML_CUDA_FA_STAGE_MAX_MB=1` under every other
  env layer of a staging build (`faStageDefaultEnv`). Every operand is then over the cap and
  reads natively, and the priced arena rounds to nothing (`faStageGB` is not emitted). The
  fork measured only +1.3% pp at 32k and +4.5% at 150k (RDNA4), against 0.7-0.9 GB of window
  on a 24 GB card. **Opt in** by setting the variable on the backend row or the model
  (`512` = the fork's default); the sizer then prices it from that value. NOT `0` to disable:
  `0` is unbounded.
- **Windows retain factor 1.82**: measured on Muse Glimmer 1.5 at -c 409600 q8_0, a
  320k-token prefill grew the process +65 / +261 / +401 MiB. The last step is the final arena
  to the MiB (2 x 409600 x 256 x 2 B), the total 1.82x it.
- **Two regimes in `sizeProfile`**: solve the window with the arena as an extra slope; if that
  window runs the arena past its cap, solve again with the capped arena as a KV constant. It
  rides in `kvReserve` (so placement and `estVramGB` carry it) but never in the checkpoint
  math. `EstimatePlan` reports it under the compute buffer.
- **Credit**: the post-load measurement is taken after a SHALLOW request, before the arena
  exists, so it would hand the arena back as credit. The entry emits `faStageGB:` (the arena
  at its window) and the server adds it to the headroom the credit is computed against. A
  measurement taken after a deep request includes the arena and lowers the credit, which is
  the safe direction.
- Not gated on the GPU arch: the marker says the build stages, and the fork is RDNA-only.

## Measured VRAM credit (`vramcredit.go`)

The estimate is a model and runs high on some builds and arches; on a tight card a high
estimate is real speed lost, because generate spills layers to cover memory the process
never allocates (Qwen4-35B-A3B's `-32k` entry: est 22.8 GB, 20.98 GB measured). So the
post-load VRAM check (`internal/server/vramdemotion.go`) files each llama load's dedicated
VRAM against its estimate, and generate gives the overshoot back:

- **Store**: `vram-calibration.json` beside the generate file, model id ->
  `{key, gb, estGB, vramMB, measuredAt}`. Machine-written only, kept out of the sidecar.
  Loaded in `LoadGenerateFile` (unexported `Settings.vramCredits`) and folded into the
  inputs hash (model/key/GB only), so a credit change regenerates.
- **Credit** = `quantize(uncreditedEst - vramOverheadGB - 0.25 slack - dedicated)`, floored to
  0.25 GB steps, capped at 1.5 GB. The 0.25 step is also the hysteresis: the stored value only
  moves when a reading differs from it by a full step. Two-way: a smaller overshoot lowers it;
  a DEMOTED load wipes it. The headroom is never claimed, so an entry whose estimate is off by
  less than `vramOverheadGB` gets nothing (the main Qwen4 entry: est 22.6 vs 21.73 GB = 0).
- **Key** (`calibrationKey`): genVersion, profile name, backend exe and model file
  (path/size/mtime), `computeBufFactor`, the model's whole override JSON. NOT the budget:
  autoVram moves it every boot and the overshoot is a property of the estimate. A credit
  under another key is ignored, and the next measurement drops it.
- **Applied** as negative per-profile `Overhead` before `sizeProfile`, and again by the spawn
  guard (`EstimateInput.VramCreditGB`, from the emitted `vramCreditGB:`). Generate has to: the
  guard only ever offloads MORE than the baked plan. The guard has to: otherwise it re-places
  the credited plan against the raw estimate and spills it back.
- **Not calibrated**: multi-GPU (one reading cannot say which card overshot), a profile with a
  GPU-resident projector (CLIP allocates on the first image, after the check), `device: cpu`.
  Those profiles emit no `calibrationKey:`, and the server files nothing without one.
- A credit change logs `vram credit A -> B GB` and runs `regenReload` in the background. The
  running process keeps its argv (in-place reload); the next load is placed with the credit.

## Emitted footprint (`estVramGB` / `estRamGB`)

**The sizer's footprint is emitted, not just a comment.** Every sizing emitter writes a
per-model `estVramGB:` line (`writeEstVram`, `generate_emit.go`) from the same number the
estimate already computed — `plan.EstVramGB` for LLMs, the `--max-vram` cap for image, the
vllm pool for vllm, size+overhead for embedding/qwentts.

That field is the **admission input** for the router's VRAM-budget-aware multi-load
(`internal/router/group.go`), paired with the top-level `vramBudgetGB:` (`emitVramBudget`,
= `settings.targetVramGB`, withheld when `settings.multiResident: false`).

- **CPU-resident classes deliberately emit nothing**: ASR (parakeet), SAM and TTS.cpp run on
  the CPU, so charging them GPU budget would evict a chat model for something that never
  wanted VRAM. Absent = unknown, which the router reads as "fall back to the static group
  policy" — never as 0 GB.
- **Consequence: a new emitter that puts weights on the GPU must call `writeEstVram`** or its
  model can never be co-resident.
- `writeEstRam` writes the companion `estRamGB:` (the weights/KV share that does *not* fit on
  the GPU) — purely informational, surfaced as the Models table's Est RAM column so a partial
  offload's system-memory cost is visible before loading. Nothing in the router reads it.
