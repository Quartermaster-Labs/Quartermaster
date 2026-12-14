package autogen

// Strata's setup writes into the models folder: the native "trunk" gguf it cuts
// from the user's model, and (for a sharded model) a source folder holding the
// user's shards under the names it expects, usually as hardlinks. Without this
// filter the gguf walk serves both as llama models: the trunk as a bogus model
// of its own ("trunk40"), and the staged shard as a second copy of the real
// model, qualified by the "strata" folder as its publisher. The run configs say
// exactly which files those are, so they decide, not the folder's name.

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// strataNativeFlags are the run-config args whose value is a file Strata's own
// setup WROTE (the native trunk: the model's dense layers re-cut for the
// engine). llama.cpp cannot serve it as the model it came from.
var strataNativeFlags = map[string]bool{"--native": true, "--native-dense-gguf": true}

// strataDataDirs is every Strata data dir autogen knows: one per registered
// Strata row, plus strataDataDir when it is set and no row resolved to it.
func strataDataDirs(s Settings) []string {
	_, dirs := strataBackends(s)
	if d := strings.TrimSpace(s.StrataDataDir); d != "" {
		d = filepath.Clean(d)
		if !slices.ContainsFunc(dirs, func(x string) bool { return config.PathEqual(x, d) }) {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// strataLeftovers reads the run configs under every known data dir and returns
// what the gguf walk must not serve, both as PathKeys:
//   - native: the files named by strataNativeFlags;
//   - staging: each run config's custom_source dir, the folder setup read the
//     user's gguf from.
func strataLeftovers(s Settings) (native, staging map[string]bool) {
	native, staging = map[string]bool{}, map[string]bool{}
	for _, dir := range strataDataDirs(s) {
		for _, f := range strataRunConfigs(dir) {
			raw, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			var rc strataRunConfig
			if json.Unmarshal(raw, &rc) != nil {
				continue
			}
			for i, a := range rc.Args {
				flag, val, inline := strings.Cut(a, "=")
				if !strataNativeFlags[flag] {
					continue
				}
				if !inline {
					if i+1 >= len(rc.Args) {
						continue
					}
					val = rc.Args[i+1]
				}
				if val = strings.TrimSpace(val); val != "" {
					native[config.PathKey(filepath.Clean(val))] = true
				}
			}
			if src := strings.TrimSpace(rc.CustomSource); src != "" {
				staging[config.PathKey(filepath.Clean(src))] = true
			}
		}
	}
	return native, staging
}

// dropStrataLeftovers removes the rows strataLeftovers names from a discovery
// result. A native file always goes. A row in a staging dir goes only when it
// repeats a row kept elsewhere (the same file through a hardlink, or a copy of
// the same name and size): custom_source may be the user's REAL model folder,
// and then its model must stay listed. Row order is not kept; Generate sorts.
func dropStrataLeftovers(rows []GgufRow, s Settings) []GgufRow {
	native, staging := strataLeftovers(s)
	if len(native) == 0 && len(staging) == 0 {
		return rows
	}
	var kept, staged []GgufRow
	for _, r := range rows {
		switch {
		case native[config.PathKey(filepath.Clean(r.FullPath))]:
		case staging[config.PathKey(filepath.Dir(r.FullPath))]:
			staged = append(staged, r)
		default:
			kept = append(kept, r)
		}
	}
	if len(staged) == 0 {
		return kept
	}
	infos := make([]os.FileInfo, len(kept))
	for i, k := range kept {
		infos[i], _ = os.Stat(k.FullPath)
	}
	others := len(kept)
	for _, r := range staged {
		if !repeatsRow(r, kept[:others], infos) {
			kept = append(kept, r)
		}
	}
	return kept
}

// stagedSizeSlack is how far a staged file's size may drift from the listed
// file of the same name and still count as the same model. Staging links the
// user's file, but editing that file in place afterwards (a tensor re-quant, a
// grafted MTP head) writes a new file: the link then keeps the OLD bytes, so
// neither os.SameFile nor an exact size match holds any more (20.52 vs 20.56 GB
// on the live Qwen4 shard after its hc_ graft). An edit moves the size by well
// under a percent; a different model that merely shares a generic file name
// almost never lands within a few.
const stagedSizeSlack = 0.05

// repeatsRow reports whether r is the same model file as one of rows (infos
// holds their stats, nil where the stat failed): the same file, or one of the
// same name and nearly the same size (a copy, or a link left behind by an
// in-place edit of the original).
func repeatsRow(r GgufRow, rows []GgufRow, infos []os.FileInfo) bool {
	ri, _ := os.Stat(r.FullPath)
	for i, k := range rows {
		if ri != nil && infos[i] != nil && os.SameFile(ri, infos[i]) {
			return true
		}
		if r.SizeGB > 0 && k.SizeGB > 0 && strings.EqualFold(r.FileName, k.FileName) &&
			math.Abs(r.SizeGB-k.SizeGB) <= stagedSizeSlack*math.Max(r.SizeGB, k.SizeGB) {
			return true
		}
	}
	return false
}
