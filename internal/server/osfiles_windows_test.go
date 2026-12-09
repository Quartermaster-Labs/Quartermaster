//go:build windows

package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestOSFiles_ClipboardLive puts a real file on the clipboard and reads it back
// through PowerShell's FileDropList, the same list Explorer and Chromium paste
// from. Opt-in (QM_CLIPBOARD_LIVE=1): it replaces whatever the user has copied.
func TestOSFiles_ClipboardLive(t *testing.T) {
	if os.Getenv("QM_CLIPBOARD_LIVE") != "1" {
		t.Skip("set QM_CLIPBOARD_LIVE=1; overwrites the clipboard")
	}
	path := filepath.Join(t.TempDir(), "Rapport été.pdf") // non-ASCII on purpose
	if err := os.WriteFile(path, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyFileToClipboard(path); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("powershell", "-NoProfile", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; (Get-Clipboard -Format FileDropList).FullName").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); !strings.EqualFold(got, path) {
		t.Fatalf("clipboard holds %q, want %q", got, path)
	}
}
