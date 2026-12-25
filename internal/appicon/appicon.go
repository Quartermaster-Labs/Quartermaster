// Package appicon holds the icon a Linux desktop shows for Quartermaster in its
// menu and taskbar, and keeps the copy on disk current.
//
// A Linux binary cannot carry an icon, so the desktop reads one from the user's
// icon theme. The setup program puts it there, but an update replaces only the
// binary: without Refresh, whoever updates keeps the icon of the version they
// first installed.
package appicon

import (
	"bytes"
	"context"
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Written by packaging/icons/gen.py.
//
//go:embed quartermaster.png
var png []byte

// Name is what a desktop entry's Icon= key says. A name rather than a path, so the
// theme can scale it.
const Name = "quartermaster"

// DataHome is the XDG data directory, wherever the user moved it.
func DataHome() string {
	if d := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".local", "share")
}

func themeDir() string { return filepath.Join(DataHome(), "icons", "hicolor") }

// Path is where the icon goes. hicolor is the theme every other one falls back to,
// so it is found whatever theme the user has.
func Path() string {
	return filepath.Join(themeDir(), "512x512", "apps", Name+".png")
}

// Install writes the icon, creating its folder when needed.
func Install() error {
	path := Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Renamed into place, so a desktop never reads half a picture.
	tmp := path + ".part"
	if err := os.WriteFile(tmp, png, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// Refresh replaces an icon left by an older version and reports whether it did. No
// icon there means setup was told to add no menu entry, or never ran: nothing is
// created then.
func Refresh() (bool, error) {
	have, err := os.ReadFile(Path())
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if bytes.Equal(have, png) {
		return false, nil
	}
	if err := Install(); err != nil {
		return false, err
	}
	UpdateCache()
	return true, nil
}

// UpdateCache rebuilds GTK's index of the theme, which would otherwise keep
// answering with the old icon. Best effort: a desktop without the tool has no index.
func UpdateCache() {
	bin, err := exec.LookPath("gtk-update-icon-cache")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, bin, "-q", "-t", "-f", themeDir()).Run()
}
