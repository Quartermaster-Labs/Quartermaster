//go:build linux

package main

import (
	"log/slog"
	"path/filepath"
	"sync"

	"github.com/quartermaster-labs/quartermaster/internal/apppaths"
	"github.com/quartermaster-labs/quartermaster/internal/appwindow"
)

// appWindow is the dashboard's window. Closing it hides it while there is a tray
// icon to bring it back with. Without one it ends the window's process, so that
// nothing invisible is left running, and Show starts another.
type appWindow struct {
	url string
	err error // why the first window did not open; set before ready closes

	ready chan struct{}

	mu   sync.Mutex
	proc *appwindow.Proc
}

func startAppWindow(url string) *appWindow {
	aw := &appWindow{url: url, ready: make(chan struct{})}
	go func() {
		defer close(aw.ready)
		p, err := openWindow(url)
		aw.mu.Lock()
		aw.proc, aw.err = p, err
		aw.mu.Unlock()
	}()
	return aw
}

func openWindow(url string) (*appwindow.Proc, error) {
	dir := filepath.Join(apppaths.CacheDir(), "window")
	p, err := appwindow.Start(dir, "-url", url, "-dir", dir, "-ask-close")
	if err != nil {
		return nil, err
	}
	go func() {
		for line := range p.Lines() {
			if line != "closing" {
				continue
			}
			answer := "close"
			if trayVisible() {
				answer = "hide"
			}
			p.Send(answer)
		}
	}()
	return p, nil
}

func (aw *appWindow) Ready() error {
	<-aw.ready
	return aw.err
}

// Show raises the window, opening a new one if it was closed.
func (aw *appWindow) Show() {
	aw.mu.Lock()
	defer aw.mu.Unlock()
	if aw.proc != nil && aw.proc.Send("show "+takeActivationToken()) {
		return
	}
	p, err := openWindow(aw.url)
	if err != nil {
		slog.Warn("could not reopen the app window, using the browser", "error", err)
		openInBrowser(aw.url)
		return
	}
	aw.proc = p
}

func (aw *appWindow) Close() {
	aw.mu.Lock()
	defer aw.mu.Unlock()
	if aw.proc != nil {
		aw.proc.Close()
		aw.proc = nil
	}
}
