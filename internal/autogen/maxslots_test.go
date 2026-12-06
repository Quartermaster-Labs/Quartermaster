package autogen

import (
	"os"
	"path/filepath"
	"testing"
)

// settings.maxParallelSlots replaces the old hard cap of 8: unset it defaults
// to 16, set it moves the clamp every slot count goes through, and loading a
// file without it puts the default back.
func TestMaxParallelSlots_Setting(t *testing.T) {
	t.Cleanup(func() { setMaxParallelSlots(0) })
	dir := t.TempDir()
	gen := filepath.Join(dir, "quartermaster-generate.yaml")
	load := func(body string) GenerateFile {
		t.Helper()
		if err := os.WriteFile(gen, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		gf, err := LoadGenerateFile(gen, "")
		if err != nil {
			t.Fatal(err)
		}
		return gf
	}

	gf := load("settings:\n  maxParallelSlots: 24\n")
	if gf.Settings.MaxParallelSlots != 24 || MaxParallelSlots() != 24 {
		t.Fatalf("cap = %d (settings %d), want 24", MaxParallelSlots(), gf.Settings.MaxParallelSlots)
	}
	if got := EffectiveParallel(&Override{Parallel: 20}); got != 20 {
		t.Fatalf("EffectiveParallel(20) = %d under a cap of 24", got)
	}
	if got := EffectiveParallel(&Override{Parallel: 400}); got != 24 {
		t.Fatalf("EffectiveParallel(400) = %d, want the 24 cap", got)
	}

	gf = load("settings: {}\n")
	if gf.Settings.MaxParallelSlots != DefaultMaxParallelSlots || MaxParallelSlots() != DefaultMaxParallelSlots {
		t.Fatalf("unset cap = %d (settings %d), want %d", MaxParallelSlots(), gf.Settings.MaxParallelSlots, DefaultMaxParallelSlots)
	}
	if got := EffectiveParallel(&Override{Parallel: 13}); got != 13 {
		t.Fatalf("EffectiveParallel(13) = %d, want 13 under the default cap", got)
	}
}
