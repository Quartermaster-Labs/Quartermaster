package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/appwindow"
)

// setWindowProgram stands a shell script in for the window.
func setWindowProgram(t *testing.T, script string) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DISPLAY", ":0")
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte("#!/bin/sh\n" + script))
	_ = zw.Close()
	old := appwindow.Program
	appwindow.Program = buf.Bytes()
	t.Cleanup(func() { appwindow.Program = old })
}

func TestOfferWindow(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		want         windowAnswer
		installs     int
	}{
		{"no dialog", "echo fail no GTK\nexit 1", windowNotAsked, 0},
		{"browser", "echo ready\necho browser\nread x", windowAnswered, 0},
		{"closed", "echo ready", windowCancelled, 0},
		{"crashed", "echo ready\nexit 139", windowNotAsked, 0},
		// The first install fails, the script checks it was told why, and asks again.
		{"install, second try", "echo ready\necho install\nread x\n[ \"$x\" = 'fail wrong password' ] && echo install\nread x", windowAnswered, 2},
		{"install fails, then browser", "echo ready\necho install\nread x\necho browser\nread x", windowAnswered, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setWindowProgram(t, tc.script)
			installs := 0
			got := offerWindow("pkg", func(context.Context) error {
				if installs++; installs == 1 {
					return errors.New("wrong password")
				}
				return nil
			}, func(string) {})
			if got != tc.want || installs != tc.installs {
				t.Errorf("answer %d after %d installs, want %d after %d", got, installs, tc.want, tc.installs)
			}
		})
	}
}

func TestRunWindow(t *testing.T) {
	never := make(chan struct{})
	finished := make(chan struct{})
	close(finished)
	for _, tc := range []struct {
		name, script string
		done         chan struct{}
		ok           bool
	}{
		{"wizard finished", "echo ready\nread x\nexit 1", finished, true},
		{"closed by the user", "echo ready", never, true},
		{"crashed", "echo ready\nexit 139", never, false},
		{"no engine", "echo fail no engine\nexit 1", never, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setWindowProgram(t, tc.script)
			if err := runWindow("http://127.0.0.1:1", tc.done); (err == nil) != tc.ok {
				t.Errorf("runWindow() = %v, want success %v", err, tc.ok)
			}
			closeWindowDir()
			if _, err := os.Stat(windowDir()); !os.IsNotExist(err) {
				t.Error("the window's directory was left behind")
			}
		})
	}
}
