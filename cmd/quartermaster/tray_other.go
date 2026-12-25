//go:build !windows && !linux

package main

// runTray has no system-tray implementation here. It just blocks until shutdown.
func runTray(openURL string, onOpenApp func(), onExit func(), exitChan <-chan struct{}) {
	<-exitChan
}
