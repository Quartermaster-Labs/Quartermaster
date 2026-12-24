//go:build linux

package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/apppaths"
	"github.com/quartermaster-labs/quartermaster/internal/webkitgtk"
)

// windowGz is cmd/quartermaster-window, gzipped. The committed file is empty;
// packaging/windowpayload fills it in before a Linux build.
//
// Embedded, not shipped beside the server, because the in-app updater replaces
// exactly one file: a second program would stay at the version it was installed
// with.
//
//go:embed window/linux.gz
var windowGz []byte

// windowStart bounds how long the window may take to report that it exists.
const windowStart = 20 * time.Second

// appWindow runs the native window as a child process. A child, unlike the
// Windows window: loading GTK would make the server depend on the C library, and
// a crash in WebKit would take the loaded models with it.
//
// Closing the window ends the child, and Show starts another. There is no tray
// on Linux to bring a hidden window back from, and a closed one costs no memory.
type appWindow struct {
	url string
	err error // why the first window did not open; set before ready closes

	ready chan struct{}

	mu   sync.Mutex
	proc *windowProc
}

type windowProc struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	done  chan struct{} // closed once the process has been reaped
}

func startAppWindow(url string) *appWindow {
	aw := &appWindow{url: url, ready: make(chan struct{})}
	go func() {
		defer close(aw.ready)
		p, err := startWindowProc(url)
		aw.mu.Lock()
		aw.proc, aw.err = p, err
		aw.mu.Unlock()
	}()
	return aw
}

func (aw *appWindow) Ready() error {
	<-aw.ready
	return aw.err
}

// Show raises the window, opening a new one if it was closed.
func (aw *appWindow) Show() {
	aw.mu.Lock()
	defer aw.mu.Unlock()
	if aw.proc != nil && aw.proc.send("show") {
		return
	}
	p, err := startWindowProc(aw.url)
	if err != nil {
		slog.Warn("could not reopen the app window, using the browser", "error", err)
		openInBrowser(aw.url)
		return
	}
	aw.proc = p
}

// Close ends the window. It exits by itself when its input closes; the kill is
// for one that hangs.
func (aw *appWindow) Close() {
	aw.mu.Lock()
	defer aw.mu.Unlock()
	if aw.proc == nil {
		return
	}
	aw.proc.stdin.Close()
	select {
	case <-aw.proc.done:
	case <-time.After(5 * time.Second):
		_ = aw.proc.cmd.Process.Kill()
	}
	aw.proc = nil
}

// send reports false when the window is gone.
func (p *windowProc) send(word string) bool {
	select {
	case <-p.done:
		return false
	default:
	}
	_, err := io.WriteString(p.stdin, word+"\n")
	return err == nil
}

func startWindowProc(url string) (*windowProc, error) {
	if len(windowGz) == 0 {
		return nil, errors.New("this build has no native window")
	}
	if !webkitgtk.HasDisplay() {
		return nil, errors.New("no desktop session")
	}
	dir := filepath.Join(apppaths.CacheDir(), "window")
	exe, err := unpackWindow(dir)
	if err != nil {
		return nil, fmt.Errorf("unpacking the window program: %w", err)
	}

	cmd := exec.Command(exe, "-url", url, "-dir", dir)
	cmd.Env = windowEnv(os.Environ(), exists("/proc/driver/nvidia/version"))
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// A pipe of our own, not StdoutPipe: Wait closes that one as soon as the
	// process exits, which can lose the line saying why it did.
	stdout, childOut, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = childOut
	err = cmd.Start()
	childOut.Close()
	if err != nil {
		stdout.Close()
		return nil, err
	}

	p := &windowProc{cmd: cmd, stdin: stdin, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()

	first := make(chan string, 1)
	go func() {
		defer stdout.Close()
		r := bufio.NewReader(stdout)
		line, _ := r.ReadString('\n')
		first <- strings.TrimSpace(line)
		_, _ = io.Copy(io.Discard, r) // page console output under QM_APP_DEBUG
	}()
	select {
	case line := <-first:
		if line == "ready" {
			return p, nil
		}
		err = errors.New("the window program exited")
		if reason, ok := strings.CutPrefix(line, "fail "); ok {
			err = errors.New(reason)
		}
	case <-time.After(windowStart):
		err = errors.New("the window program did not start in time")
	}
	stdin.Close()
	_ = cmd.Process.Kill()
	return nil, err
}

// windowEnv works around WebKitGTK drawing a blank window on NVIDIA's own driver
// by turning off the buffer sharing that causes it. Set here, not in the child:
// a Go program without cgo cannot change the environment C code sees. A value
// the user set wins.
func windowEnv(env []string, nvidia bool) []string {
	const key = "WEBKIT_DISABLE_DMABUF_RENDERER"
	if !nvidia || os.Getenv(key) != "" {
		return env
	}
	return append(env, key+"=1")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// unpackWindow writes the embedded program into dir and returns its path. The
// name carries a hash of the content, so an update never runs the old one, and
// a file already there is known to be complete because it was renamed into place.
func unpackWindow(dir string) (string, error) {
	sum := sha256.Sum256(windowGz)
	exe := filepath.Join(dir, "quartermaster-window-"+hex.EncodeToString(sum[:6]))
	if exists(exe) {
		return exe, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "quartermaster-window-*"))

	zr, err := gzip.NewReader(bytes.NewReader(windowGz))
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".unpack-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, zr); err != nil {
		tmp.Close()
		return "", err
	}
	if err := errors.Join(tmp.Chmod(0o700), tmp.Close()); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), exe); err != nil {
		return "", err
	}
	for _, f := range old {
		_ = os.Remove(f)
	}
	return exe, nil
}
