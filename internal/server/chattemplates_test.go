package server

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallChatTemplates_WritesAndRefreshes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "templates")
	if err := InstallChatTemplates(dir); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, StableToolTemplateName)
	got, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(got, stableToolTemplate) || !strings.Contains(string(got), "qm:stable-tool-prefix") {
		t.Fatalf("installed template wrong: %v", err)
	}
	// Identical: left alone (mtime unchanged).
	old := time.Now().Add(-time.Hour)
	os.Chtimes(p, old, old)
	if err := InstallChatTemplates(dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); !fi.ModTime().Equal(old) {
		t.Fatalf("identical template was rewritten")
	}
	// Drifted: replaced with the embedded copy.
	os.WriteFile(p, []byte("edited"), 0o644)
	if err := InstallChatTemplates(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, stableToolTemplate) {
		t.Fatalf("drifted template not refreshed")
	}
}
