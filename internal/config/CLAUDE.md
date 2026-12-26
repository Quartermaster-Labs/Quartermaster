# internal/config

## Purpose

Parses, validates, and normalizes the quartermaster YAML config into the in-memory `Config` struct consumed by the rest of the server. It owns macro expansion, `${PORT}` allocation, command sanitization (shlex into argv), group/matrix routing normalization, the swap-matrix DSL, request filters, remote peers, and the fork's per-listener catalogs.

## Key files

| File | Role |
|---|---|
| `config.go` | Top-level `Config` struct, `LoadConfig`/`LoadConfigFromReader`, macro + env-macro expansion, `${PORT}` allocation, `SanitizeCommand`, routing/group normalization, validation. |
| `model_config.go` | `ModelConfig` (per-model fields), defaults via `UnmarshalYAML`, `SanitizedCommand`, `ModelCapConfig`, `TimeoutsConfig`, `ModelFilters` (legacy `strip_params` shim). |
| `filters.go` | `Filters` type (`stripParams`/`setParams`/`setParamsByID`) and sanitizers that drop protected params and sort keys. Shared by models and peers. |
| `listeners.go` | Fork feature: `ListenerConfig` plus helpers (`validateListeners`, `ListenerModelSets`, `ListenerAddrs`) mapping a listen address to the groups/models it exposes. |
| `matrix.go` | `MatrixConfig` swap-matrix model, `ValidateMatrix` (var/evict-cost validation, dependency topo-sort, set expansion), `ResolvedEvictCosts`. |
| `matrix_dsl.go` | Lexer/recursive-descent parser/expander for the set DSL (`&`, `|`, `(...)`, `+ref`); `ParseAndExpandDSL`, `extractRefs`. |
| `peer.go` | `PeerConfig`/`PeerDictionaryConfig` for remote upstream peers, with URL + non-empty-models validation. |
| `performance.go` | `PerformanceConfig` for the system perf monitor (`disabled`, `every`), defaults + validation (min 5s). |

## Important types & functions

- `Config` — `config.go`. Root config object; `Models`, `Routing`, `Listeners`, `Peers`, `Macros`, `StartPort`, etc. Holds unexported `aliases` map.
- `LoadConfig(path)` / `LoadConfigFromReader(r)` — `config.go` / `config.go`. Single entry point: reads YAML, expands env macros (phase 1, string-level), unmarshals with defaults, validates, expands per-model macros, allocates ports, normalizes routing, and validates listeners.
- Macro expansion — per-model loop in `LoadConfigFromReader` at `config.go`. Merged macro list is `MODEL_ID` + global macros + model macros (model overrides global); substituted in LIFO order across `cmd`, `cmdStop`, `proxy`, `checkEndpoint`, filters, name, description, and (type-preserving) metadata.
- `${env.VAR}` substitution — `substituteEnvMacros` `config.go` (strips YAML comments before scanning so macros in comments are ignored).
- `${PORT}` allocation — `config.go`. Only allocated when `cmd` uses `${PORT}`; ports assigned sequentially from `StartPort` over sorted model IDs. `proxy` may use `${PORT}` only if `cmd` does.
- `SanitizeCommand(cmdStr)` — `config.go`. Strips `#` comment lines, joins `\`-continued lines, then shlex-splits into argv (Windows vs POSIX rules by `runtime.GOOS`). `ModelConfig.SanitizedCommand` (`model_config.go`) wraps it for `cmd`.
- `ParseCmd(cmd)` / `CmdInfo` — `cmdinfo.go`. Memoized, read-only parse of a rendered launch command: `Argv`, `ModelPath` (`-m`/`--model`/`--model-path`/`--diffusion-model`, else vllm's positional `<exe> serve <model>`, slash-normalized — the fork's model "family" key; a backend whose model flag is missing from `modelPathFlags` gets no family key AND cannot be saved from the config editor, which 400s with "model has no gguf path to override"), plus token-exact accessors `Has`/`Value`/`Values`/`Int`/`HasValue` (all handle `--flag=value`). Use this instead of re-splitting or substring-sniffing a command.
- `ModelConfig` — `model_config.go`; defaults (incl. `proxy: http://localhost:${PORT}`, platform-specific `cmdStop`) in its `UnmarshalYAML` `model_config.go`.
- `Filters` — `filters.go`; `SanitizedStripParams`, `SanitizedSetParams`, `SanitizedSetParamsByID` all drop `ProtectedParams` (`model`).
- `ListenerConfig` / `ListenerModelSets` — `listeners.go` / `listeners.go`. Per-address reachable model set = union of its groups' members.
- `MatrixConfig` / `ValidateMatrix` — `matrix.go` / `matrix.go`. `ExpandedSet` (`matrix.go`) is one valid concurrent-model combination.
- `ParseAndExpandDSL` — `matrix_dsl.go`. `&` (cartesian product) binds tighter than `|` (union); capped at `maxDSLExpansions` (1000).
- `RealModelName` / `FindConfig` — `config.go` / `config.go`. Resolve a requested name (model ID or alias) to a real model. `RealModelName` also strips the fork's per-request context suffix, so `"qwen?ctx=32768"` resolves to `qwen`.
- `SplitCtxRequest(name)` / `CtxSuffix` / `MinRequestCtx` / `MaxRequestCtx` — `config.go`. Split `"model?ctx=N"` into base + N. `ok=false` for no suffix, a non-numeric N, or an N outside the bounds — callers then treat the string as an ordinary (unresolvable) model name rather than clamping. Acted on only by `internal/server`'s dispatcher.

## Config structure

Top-level YAML keys map to `Config`: `healthCheckTimeout`, `logRequests`, `logLevel`, `logToStdout`, `metricsMaxInMemory`, `captureBuffer`, `performance`, `globalTTL`, `startPort`, `macros`, `models`, `profiles`, `hooks`, `apiKeys`, `peers`, `listeners`, and the routing block.

Routing has two equivalent input styles, normalized into the canonical `Config.Routing` (`RoutingConfig`, `config.go`):
- Legacy top-level `groups:` / `matrix:` keys, or
- The newer `routing.router.use` (`group` | `matrix`) with `routing.router.settings`.

The two styles are mutually exclusive, and `groups` XOR `matrix` always holds. When neither groups nor matrix is given, `AddDefaultGroupToConfig` (`config.go`) places all orphan models in `(default)`. Scheduler is `routing.scheduler` (only `fifo` supported, with per-model priority).

Each `models:` entry (`ModelConfig`) carries `cmd`, `cmdStop`, `proxy`, `aliases`, `env`, `checkEndpoint`, `ttl`, `unlisted`, `useModelName`, `name`, `description`, `concurrencyLimit`, `filters`, `macros`, `metadata`, `sendLoadingState`, `timeouts`, `capabilities`, and `audiocpp`.

- **`audiocpp` (`AudioCppConfig`: `family`/`path`/`task`) is the one backend knob that is not on a command line**, because `audiocpp_server` has no `--model` flag at all: a model can only be named inside the JSON file it takes as `--config`. Keeping the entry here rather than writing a JSON file per model at generate time means one source of truth and nothing left behind when a model is renamed or removed; `internal/server/audiocppconfig.go` materializes the file at spawn. Pure data here, like `estVramGB` - the config layer only carries it. `sessionOptions` (string map) is copied into the JSON's `session_options`; it names the per-quant components of a multi-file package (MiniMax Music 3) and carries ACE-Step's `ace_step.mem_saver`. The music classes advertise through `capabilities.music`, `musicEdit` and `separation`, rendered on `/v1/models` as `music_generation`, `music_edit` and `audio_separation`.
- **`strata` (`StrataConfig`: `source`/`reserveMiB`/`maxContext`/`hipOrdinal`/`ramKeepGiB`/`prefill`/`mtp`/`kv`/`spec`/`pleIo`; a zero field leaves the run config's own value) is the same shape for Strata's run config**, materialized at spawn by `internal/server/strataconfig.go` (see `internal/autogen/strata.md`). Its presence is also what scopes a per-model `healthCheckTimeout`: every other model gets the global value copied in, a `strata:` model keeps its own only when it is longer (a real load is 1-3 minutes).

## Gotchas / conventions

- **Macros expand at config-load time, not spawn time.** Anything that must vary per launch cannot use this substitution loop. The fork's two cases both went elsewhere: per-request ctx mints a synthetic model whose cmd is re-rendered by the autogen sizer (`internal/server/variant.go`), and live-VRAM offload rewrites argv at spawn (`Server.WireDynamicOffload`).
- `${PORT}` and `${MODEL_ID}` are reserved macro names; user macros matching them are rejected. `${PID}` in `cmdStop` is left unsubstituted (replaced at runtime by the process layer).
- After substitution the loader hard-fails on any remaining `${...}` macro (`config.go`), so unknown macros are a load error, not a silent passthrough.
- `setParamsByID` keys auto-register as aliases for the model (`config.go`); conflicts with real model IDs or other aliases are errors.
- `ProtectedParams` (currently just `model`) can never be stripped or set via filters.
- **`listenPort` on a model is a second door, `listeners:` is a replacement.** A model that names a port is also served there, alone or with the others that name it; the main address keeps everything, eviction groups are untouched, and it works with the matrix router. `ListenerModelSets` keys it as `:port` (`ModelPortAddr`), `ModelPorts` lists what to bind. A `listeners:` block instead takes the place of `-listen`, which is why per-model ports do not generate one.
- Listeners require the **group** router (not matrix) and reference existing groups; an address absent from `ListenerModelSets` is unrestricted by convention. See the fork goal of multi-listener with separate catalogs.
- Platform-specific behavior: `SanitizeCommand` uses Windows vs POSIX shlex, and the default `cmdStop` is `taskkill ...` on Windows. Expect platform-tagged differences in tests.
- **Never substring-sniff a command** (`strings.Contains(cmd, "--spec-type draft-mtp")`). The emitter renders one flag per line, so flag and value are routinely separated by a newline and a contiguous-substring test silently goes blind; a longer flag (`--model-draft`) also matches a shorter one's prefix. `ParseCmd(cmd).Has/Value/HasValue` is token-exact and answers both correctly. It is also the only cheap option on the request hot path — `modelFamily` and the slot-cache gates run per request, and re-shlexing there was measurable churn.
- **`CmdInfo` is shared and must not be mutated.** `ParseCmd` hands every caller the same cached value, `Argv` included. Anything that REWRITES argv (the spawn path: `SanitizedCommand`, `autogen.LiveOffloadArgs`) must keep calling `SanitizeCommand` for its own private copy.
- **`vramBudgetGB` (top level) + `ModelConfig.EstVramGB` are the multi-load admission pair (fork).** Both are pure data here — the config layer only carries them; the policy lives in `internal/router/group.go` and the numbers are emitted by `internal/autogen`. `vramBudgetGB: 0` (the default, and every hand-written config) keeps the legacy static swap/exclusive behaviour untouched, and a model with `estVramGB: 0` is **unknown, not free** — the router refuses to admit it against a budget and falls back to the static policy. Don't default either field to a guess.
- **`ramBudgetGB` + `ModelConfig.EstRamGB` + `GroupConfig.Pool` are the second pool.** A group with `pool: ram` (`IsRAMPool`, autogen's `cpu` group) is admitted against `ramBudgetGB` instead of VRAM. Every resident's `estRamGB` is charged, including a GPU model's offloaded share, but only ram-pool members are ever evicted for RAM. `ramBudgetGB: 0` means no RAM accounting: the ram-pool group falls back to its static `swap` rule, confined to its own members.
- `*_test.go` files in this package (`*_test.go`) cover load/macro/matrix/listener behavior and should be run with `go test ./internal/config/...`.

## Connections

`internal/config` is a foundational, dependency-free leaf package imported widely:
- `internal/router` (`base.go`, `group.go`, `matrix*.go`) and `internal/router/scheduler` — consume groups, matrix `ExpandedSets`, evict costs, and scheduler priority.
- `internal/process` (`process_command.go`) — reads `ModelConfig` for spawning (`SanitizedCommand`, env, timeouts, `cmdStop`).
- `internal/server` (routes, `/v1/models`, filters, auth) — uses `Filters`, capabilities, peers, and `ListenerModelSets`/`ListenerAddrs` for per-listener catalogs.
- `internal/perf` — driven by `PerformanceConfig`.
- `internal/shared`, `cmd/monitor-test`, and the entry point `cmd/quartermaster/quartermaster.go`.
