//go:build windows

package server

import (
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const osFilesSupported = true

// openWithDefaultApp hands a file to its registered app, the same as a
// double-click in Explorer. An extension with no association (.md on a stock
// install) fails with SE_ERR_NOASSOC; the client then falls back to the
// rendered browser view.
func openWithDefaultApp(path string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

var (
	fileUser32                   = windows.NewLazySystemDLL("user32.dll")
	fileKernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procCreateWindowExW          = fileUser32.NewProc("CreateWindowExW")
	procDestroyWindow            = fileUser32.NewProc("DestroyWindow")
	procOpenClipboard            = fileUser32.NewProc("OpenClipboard")
	procCloseClipboard           = fileUser32.NewProc("CloseClipboard")
	procEmptyClipboard           = fileUser32.NewProc("EmptyClipboard")
	procSetClipboardData         = fileUser32.NewProc("SetClipboardData")
	procRegisterClipFmt          = fileUser32.NewProc("RegisterClipboardFormatW")
	procGlobalAlloc              = fileKernel32.NewProc("GlobalAlloc")
	procGlobalLock               = fileKernel32.NewProc("GlobalLock")
	procGlobalUnlock             = fileKernel32.NewProc("GlobalUnlock")
	procGlobalFree               = fileKernel32.NewProc("GlobalFree")
	procRtlMoveMemory            = fileKernel32.NewProc("RtlMoveMemory")
	errClipboardBusy             = errors.New("the clipboard is in use by another program")
	hwndMessage                  = ^uintptr(2) // HWND_MESSAGE = (HWND)-3
	cfHDROP              uintptr = 15
)

const (
	gmemMoveable   = 0x0002
	dropEffectCopy = 1
)

// copyFileToClipboard puts one file on the clipboard the way Explorer's Copy
// does: CF_HDROP (a DROPFILES header plus a double-NUL-terminated UTF-16 path
// list) and "Preferred DropEffect" = copy, so pasting into a folder copies
// rather than moves.
//
// The clipboard needs an OWNER window: OpenClipboard(NULL) followed by
// EmptyClipboard leaves no owner, and SetClipboardData then fails. A
// message-only STATIC window serves, created and destroyed on one locked OS
// thread (window affinity). Data set without delayed rendering survives the
// owner's destruction.
func copyFileToClipboard(path string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cls, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if hwnd == 0 {
		return fmt.Errorf("clipboard window: %w", err)
	}
	defer procDestroyWindow.Call(hwnd)

	// Another program may hold the clipboard for a moment (clipboard managers
	// do, on every change); retry briefly instead of failing the click.
	opened := false
	for i := 0; i < 10; i++ {
		if r, _, _ := procOpenClipboard.Call(hwnd); r != 0 {
			opened = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !opened {
		return errClipboardBusy
	}
	defer procCloseClipboard.Call()
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("empty clipboard: %w", err)
	}

	wpath, err := windows.UTF16FromString(path) // NUL-terminated
	if err != nil {
		return err
	}
	wpath = append(wpath, 0) // the list's terminating NUL
	const header = 20        // sizeof(DROPFILES): pFiles, pt.x, pt.y, fNC, fWide
	buf := make([]byte, header+2*len(wpath))
	putU32(buf[0:], header) // pFiles: offset of the path list
	putU32(buf[16:], 1)     // fWide: UTF-16 paths
	for i, c := range wpath {
		buf[header+2*i] = byte(c)
		buf[header+2*i+1] = byte(c >> 8)
	}
	if err := setClipData(cfHDROP, buf); err != nil {
		return fmt.Errorf("set file list: %w", err)
	}

	name, _ := windows.UTF16PtrFromString("Preferred DropEffect")
	if f, _, _ := procRegisterClipFmt.Call(uintptr(unsafe.Pointer(name))); f != 0 {
		eff := make([]byte, 4)
		putU32(eff, dropEffectCopy)
		_ = setClipData(f, eff) // advisory; the file list alone pastes fine
	}
	return nil
}

// setClipData copies b into a movable global block and hands it to the
// clipboard, which owns it from then on. On failure the block is ours to free.
func setClipData(format uintptr, b []byte) error {
	h, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(b)))
	if h == 0 {
		return err
	}
	p, _, err := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return err
	}
	// RtlMoveMemory rather than unsafe.Slice over p: turning a uintptr back
	// into an unsafe.Pointer is the pattern vet (rightly) refuses.
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	procGlobalUnlock.Call(h)
	if r, _, err := procSetClipboardData.Call(format, h); r == 0 {
		procGlobalFree.Call(h)
		return err
	}
	return nil
}

func putU32(b []byte, v uint32) {
	b[0], b[1], b[2], b[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
}
