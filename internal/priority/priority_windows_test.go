//go:build windows

package priority

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The tests re-execute the test binary as helper processes, so the priority of
// the test process itself (which may well be low) is neither relied on nor
// touched.
const helperEnv = "QM_PRIORITY_HELPER"

const (
	createNoWindow    = 0x08000000
	detachedProcess   = 0x00000008
	createNewGroup    = 0x00000200
	breakawayFromJob  = 0x01000000
	helperLowered     = "lowered"
	helperAboveNormal = "above"
	helperReport      = "report"
)

type values struct {
	Class, IO, Page uint32
}

type report struct {
	Before, After values
	Note, Err     string
	// Inherited is what a child started before Raise saw.
	Inherited values
	// Children holds what a child of the helper saw, per way of launching it.
	Children map[string]values
}

// The launch flags the server uses for its children: none, the engines'
// (internal/process) and the self-update relaunch's (internal/update).
var launches = map[string]*syscall.SysProcAttr{
	"plain":    nil,
	"engine":   {HideWindow: true, CreationFlags: createNoWindow},
	"relaunch": {HideWindow: true, CreationFlags: detachedProcess | createNewGroup | breakawayFromJob},
	"fallback": {HideWindow: true, CreationFlags: detachedProcess | createNewGroup},
}

func current(t *testing.T) values {
	t.Helper()
	class, err := windows.GetPriorityClass(windows.CurrentProcess())
	if err != nil {
		t.Fatal(err)
	}
	io, err := queryValue(windows.ProcessIoPriority)
	if err != nil {
		t.Fatal(err)
	}
	page, err := queryValue(windows.ProcessPagePriority)
	if err != nil {
		t.Fatal(err)
	}
	return values{class, io, page}
}

func setValue(t *testing.T, class int32, v uint32) {
	t.Helper()
	if err := windows.NtSetInformationProcess(windows.CurrentProcess(), class,
		unsafe.Pointer(&v), uint32(unsafe.Sizeof(v))); err != nil {
		t.Fatalf("set process information %d to %d: %v", class, v, err)
	}
}

// runHelper starts the test binary in the given helper mode and decodes what it
// wrote. The output goes through a file because a detached child of a detached
// process has no console to inherit handles from.
func runHelper(t *testing.T, mode string, attr *syscall.SysProcAttr, into any) {
	t.Helper()
	out := t.TempDir() + `\report.json`
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), helperEnv+"="+mode, helperEnv+"_OUT="+out)
	cmd.SysProcAttr = attr
	if b, err := cmd.CombinedOutput(); err != nil {
		// The relaunch flags ask to leave the job, which an outer job (a CI
		// runner's) may refuse. internal/update falls back in that case.
		if attr != nil && attr.CreationFlags&breakawayFromJob != 0 && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Skip("this job does not allow breakaway")
		}
		t.Fatalf("helper %s: %v\n%s", mode, err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, into); err != nil {
		t.Fatal(err)
	}
}

func TestHelperProcess(t *testing.T) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		return
	}
	var result any
	switch mode {
	case helperReport:
		result = current(t)
	default:
		if mode == helperLowered {
			setValue(t, windows.ProcessIoPriority, 1)
			setValue(t, windows.ProcessPagePriority, 2)
		} else {
			setValue(t, windows.ProcessIoPriority, normalIOPriority)
			setValue(t, windows.ProcessPagePriority, normalPagePriority)
		}
		r := report{Before: current(t), Children: map[string]values{}}
		runHelper(t, helperReport, nil, &r.Inherited)
		note, err := Raise()
		r.Note = note
		if err != nil {
			r.Err = err.Error()
		}
		r.After = current(t)
		for name, attr := range launches {
			t.Run(name, func(t *testing.T) {
				var v values
				runHelper(t, helperReport, attr, &v)
				r.Children[name] = v
			})
		}
		result = r
	}
	b, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv(helperEnv+"_OUT"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkChildren(t *testing.T, r report) {
	t.Helper()
	want := values{windows.NORMAL_PRIORITY_CLASS, normalIOPriority, normalPagePriority}
	for name := range launches {
		got, ok := r.Children[name]
		if !ok {
			if name != "relaunch" {
				t.Errorf("no report from the %s child", name)
			}
			continue
		}
		if got != want {
			t.Errorf("%s child: got %+v, want %+v", name, got, want)
		}
	}
}

func TestRaise_BelowNormal(t *testing.T) {
	for name, class := range map[string]uint32{
		"below normal": windows.BELOW_NORMAL_PRIORITY_CLASS,
		"idle":         windows.IDLE_PRIORITY_CLASS,
	} {
		t.Run(name, func(t *testing.T) {
			var r report
			runHelper(t, helperLowered, &syscall.SysProcAttr{CreationFlags: class}, &r)
			if want := (values{class, 1, 2}); r.Before != want {
				t.Fatalf("helper did not start lowered: got %+v, want %+v", r.Before, want)
			}
			// The control: without Raise a child takes the low values, so the
			// normal ones checked below come from the fix.
			if r.Inherited != r.Before {
				t.Errorf("child started before Raise: got %+v, want %+v", r.Inherited, r.Before)
			}
			if r.Err != "" {
				t.Errorf("Raise: %s", r.Err)
			}
			want := values{windows.NORMAL_PRIORITY_CLASS, normalIOPriority, normalPagePriority}
			if r.After != want {
				t.Errorf("after Raise: got %+v, want %+v", r.After, want)
			}
			if r.Note == "" {
				t.Error("Raise changed the priority without saying so")
			}
			t.Log(r.Note)
			t.Logf("children: %+v", r.Children)
			checkChildren(t, r)
		})
	}
}

func TestRaise_AboveNormalLeftAlone(t *testing.T) {
	var r report
	runHelper(t, helperAboveNormal, &syscall.SysProcAttr{CreationFlags: windows.ABOVE_NORMAL_PRIORITY_CLASS}, &r)
	if r.Err != "" || r.Note != "" {
		t.Errorf("Raise: note %q, error %q, want both empty", r.Note, r.Err)
	}
	if r.After != r.Before || r.After.Class != windows.ABOVE_NORMAL_PRIORITY_CLASS {
		t.Errorf("Raise changed an above-normal process: before %+v, after %+v", r.Before, r.After)
	}
	checkChildren(t, r)
}
