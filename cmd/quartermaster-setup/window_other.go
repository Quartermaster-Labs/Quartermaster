//go:build !windows && !linux

package main

import "errors"

// runWindow has no native implementation here yet; main falls back to the
// browser, which shows the identical wizard.
func runWindow(string, <-chan struct{}) error {
	return errors.New("no native window on this platform")
}
