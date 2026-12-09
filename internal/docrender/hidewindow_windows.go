//go:build windows

package docrender

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps a child from flashing a console: the packaged exe is a
// -H=windowsgui build with no console of its own.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
