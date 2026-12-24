//go:build !windows && !linux

package main

import "errors"

// appWindow has no native implementation on macOS yet. Everything the window
// shows is served over HTTP anyway, so the fallback is the browser.
type appWindow struct{}

func startAppWindow(url string) *appWindow { return &appWindow{} }

func (aw *appWindow) Ready() error {
	return errors.New("there is no native window on this platform; open the dashboard in a browser")
}

func (aw *appWindow) Show()  {}
func (aw *appWindow) Close() {}
