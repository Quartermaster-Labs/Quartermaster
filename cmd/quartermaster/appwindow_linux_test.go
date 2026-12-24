//go:build linux

package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/appwindow"
)

func TestAppWindow_ReopensAfterClose(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("DISPLAY", ":0")
	// Reports ready, then exits at the first word it is sent, like a user closing
	// the window.
	log := filepath.Join(cache, "starts")
	var script bytes.Buffer
	zw := gzip.NewWriter(&script)
	_, _ = zw.Write([]byte("#!/bin/sh\necho x >> " + log + "\necho ready\nread word\n"))
	_ = zw.Close()
	old := appwindow.Program
	appwindow.Program = script.Bytes()
	t.Cleanup(func() { appwindow.Program = old })

	aw := startAppWindow("http://localhost:1")
	if err := aw.Ready(); err != nil {
		t.Fatal(err)
	}
	first := aw.proc
	aw.Show()
	<-first.Done()
	aw.Show()
	if aw.proc == first {
		t.Fatal("Show did not start a new window")
	}
	second := aw.proc
	aw.Close()
	<-second.Done()
	if b, _ := os.ReadFile(log); string(b) != "x\nx\n" {
		t.Errorf("starts = %q, want two", b)
	}
}
