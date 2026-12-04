//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// An upgrade over a running install must stop the old instance with the
// installed binary's own -quit, run from the install directory (that is where
// it finds the stored settings naming its port). A stub script stands in for
// the binary and records how it was called.

func TestSetup_StopRunningInstallRunsQuit(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "quartermaster-"+runtime.GOOS+"-test")
	script := "#!/bin/sh\necho \"$@\" > called\npwd >> called\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	var logs []string
	stopRunningInstall(dir, func(m string) { logs = append(logs, m) })

	got, err := os.ReadFile(filepath.Join(dir, "called"))
	if err != nil {
		t.Fatalf("installed binary was not run: %v (log %q)", err, logs)
	}
	lines := strings.Split(strings.TrimSpace(string(got)), "\n")
	if len(lines) != 2 || lines[0] != "-quit" {
		t.Fatalf("binary called as %q, want -quit", lines)
	}
	// pwd may print a symlink-resolved path (macOS /var -> /private/var).
	if want, _ := filepath.EvalSymlinks(dir); lines[1] != dir && lines[1] != want {
		t.Errorf("ran in %q, want the install dir %q", lines[1], dir)
	}
}

func TestSetup_StopRunningInstallNothingInstalled(t *testing.T) {
	var logs []string
	stopRunningInstall(t.TempDir(), func(m string) { logs = append(logs, m) })
	if len(logs) != 0 {
		t.Errorf("a first install logged %q; there was nothing to stop", logs)
	}
}

func TestSetup_StopRunningInstallFailureIsNotFatal(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "quartermaster-"+runtime.GOOS+"-test")
	// An old build with no -quit flag exits 2 on the unknown flag.
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var logs []string
	stopRunningInstall(dir, func(m string) { logs = append(logs, m) })
	if len(logs) == 0 || !strings.Contains(logs[len(logs)-1], "restart it after setup") {
		t.Errorf("failure not reported to the user: %q", logs)
	}
}
