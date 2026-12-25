package appicon

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAppIcon_RefreshReplacesAnOldIcon(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("PATH", "")
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte("the icon of an older version"), 0o644); err != nil {
		t.Fatal(err)
	}

	if changed, err := Refresh(); err != nil || !changed {
		t.Fatalf("Refresh = %v, %v, want true, nil", changed, err)
	}
	if got, _ := os.ReadFile(Path()); !bytes.Equal(got, png) {
		t.Error("the old icon is still there")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(Path()), "*.part")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	if changed, err := Refresh(); err != nil || changed {
		t.Errorf("a current icon was written again: %v, %v", changed, err)
	}
}

func TestAppIcon_RefreshCreatesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	if changed, err := Refresh(); err != nil || changed {
		t.Fatalf("Refresh = %v, %v, want false, nil", changed, err)
	}
	if left, _ := os.ReadDir(home); len(left) > 0 {
		t.Error("made an icon nobody asked for")
	}
}
