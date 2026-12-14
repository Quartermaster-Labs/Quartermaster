package autogen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// strataLeftoverTree lays out the live shape: the user's real model in its own
// folder, and a Strata source folder holding a hardlink of it plus the native
// trunk setup wrote. A second run config points custom_source at a folder whose
// model exists nowhere else. It returns the models root and the Strata data dir.
func strataLeftoverTree(t *testing.T, dataDir string) (root string) {
	t.Helper()
	root = t.TempDir()
	realDir := filepath.Join(root, "unsloth", "Qwen-X-GGUF")
	src := filepath.Join(root, "strata", "gguf-src")
	own := filepath.Join(root, "mine", "Solo")
	for _, d := range []string{realDir, src, own, filepath.Join(dataDir, "install")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeStub(t, realDir, "Qwen-X-Q4_K_M.gguf", 1024)
	if err := os.Link(filepath.Join(realDir, "Qwen-X-Q4_K_M.gguf"), filepath.Join(src, "Qwen-X-Q4_K_M.gguf")); err != nil {
		t.Skipf("hardlinks unsupported here: %v", err)
	}
	writeStub(t, src, "trunk40-Q4_K_M.gguf", 2048)
	writeStub(t, own, "Solo-Q8_0.gguf", 1024)

	trunk := filepath.Join(src, "trunk40-Q4_K_M.gguf")
	for file, rc := range map[string]map[string]any{
		"strata-qwen-x.json": {
			"model_name": "qwen-x",
			"args": []string{"--pack", filepath.Join(root, "strata", "packs", "qwen-x"),
				"--native", trunk, "--native-dense-gguf=" + trunk, "--expert-cache", "auto"},
			"custom_source": src,
		},
		"strata-solo.json": {"model_name": "solo", "args": []string{"--pack", "p"}, "custom_source": own},
	} {
		raw, err := json.Marshal(rc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, "install", file), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func rowFiles(rows []GgufRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, filepath.ToSlash(r.FullPath))
	}
	slices.Sort(out)
	return out
}

// The trunk goes, the staged hardlink goes, and a model whose only copy sits in
// a source folder stays. strataDataDir alone (no Strata row) is enough to find
// the run configs.
func TestDropStrataLeftovers(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "Strata")
	root := strataLeftoverTree(t, dataDir)
	rows, err := DiscoverGgufModelsMulti([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("fixture discovered %v, want 4 rows", rowFiles(rows))
	}

	got := rowFiles(dropStrataLeftovers(rows, Settings{StrataDataDir: dataDir}))
	want := []string{
		filepath.ToSlash(filepath.Join(root, "mine", "Solo", "Solo-Q8_0.gguf")),
		filepath.ToSlash(filepath.Join(root, "unsloth", "Qwen-X-GGUF", "Qwen-X-Q4_K_M.gguf")),
	}
	if !slices.Equal(got, want) {
		t.Errorf("kept %v\nwant %v", got, want)
	}

	// No Strata known: nothing is touched.
	if n := len(dropStrataLeftovers(rows, Settings{})); n != 4 {
		t.Errorf("with no Strata data dir, kept %d rows, want all 4", n)
	}
}

// A copy (not a hardlink) of a listed model in a source folder is a repeat too,
// matched by file name and size.
func TestDropStrataLeftovers_CopyMatchesByNameAndSize(t *testing.T) {
	a := GgufRow{FullPath: "/m/real/X-Q4.gguf", FileName: "X-Q4.gguf", SizeGB: 20.5}
	b := GgufRow{FullPath: "/m/src/X-Q4.gguf", FileName: "x-q4.gguf", SizeGB: 20.5}
	if !repeatsRow(b, []GgufRow{a}, []os.FileInfo{nil}) {
		t.Error("same name and size not treated as a repeat")
	}
	b.SizeGB = 11
	if repeatsRow(b, []GgufRow{a}, []os.FileInfo{nil}) {
		t.Error("a different size was treated as a repeat")
	}
}

// A staged link whose original was later edited in place (the live case: the
// Qwen4 shard 1 grafted from 20.52 to 20.56 GB, which broke the hardlink) is
// still the same model. A same-named file of a clearly different size is not.
func TestDropStrataLeftovers_InPlaceEditedOriginal(t *testing.T) {
	orig := GgufRow{FullPath: "/m/unsloth/Q-UD-IQ4_XS.gguf", FileName: "Q-UD-IQ4_XS.gguf", SizeGB: 20.56}
	stale := GgufRow{FullPath: "/m/strata/gguf-src/Q-UD-IQ4_XS.gguf", FileName: "Q-UD-IQ4_XS.gguf", SizeGB: 20.52}
	if !repeatsRow(stale, []GgufRow{orig}, []os.FileInfo{nil}) {
		t.Error("a stale link of an in-place edited model was not treated as a repeat")
	}
	stale.SizeGB = 18.9 // more than 5% away
	if repeatsRow(stale, []GgufRow{orig}, []os.FileInfo{nil}) {
		t.Error("a same-named file 8% smaller was treated as a repeat")
	}
}

// End to end: with a Strata row registered, the generated config lists the
// Strata model, the real gguf once, and neither the trunk nor the staged copy.
func TestGenerate_StrataLeftoversNotServed(t *testing.T) {
	withCard(t, 24, true)
	dataDir, launcher := strataFixture(t, map[string]string{})
	s := strataSettings(t, launcher)
	s.ModelsRoot = strataLeftoverTree(t, dataDir)

	out, err := Generate(GenerateFile{Settings: s}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "trunk40") {
		t.Errorf("the native trunk was served:\n%s", out)
	}
	if strings.Contains(out, `-strata"`) {
		t.Errorf("the staged copy was served under the strata folder's name:\n%s", out)
	}
	for _, want := range []string{`"strata-qwen-x"`, `"strata-solo"`, `"qwen-x-q4_k_m"`, `"solo-q8_0"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s:\n%s", want, out)
		}
	}
}
