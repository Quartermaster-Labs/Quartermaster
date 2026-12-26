package process

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
)

func waitStopped(t *testing.T, p *ProcessCommand) {
	t.Helper()
	for end := time.Now().Add(testStopTimeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if p.State() == StateStopped {
			return
		}
	}
	t.Fatalf("still %s, want stopped", p.State())
}

func TestProcessCommand_LastFailure_Load(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const msg = "cudaMalloc failed: out of memory"
	p := newProcessCommand(t, config.ModelConfig{
		Cmd:           `"` + filepath.ToSlash(exe) + `"`,
		Env:           []string{exitWithEnv + "=" + msg},
		Proxy:         fmt.Sprintf("http://127.0.0.1:%d", getFreePort(t)),
		CheckEndpoint: "/health",
	})
	if _, ok := p.LastFailure(); ok {
		t.Fatal("a failure before the first start")
	}
	if p.Run(testStartTimeout) == nil {
		t.Fatal("Run succeeded, want an error")
	}
	f, ok := p.LastFailure()
	if !ok || f.Reason != msg || f.Crashed || f.At.IsZero() {
		t.Fatalf("LastFailure = %+v, %v; want the backend's own line", f, ok)
	}
}

// A backend that is not there at all: the reason is the missing file, not the
// whole command line the log gets.
func TestProcessCommand_LastFailure_NoExecutable(t *testing.T) {
	p := newProcessCommand(t, config.ModelConfig{
		Cmd:           "no-such-backend-xyz --secret-flag value",
		Proxy:         fmt.Sprintf("http://127.0.0.1:%d", getFreePort(t)),
		CheckEndpoint: "/health",
	})
	if p.Run(testStartTimeout) == nil {
		t.Fatal("Run succeeded, want an error")
	}
	f, ok := p.LastFailure()
	if !ok || !strings.Contains(f.Reason, "no-such-backend-xyz") || strings.Contains(f.Reason, "secret-flag") {
		t.Fatalf("LastFailure = %+v, %v", f, ok)
	}
}

func TestProcessCommand_LastFailure_CrashThenRestart(t *testing.T) {
	skipIfNoSimpleResponder(t)
	cmd, port := simpleResponderCmd(t)
	p := newProcessCommand(t, config.ModelConfig{
		Cmd: cmd, Proxy: fmt.Sprintf("http://127.0.0.1:%d", port), CheckEndpoint: "/health",
	})
	t.Cleanup(func() { p.Stop(testStopTimeout) })
	runAsync(t, p)

	proc, err := os.FindProcess(p.PID())
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatal(err)
	}
	waitStopped(t, p)
	if f, ok := p.LastFailure(); !ok || !f.Crashed {
		t.Fatalf("LastFailure = %+v, %v; want a crash", f, ok)
	}

	runAsync(t, p)
	if f, ok := p.LastFailure(); ok {
		t.Fatalf("LastFailure = %+v after it loaded again, want none", f)
	}
	// Asked for, so not a failure.
	if err := p.Stop(testStopTimeout); err != nil {
		t.Fatal(err)
	}
	if f, ok := p.LastFailure(); ok {
		t.Fatalf("LastFailure = %+v after an ordinary stop, want none", f)
	}
}

func TestProcessCommand_LastFailure_NotOnCancel(t *testing.T) {
	skipIfNoSimpleResponder(t)
	cmd, port := simpleResponderCmd(t)
	p := newProcessCommand(t, config.ModelConfig{
		Cmd: cmd, Proxy: fmt.Sprintf("http://127.0.0.1:%d", port), CheckEndpoint: "/never-ready",
	})
	done := make(chan error, 1)
	go func() { done <- p.Run(testStartTimeout) }()
	for end := time.Now().Add(testStopTimeout); p.State() != StateStarting && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if err := p.Stop(testStopTimeout); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrStartAborted) {
		t.Fatalf("Run = %v, want ErrStartAborted", err)
	}
	if f, ok := p.LastFailure(); ok {
		t.Fatalf("LastFailure = %+v after a cancelled load, want none", f)
	}
}

func TestExitTail_LastReasonIsTheNewestError(t *testing.T) {
	var tail exitTail
	tail.Write([]byte("srv: error: request 12 was cancelled\nslot 0 released\nggml_vulkan: device lost, fatal\nbye\n"))
	if got, want := tail.lastReason(), "ggml_vulkan: device lost, fatal"; got != want {
		t.Fatalf("lastReason = %q, want %q", got, want)
	}
	var quiet exitTail
	quiet.Write([]byte("slot 0 released\n"))
	if got := quiet.lastReason(); got != "" {
		t.Fatalf("no error printed: lastReason = %q, want none", got)
	}
	if got := (*exitTail)(nil).lastReason(); got != "" {
		t.Fatalf("nil tail: %q", got)
	}
}
