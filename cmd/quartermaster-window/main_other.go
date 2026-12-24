//go:build !linux

// Command quartermaster-window is the Linux app window; see main_linux.go. This
// file exists so `go build ./...` has something to compile elsewhere.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "quartermaster-window is Linux-only")
	os.Exit(1)
}
