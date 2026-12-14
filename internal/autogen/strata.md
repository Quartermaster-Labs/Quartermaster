# autogen - the Strata backend

`strata.go` (emitter, discovery), `internal/server/strataconfig.go` (spawn-time run-config
materializer). Strata (https://github.com/Niko1221/Strata, MIT) is a Python control server plus a
C++ engine that runs MoE models too big for VRAM by streaming experts from host RAM. QM treats it as
a backend KIND `strata`, class `llm`, beside `llama` and `vllm`.

Pinned release: **v0.2.26** (Terminal `strata-control-0.1.74`, engine `strata-q4-lite` 0.1.74).
File references below are to that release's source; "live" means observed on the dev box (AMD RX
7900 XTX, `hip-rdna3` engine flavour, Windows 11, 31 GB RAM).

**Also tested: v0.2.28 (2026-12-05), Control and engine `strata-q4-lite` 0.1.75.1**, through QM with
no code change. The run config, the derived config (scheduler off), `--vram-reserve-mib` (QM's 1152
beats the engine's new Windows default of 1.5 GB kept free), MTP and the load log all work as on 0.1.74.
The learned profile recorded the load under `0.1.75.1` and its 0.1.74 fit predicted 7466 slots for
7555 real. Decode matched 0.1.74 (cap61 104.5, hept 128.8 t/s at 256k). Prefill at 24k read 1961-2026
t/s against 2269, which is the RAM, not the engine: the RAM copy is `available - --ram-keep-gib - ~0.7
GiB` on both versions, and that session had ~0.5 GiB less available (15.0 vs 15.4-15.6 GiB), so 77% of
the prompt path's lend slots read from the SSD instead of 53-71%. Prefill on this box is that sensitive
to free RAM.

## The one rule

QM has ONE scheduler (`AGENTS.md`, "Architectural invariant"). Strata ships its own: lazy load, idle
unload, a free-VRAM admission floor, a before-load hook, an activity lease. Every one of those is
forced off in the run config QM launches, so Strata is a model server QM starts and stops, never a
second thing deciding residency.

## Verified facts

### Install layout (live, `E:\Apps\LLM\Strata`)

| Path | What |
|---|---|
| `terminal\<ver>\` + `terminal\current` (link) | the Terminal: bundled `python\python.exe`, `strata.py`, `setup.py`, `serve\server.py`, `bin\strata.cmd` |
| `components\shapes\q4_lite\engine\<ver>-windows-x86_64-hip-rdna3\` | engine package: `strata.exe`, `strata-q4-lite.exe`, `strata-device.exe`, HIP dlls |
| `install\strata-<model>.json` | one RUN CONFIG per installed model (plus a `.log` and a `run-*.bat`) |
| `<models dir>\packs\<model>\` | converted weights (`dense.bin`, `tokenizer\`, index files) |

The data dir is the parent of `terminal\`, `components\` and `install\`. The Terminal finds the engine
only through `STRATA_COMPONENTS_DIR` (live: without it the start fails with "no engine package").

### Entrypoint and environment

- `bin\strata.cmd` hands over to the bundled python with `strata.py %*` (`bin/strata.cmd`, the
  `:bundled` label sets `PYTHONNOUSERSITE=1`, clears `PYTHONHOME`/`PYTHONPATH`; line 7 sets
  `PYTHONUTF8=1`).
- `strata serve --config CONFIG.json [--host H] [--port P] [--engine strata|mock] [--ready-file F]
  [--shutdown-timeout S] [--plan --output json] [--output human|json|jsonl]` (`strata_cli/cli.py`
  `_serve` ~1005, `_serve_jsonl` ~928; `--profile` is an alias of `--config`). `--plan --output json`
  prints the effective `engine_argv` without starting anything.
- `serve` runs the Python server IN-PROCESS (no second python) and takes a shared activity lease.
  Run configs written by Strata's own launcher use `serve\server.py --engine strata --config ... --port`
  directly (the generated `run-*.bat`), which is the same server.
- Env that mattered live: `STRATA_DATA_DIR`, `STRATA_COMPONENTS_DIR`, `STRATA_INSTALL_DIR`,
  `STRATA_CONTROL_INSTALL=1`, `PYTHONUTF8=1`, `PYTHONNOUSERSITE=1`, `PYTHONPATH=<terminal root>`.
  QM sets all of them in the model's `env:` list (derived from the backend path).
- **The HTTP port binds only AFTER the engine reports ready** (`serve/server.py` startup order; live
  mock: port opened ~0.3 s after launch, real engine: 1-3 minutes of "loading the experts into RAM").
  So QM's `/health` poll naturally fails until the model is resident.

### Run config (`install\strata-*.json`, `serve/runconfig.py`)

Keys seen live: `exe` (`component:strata-q4-lite`), `args` (the list the ENGINE receives), `cwd`,
`tokenizer`, `model_name`, `arch`, `log`, `port`, `drafting`, `effort`, `thinking`, `backend` (`hip`),
`gpu`, `gpus_asked`, `custom`, `custom_bytes`, `display_name`, `base_family`, `base_model`,
`args_written`, and the lifecycle keys `lazy_load`, `idle_unload_s`, `min_free_vram_mib`,
`before_load`, plus `hip_ordinal`.

- `lazy_load`, `idle_unload_s`, `min_free_vram_mib`, `before_load` are Strata's own scheduler. QM
  writes `false`, `0`, `0` and removes `before_load` in the copy it launches.
- `tokenizer` is the pack's tokenizer folder, and its `chat_template.jinja` is the template the
  engine renders with (the `--native` gguf is a bare trunk with none baked in). `ReadStrataModel`
  scans it with `scanChatTemplate` into `EffortLevels`, emitted as `capabilities.reasoningEffort`;
  without it the playground offered thinking as plain on/off. Qwen4's guard is
  `not in ('xhigh', 'high', 'low', 'off')`, and `off` is dropped (it is the enable_thinking switch).
  The proxy's `applyReasoningEffort` then hands Strata `chat_template_kwargs.reasoning_effort` /
  `enable_thinking`, both of which `serve/frontend.py` reads.
- `gpu` is the DISPLAY-ADAPTER order and is wrong on a box with an iGPU (live: `gpu:1` with no
  `hip_ordinal` -> "no ROCm-capable device"). `hip_ordinal` selects the HIP device (`serve/server.py`
  `hip_visible` ~4209, `child_env` ~4390). QM writes `hip_ordinal` itself from its own device pick.
- `args` carries `--vram-reserve-mib N` (engine flag; the VRAM Strata leaves free), `--kv`,
  `--max-context`, `--spec`, `--prefill`. A native IQ pack REQUIRES `--spec T` with T >= 2 plus
  `--prefill` (live: `--spec 0` is rejected). So "spec off" is not expressible for the native Qwen4
  pack; the baseline is `--spec 2`.
- Strata edits only `EDITABLE` keys of the run config itself (`serve/runconfig.py`); QM never edits
  the user's file, it writes a derived copy (see Design).

### Engine child and stop behaviour

- The server starts the engine (`strata-q4-lite.exe` / `strata.exe --serve`) through a lifeline
  wrapper (`serve/server.py` 379, `serve/lifeline.py`): the child lives in a kill-on-close job object
  owned by the python process, so killing the python process takes the engine with it.
- Live (mock engine, and the real tree seen in `r4.csv`: `python.exe` -> `strata.exe`): a plain
  `taskkill` (no /F) does NOT stop a windowless server; `taskkill /F /T /PID` stops the whole tree and
  VRAM returns to baseline. QM stops processes with `taskkill /t` then `/f /t` (see
  `internal/process/CLAUDE.md`), which is the working path. `install_stop_handlers`
  (`serve/server.py` 9964) covers Ctrl+C/SIGTERM for a foreground run.
- NOT verified live: child-engine survival after a PARENT-ONLY kill with a REAL engine (the real
  load was aborted, see "Live results"). The job-object design says it dies; QM's `/t` kill does not
  rely on that.

### HTTP surface

- `GET /health` (`serve/server.py` ~8225): `{"status":"ok","max_context":N,"model":ID,"family":F,
  "images":bool,"api_key":bool,"image_generation":bool,"loaded":bool,"service":"strata"}`.
- `GET /v1/models`: one entry, `id` = the run config's `model_name`, `status.value` `loaded`,
  `max_model_len`/`context_length`/`max_context_length`/`limit.context`, `meta.n_ctx`.
- `POST /v1/chat/completions` (stream and not): OpenAI shape with `reasoning_content`, `usage` incl.
  `prompt_tokens_details.cached_tokens` and `completion_tokens_details.reasoning_tokens`.
- `timings` is llama.cpp's shape (`serve/server_parts/core.py` `request_timings` 407): `cache_n`,
  `prompt_n`, `prompt_ms`, `prompt_per_second`, `predicted_n`, `predicted_ms`,
  `predicted_per_second`, plus `draft_n`/`draft_n_accepted` only when speculation reports them. Any
  figure can be `null`, and the whole field is absent on the mock engine (`serve/server.py` 7457: it
  rides the LAST stream chunk). So QM's existing llama-style metrics reading applies unchanged.
- Strata auth (`api_key`) is off unless configured; QM talks to it on loopback.

### Models enumeration

`strata models list --json [--install-dir D]` is the machine-readable list, but it needs the whole
Terminal environment to run. Run configs are plain JSON files, so QM discovery reads
`install\strata-*.json` directly: `model_name` is the id, `arch`/`base_family`/`display_name` label
it, `custom_bytes` (when present) is the on-disk model size.

## Design

### Backend row

Kind `strata`, `Path` = `...\terminal\current\bin\strata.cmd` (manual row, no installer needed). The
data dir is derived from the path (walk up to the folder that holds `terminal\` and `install\`);
`Settings.StrataDataDir` overrides it for an unusual layout. Kind `strata` serves class `llm` (so it
shows with the LLM backends) but is **never auto-picked** for a GGUF: a GGUF cannot be run by Strata,
and a star on a Strata row must not capture the GGUF pipeline. It is also ignored by `ClassTaken` and
the star mover, so adding it never steals llama's star.

### Discovery and ids

`emitStrataModels` runs after the GGUF loop. Each run config becomes a model `strata-<model_name>`.
The `strata-` prefix keeps it clear of a GGUF row id; if a GGUF id is still equal, a `-2`, `-3` suffix
is appended. A GGUF explicitly pinned to a Strata row is `# SKIPPED` with the reason. Nothing is
parsed or converted: model preparation is Strata's own `setup.py`.

### Emitter

```
cmd: >
  <strata.cmd> serve --host 127.0.0.1 --port ${PORT} [extra args from Override.CustomArgs]
     # no --config here: the spawn hook appends the derived one
env: STRATA_DATA_DIR=..., STRATA_COMPONENTS_DIR=..., STRATA_INSTALL_DIR=..., STRATA_CONTROL_INSTALL=1
     # strata.cmd sets PYTHONUTF8/PYTHONNOUSERSITE and clears PYTHONPATH itself
checkEndpoint: /health
healthCheckTimeout: 600     # a real load is 1-3 minutes of RAM fill
strata:                     # typed block, see config.StrataConfig
  source: <install\strata-X.json>
  reserveMiB: 1152            # a floor; the spawn raises it (see below)
  maxContext: <Override.Ctx, when pinned>
  hipOrdinal: <Settings.StrataHipOrdinal, only when set>
  ramKeepGiB: <run config's own --ram-keep-gib, else 8>
  prefill: "auto:32768"       # only when the run config's args already set --prefill; auto:20480 past 128K KV cells
  mtp: <custom_source>/mtp-rt # only when that folder holds dense.bin
  parallel: <Override.Parallel, else the run config's own count; only above 1>
```

Per-model overrides match on the run config path (`*/strata-X.json`); `skip`, `ctx`, `parallel`,
`customArgs` and `unlisted` apply, every llama/vllm knob is ignored.

**Variants** work as on a llama or image model: each `variants:` entry is served as `<id>-<name>` over
the SAME run config (`emitStrataModel` loops them through `emitStrataEntry`), with
`mergeStrataVariant` folding it onto the base: a non-zero variant value wins (ctx, VRAM budget,
parallel, every `Strata*` knob, mmproj, a set slotCache), blank inherits, `unlisted` is the
variant's own, and custom args follow the `pins.go` rule (the base's EFFECTIVE text, so a model whose
args are switched off passes none down; `none` drops them). The derived run config is named after
the served id (`strataConfigName`), so variants never overwrite each other's file, and they share
the run config's recorded loads and fitted profile. `StrataKnobErr` validates each variant as its
merged override. A variant can only switch the MTP head off (`""` inherits, `off` drops it).

**The window is the model's** (`StrataTrainedCtx`, the editor's context max): the gguf's
`context_length` whenever the native gguf is readable, then the seed's `trainedCtx`. Qwen4's seed
said 262144 (the largest window MEASURED) and outranked the gguf's 1048576, which capped the editor at
256K; it now says 1048576 too. A 1M window is allowed but expensive on a 24 GB card: int8 KV at 1M is
~11.6 GiB plus ~1.2 GiB of MTP head KV, which leaves the expert cache ~1-2 GB and decode far slower
than at 256K; the scratch above 256K is not measured (the outermost seed point is held flat). `strata.go` is the whole emitter; the tests are
`strata_test.go` (autogen) and `strataconfig_test.go` (server), with a real run config as
`testdata/strata-run-config.json`.

`estVramGB` is the device's whole usable budget (Strata sizes its GPU use itself, so QM reserves the
card for it). `estRamGB` is the run config's `custom_bytes` when present (live: the Windows expert
arena is read into pinned RAM, ~20 GB for a 19.9 GB model), else a documented conservative 24 GB.

### Spawn-time materializer (the audio.cpp pattern)

`strataSpawnArgs` (one half of the single `SetSpawnArgs` slot, composed in `WireDynamicOffload` in
both branches) reads `strata.source`, writes a derived copy under `apppaths.CacheDir()/strata/` (atomic
tmp+rename, fnv-hashed name) with the QM-owned changes, and appends `--config <derived>` to the argv. A model
without a `strata:` block, or an argv with a hand-written `--config`, passes through. The derived copy:

- `lazy_load=false`, `idle_unload_s=0`, `min_free_vram_mib=0`, `before_load` removed;
- **output fidelity, forced**: `answer_room=false` and `env.STRATA_ROUTE_TAIL_SKIP="0"` (other `env`
  keys kept). Answer room (`serve/server.py` ~6464, from `max_tokens >= 1024`) caps thinking at
  `max_tokens - max(512, max_tokens/4)` and injects a wrap-up the client never sent: live, a 1500-token
  request came out as "988 generated" + a second pass "19 read, 494 generated". Tail skip skips
  low-ranked experts not yet on the GPU (engine default for an unset value is rank 7 on CUDA and
  gfx1200/1201); serve only defaults it to 0 when unset, so a run config saying 7 would win. Owner
  rule: QM serves the model's own answer, never a speed trade that changes it. Same rule for any
  future engine with similar switches (e.g. Basalt's answer room);
- `env.STRATA_ARENA_RAM_WAIT_S="0"`: the engine otherwise waits 20 s for RAM to free before falling
  back to reading experts from the files; QM already checked the RAM, so it only slowed cold loads
  (37 s -> 16 s). No output change;
- `--vram-reserve-mib` (and `--max-context` when the model pins a ctx) set inside `args`. The engine
  counts the reserve against the VRAM **free at load** (log: "18.27 GiB free, 1024 MiB reserved"), so
  the desktop is already outside it. The spawn sets it to `max(reserveMiB, free - estVramGB)`
  (`strataLiveReserveMiB`, free = the live perf reading after eviction). The old autogen rule (card
  total - budget) counted the desktop twice: 3012 MiB on the 24 GB card, and 1024 gave +6% prefill
  (bigger expert cache). The floor 1152 = the engine's 1024 MiB demotion warning plus slack (reserve
  1024 left 997 MiB free at the first request);
- `--prefill auto:32768` replacing setup's 4096 (Qwen4 pp24k 1917 -> 2883 t/s fp16 KV, 3235 int8;
  65536 adds nothing), and `auto:20480` once window x slots passes 128K cells (`strataPrefillFor`).
  A chunk borrows `273 + 0.265 x N` MiB from the expert cache while a prompt is read; at a 256K int8
  window the cache is ~12 GB and a 32768 chunk took 8.75 GB of it. Measured 2026-12-07 (int8, 24 GB
  7900 XTX), 20480 vs 32768: -8% at 32K, -2% at 64K, even at 128K, +16% pp24k / +6% pp48k at 256K.
  The cut is by cells, not by the estimate's leftover cache, because three windows are all that was
  measured and fp16 KV (twice the bytes per cell) was not swept;
- with an MTP head: `drafting="mtp"` (setup's default "off" strips `--mtp`), `--mtp <dir>`,
  `--spec 3` (replacing setup's no-head baseline 2) and `--spec-min-p 0.5`. K3/p0.5 was the measured
  best (cap61 tg 105-120, hept 127-139 vs 86 with no head). Speculation is verified: no output change;
- `--kv` is left as setup wrote it (`int8`). Owner's pick on 2026-12-05: int8 is ~10% faster prefill,
  fp16 ~10-15% faster decode, and prefill matters more;
- `hip_ordinal` set only when `Settings.StrataHipOrdinal` is given (QM does not derive it: the
  mapping from a QM device to a HIP ordinal is unverified, so the run config's own value stands);
- the source file and all other keys untouched, and the user's own file is never edited.

**Live RAM guard.** Before anything else, `strataRAMCheck` refuses the spawn when the box's free RAM
right now (`GlobalMemoryStatusEx` ullAvailPhys on Windows, MemAvailable on Linux, `sysmem_*.go`) is
below `estRamGB + 4 GB`. The check also runs when the argv names its own `--config`. This is needed
because Strata copies experts into a RAM arena instead of mapping the file, so it cannot shed pages
under pressure. The router's `ramBudgetGB` counts only QM's own residents, and Strata's own 2.5 GB
floor did not stop the live run that reached 0.98 GB free. The guard runs at spawn time, after
eviction, so RAM freed by evicted models is already counted. With no reading (darwin) it allows the
spawn.

The live-offload guard (`LiveOffloadPlan`) already leaves this argv alone: it has no `-m`/`.gguf`
and no `--max-vram`, so it falls through the "not a llama.cpp model load" return.

### Regen hash

The run configs' size+mtime are folded into the regen hash input and `genVersion` is bumped (v135),
so installing or removing a Strata model regenerates the config. `buildHashInput` now takes the
`Settings` for this. The v135 history comment in `hash.go` sits where the release-next branch has
v129-v133, so merging the two is a likely textual conflict there (take both comments, keep the
highest number).

### Editor knobs and the VRAM split (strataknobs.go)

A Strata model is edited like any other model: the config API keys its override on the run config
path (`resolveModelOverrideKey`, `internal/server/configapi.md`), and the editor shows a Strata form
instead of the llama one (`ui-svelte/dashboard.md`).

- **Knobs** are typed `Override` fields, never free text into the engine argv:
  - `StrataKv` (`--kv`, one of `StrataKvTypes`)
  - `StrataMtp` (`off` drops the head)
  - `StrataSpec` (`--spec`, 2 to 8: a native pack refuses less than 2)
  - `StrataPrefill` (`auto`, `auto:N` or `N`)
  - `StrataRamKeepGiB`
  - `Ctx` as `--max-context`
  - `Parallel` as the run config's `parallel` (serve's `--batch N`): 1 forces one at a time, blank keeps
    the run config's own count, up to `StrataMaxParallel` (64, Strata's own limit, independent of the
    llama `maxParallelSlots` setting)

  `StrataKnobErr` validates them on save, on preview and on the estimate route. `StrataBlock`
  is the ONE place an override becomes the `strata:` block, used by the emitter, the preview and the
  estimate alike, so the three cannot disagree. Blank means QM's default (the Auto value the editor
  labels), not the engine's. answer_room and `STRATA_ROUTE_TAIL_SKIP` are deliberately NOT knobs:
  they change the output, and QM forces them off (owner rule).
- **The VRAM model** (`strataProfiles`, keyed `family/base_model`) is fitted from the engine's own
  load-log lines, because Strata reports no plan before it loads. The expert cache is ELASTIC: the
  spawn reserve leaves the engine exactly the budget (`estVramGB`), and the cache takes what the
  rest leaves. Every knob therefore moves VRAM between the cache and something else, and never
  changes the total:
  - **Cache** = budget - fixed weights - KV (ctx x (kvBytes[type] + kvExtra) + state) - MTP head
    (base + ctx x (kvBytes/10 + extra)) - scratch. The cache is capped at every expert
    (`maxSlots`), the only case where the total comes in under the budget.
  - **Scratch** is the compute and staging the engine logs nowhere, kept as (ctx, MiB) points:
    linear between them, flat beyond the outermost (Qwen4's seed: 1740 MiB at 32K, 2200 at 64K).
  - **Prompt chunk**: while a prompt is read, `--prefill N` borrows 273 MiB + 0.265 MiB/token out
    of the cache and gives it back for generation. The estimate shows it as a slice of the cache,
    not an extra.
  - **Batch slots**: each is a session BESIDE the solo one, sized to the full window, with its own
    KV and state, so the KV term is charged `1 + parallel` times and comes out of the cache
    (`EstimateResult.StrataBatch`). Checked against the engine's own line "--batch: N slot sessions
    ... (X GiB each)" on 0.1.75.1 int8: 1.55 GiB at 128K, 0.25 at 16K, 0.18 at 10K (unit test,
    within 5%).
  - **An unprofiled model** (`StrataProfiled` false) is estimated as its whole budget in one
    block. Splitting it with another model's figures would be a guess presented as a measurement.
    It stays that way only until its first load: see Learned profiles below.
- `EstimateResult` carries the split as `Strata`, `StrataProfiled`, `StrataKv`, `ExpertCacheGB`,
  `PromptChunkGB` and `ExpertSlots`. Every other figure reuses the llama fields (`KvReserveGB`,
  `DraftGB`, `ComputeBufGB`), so the bar's segment code needs only two new slices.

### Learned profiles (strataload.go, server/strataloads.go)

The hand-fitted Qwen4 table is a seed, not the mechanism: every load QM spawns is measured and the
profile is refitted from the model's own loads, so a new model gets the split bar after one load.

- **Recording.** `strataSpawnArgs` notes QM's free-VRAM reading at spawn (`noteStrataSpawn`), the
  one figure the engine's log lacks, plus the size of the engine's log FILE (the run config's
  `log`, `StrataModel.Log`). The figures are only in that file: `strata serve`'s stdout carries
  progress lines ("filling the GPU's expert cache (7593 experts, ...)"), none of which the fit can
  use (found on the first live load, 2026-12-05). The file is appended across every run, so only
  the bytes past the spawn's offset are read; the process log is the fallback when the run config
  names no log or the file's new bytes hold no load. On the model's Ready event the recorder
  re-reads every 3 s (up to 3 min) until the end-free line shows, parses the newest run
  (`ParseStrataLoadLog`: engine version, argv knobs, "expert cache auto: N GiB free", slots, ranked
  pairs, MTP MiB, chunk slots, end free) and files it in **`strata-loads.json` beside the generate
  file**, keyed by the lower-cased model name. A launch whose argv named its own `--config` has no
  spawn record and is not measured. The log line is `strata: load measured: N expert slots at C
  ctx, kv K, mtp M (predicted P)`.
- **Store rules.** A new load replaces an older one of the same shape (engine, pack size, ctx, kv,
  mtp, prefill); 24 per model; atomic write; a corrupt file starts over. `PredictedSlots` is what
  the profile said BEFORE the load was added, which is the self-check the editor shows.
- **What the fit uses.** Only loads from the newest load's engine version and the current pack size
  (a new engine or a re-packed model invalidates the old figures), and never a batched one
  (`StrataLoad.Batch`, parsed from `--batch`/`--slots` in the logged argv): its slot sessions sit
  between the free reading and the cache, so a fit taking it as solo reads them as scratch (three
  batched 2026-12-06 loads filed before `Batch` existed had to be marked by hand). A batched load is
  also a different shape for the replace-same-shape rule. From the gguf (`--native`):
  fp16 KV bytes per token (scaled by the engine's storage ratio per `--kv` type: int8/fp8 33/64,
  k8v4 51/128, q4_0 9/32), recurrent state, `1/attention layers` as the MTP head's KV share,
  experts x layers as `maxSlots`, and the trained window when there is no seed.
- **The fit**, all MiB:
  - weights+KV+head = free at spawn - engine free; a least-squares line in ctx gives `fixed` and the
    per-token KV extra (held at the seed's value, or 0, with one distinct ctx).
  - scratch = engine free - reserve - cache (a capped cache uses end free + 150 instead); the
    MEDIAN per ctx, because one of the nine Qwen4 research runs sits 196 MiB above its siblings
    and a mean would drag the whole 32K point.
  - MTP base and per-token extra from the logged head size; a head with no seed and no measurement
    is priced at its folder's size on disk.
  - the prompt chunk is a line in prefill tokens (the seed gives the slope from one point).
- **Accuracy (unit-tested against the research table):** every clean Qwen4 run within 20 slots;
  one 32K load plus the seed predicts the 128K run within 60.
- **The editor's budget is the fill, not `estVramGB`** (`StrataFillGB`). The spawn reserves
  `max(floor, free - budget)`, so the engine fills `min(budget, free at spawn - floor)`. With a
  1152 MiB floor and 21.2 GB free, a 21 GB budget fills 20.08 GB: the floor wins and ~0.9 GB of the
  budget is never used. The newest load's free reading stands in for the next spawn's;
  `TargetVramGB` keeps the budget so the bar shows the gap. The hand-fitted seed had hidden this by
  folding the gap into its fixed cost (right total, wrong split); the first measured profile
  exposed it as an editor over-prediction of 576 slots.
- **Live results (2026-12-05, engine 0.1.74, int8, MTP on):** seed predicted 7030 for a 7610-slot
  load; the refit predicted a same-shape reload at 7613 (measured 7567) and a never-measured 131072
  window at 8635 (measured 8627, editor preview 8626).
- A model with neither a seed nor a load that has a spawn reading stays unprofiled, because without
  QM's free reading nothing places the weights.

## Phase 2 plan

- **Readiness**: the port only binds when the engine is ready, so a 200 on `/health` already means
  resident. `healthCheckTimeout` is raised per model for the 1-3 minute load: `config.go` used to
  overwrite every model's value with the global one, and now honors a per-model value ONLY for a model
  with a `strata:` block and ONLY when it is longer than the global (tested in
  `TestLoadConfig_HealthCheckTimeoutScopedToStrata`). A `loaded:false` body
  (a Strata-side unload we forbid) would still read as healthy; QM checks status only, so this stays
  an open question rather than a code path.
- **Stop**: QM's tree kill is enough for python -> engine. No change to `internal/process`.
- **Metrics**: `timings` is llama-shaped, so `buildMetrics` already reads it. A fixture test pins the
  recorded shapes (mock-recorded chat/stream JSON, plus the source-derived real `timings` object).
  (`stratametrics_test.go`, fixtures in `internal/server/testdata/strata`). Since Strata can send a `timings`
  figure as null, `buildMetrics` now only overrides the usage counts with a timings figure that is a JSON
  number: a null used to zero the token counts. llama-server always sends numbers, so nothing changes there.

## Phase 3 (installer): stopped at a design note, catalogued as Manual

What is verified from the release assets and the installed tree:

- The Terminal is a plain release asset (`strata-control-0.1.74-windows-x86_64.zip`, 63 MB, sha256 in
  `SHA256SUMS.txt` and `strata-feed.json`). It extracts to `terminal\<ver>` with a directory JUNCTION
  `terminal\current` pointing at it. `internal/backends` has neither a junction step nor any SHA256
  verification today.
- The engine is also a release asset (`strata-q4-lite-0.1.74-windows-x86_64-hip-rdna3.tar.gz` and the
  other flavours, in the same SHA256SUMS), but it is not just unpacked: an installed engine is
  `components\shapes\q4_lite\engine\<ver>-windows-x86_64-hip-<variant>\` carrying an
  `engine-component.json` (per-file sha256 + bytes, archs, backend, entrypoint) beside
  `components\.updates\state.json` (feed key id, sequence, source). Those are Strata's own bookkeeping.
- Strata ships its own non-interactive installer for exactly this: `strata update [--backend B]
  [--no-control] [--yes] [--check] [--output jsonl]` "download and install the engine for this PC (and
  Control) from the signed feed; switches only after a test start". `--check` only reads the feed.

Why QM does not install it: the supported path for the engine is Strata's signed-feed updater, which
verifies the feed signature, the per-file manifest and does a test start before switching. Re-implementing
that from outside would fake a trust chain QM cannot check, and a hand-unpacked engine that Strata's
`doctor` rejects is worse than no install. The test start also needs an installed model, so `strata
update` on a fresh data dir was NOT run (it would download 0.2-0.8 GB and its behaviour with no model is
unverified). Hence the catalog entry `strata` is `Manual` with setup text (the vllm precedent), kind
`strata`, never installable, and the user adds the `strata.cmd` path as a backend row.

Design for a later managed install (not built): (1) download the Terminal zip, verify its sha256 against
the release's `SHA256SUMS.txt`, extract to `<strata>\terminal\<ver>`, point the `current` junction at it;
(2) run `strata update --yes --no-control --output jsonl` with the `STRATA_*` environment from "Entrypoint
and environment", mapping its events onto the existing job phases; (3) update and rollback = repeat (1)
for the new version and re-point the junction (the old `terminal\<ver>` stays for rollback), and let
`strata update` own the engine's own rollback. This needs a junction-aware layout, a SHA256SUMS check and a
post-extract exec step in `internal/backends`, which is a package-level change rather than a catalog row.

What the 0.1.74 -> 0.1.75.1 update showed (live, 2026-12-05, `strata update --yes --output jsonl
--model-config <run config>` with QM's `STRATA_*` env, 4 minutes): it updates the engine AND Control in
one run (phases feed, download, verify "package signature and every file", test, per component; a
final `ok` line with `installed_before/after` per component). Control does NOT land in `terminal\<ver>`:
it goes to `components\control\<ver>\`, and the old Terminal's `strata.cmd` hands over to it from the
next command. So the `terminal\current` junction stayed on 0.1.74 and QM's backend path kept working
untouched; a managed install only needs step (1) once, for the first Terminal, and updates are just
step (2) without `--no-control`. The engine test start took seconds (it did not load the model), and
the old engine folder is kept beside the new one. `--check --output jsonl` reports
`shape_engines[].installed/offered` and `control.installed/offered`, which is the update-available
signal. upstream's own `install.ps1` is the reference for step (1): it checks the Terminal zip against
`install-manifest.txt` and runs `strata update --check --no-engine` before pointing the junction.

## Phase 4 design (not built)

- **Model install from the QM model browser**: a background job that drives
  `python setup.py --yes --no-start --output jsonl` (events `step`/`ok`/`warning`/`progress`/`error`/
  `done`; `done.run_config` names the new run config) with the QM models folder passed as Strata's
  models dir. Progress maps onto the existing download-job UI. A custom GGUF goes in through
  `--gguf-dir D --custom-label L`; a sharded GGUF needs its shards staged under the names Strata
  expects (live: hardlinks).
  **Requirement**: setup wanted shard 2 under the Q4_K_XL name for an IQ4_XS model, so QM stages each
  job's shards in a per-job folder under its own cache/data dir (never hardlinks inside the user's model
  folders). The folder can NOT be removed when the job ends: the run config's `custom_source` and
  `--ple-gguf` point into it, and `--native`/`--native-dense-gguf` name the trunk setup writes there, so
  the engine reads it at every start. It lives as long as the installed model.
- **UI knobs**: BUILT as typed fields rather than a flag table (see "Editor knobs and the VRAM
  split"). The "Custom launch arguments" pane (the llama component) is the only free text. It goes on the
  serve command line, never into the derived run config, and owns no knob: the save and preview use
  `applyStrataOverrideDTO`, which skips llama's flag-table ownership (otherwise `-c` typed there
  cleared the context knob). Engine flags are reached through the knobs; letting the text reach the
  engine would also bypass the forced-off answer room and tail skip.
- **Dashboard stats**: Strata `/metrics` (draft acceptance, expert cache hit rate) shown next to the
  llama metrics; nothing to scrape until the live shape is recorded.

## Live results (2026-12-04)

- Setup with the user's own UD-IQ4_XS GGUF unmodified (hardlinks into a staging dir for the shard
  naming) succeeded: 20.7 GB new on D: (trunk40 gguf 19.9 GB, packs 0.8 GB), Strata install 0.5 GB.
  Conversion peaked at ~17.8 GB mapped working set; commit headroom stayed above 27 GB.
- Mock engine (`--engine mock`): server up in ~0.3 s, `/health`, `/v1/models`, chat (stream and not)
  recorded, JSONL lifecycle (`starting`/`ready`/`stopping`/`draining`/`stopped`) confirmed, forced
  tree-kill stops it cleanly.
- Real engine, first four starts: three start failures were each a finding (no `STRATA_COMPONENTS_DIR`;
  `--spec 0` invalid for a native pack; `gpu:1` with no `hip_ordinal`). The fourth reached the expert
  load and was **aborted by the safety watchdog**: loading ~20 GB of experts into pinned RAM drove
  available RAM from 18.6 GB to 1.0 GB on a 31 GB box.
- Real engine, low-RAM attempts (after reading the engine's own memory flags, see "Memory modes"):
  `--ram-budget-mib` is a `strata-q4-lite` (`.strata` build) flag; the GGUF build runs on `strata.exe`,
  which answers "unknown argument: --ram-budget-mib" and then access-violates while printing its usage
  (0xC0000005, harmless, no model touched). With `--resident-budget-gib 8` the engine loaded only 8 GiB
  of experts into RAM (available RAM stayed >= 16.6 GB, so the RAM problem IS solved by the flag), then
  started "filling the GPU's expert cache (9643 experts, 15.30 GiB of VRAM)": GPU dedicated usage went
  2.4 -> 21.5 GB and the Windows COMMIT headroom (commit limit 59.2 GB minus committed bytes) fell from
  26.9 GB to 6.2 GB in about 5 s and was still falling. The watchdog (commit headroom floor 8 GB) killed
  the tree. This box already commits ~30 GB to other applications, so the run would have driven the
  system toward commit exhaustion (other programs' allocations failing). Not forced.
- After every aborted run: no `strata*.exe` process remained, GPU dedicated usage was back at the
  ~2.1 GB baseline and available RAM at ~19 GB, so a forced tree-kill of a REAL engine releases VRAM
  (observed from the aborted runs, not from a QM-driven stop).
- Verified finding: **Qwen4 UD-IQ4_XS on Strata needs about 20 GB of free RAM on a 24 GB card in its
  default mode, and even in the low-RAM mode (`--resident-budget-gib 8`) it charges about 20 GB of
  system commit for the GPU expert cache and pinned buffers. This 31 GB box (with ~30 GB already
  committed) cannot run it without closing applications.** Strata's own setup warns the same: "UD-IQ4_XS
  runs best with about 64 GB of RAM". No pp/tg number exists for the real engine.
- Preparing the user's GGUF: setup wanted shard 2 under the **Q4_K_XL** name
  (`Qwen4-35B-A3B-UD-Q4_K_XL-00002-of-00002.gguf`, the PLE table lives there), so the IQ4_XS shard 2 was
  hardlinked into a staging dir (no extra disk). QM's model-install design (Phase 4) must handle that
  name expectation itself (a per-job staging folder inside QM's cache/data dir, kept for the model's
  lifetime, see above), never by dropping hardlinks into the user's model folders.

## Setup's files in the models folder (strataleftovers.go)

The manual install above put the staging folder and the trunk under the models root, and the gguf walk
served them as llama models: the trunk as its own bogus model (`trunk40-ud-iq4_xs`, Strata's re-cut of the
model for its own engine, not something to hand llama.cpp), and the staged shard 1 as a second copy of the real model, named
`...-strata` after the folder. Generate now drops them, keyed on the run configs, never on a folder name:

- every file named by `--native` / `--native-dense-gguf` (either `--flag value` or `--flag=value`);
- a gguf in a run config's `custom_source` dir only when it repeats a row kept elsewhere (`os.SameFile`, so
  hardlinks; or the same file name and a size within 5%, so copies). `custom_source` may be the user's REAL model
  folder, and then that model must stay listed. The size slack is for an original edited in place after
  setup: that writes a new file, so the staged hardlink keeps the old bytes and is no longer `SameFile`
  (2026-12-14: the hc_ Q8_0 graft took the unsloth Qwen4 shard 1 from 20.52 to 20.56 GB, and the stale
  link came back as `qwen4-35b-a3b-ud-iq4_xs-strata` with five llama variants under the real model's card).

The run configs are found under every registered Strata row's data dir, plus `strataDataDir` when it is set (no row
needed). With neither, autogen cannot know where the run configs are and the leftovers stay listed. The pack folder holds no
gguf and needs no rule.

### QM-driven mock run (a dev build on port 1260, a Scratch config holding ONLY the Strata model)

Generated from a control file naming the Strata row, `strataDataDir` and `customArgs: --engine mock`
(the real run config, so the emitter, the materializer and the spawn were all the shipped code):

- The generated config loaded and `/v1/models` listed `strata-qwen4-35b-a3b-custom-qwen4-ud-iq4xs`.
- First chat request: QM spawned `cmd.exe /c strata.cmd serve --host 127.0.0.1 --port 5800 --engine mock
  --config <cache>\strata\<id>-<hash>.json`, `ready in 1.3 s`, reply 200 with the mock text. One
  `http: proxy error: dial tcp [::1]:5800 refused` line appeared during startup and the request still
  succeeded (the proxy dials `localhost`, Strata listens on 127.0.0.1 only; a retry reaches IPv4).
- The derived run config had `lazy_load=false`, `idle_unload_s=0`, `min_free_vram_mib=0`, no
  `before_load`, `--max-context 32768` in `args`. `strata serve` does not block on stdin when QM spawns it.
- Process tree: `qm-dev -> cmd.exe -> python.exe (strata.py serve)`; the mock engine runs inside the
  python process. `POST /api/models/unload/<id>` stopped both `cmd.exe` and `python.exe` in under 4 s.
- Streaming and non-streaming chats were recorded in `/api/metrics` with the usage counts (24 in / 13 out),
  rates `-1` (no `timings` on the mock engine).
- **Hard-killing the QM process left no Strata python behind** (checked twice, the second time with the
  python confirmed running just before the kill). This answers the parent-only kill question for the
  mock, where there is no separate engine child; with a real engine the engine is in Strata's own
  kill-on-close job (see "Engine child and stop behaviour"), which is the part still unobserved.
- Afterwards no `qm-dev`, no Strata python, main QM `/running` empty throughout.

## Memory modes (engine flags, read from the v0.2.26 source and the engine binary)

| Flag | Applies to | Effect |
|---|---|---|
| (default, GGUF build) | `strata.exe` | all experts are read into a pinned RAM arena (`STRATA_ARENA_PIN_GIB`, default up to 29, `auto`, or a cap; `STRATA_ARENA_FALLBACK_RESIDENT`, `STRATA_ARENA_RAM_WAIT_S`) and part is locked for the GPU |
| `--mmap-experts` | `strata.exe` | opt out of the arena: experts are `MapViewOfFile`d and read through the OS file cache (`serve/server_parts/engines.py` `experts_loading_words`, setup uses it on unified-memory GPUs) |
| `--resident-budget-gib N` | `strata.exe` | the N GiB most-used experts in RAM, the rest read from the model files; setup's rule is `nominal RAM - 17`, at least 8 (`setup.py` `resident_budget_gib`) and it is only written for a low-RAM PC |
| `--resident-experts` | `strata.exe` | low-RAM resident mode: copied only when it fits beside the engine's own headroom |
| `--ple-io direct\|mmap\|ram` | `strata.exe` | PLE n-gram table reads. With no flag the engine decides (0.1.75.1): `ram` when the table plus the expert arena still to fill fit in available RAM (`STRATA_PLE_AUTO_RAM=0` turns that off), else direct, switching to `mmap` when direct reads measure slow. `ram` locks the whole table (10.7 GiB for Qwen4). **QM's ngramIo knob** (below) |
| `--ram-keep-gib W` | `strata.exe` | RAM to leave free (`STRATA_RAM_KEEP_GIB` is the env twin, default 0). The full arena is used only if W GiB stay available after it; otherwise the hottest experts get a RAM copy that leaves max(W, 8 GiB on Windows) free and the rest are read from the model files. Strata's setup recommends 8 on 32 GB hosts. **QM sets it** (below) |
| `--ram-budget-mib N` / `--ssd-experts` | `strata-q4-lite.exe` / NVFP4 | the `.strata` build's RAM budget (`auto` = physical RAM minus `ENGINE_RAM_RESERVE_GIB` 10), the rest stays on the drive; NOT accepted by `strata.exe` |

The engine's own "memory guard: limit X GiB (source: ...), available Y GiB, floor 2560 MiB" line is
informational: it is the floor below which session parking and save/restore are refused, it never fails a
start (`strata_control/tune_session.py`). The arena size is computed from PHYSICAL RAM, not from what is
free, which is why a busy box overshoots.

## RAM: --ram-keep-gib (QM's default)

A full-arena Strata load needs the model's size plus margin free (~24 GB for Qwen4 UD-IQ4_XS), which a
31 GB box with a browser open does not have, and QM's spawn guard used to refuse it outright. The engine
can fit itself instead: with `--ram-keep-gib W` it takes the arena only when W GiB stay free after it and
otherwise copies just the hottest experts, reading the rest from the files. So:

- autogen emits `strata.ramKeepGiB` = the run config's own `--ram-keep-gib` when its args set one (an
  explicit 0, "arena whenever it fits", is honoured and emits nothing), else `strataRamKeepGiB` = 8,
  Strata's own advice for 32 GB hosts and its Windows floor for the partial copy anyway.
- `deriveStrataConfig` writes it into the derived args via `setEngineFlag`.
- `strataRAMCheck`: with `ramKeepGiB > 0` the floor is Strata's engine base (5.3 GB,
  `strata_control/updater.py` `ENGINE_BASE_GB`) + the 4 GB margin = 9.3 GB available; with 0 it is the
  old `estRamGB + 4`.
- `estRamGB` is unchanged: the scheduler still charges the whole model, the conservative side, since
  an engine that finds more RAM free takes it.

## Parked conversations: --conversation-cache-mib (set at spawn)

With no `--conversation-cache-mib` the engine parks conversations in 40% of the RAM free once the model
is loaded, at most 8 GiB, and refuses any park that would leave less than its floor
(`--conversation-cache-min-free-mib`, 2560 MiB) free. That share fits ONE agent. Two slots serving an
agent and its auto-mode classifier on the 31 GB box (ram-keep 8): the engine picked ~2.3 GiB, the agent's
84k-token snapshot alone was 1.6 GiB (~19.3 KB/token on Qwen4), and the classifier's 760 MiB was refused
on every call (`skip parking (snapshot 760 MiB exceeds available budget)`), so each call read ~6k tokens
again (3 s).

`strataSpawnArgs` therefore computes `StrataConfig.ConversationCacheMiB` (`yaml:"-"`, never in the
generated file) from the free RAM read before the load, and `deriveStrataConfig` writes it:

- free after load = free now - `estRamGB`, but at least `ramKeepGiB` (8 GiB on Windows whatever it says),
  since the engine copies fewer experts to keep that much free.
- budget = min(8 GiB, free after load - floor - 1.5 GiB slack), rounded down to 256 MiB. The engine's
  floor still guards every park; QM just stops leaving 60% of the headroom unused.
- **Only ever raises.** When the engine's own 40% is at least as large (a big-RAM box, where Strata's
  control layer may lift it past 8 GiB itself, `conversation_cache_size.py`) nothing is written. A run
  config whose args already carry `--conversation-cache-mib` keeps its own value.
- The flag also turns on serve's `--conversation-cache-min-tokens 1024` default, so tiny side requests
  (titles) no longer evict the agent's parked conversation.

On the 31 GB box this is 4096 MiB. Bigger still means less RAM for experts: lowering `ramKeepGiB` buys
expert reads from disk, not conversations.

## N-gram table: ngramIo -> strata.pleIo

The editor's n-gram knob reaches Strata as `strata.pleIo`, and Strata keeps three states where llama
has two:

- `""` (Auto): no flag, the run config's own `--ple-io` (if any) and the engine's residency policy
  above. This is the default and the right one on a 32 GB box: `ram` there takes 10.7 GiB the expert
  arena would otherwise use.
- `disk` -> `--ple-io direct`. Not the same as Auto, because Auto may choose RAM by itself.
- `ram` -> `--ple-io ram`, and the table's file size (`StrataModel.PleGB`, read off `--ple-gguf`) is
  added to `estRamGB` so the RAM pool sees it. The run config's own `--ple-io ram` on Auto is charged
  the same way. Auto's possible RAM pick is NOT charged: the engine only takes it when it fits.
- `vram` is refused (`ngramIoErr`): the engine reads the table on the CPU.

The form shows the select only when the run config has a `--ple-gguf` (`strataInfoDTO.pleGB`).

## KV streaming: kvResident (strataknobs.go, server/strataconfig.go)

Strata's `--kv-resident N` keeps N cells of each attention (QSA) layer's K/V in VRAM and the whole K/V
in pinned host RAM; the VRAM freed goes to expert slots. The engine minimum is 20480, Strata setup's
`--kv-streaming on` writes 32768 (the attention reads a 32K window). A context at or under N does not
stream. llama.cpp has no equivalent: `--no-kv-offload` is all-or-nothing (all K/V and attention on the CPU).

- Override `strataKvResident`: 0 = the run config's own (`StrataModel.KvResident`, read from its args),
  -1 = off (derive strips the flag), N >= 20480 = on (derive sets it). Variants inherit it.
- Estimate (`strataKvStreamCells`): when streamed, VRAM KV = `(N x kvB + ctx x kvExtraBytes)/MiB + state`
  per session. The per-cell indexing term (kvExtraBytes) does NOT stream: Strata measured ~1.8 KB/cell
  beyond 32K staying on the card. Pinned RAM = `ctx x (kvB + kvExtraBytes) x sessions`, reported as
  `kvPinnedRamGB` and added to `estRamGB` (the emitter adds it too, `strataKvPinnedGB`), since pinned
  pages cannot be swapped and the scheduler must see them.
- Learned profiles: a load whose ctx exceeded its recorded `kvResident` is kept out of the fit (its KV
  term is a different line); `strataLoadBlock` prices an unstreamed load with -1 so a run config that
  streams does not reprice it.
- Unverified: whether the engine's `--ram-keep-gib` arena sizing subtracts the pinned K/V. Bench it by
  watching the lowest free RAM during a long-context load before trusting `strataRAMCheck` here.

## HIP device: hipOrdinal (stratahip.go)

Strata's serve exports `HIP_VISIBLE_DEVICES` from the run config: `hip_ordinal` when setup recorded one, else
`"gpu"`, which setup numbers in display-adapter order. On this box that is `gpu: 1` (the iGPU is adapter 0)
while HIP lists only the 7900 XTX, as device 0, so the first QM launch died in 8 s with "native embedding:
cannot pin 333 MiB: no ROCm-capable device is detected" (QM's error only quoted the line before it, "PCIe
probe failed -> pcie_frac default 0.55", which is a harmless warning). Strata's own fallback
(`hip_auto_devices`) skips any config whose exe is a `component:` reference, i.e. every setup-written one.

autogen now emits `hipOrdinal` from, in order: the `strataHipOrdinal` setting; else, for a `backend: hip`
run config with no `hip_ordinal`, HIP's own list from the `strata-device --list-devices` that ships in every
HIP engine package (`components/**/engine/*-hip*/`), but only when it lists exactly one device. Several
devices, none, or a failed probe emit nothing. The probe is memoised per lister (size+mtime) and draws on the
same probe budget as `ListBackendDevices`. QM's own telemetry is never used for this: it is DXGI order, the
order that caused the bug.

## Pictures: the picture reader (stratavision.go, server/strataconfig.go)

Strata reads an image with a separate program beside the engine (`strata-vision`), configured by the run
config's `"vision"` section; the server appends `--vision` to the engine itself. Setup writes that section only
when it was run with pictures on, so a model installed without them has none even with the projector in the
models folder. QM then authors one in the DERIVED copy (never Strata's own file):
`{"exe","mmproj","model","gpu":false,"max_tokens":300,"threads"}`, the section setup writes for a GGUF model
with the reader on the CPU. RAM only, no VRAM: the expert cache keeps every MiB of its budget.

**Placement** is the model's `mmproj` override, the same gpu / ram / none a llama projector takes, shown as
"Picture reader" in the Strata form (hidden when the run config has its own section: setup chose there).
Blank or `ram` = the CPU reader (default). `none` = no section. `gpu` = the emitter writes
`strata.mmprojGpu: true` and the spawn writes setup's GPU section (`vision_reader.choose`):
`strata-vision-hip` on `backend: hip`, `strata-vision-sycl` on sycl, `strata-vision` with `gpu: true` on cuda,
`max_tokens` 1024. Any other backend keeps the CPU reader.

- **VRAM.** The GPU reader needs ~1.5 GB (Strata's `READER_NEEDS_MIB` = 1536; 1,342 MiB measured). It starts
  BEFORE the engine, which sizes its expert cache around what is left, so `estVramGB` (the whole budget) is
  unchanged. `StrataEstimate` carves the 1536 MiB out of the cache and reports it as `mmprojGB` (the bar's
  "Vision projector" segment). RAM drops to the 0.25 GB overhead.
- **Fallback.** `cpu_exe` (the CPU reader Strata uses when the GPU one does not start) is written only beside a
  plain engine path. Strata resolves a `component:` reference for `exe` alone, so a component reference in
  `cpu_exe` would be spawned as written. Beside a component engine a failed GPU reader leaves that load
  text-only (one line in the engine log). Not worth reimplementing Strata's component resolver to close.
- **AMD stays resident.** On HIP the reader's on-demand/elastic mode is off by default, so the 1.5 GB is held
  whether a picture comes or not.

- **Which projector.** `strataProjector`: none when the run config has its own section (`HasVision`), when the
  run config names no `--native` gguf, or when the override says `mmproj: none`; an override's `mmprojFile` wins
  outright; otherwise the projector of a discovered gguf row with the same arch, embedding width and (when both
  carry one) vocab, whose `clip.vision.projection_dim` equals that width. Block count is NOT compared: the
  native trunk drops the MTP block (40 of Qwen4's 41).
- **Reader exe.** Named the way the engine is: `component:<id>/strata-vision` beside a `component:<id>` engine
  (Strata resolves it to the sibling program in the same engine folder and hash-checks it, so an engine update
  keeps working); beside a plain exe path, `strata-vision(.exe)` next to it. `model` is the `--native` gguf.
- **Threads** = logical CPUs / 2, capped at 16 (setup's `VISION_THREADS_CAP`). **max_tokens** 300 (setup's CPU
  default; the GPU reader's is 1024).
- **RAM.** `estRamGB` grows by the projector file + 0.25 GB on the CPU, the 0.25 GB alone on the GPU
  (`strataVisionRamGB`; Strata puts the resident CPU reader at ~1.05 GB with the 0.84 GiB Qwen4 projector).
- **Emit.** `strata.mmproj` carries the path to the materializer; a model with a section of either origin gets
  `capabilities: in: [text, image]`, so the playground offers attachments.

## Saved conversations: the slot cache (strata.slotSavePath)

Strata's server answers llama-server's slot API as written: `GET /slots` (one slot, `n_prompt_tokens`,
`is_processing`), `POST /slots/0?action=save|restore {"filename"}` into its `slot_save_path`, and
`usage.prompt_tokens_details.cached_tokens` on the next request. So QM's slot cache drives it unchanged.

- **Enrolment** is a llama model's: the cache on fleet-wide and `slotCache: true` on the model (the "Save KV
  cache to disk" toggle in the Strata form). The emitter then writes `strata.slotSavePath` = the cache folder
  (`slotKvPath`), the derived copy gets it as `slot_save_path` (absolute, replacing the run config's own), and
  `server.go`'s participation check accepts it beside `--slot-save-path`.
- **Exact restores only.** `slotRecurrent` answers true for every Strata model, so preamble mint/seed and
  `bestSeed` are skipped. A session file is the whole conversation the engine held; partial-prefix reuse was
  never measured there, and a miss is a ~1.2 GB read (per 63K tokens) for a full prefill.
- **Refusals map onto the existing handling.** The engine checks a file against the model files and engine
  build and refuses a mismatch as `invalid` (HTTP 400), which `restore` already treats as "delete it". `memory`
  (503), `storage` (507) and `io` (500) keep the file. A missing file is 404. Strata refuses save/restore
  outright (501) with `parallel`/`--batch`, which the editor's slot knob or the run config can set.
- **A batched model never enrols** (`StrataConfig.SavesSlots`). `strataParallel` reads the run config's
  `parallel` (number or string) or `--batch`/`--slots` in its args, and the override's `parallel` wins over
  it; above 1 the emitter writes `strata.parallel` and no `slotSavePath`, whatever the toggle says, and
  `deriveStrataConfig` leaves the run config's own `slot_save_path` alone. The block's count is the ONE
  source at spawn: `deriveStrataConfig` writes it as `parallel` (deleting the key at 1) and strips the
  args' own `--batch`/`--slots` (`dropEngineFlag`, which leaves `--batch-mtp`), so a run config's
  `--batch 10` cannot outvote an override asking for one at a time. Why it matters beyond the 501: the slot-cache middleware holds a
  per-slot gate for the whole response, and `slotSlots` counts slots from `-np`/`--parallel` in the cmd,
  which a Strata cmd never has. So an enrolled `parallel: 2` model got ONE gate and QM queued every
  second request behind the first (measured 2026-12-06: walls 11 s / 22 s, the engine never saw two at
  once). Cost of the trade: a batched model gets no eviction-time save, so a GPU handoff re-prefills.
- **What batching buys** (Qwen4-35B, 2x128k vs solo 256k, measured 2026-12-06 straight at the engine). Compare
  like with like: a wall-clock aggregate includes both prefills, an engine `predicted_per_second` does not.
  Two distinct cap61 requests (1000 tokens each) end to end: 95 t/s batched vs 74 queued one after the other
  (+28%). Decode alone: the two slots' rates sum to ~145 (67 + 78) vs 106 for one solo MTP stream (+36%,
  in line with upstream's +31-39%), although batch slots drop MTP drafts. `--batch-mtp` decodes the same
  (65 + 79) and ends lower end to end (87), as BATCHING.md predicts when most experts are resident.
  Prefills are admitted one at a time: two 24k prompts finish at 13 s and 24 s (each ~2100 pp), and a 24k
  prompt joining a decode stream slows that stream to ~48 t/s over its wall (it decodes for half of each chunk's
  time, `STRATA_BATCH_DECODE_SHARE`). Each slot session takes ~1.55 GiB from the expert cache at 128k
  (6759-6792 slots vs 7721); the batched run still read 14.8% of routed experts from the CPU.
  4x16k (same day) reserves less KV than one 256k context, so its expert cache is LARGER (8990 slots / 14.27
  GiB vs 7724): a lone request keeps 106.5 t/s, 2 at once 111.5 end to end vs 75.2 queued (+48%), 4 at once
  152.1 vs 86.0 queued (+77%, decode sum ~201, each user 44-57 t/s, all done at 26 s vs 13-46 s queued).
  Prompt reading stays one at a time (four 8k prompts done at 5/8/11/14 s, ~2600 pp each). The price is
  the context: every slot, the solo path included, is capped at 16k.
- Strata's `/slots` POSTs demand `Content-Type: application/json` and no foreign `Origin`; `slotAction` sends
  the first and never the second.

## Open questions

1. **Host memory**: the arena-mode finding above stands; whether `--ram-keep-gib` (QM's default, see
   "RAM: --ram-keep-gib" below) also stays inside this box's commit headroom while the GPU expert cache
   fills is not yet observed. The earlier commit-floor kill happened at 26.9 GB headroom; the box now
   reports ~57 GB, so a retry is due.
2. **Real-engine throughput** against the llama.cpp HIP baseline (~1887 pp / 89 tg for QM's config):
   not measured (see 1).
3. **Parent-only kill with a real engine**: observed clean for the mock engine (no engine child);
   the real engine child's job-object cleanup is by design, not observed.
4. **`/health` `loaded:false`** with a real engine after an engine crash: Strata restarts it on the next
   request; QM's status-only check sees 200. Behaviour under a crash loop is unobserved.
5. **Engine delivery for the installer**: resolved as above (release asset AND signed feed, installed only
   through `strata update`). Open: how `strata update` behaves on a data dir with no installed model.
6. **`before_load`**: removed in the derived copy on the assumption it is a Strata-side hook; its
   semantics were not read in full.
7. **Spec off**: not expressible on a native pack (`--spec >= 2`), so the baseline runs spec 2.
8. **Multi-GPU**: single GPU only; `hip_ordinal` is a single value and nothing here pools devices.
