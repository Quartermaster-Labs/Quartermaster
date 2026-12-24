package appwindow

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func setProgram(t *testing.T, content string) {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(content))
	_ = zw.Close()
	old := Program
	Program = buf.Bytes()
	t.Cleanup(func() { Program = old })
}

func TestAppWindow_UnpackReplacesOldVersion(t *testing.T) {
	dir := t.TempDir()
	setProgram(t, "version one")
	first, err := unpack(dir)
	if err != nil {
		t.Fatal(err)
	}
	setProgram(t, "version two")
	second, err := unpack(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(second); string(b) != "version two" {
		t.Errorf("unpacked %q, want version two", b)
	}
	if st, err := os.Stat(second); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v (%v), want 0700", st.Mode(), err)
	}
	if exists(first) {
		t.Error("the old version was left behind")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".unpack-*")); len(left) > 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

// The window reports why it cannot open, and that reason has to reach the log.
func TestAppWindow_ReportsFailure(t *testing.T) {
	t.Setenv("DISPLAY", ":0")
	setProgram(t, "#!/bin/sh\necho fail no engine\nexit 1\n")
	if _, err := Start(t.TempDir()); err == nil || err.Error() != "no engine" {
		t.Errorf("Start() = %v, want no engine", err)
	}
}

func TestAppWindow_Conversation(t *testing.T) {
	t.Setenv("DISPLAY", ":0")
	setProgram(t, "#!/bin/sh\necho ready\nread line\necho \"$1 $line\"\nread line\nexit 3\n")
	p, err := Start(t.TempDir(), "got")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Send("two\nlines") {
		t.Fatal("Send failed on a running window")
	}
	if line := <-p.Lines(); line != "got two lines" {
		t.Errorf("line = %q", line)
	}
	p.Close()
	if _, open := <-p.Lines(); open {
		t.Error("Lines still open after the window ended")
	}
	if p.Err() == nil {
		t.Error("exit code 3 was not reported")
	}
	if p.Send("show") {
		t.Error("Send succeeded after the window ended")
	}
}

func TestAppWindow_NvidiaWorkaround(t *testing.T) {
	const kv = "WEBKIT_DISABLE_DMABUF_RENDERER=1"
	t.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "")
	if !slices.Contains(environ(nil, true), kv) {
		t.Error("not set on NVIDIA")
	}
	if slices.Contains(environ(nil, false), kv) {
		t.Error("set without NVIDIA")
	}
	t.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "0")
	if slices.Contains(environ(nil, true), kv) {
		t.Error("overrode the user's value")
	}
}
