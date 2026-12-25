//go:build linux

package main

import (
	"log/slog"

	"github.com/godbus/dbus/v5"

	"github.com/quartermaster-labs/quartermaster/internal/appicon"
)

// refreshMenuIcon gives an updated install the icon of its new version. The update
// replaces the binary and nothing else, and the menu reads the icon from a file.
func refreshMenuIcon() {
	changed, err := appicon.Refresh()
	if err != nil {
		slog.Warn("could not update the menu icon", "error", err)
		return
	}
	if !changed {
		return
	}
	// KDE keeps icons in memory and would show the old one until the next login.
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer conn.Close()
	_ = conn.Emit("/KIconLoader", "org.kde.KIconLoader.iconChanged", int32(0))
}
