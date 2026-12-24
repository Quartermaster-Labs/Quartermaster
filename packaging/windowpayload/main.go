// Command windowpayload puts the Linux app window into the tree for the server or
// setup build that follows to embed.
//
//	go run ./packaging/windowpayload amd64   # build cmd/quartermaster-window for it
//	go run ./packaging/windowpayload clean   # put the empty placeholder back
//
// The committed payload is an empty file, so a plain `go build` always works and
// gives programs that open the browser instead. Always run clean afterwards, or
// the next build for another platform embeds the wrong program.
package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const payload = "internal/appwindow/linux.gz"

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: windowpayload amd64|arm64|clean")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "windowpayload:", err)
		os.Exit(1)
	}
}

func run(arch string) error {
	if arch == "clean" {
		return os.WriteFile(payload, nil, 0o644)
	}
	tmp, err := os.MkdirTemp("", "qm-window")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	bin := filepath.Join(tmp, "window")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", bin, "./cmd/quartermaster-window")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	raw, err := os.ReadFile(bin)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(raw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(payload, buf.Bytes(), 0o644)
}
