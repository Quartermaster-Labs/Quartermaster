package server

// Spawn-time derivation of the run config a Strata model is launched with.
//
// `strata serve --config X.json` starts one model from a run config that
// Strata's own setup wrote and owns. That file carries Strata's own scheduler
// (lazy load, idle unload, a free-VRAM floor, a before-load hook), which would
// be a second scheduler beside QM's single router. So QM never launches the
// user's file: at the moment of spawn it writes a derived copy into a cache
// directory it owns, with those fields forced off and the values QM decides
// (the VRAM to leave free, a pinned context) applied, and appends --config
// pointing at it. The user's run config is never edited.
//
// The generated YAML carries the typed `strata:` block (config.StrataConfig);
// the file is rewritten on every spawn and deliberately not deleted on stop,
// exactly like audio.cpp's (audiocppconfig.go): it is regenerable, bounded to
// one per Strata model, and the exact config a process was launched with is
// worth keeping to read.

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/apppaths"
	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// strataConfigDir is where the derived run configs live. A variable only so a
// test can redirect it away from the real per-user cache directory.
var strataConfigDir = func() string { return filepath.Join(apppaths.CacheDir(), "strata") }

// materializeSpawnArgs runs every spawn-time config writer in a fixed order.
// The process layer holds ONE argv rewriter, so the file-materializing tenants
// (audio.cpp, Strata) compose here and WireDynamicOffload calls this once.
// Each is a no-op for a model without its typed block.
func (s *Server) materializeSpawnArgs(modelID string, args []string) ([]string, error) {
	args, err := s.audioCppSpawnArgs(modelID, args)
	if err != nil {
		return nil, err
	}
	return s.strataSpawnArgs(modelID, args)
}

// availRAMGB reads the physical memory free right now. A variable so tests can
// pin it.
var availRAMGB = sysAvailRAMGB

// strataMTPSpec and strataMTPMinP are the speculation settings used with an MTP
// head: draft 3 tokens, keep a draft only above probability 0.5.
const (
	strataMTPSpec = "3"
	strataMTPMinP = "0.5"
)

// strataRAMMarginGB is the free RAM a Strata load must leave behind.
const strataRAMMarginGB = 4.0

// strataEngineBaseGB is the RAM the engine needs before any expert: Strata's own
// figure (strata_control/updater.py ENGINE_BASE_GB) for a load that fits its
// expert copy to the free RAM.
const strataEngineBaseGB = 5.3

// strataRAMCheck refuses a Strata spawn that would run the box out of memory.
// Strata copies its experts into a RAM arena at load (about 20 GB for Qwen4
// UD-IQ4_XS) instead of mapping the file, so unlike llama-server it cannot shed
// pages under pressure. A live run on a 31 GB box fell to 0.98 GB available
// before it was killed, under Strata's own 2.5 GB floor. QM's RAM budget only
// counts QM's own residents, so this check reads the live figure, which covers
// every other program as well. It runs after eviction, but the RAM an evicted
// engine held is NOT back yet: stop returns while the old Strata is still
// tearing down its expert arena. A swap between two Strata models (a model and
// its variant) read 5.5 GB free that became 16.8 GB seconds later and failed
// with a 500, so a short reading is re-read for strataRAMSettle before it
// counts as a refusal.
//
// With --ram-keep-gib set (ramKeepGiB > 0) the engine no longer demands the
// whole arena: it uses it only when the kept amount stays free after it, and
// otherwise copies just the hottest experts and reads the rest from the model
// files. Then the floor is the engine's own base, Strata's low-RAM rule.
func strataRAMCheck(estGB, ramKeepGiB float64) error {
	if estGB <= 0 {
		return nil
	}
	need := estGB + strataRAMMarginGB
	if ramKeepGiB > 0 {
		need = strataEngineBaseGB + strataRAMMarginGB
	}
	avail, ok := waitAvailRAM(need)
	if !ok || avail >= need {
		return nil
	}
	if ramKeepGiB > 0 {
		return fmt.Errorf("not enough free RAM to load: even reading most experts from disk, the engine needs %.1f GB available, but only %.1f GB is; close memory-heavy programs and try again",
			need, avail)
	}
	return fmt.Errorf("not enough free RAM to load: this model reads about %.1f GB into RAM and %.0f GB must stay free, so it needs %.1f GB available, but only %.1f GB is; close memory-heavy programs or set ramKeepGiB so it reads the rest from disk",
		estGB, strataRAMMarginGB, need, avail)
}

// strataRAMSettle is how long a short free-RAM reading is re-read before a
// Strata spawn is refused, and strataRAMPoll how often. The arena of an engine
// that was just stopped comes back within seconds; a box that is really full
// costs one failed load this much later. Variables so tests can shrink them.
var (
	strataRAMSettle = 30 * time.Second
	strataRAMPoll   = 500 * time.Millisecond
)

// waitAvailRAM reads free RAM until it reaches need or strataRAMSettle runs
// out, and returns the last reading. ok is false when there is no reading.
func waitAvailRAM(need float64) (float64, bool) {
	avail, ok := availRAMGB()
	deadline := time.Now().Add(strataRAMSettle)
	for ok && avail < need && time.Now().Before(deadline) {
		time.Sleep(strataRAMPoll)
		avail, ok = availRAMGB()
	}
	return avail, ok
}

// strataSpawnArgs derives this model's run config and appends --config. A model
// with no `strata:` block passes through untouched, and so does an argv that
// already names a config: a --config (or --profile) typed into the custom
// arguments is the user taking the wheel, and a second one would either be
// ignored or silently win.
func (s *Server) strataSpawnArgs(modelID string, args []string) ([]string, error) {
	mc, ok := s.config().Models[modelID]
	if !ok || mc.Strata.Empty() {
		return args, nil
	}
	if err := strataRAMCheck(mc.EstRamGB, mc.Strata.RamKeepGiB); err != nil {
		return nil, fmt.Errorf("strata: %w", err)
	}
	for _, a := range args {
		if a == "--config" || a == "--profile" || strings.HasPrefix(a, "--config=") || strings.HasPrefix(a, "--profile=") {
			return args, nil
		}
	}
	sc := mc.Strata
	free, ok := s.freeVramGB()
	sc.ReserveMiB = strataLiveReserveMiB(sc.ReserveMiB, free, ok, mc.EstVramGB)
	ram, ramOK := availRAMGB()
	sc.ConversationCacheMiB = strataConvCacheMiB(ram, ramOK, mc.EstRamGB, sc.RamKeepGiB, runtime.GOOS == "windows")
	path, err := writeStrataConfig(modelID, sc)
	if err != nil {
		// Refusing the spawn is the honest outcome: starting `strata serve` with
		// no config only prints a usage error.
		return nil, fmt.Errorf("strata: %w", err)
	}
	// The load's recorder needs this reading: the engine's log has every other
	// figure of the fit but not the VRAM it started from (strataloads.go).
	s.noteStrataSpawn(modelID, mc, free, ok)
	return append(append([]string{}, args...), "--config", path), nil
}

// strataLiveReserveMiB is the --vram-reserve-mib a Strata spawn gets. The engine
// counts its reserve against the VRAM free when it loads (its log: "18.27 GiB
// free, 1024 MiB reserved"), so the desktop and every other program are already
// outside it. QM's budget for the model (budgetGB, its estVramGB) is the most it
// may fill, so the reserve is whatever the card has free beyond that budget,
// never under the floor autogen wrote.
//
// Card total minus budget, the earlier rule, counted the desktop twice: on a
// 24 GB card with a 21 GB budget it reserved 3 GB on top of the 2-3 GB the
// desktop already held, and the smaller expert cache cost 6% of prefill.
//
// The reading is taken after eviction, but the perf sample can still show an
// evicted model's memory. That errs low (toward the floor), and a budget measured
// from the free VRAM leaves a gap under a GiB anyway, so the floor is what an
// unpinned budget gets in practice.
func strataLiveReserveMiB(floorMiB int, freeGB float64, ok bool, budgetGB float64) int {
	if !ok || budgetGB <= 0 || floorMiB <= 0 {
		return floorMiB
	}
	if r := int(math.Ceil((freeGB - budgetGB) * 1024)); r > floorMiB {
		return r
	}
	return floorMiB
}

// The engine's own conversation cache rule and the figures around it
// (engine/include/strata/core/conversation_memory.hpp, strata_control/
// conversation_cache_size.py): with no --conversation-cache-mib it takes 40% of
// the RAM free once the model is loaded, at most 8 GiB, and every park is
// refused that would leave less than the floor free.
const (
	strataConvEngineShare = 0.40
	strataConvEngineCap   = 8192 // MiB
	strataConvFloorMiB    = 2560 // --conversation-cache-min-free-mib default
	// strataConvSlackMiB is kept above the floor on top: the RAM other programs
	// grow into while a conversation sits parked.
	strataConvSlackMiB = 1536
	// strataWinRamKeepGiB is the free RAM the engine's partial expert copy
	// leaves on Windows whatever --ram-keep-gib says (strata.md, RAM).
	strataWinRamKeepGiB = 8
)

// strataConvCacheMiB is the --conversation-cache-mib a Strata spawn gets, or 0
// to leave the engine's own sizing alone.
//
// The engine's 40% share is sized for one conversation. Two slots (an agent
// and its auto-mode classifier, measured) are two conversations that both want
// parking: on the 31 GB box the engine picked ~2.3 GiB, the agent's 84k-token
// snapshot alone was 1.6 GiB, and the classifier's 760 MiB was refused on every
// call ("skip parking"), so each one read ~6k tokens again (3 s). The engine's
// floor already guards the machine on every park, so QM hands it everything
// above floor + slack instead of 40%.
//
// The free RAM after the load is estimated from the reading taken before it:
// with --ram-keep-gib the engine leaves at least that much (8 GiB on Windows)
// by copying fewer experts. Only ever RAISES the budget: when the engine's own
// share is at least as large (lots of RAM, where Strata's control layer may
// lift it past 8 GiB by itself) it returns 0, so the run config's own
// --conversation-cache-mib and Strata's big-RAM rule keep working.
func strataConvCacheMiB(availGB float64, ok bool, estRamGB, ramKeepGiB float64, windows bool) int {
	if !ok || availGB <= 0 {
		return 0
	}
	freeAfter := (availGB - max(estRamGB, 0)) * 1024
	if ramKeepGiB > 0 {
		keep := ramKeepGiB
		if windows {
			keep = max(keep, strataWinRamKeepGiB)
		}
		freeAfter = max(freeAfter, keep*1024)
	}
	engine := min(strataConvEngineCap, strataConvEngineShare*freeAfter)
	mine := min(strataConvEngineCap, freeAfter-strataConvFloorMiB-strataConvSlackMiB)
	mine = math.Floor(mine/256) * 256
	if mine <= engine {
		return 0
	}
	return int(mine)
}

// writeStrataConfig derives modelID's run config from its source and returns
// the path. The write is atomic (temp file + rename): a respawn racing a
// rewrite of the same model's file must not hand Strata a half-written one.
func writeStrataConfig(modelID string, sc config.StrataConfig) (string, error) {
	raw, err := os.ReadFile(sc.Source)
	if err != nil {
		return "", fmt.Errorf("reading the run config: %w", err)
	}
	data, err := deriveStrataConfig(raw, sc)
	if err != nil {
		return "", fmt.Errorf("%s: %w", sc.Source, err)
	}
	dir := strataConfigDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, strataConfigName(modelID))
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// deriveStrataConfig applies QM's ownership to a run config's JSON. Every key it
// does not name is kept as Strata wrote it (unknown keys included), only the
// order of the keys is lost.
func deriveStrataConfig(raw []byte, sc config.StrataConfig) ([]byte, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("not a JSON run config: %w", err)
	}
	set := func(key string, v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		doc[key] = b
		return nil
	}
	// Strata's own scheduler, forced off: QM is the only thing deciding when this
	// model is resident, and a Strata-side unload would leave QM believing a
	// dead model is loaded.
	for key, v := range map[string]any{"lazy_load": false, "idle_unload_s": 0, "min_free_vram_mib": 0} {
		if err := set(key, v); err != nil {
			return nil, err
		}
	}
	delete(doc, "before_load")
	// Output fidelity, forced: QM serves the model's own answer, so nothing that
	// trades it for speed or rewrites the trajectory stays on.
	//  - answer_room: from max_tokens >= 1024 Strata's serve caps thinking at
	//    max_tokens - max(512, max_tokens/4) and injects a wrap-up so an answer
	//    fits. That is a prompt the client never sent; a client wanting a cap
	//    sends a reasoning budget.
	//  - STRATA_ROUTE_TAIL_SKIP=0: the engine's rule for an unset value skips
	//    low-ranked experts not yet on the GPU (rank 7 on CUDA, gfx1200/1201).
	//    Serve only defaults it to 0 when unset, so a run config saying 7 would
	//    otherwise win.
	if err := set("answer_room", false); err != nil {
		return nil, err
	}
	env := map[string]any{}
	if rawEnv, ok := doc["env"]; ok && string(rawEnv) != "null" {
		if err := json.Unmarshal(rawEnv, &env); err != nil {
			return nil, fmt.Errorf("env is not an object: %w", err)
		}
	}
	env["STRATA_ROUTE_TAIL_SKIP"] = "0"
	// STRATA_ARENA_RAM_WAIT_S=0: when the expert arena does not fit, the engine
	// waits (20 s by default) for RAM to come free before it falls back to reading
	// experts from the files. QM checked the free RAM before the spawn and nothing
	// else is about to release any, so the wait only lengthens every cold load
	// (measured 37 s -> 16 s). It changes no output.
	env["STRATA_ARENA_RAM_WAIT_S"] = "0"
	if err := set("env", env); err != nil {
		return nil, err
	}
	if sc.MTP != "" {
		// Strata's default drafting ("off") strips --mtp from the args, so the
		// head is only used with drafting set to "mtp".
		if err := set("drafting", "mtp"); err != nil {
			return nil, err
		}
	}
	if sc.HipOrdinal != nil {
		if err := set("hip_ordinal", *sc.HipOrdinal); err != nil {
			return nil, err
		}
	}
	if vision := strataVisionSection(doc, sc.Mmproj, sc.MmprojGpu); vision != nil {
		if err := set("vision", vision); err != nil {
			return nil, err
		}
	}
	// QM's slot cache folder, so the files the engine writes are the ones the
	// cache prunes and restores. Absolute, so the run config's cwd never moves it.
	// Not for a batched model (SavesSlots): the engine 501s every save there.
	if sc.SavesSlots() {
		if err := set("slot_save_path", filepath.FromSlash(sc.SlotSavePath)); err != nil {
			return nil, err
		}
	}
	// Batch slots: the block's count, always. It is the run config's own unless
	// the editor set one (StrataBlock), so it goes in as "parallel" (serve turns
	// that into --batch N) and any --batch / --slots the args carried comes out:
	// left in, an arg would outvote an override that asks for fewer, or for one
	// at a time.
	if sc.Parallel > 1 {
		if err := set("parallel", sc.Parallel); err != nil {
			return nil, err
		}
	} else {
		delete(doc, "parallel")
	}
	if rawArgs, ok := doc["args"]; ok {
		var args []string
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, fmt.Errorf("args is not a list of strings: %w", err)
		}
		if kept := dropEngineFlag(dropEngineFlag(args, "--batch"), "--slots"); len(kept) != len(args) {
			if err := set("args", kept); err != nil {
				return nil, err
			}
		}
	}
	if sc.ReserveMiB > 0 || sc.MaxContext > 0 || sc.RamKeepGiB > 0 || sc.Prefill != "" || sc.MTP != "" || sc.Kv != "" || sc.Spec > 0 || sc.PleIo != "" || sc.KvResident != 0 || sc.ConversationCacheMiB > 0 {
		var args []string
		if rawArgs, ok := doc["args"]; ok {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("args is not a list of strings: %w", err)
			}
		}
		if sc.ReserveMiB > 0 {
			args = setEngineFlag(args, "--vram-reserve-mib", strconv.Itoa(sc.ReserveMiB))
		}
		if sc.MaxContext > 0 {
			args = setEngineFlag(args, "--max-context", strconv.Itoa(sc.MaxContext))
		}
		if sc.RamKeepGiB > 0 {
			args = setEngineFlag(args, "--ram-keep-gib", strconv.FormatFloat(sc.RamKeepGiB, 'f', -1, 64))
		}
		if sc.Prefill != "" {
			args = setEngineFlag(args, "--prefill", sc.Prefill)
		}
		if sc.MTP != "" {
			// The MTP head drafts strataMTPSpec tokens per step. --spec is set, not
			// defaulted: setup writes --spec 2, its baseline for running WITHOUT a
			// head, and with the head 3 is the measured best (Qwen4 on a 7900 XTX:
			// K3 at min-p 0.5 beat K2 and K4). The full model verifies every draft
			// and min-p only filters which drafts are proposed, so these set the
			// speed, not the answer.
			args = setEngineFlag(args, "--mtp", sc.MTP)
			args = setEngineFlag(args, "--spec", strataMTPSpec)
			args = setEngineFlag(args, "--spec-min-p", strataMTPMinP)
		}
		// The editor's knobs. --spec after the MTP default so a chosen window wins
		// over it; without a head it replaces the run config's own.
		if sc.Spec > 0 {
			args = setEngineFlag(args, "--spec", strconv.Itoa(sc.Spec))
		}
		if sc.Kv != "" {
			args = setEngineFlag(args, "--kv", sc.Kv)
		}
		// The n-gram table. "disk" is --ple-io direct rather than a dropped flag:
		// with no flag the engine locks the table in RAM by itself when RAM looks
		// free, which is exactly what a user who picked disk is refusing.
		switch sc.PleIo {
		case "ram":
			args = setEngineFlag(args, "--ple-io", "ram")
		case "disk":
			args = setEngineFlag(args, "--ple-io", "direct")
		}
		// KV streaming. Off strips the run config's own window, so the whole K/V
		// goes back to VRAM.
		switch {
		case sc.KvResident > 0:
			args = setEngineFlag(args, "--kv-resident", strconv.Itoa(sc.KvResident))
		case sc.KvResident < 0:
			args = dropEngineFlag(args, "--kv-resident")
		}
		// The parked-conversation budget. A run config that sets its own keeps it:
		// that is the user (or Strata's big-RAM rule at setup) having decided.
		if sc.ConversationCacheMiB > 0 && engineFlagValue(args, "--conversation-cache-mib") == "" {
			args = setEngineFlag(args, "--conversation-cache-mib", strconv.Itoa(sc.ConversationCacheMiB))
		}
		if err := set("args", args); err != nil {
			return nil, err
		}
	}
	out, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// strataVisionThreadsCap is Strata setup's VISION_THREADS_CAP: the CPU reader
// gets one thread per physical core (half the logical ones), at most this many.
const strataVisionThreadsCap = 16

// strataVisionMaxTokens is Strata setup's default image-token cap for the CPU
// reader (VISION["cpu"]["max_tokens"]); the GPU reader's is 1024.
const strataVisionMaxTokens = 300

// strataVisionGPUMaxTokens is the GPU reader's (VISION["gpu"]["max_tokens"]).
const strataVisionGPUMaxTokens = 1024

// strataNumCPU is the logical CPU count. A variable so a test can pin it.
var strataNumCPU = runtime.NumCPU

// strataVisionSection is the "vision" section QM writes when it paired a
// projector (mmproj) and the run config has none of its own. It is the section
// Strata's setup writes for a GGUF model with pictures on. By default the
// reader is on the CPU: RAM only, no VRAM, so the expert cache keeps every MiB
// of its budget. The server appends --vision to the engine itself.
//
// gpu (the model's mmproj: gpu pin) asks for the GPU reader, setup's
// vision_reader.choose: strata-vision-hip on HIP, strata-vision-sycl on SYCL,
// strata-vision with "gpu": true on CUDA (one program for both there), at the
// GPU reader's image limit. Any other backend keeps the CPU reader. The reader
// starts before the engine, which sizes its expert cache around it.
// "cpu_exe" (the CPU reader Strata falls back on when the GPU one does not
// start) is written only beside a plain engine path: Strata resolves a
// component reference for "exe" alone, so a reference there would be spawned
// as written. Beside a component engine a GPU reader that does not start
// leaves that load text-only, with one line in the engine log.
//
// The reader is named the way the engine is: "component:<id>/strata-vision"
// beside a "component:<id>" engine, which Strata resolves (and hash-checks)
// to the reader in the same engine folder, so an engine update keeps it
// working; beside a plain path, the reader next to that exe. The reader loads
// the run config's --native gguf with the projector, as setup's does.
//
// nil (nothing written) when no projector was paired, when the run config has
// its own section, or when the engine or --native cannot be read from it.
func strataVisionSection(doc map[string]json.RawMessage, mmproj string, gpu bool) map[string]any {
	if mmproj == "" {
		return nil
	}
	if raw, ok := doc["vision"]; ok && string(raw) != "null" {
		return nil
	}
	var exe string
	if raw, ok := doc["exe"]; !ok || json.Unmarshal(raw, &exe) != nil || strings.TrimSpace(exe) == "" {
		return nil
	}
	var args []string
	if raw, ok := doc["args"]; ok {
		_ = json.Unmarshal(raw, &args)
	}
	native := engineFlagValue(args, "--native")
	if native == "" {
		return nil
	}
	exe = strings.TrimSpace(exe)
	program := strataCPUReader
	if gpu {
		var backend string
		if raw, ok := doc["backend"]; ok {
			_ = json.Unmarshal(raw, &backend)
		}
		program = strataGPUReaders[strings.ToLower(strings.TrimSpace(backend))]
		gpu = program != ""
		if !gpu {
			program = strataCPUReader
		}
	}
	var reader, cpuReader string
	if rest, ok := strings.CutPrefix(exe, "component:"); ok {
		component, _, _ := strings.Cut(rest, "/")
		reader = "component:" + strings.TrimSpace(component) + "/" + program
	} else {
		ext := ""
		if strings.EqualFold(filepath.Ext(exe), ".exe") {
			ext = ".exe"
		}
		reader = filepath.Join(filepath.Dir(exe), program+ext)
		cpuReader = filepath.Join(filepath.Dir(exe), strataCPUReader+ext)
	}
	threads := min(max(strataNumCPU()/2, 1), strataVisionThreadsCap)
	section := map[string]any{
		"exe":        reader,
		"mmproj":     filepath.FromSlash(mmproj),
		"model":      native,
		"gpu":        gpu,
		"max_tokens": strataVisionMaxTokens,
		"threads":    threads,
	}
	if gpu {
		section["max_tokens"] = strataVisionGPUMaxTokens
		if cpuReader != "" && cpuReader != reader {
			section["cpu_exe"] = cpuReader
		}
	}
	return section
}

// strataCPUReader is the CPU picture reader of every engine package.
const strataCPUReader = "strata-vision"

// strataGPUReaders is the GPU picture reader per run-config backend (Strata's
// strata_control/vision_reader.py). CUDA's is the CPU program run with --gpu.
var strataGPUReaders = map[string]string{
	"hip":  "strata-vision-hip",
	"sycl": "strata-vision-sycl",
	"cuda": strataCPUReader,
}

// engineFlagValue reads a `--flag v` / `--flag=v` value from an engine argv,
// "" when the flag is absent or has no value.
func engineFlagValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if v, ok := strings.CutPrefix(a, flag+"="); ok {
			return v
		}
	}
	return ""
}

// setEngineFlag sets a `--flag value` pair in an engine argv: it replaces the
// value when the flag is there (either `--flag v` or `--flag=v`) and appends the
// pair when it is not.
// dropEngineFlag removes every `flag value` / `flag=value` from engine args.
func dropEngineFlag(args []string, flag string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == flag:
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
			}
		case strings.HasPrefix(a, flag+"="):
		default:
			out = append(out, a)
		}
	}
	return out
}

func setEngineFlag(args []string, flag, value string) []string {
	out := append([]string{}, args...)
	for i, a := range out {
		switch {
		case a == flag:
			if i+1 < len(out) {
				out[i+1] = value
				return out
			}
			return append(out, value)
		case strings.HasPrefix(a, flag+"="):
			out[i] = flag + "=" + value
			return out
		}
	}
	return append(out, flag, value)
}

// strataConfigName is a filesystem-safe, collision-free file name for a model
// id, built the same way audioCppConfigName is: the readable part sanitized, a
// hash of the ORIGINAL id appended.
func strataConfigName(modelID string) string {
	var b strings.Builder
	for _, r := range modelID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(modelID))
	name := strings.Trim(b.String(), "._")
	if name == "" {
		name = "model"
	}
	if len(name) > 80 {
		name = name[:80]
	}
	return fmt.Sprintf("%s-%08x.json", name, h.Sum32())
}
