//go:build linux

package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func setWindowPayload(t *testing.T, content string) {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(content))
	_ = zw.Close()
	old := windowGz
	windowGz = buf.Bytes()
	t.Cleanup(func() { windowGz = old })
}

func TestAppWindow_UnpackReplacesOldVersion(t *testing.T) {
	dir := t.TempDir()
	setWindowPayload(t, "version one")
	first, err := unpackWindow(dir)
	if err != nil {
		t.Fatal(err)
	}
	setWindowPayload(t, "version two")
	second, err := unpackWindow(dir)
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
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DISPLAY", ":0")
	setWindowPayload(t, "#!/bin/sh\necho fail no engine\nexit 1\n")
	aw := startAppWindow("http://localhost:1")
	if err := aw.Ready(); err == nil || err.Error() != "no engine" {
		t.Errorf("Ready() = %v, want no engine", err)
	}
	aw.Close()
}

func TestAppWindow_ReopensAfterClose(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("DISPLAY", ":0")
	// Reports ready, then exits at the first word it is sent, like a user closing
	// the window.
	log := filepath.Join(cache, "starts")
	setWindowPayload(t, "#!/bin/sh\necho x >> "+log+"\necho ready\nread word\n")
	aw := startAppWindow("http://localhost:1")
	if err := aw.Ready(); err != nil {
		t.Fatal(err)
	}
	first := aw.proc
	aw.Show()
	<-first.done
	aw.Show()
	if aw.proc == first {
		t.Fatal("Show did not start a new window")
	}
	second := aw.proc
	aw.Close()
	<-second.done
	if b, _ := os.ReadFile(log); string(b) != "x\nx\n" {
		t.Errorf("starts = %q, want two", b)
	}
}

func TestAppWindow_NvidiaWorkaround(t *testing.T) {
	const kv = "WEBKIT_DISABLE_DMABUF_RENDERER=1"
	t.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "")
	if !slices.Contains(windowEnv(nil, true), kv) {
		t.Error("not set on NVIDIA")
	}
	if slices.Contains(windowEnv(nil, false), kv) {
		t.Error("set without NVIDIA")
	}
	t.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "0")
	if slices.Contains(windowEnv(nil, true), kv) {
		t.Error("overrode the user's value")
	}
}
