package setup

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func runWizard(t *testing.T, opts Options, c Choices) Status {
	t.Helper()
	c.Dir = t.TempDir()
	w := New(opts)
	if err := w.Start(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 600; i++ {
		if st := w.Status(); st.Phase == PhaseDone || st.Phase == PhaseError {
			return st
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the install did not finish")
	return Status{}
}

// Refusing the password must leave a working install that says what happened.
func TestWizard_WindowInstallFailureIsAWarning(t *testing.T) {
	st := runWizard(t, Options{
		WindowPackage: "webkit-pkg",
		InstallWindow: func(context.Context) error { return errors.New("refused") },
	}, Choices{NativeWindow: true})
	if st.Phase != PhaseDone {
		t.Fatalf("phase = %s (%s), want done", st.Phase, st.Error)
	}
	if all := strings.Join(st.Warnings, "\n"); !strings.Contains(all, "webkit-pkg") || !strings.Contains(all, "refused") {
		t.Errorf("warnings = %q, want the package and the reason", all)
	}
}

func TestWizard_WindowInstallOnlyWhenChosen(t *testing.T) {
	called := false
	opts := Options{InstallWindow: func(context.Context) error { called = true; return nil }}
	runWizard(t, opts, Choices{})
	if called {
		t.Error("installed without being asked")
	}
	runWizard(t, opts, Choices{NativeWindow: true})
	if !called {
		t.Error("not installed when asked")
	}
}
