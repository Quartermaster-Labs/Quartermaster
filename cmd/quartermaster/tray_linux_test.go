//go:build linux

package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakePanel stands in for the desktop's half of the tray.
type fakePanel struct{ items chan string }

func (p fakePanel) RegisterStatusNotifierItem(name string) *dbus.Error {
	p.items <- name
	return nil
}

func (p fakePanel) Get(_, _ string) (dbus.Variant, *dbus.Error) { return dbus.MakeVariant(true), nil }

func sessionBus(t *testing.T) *dbus.Conn {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Skipf("dbus-daemon does not start here: %v", err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func receive[T any](t *testing.T, ch <-chan T) (v T) {
	t.Helper()
	select {
	case v = <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
	}
	return v
}

func TestTray_OnTheBus(t *testing.T) {
	desktop := sessionBus(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	clicks := make(chan int32, 4)
	tr, err := startTray(func(item int32) { clicks <- item })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tr.conn.Close(); theTray.Store(nil) })
	theTray.Store(tr)
	if trayVisible() {
		t.Error("visible without a panel")
	}

	// A panel that starts later, as at login.
	panel := fakePanel{items: make(chan string, 4)}
	_ = desktop.Export(panel, "/StatusNotifierWatcher", watcher)
	_ = desktop.Export(panel, "/StatusNotifierWatcher", "org.freedesktop.DBus.Properties")
	if _, err := desktop.RequestName(watcher, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	name := receive(t, panel.items)
	for i := 0; !trayVisible(); i++ {
		if i == 100 {
			t.Fatal("not visible with a panel")
		}
		time.Sleep(20 * time.Millisecond)
	}

	item, menu := desktop.Object(name, itemPath), desktop.Object(name, menuPath)
	var icons []pixmap
	if err := item.StoreProperty(itemIface+".IconPixmap", &icons); err != nil || len(icons) == 0 {
		t.Fatalf("icons = %d, %v", len(icons), err)
	}
	for _, p := range icons {
		if len(p.Pixels) != int(4*p.Width*p.Height) {
			t.Errorf("%dx%d icon has %d bytes", p.Width, p.Height, len(p.Pixels))
		}
	}

	var iconName, iconDir string
	if err := errors.Join(item.StoreProperty(itemIface+".IconName", &iconName), item.StoreProperty(itemIface+".IconThemePath", &iconDir)); err != nil {
		t.Fatal(err)
	}
	if svg, err := os.ReadFile(filepath.Join(iconDir, iconName+".svg")); err != nil || !bytes.Contains(svg, []byte("ColorScheme-Text")) {
		t.Errorf("icon %q in %q: %v", iconName, iconDir, err)
	}

	var revision uint32
	var root menuNode
	if err := menu.Call(menuIface+".GetLayout", 0, int32(0), int32(-1), []string{}).Store(&revision, &root); err != nil {
		t.Fatal(err)
	}
	if len(root.Children) != menuExit {
		t.Errorf("menu has %d entries, want %d", len(root.Children), menuExit)
	}

	if err := item.Call(itemIface+".ProvideXdgActivationToken", 0, "token").Err; err != nil {
		t.Fatal(err)
	}
	if err := item.Call(itemIface+".Activate", 0, int32(0), int32(0)).Err; err != nil {
		t.Fatal(err)
	}
	if got := receive(t, clicks); got != menuOpen {
		t.Errorf("left click = %d, want Open", got)
	}
	if first, second := takeActivationToken(), takeActivationToken(); first != "token" || second != "" {
		t.Errorf("tokens = %q, %q, want it once", first, second)
	}
	if err := menu.Call(menuIface+".Event", 0, int32(menuExit), "clicked", dbus.MakeVariant(""), uint32(0)).Err; err != nil {
		t.Fatal(err)
	}
	if got := receive(t, clicks); got != menuExit {
		t.Errorf("menu click = %d, want Exit", got)
	}

	if _, err := desktop.ReleaseName(watcher); err != nil {
		t.Fatal(err)
	}
	for i := 0; trayVisible(); i++ {
		if i == 100 {
			t.Fatal("still visible after the panel left")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
