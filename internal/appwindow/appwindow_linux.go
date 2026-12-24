package appwindow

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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/webkitgtk"
)

// Program is cmd/quartermaster-window, gzipped. The committed file is empty;
// packaging/windowpayload fills it in before a Linux build. Exported so that
// tests can put a script in its place.
//
// Embedded, not shipped beside the server, because the in-app updater replaces
// exactly one file: a second program would stay at the version it was installed
// with.
//
//go:embed linux.gz
var Program []byte

const (
	// startTimeout bounds how long a window may take to report that it exists.
	startTimeout = 20 * time.Second
	// closeTimeout is for a window that hangs instead of closing.
	closeTimeout = 5 * time.Second
)

// Proc is one running window. It ends when the user closes the window.
type Proc struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan string
	done  chan struct{} // closed once the process has been reaped
	err   error         // how it ended; read after done
}

// Start unpacks the program into dir, runs it with args and returns once its
// window exists. The error says why there is none.
func Start(dir string, args ...string) (*Proc, error) {
	if len(Program) == 0 {
		return nil, errors.New("this build has no native window")
	}
	if !webkitgtk.HasDisplay() {
		return nil, errors.New("no desktop session")
	}
	exe, err := unpack(dir)
	if err != nil {
		return nil, fmt.Errorf("unpacking the window program: %w", err)
	}

	cmd := exec.Command(exe, args...)
	cmd.Env = environ(os.Environ(), exists("/proc/driver/nvidia/version"))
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

	p := &Proc{cmd: cmd, stdin: stdin, lines: make(chan string, 4), done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	go p.read(stdout)

	select {
	case line := <-p.lines:
		if line == "ready" {
			return p, nil
		}
		err = errors.New("the window program exited")
		if reason, ok := strings.CutPrefix(line, "fail "); ok {
			err = errors.New(reason)
		}
	case <-time.After(startTimeout):
		err = errors.New("the window program did not start in time")
	}
	stdin.Close()
	_ = cmd.Process.Kill()
	return nil, err
}

func (p *Proc) read(stdout io.ReadCloser) {
	defer stdout.Close()
	defer close(p.lines)
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		select {
		case p.lines <- strings.TrimSpace(sc.Text()):
		default: // nobody is listening: page console output under QM_APP_DEBUG
		}
	}
	_, _ = io.Copy(io.Discard, stdout) // a line too long to scan must not block it
}

// Lines is what the window says after it is up. Closed when the window is.
func (p *Proc) Lines() <-chan string { return p.lines }

// Done is closed when the window is gone.
func (p *Proc) Done() <-chan struct{} { return p.done }

// Err waits for the window to go and reports whether it crashed.
func (p *Proc) Err() error {
	<-p.done
	return p.err
}

// Send passes one line to the window. False means the window is gone.
func (p *Proc) Send(line string) bool {
	select {
	case <-p.done:
		return false
	default:
	}
	_, err := io.WriteString(p.stdin, strings.ReplaceAll(line, "\n", " ")+"\n")
	return err == nil
}

// Close ends the window. It exits by itself when its input closes; the kill is
// for one that hangs.
func (p *Proc) Close() {
	p.stdin.Close()
	select {
	case <-p.done:
	case <-time.After(closeTimeout):
		_ = p.cmd.Process.Kill()
	}
}

// environ works around WebKitGTK drawing a blank window on NVIDIA's own driver
// by turning off the buffer sharing that causes it. Set here, not in the child:
// a Go program without cgo cannot change the environment C code sees. A value
// the user set wins.
func environ(env []string, nvidia bool) []string {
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

// unpack writes the embedded program into dir and returns its path. The name
// carries a hash of the content, so an update never runs the old one, and a file
// already there is known to be complete because it was renamed into place.
func unpack(dir string) (string, error) {
	sum := sha256.Sum256(Program)
	exe := filepath.Join(dir, "quartermaster-window-"+hex.EncodeToString(sum[:6]))
	if exists(exe) {
		return exe, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "quartermaster-window-*"))

	zr, err := gzip.NewReader(bytes.NewReader(Program))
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
