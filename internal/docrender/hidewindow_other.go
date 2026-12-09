//go:build !windows

package docrender

import "os/exec"

func hideWindow(*exec.Cmd) {}
