//go:build windows

package priority

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The values a normally started process has.
const (
	normalIOPriority   uint32 = 2 // IoPriorityNormal
	normalPagePriority uint32 = 5 // MEMORY_PRIORITY_NORMAL
)

// Raise sets the priority class, I/O priority and page priority of this process
// to normal, each only if it is below normal: nothing is ever lowered. None of
// this needs admin rights.
//
// The string describes what was raised and is empty when nothing had to change.
// The error reports what could not be read or raised; it is never a reason to
// stop, and the string still lists what did change.
func Raise() (string, error) {
	var changed []string
	var errs []error

	if note, err := raiseClass(); err != nil {
		errs = append(errs, fmt.Errorf("priority class: %w", err))
	} else if note != "" {
		changed = append(changed, note)
	}

	for _, v := range []struct {
		name   string
		class  int32
		normal uint32
	}{
		{"I/O priority", windows.ProcessIoPriority, normalIOPriority},
		{"page priority", windows.ProcessPagePriority, normalPagePriority},
	} {
		if note, err := raiseValue(v.class, v.normal); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.name, err))
		} else if note != "" {
			changed = append(changed, v.name+" "+note)
		}
	}

	var msg string
	if len(changed) > 0 {
		msg = "started below normal priority, which throttles disk reads; raised " + strings.Join(changed, ", ")
	}
	return msg, errors.Join(errs...)
}

func raiseClass() (string, error) {
	self := windows.CurrentProcess()
	before, err := windows.GetPriorityClass(self)
	if err != nil {
		return "", err
	}
	// The class values are not ordered (IDLE is 0x40, NORMAL 0x20), so the
	// classes below normal have to be named.
	var was string
	switch before {
	case windows.IDLE_PRIORITY_CLASS:
		was = "idle"
	case windows.BELOW_NORMAL_PRIORITY_CLASS:
		was = "below normal"
	default:
		return "", nil
	}
	if err := windows.SetPriorityClass(self, windows.NORMAL_PRIORITY_CLASS); err != nil {
		return "", err
	}
	// A job object can hold the class down while the call still succeeds.
	after, err := windows.GetPriorityClass(self)
	if err != nil {
		return "", err
	}
	if after != windows.NORMAL_PRIORITY_CLASS {
		return "", fmt.Errorf("still 0x%x after asking for normal", after)
	}
	return "priority class " + was + " -> normal", nil
}

// raiseValue raises one of the ULONG process information values to normal.
func raiseValue(class int32, normal uint32) (string, error) {
	before, err := queryValue(class)
	if err != nil {
		return "", err
	}
	if before >= normal {
		return "", nil
	}
	want := normal
	if err := windows.NtSetInformationProcess(windows.CurrentProcess(), class,
		unsafe.Pointer(&want), uint32(unsafe.Sizeof(want))); err != nil {
		return "", err
	}
	after, err := queryValue(class)
	if err != nil {
		return "", err
	}
	if after < normal {
		return "", fmt.Errorf("still %d after asking for %d", after, normal)
	}
	return fmt.Sprintf("%d -> %d", before, after), nil
}

func queryValue(class int32) (uint32, error) {
	var v, n uint32
	err := windows.NtQueryInformationProcess(windows.CurrentProcess(), class,
		unsafe.Pointer(&v), uint32(unsafe.Sizeof(v)), &n)
	return v, err
}
