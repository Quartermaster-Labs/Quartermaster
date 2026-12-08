package autogen

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

// N-gram table pairing.
//
// A Qwen4 build (arch qwen4exp) is split in two: file 1 holds the model, file 2
// is the "n-gram table", one per_layer_token_embd.weight tensor of ~20B params
// that llama.cpp keeps in system RAM (no VRAM). Unsloth names file 2
// "-00002-of-00002" beside file 1, and llama.cpp finds it by itself. Other
// publishers ship file 1 alone and put the table elsewhere under its own name
// (an ngram/ subfolder, "...-ngram-BF16.gguf" / "...-ngram-Q8_0.gguf"). That
// table has the header of a shard 2 (split.no 1, no general.architecture, one
// tensor) and loads only through `--ple <path>`.
//
// Discovery recognises such a file (Metadata.NgramTable) and drops it from the
// model list; pairNgramTable then hands it to the model whose shard 2 is
// missing. The ngramFile override pins or disables the pairing, ngramIo picks
// where the table lives while loaded.

// ngramSidecar is a discovered n-gram table gguf.
type ngramSidecar struct {
	path   string
	sizeGB float64
}

// ngramSubdir is the folder, beside a model, where publishers put the table.
const ngramSubdir = "ngram"

// Values of Override.NgramIo. "" and "disk" are the same: llama.cpp's
// --lazy-mode auto leaves a table over 4 GiB on disk and pages in the rows a
// prompt hashes to. "ram" reads it into system RAM at load. There is no "vram":
// llama.cpp pins per_layer_token_embd to the CPU on every placement.
const (
	NgramIoDisk = "disk"
	NgramIoRam  = "ram"
)

// ValidNgramIo reports whether v is an accepted ngramIo value. "vram" is
// deliberately not one of them.
func ValidNgramIo(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", NgramIoDisk, NgramIoRam:
		return true
	}
	return false
}

// ngramInRam reports whether the override asks for the table to be read into RAM.
func ngramInRam(ov *Override) bool {
	return ov != nil && strings.EqualFold(strings.TrimSpace(ov.NgramIo), NgramIoRam)
}

// shard2Missing reports whether path is shard 1 of a split set whose shard 2
// does not exist beside it, i.e. a build llama.cpp cannot complete on its own.
func shard2Missing(path string) bool {
	loc := shardRe.FindStringSubmatchIndex(path)
	if loc == nil {
		return false
	}
	idx, errIdx := strconv.Atoi(path[loc[2]:loc[3]])
	count, errCount := strconv.Atoi(path[loc[4]:loc[5]])
	if errIdx != nil || errCount != nil || idx != 1 || count < 2 {
		return false
	}
	_, err := os.Stat(fmt.Sprintf("%s-%05d-of-%05d.gguf", path[:loc[0]], 2, count))
	return err != nil
}

// ngramRank orders candidate tables: BF16 first (lossless, what the publisher
// calls the reference), then Q8_0, then anything else.
func ngramRank(name string) int {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "bf16"):
		return 0
	case strings.Contains(n, "q8_0"):
		return 1
	}
	return 2
}

// pickNgram chooses one table from the candidates: best rank, then the
// alphabetically first path so the choice is stable across runs.
func pickNgram(cands []ngramSidecar) (string, float64) {
	if len(cands) == 0 {
		return "", 0
	}
	sorted := append([]ngramSidecar(nil), cands...)
	sort.SliceStable(sorted, func(i, j int) bool {
		ri, rj := ngramRank(filepath.Base(sorted[i].path)), ngramRank(filepath.Base(sorted[j].path))
		if ri != rj {
			return ri < rj
		}
		return sorted[i].path < sorted[j].path
	})
	return sorted[0].path, sorted[0].sizeGB
}

// pairNgramTable returns the n-gram table a model needs `--ple` for: only when
// modelPath is shard 1 of a split set that lacks its shard 2, looked up in the
// model's own folder and its ngram/ subfolder. "" when the set is complete or
// no table was discovered there; inheritNgramTables (family.go) then tries the
// tables the model's family siblings load.
func pairNgramTable(modelPath string, byDir map[string][]ngramSidecar) (string, float64) {
	if len(byDir) == 0 || !shard2Missing(modelPath) {
		return "", 0
	}
	dir := filepath.Dir(modelPath)
	var cands []ngramSidecar
	cands = append(cands, byDir[dir]...)
	cands = append(cands, byDir[filepath.Join(dir, ngramSubdir)]...)
	return pickNgram(cands)
}

// NgramSidecarForDir scans one model folder (and its ngram/ subfolder) for an
// n-gram table without a full models-root walk, for the config editor. Reads
// each candidate's header, so call it only for a model that needs one.
func NgramSidecarForDir(dir string) (path string, sizeGB float64) {
	var cands []ngramSidecar
	for _, d := range []string{dir, filepath.Join(dir, ngramSubdir)} {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".gguf") {
				continue
			}
			full := filepath.Join(d, e.Name())
			meta, err := ReadGgufMetadataCached(full)
			if err != nil || !meta.NgramTable {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			cands = append(cands, ngramSidecar{path: full, sizeGB: round(float64(fi.Size())/gib, 2)})
		}
	}
	return pickNgram(cands)
}

// ngramFor resolves which table `--ple` names: the ngramFile override when it
// names a path, nothing for "none", else whatever discovery paired. An explicit
// path is stat'd for its size; one that does not exist is passed through at size
// 0 and left to save-time validation, like mmprojFor.
func ngramFor(row GgufRow, ngramFile string) (path string, sizeGB float64) {
	p := strings.TrimSpace(ngramFile)
	if strings.EqualFold(p, NoneSentinel) {
		return "", 0
	}
	if p == "" {
		return row.NgramPath, row.NgramSizeGB
	}
	if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
		return p, round(float64(fi.Size())/gib, 2)
	}
	return p, 0
}

// NgramInfoFor answers the config editor's n-gram questions for one model:
// whether the knobs are worth showing (a Qwen4 build, any model carrying a host
// table, or shard 1 of a split set), the table discovery would pair for --ple
// ("" when the set is complete or none was found), how big the table is (the
// paired file, else the table inside the model's own shards), and whether that
// table was borrowed from a family sibling under roots (family.go) rather than
// found in the model's own folder.
func NgramInfoFor(roots []string, ggufPath string, meta Metadata) (relevant bool, path string, sizeGB float64, inherited bool) {
	loc := shardRe.FindStringSubmatchIndex(ggufPath)
	split := false
	if loc != nil {
		idx, e1 := strconv.Atoi(ggufPath[loc[2]:loc[3]])
		count, e2 := strconv.Atoi(ggufPath[loc[4]:loc[5]])
		split = e1 == nil && e2 == nil && idx == 1 && count >= 2
	}
	relevant = split || meta.HostWeightsGB > 0 || strings.EqualFold(meta.Architecture, "qwen4exp")
	if shard2Missing(ggufPath) {
		path, sizeGB = NgramSidecarForDir(filepath.Dir(ggufPath))
		if path == "" && strings.TrimSpace(ggufPath) != "" {
			if d, hit := sidecarIndexFor(roots)[config.PathKey(ggufPath)]; hit && d.ngram.path != "" {
				path, sizeGB, inherited = d.ngram.path, d.ngram.sizeGB, true
			}
		}
	}
	if path == "" {
		sizeGB = meta.HostWeightsGB
	}
	return relevant, path, sizeGB, inherited
}

// ngramResidentGB is the RAM an n-gram table holds for a load's life: the
// paired (or named) table, else the one inside the model's own shards, but only
// when ngramIo "ram" reads it in. 0 on "disk", where llama's lazy mode leaves it
// in reclaimable page cache.
func ngramResidentGB(meta Metadata, row GgufRow, ov *Override) float64 {
	if !ngramInRam(ov) {
		return 0
	}
	if p, gb := ngramFor(row, ov.NgramFile); p != "" {
		return gb
	}
	return meta.HostWeightsGB
}
