// Package webkitgtk finds, and on request installs, the browser engine the Linux
// app window draws with.
//
// It is the distribution's package rather than a copy of ours: it is a whole
// browser engine, so it needs security updates, and those then arrive with the
// rest of the system's. The user approves the install in the desktop's own
// password dialog (pkexec).
//
// Nothing here is required for a working install. Without the library the
// dashboard opens in the browser.
package webkitgtk

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Library is what cmd/quartermaster-window loads. The two must name the same one.
const Library = "libwebkit2gtk-4.1.so.0"

// installTimeout covers the download and the time the password dialog waits for
// someone to notice it.
const installTimeout = 15 * time.Minute

// Plan is how to install the library on this machine.
type Plan struct {
	Package string   // the distribution's name for it
	argv    []string // run as root
}

// Installed reports whether the dynamic loader can find the library.
func Installed() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	// ldconfig lives in /sbin, which is not on every user's PATH.
	for _, bin := range []string{"ldconfig", "/sbin/ldconfig", "/usr/sbin/ldconfig"} {
		if out, err := exec.Command(bin, "-p").Output(); err == nil {
			return bytes.Contains(out, []byte(Library))
		}
	}
	for _, dir := range []string{"/usr/lib64", "/usr/lib", "/usr/lib/*-linux-gnu"} {
		if m, _ := filepath.Glob(filepath.Join(dir, Library)); len(m) > 0 {
			return true
		}
	}
	return false
}

// HasDisplay reports whether this process runs in a desktop session.
func HasDisplay() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
}

// FindPlan works out how to install the library here. ok is false when this
// distribution is not one it knows, or when there is no way to ask for the
// password.
func FindPlan() (p Plan, ok bool) {
	if runtime.GOOS != "linux" {
		return Plan{}, false
	}
	// An image-based system (Silverblue, Kinoite) has a read-only /usr, and
	// layering a package onto it takes a reboot.
	if _, err := os.Stat("/run/ostree-booted"); err == nil {
		return Plan{}, false
	}
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return Plan{}, false
	}
	defer f.Close()
	if p, ok = planFor(f); !ok {
		return Plan{}, false
	}
	if _, err := exec.LookPath(p.argv[0]); err != nil {
		return Plan{}, false
	}
	if os.Geteuid() != 0 {
		if _, err := exec.LookPath("pkexec"); err != nil {
			return Plan{}, false
		}
	}
	return p, true
}

// planFor picks the package manager from an os-release file: the distribution
// itself first, then the ones it says it is derived from.
func planFor(osRelease io.Reader) (Plan, bool) {
	var id string
	var like []string
	for sc := bufio.NewScanner(osRelease); sc.Scan(); {
		k, v, _ := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		v = strings.ToLower(strings.Trim(v, `"'`))
		switch k {
		case "ID":
			id = v
		case "ID_LIKE":
			like = strings.Fields(v)
		}
	}
	// Says it is Arch, but its system partition is read-only and replaced whole
	// by every update.
	if id == "steamos" {
		return Plan{}, false
	}
	for _, d := range append([]string{id}, like...) {
		switch d {
		case "fedora", "rhel", "centos":
			return plan("webkit2gtk4.1", "dnf", "install", "-y"), true
		case "debian", "ubuntu":
			// A shell, because a machine whose package lists are out of date
			// needs both steps and should ask for the password once. `;` and not
			// `&&`: update also fails when an unrelated repository is broken. The
			// whole line is a constant.
			const pkg = "libwebkit2gtk-4.1-0"
			return Plan{Package: pkg, argv: []string{"sh", "-c",
				"export DEBIAN_FRONTEND=noninteractive; apt-get update; " +
					"apt-get -o DPkg::Lock::Timeout=120 install -y " + pkg}}, true
		case "arch":
			// No -y: refreshing the package lists without upgrading everything is
			// how an Arch system gets broken.
			return plan("webkit2gtk-4.1", "pacman", "-S", "--needed", "--noconfirm"), true
		case "suse", "opensuse", "opensuse-tumbleweed", "opensuse-leap":
			return plan("libwebkit2gtk-4_1-0", "zypper", "--non-interactive", "install"), true
		}
	}
	return Plan{}, false
}

func plan(pkg string, argv ...string) Plan {
	return Plan{Package: pkg, argv: append(argv, pkg)}
}

// ErrDeclined means the user closed the password dialog or may not install
// packages on this machine.
var ErrDeclined = errors.New("the password prompt was cancelled or refused")

// Install runs the plan and blocks until it finishes. The error carries the
// package manager's last words, which is the only part a user can act on.
func (p Plan) Install(ctx context.Context) error {
	argv := p.argv
	asRoot := os.Geteuid() == 0
	if !asRoot {
		argv = append([]string{"pkexec"}, argv...)
	}
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	// The package manager's children can hold the output pipe open after a
	// timeout kill; do not wait for them forever.
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err == nil {
		if !Installed() {
			return fmt.Errorf("%s installed, but %s is still missing", p.Package, Library)
		}
		return nil
	}
	if ctx.Err() != nil {
		return errors.New("timed out")
	}
	var ee *exec.ExitError
	// pkexec's own exit codes: 126 dismissed, 127 not authorized.
	if !asRoot && errors.As(err, &ee) && (ee.ExitCode() == 126 || ee.ExitCode() == 127) {
		return ErrDeclined
	}
	if last := lastLine(out); last != "" {
		return fmt.Errorf("%w: %s", err, last)
	}
	return err
}

func lastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
