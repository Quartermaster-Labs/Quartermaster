//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

// openInBrowser hands the dashboard URL to the desktop's URL handler, for when
// there is no native window.
func openInBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	// Not waited on: xdg-open can block for the lifetime of the browser it
	// starts, and nothing here cares whether it succeeded.
	_ = cmd.Start()
}
