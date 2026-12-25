//go:build linux

package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/godbus/dbus/v5"

	"github.com/quartermaster-labs/quartermaster/internal/apppaths"
	"github.com/quartermaster-labs/quartermaster/internal/webkitgtk"
)

// One colour, which the desktop replaces with its panel's text colour, so the icon
// looks like its neighbours on a dark panel and on a light one. A desktop only does
// that to an icon it reads from a file: pixels sent over the bus are shown as they are.
//
//go:embed tray-symbolic.svg
var trayIcon []byte

// For a panel that takes only pixels.
//
//go:embed tray.ico
var trayPixels []byte

// Not "quartermaster-...": KDE drops the parts after a dash one by one until it
// knows the name, and would find the app icon.
const trayIconName = "qmtray-symbolic"

// The tray icon is a service on the session bus: a StatusNotifierItem, whose menu
// is a com.canonical.dbusmenu. The desktop draws both and calls back on a click,
// so none of this needs GTK in the server.
//
// Written out rather than taken from a systray library because those drop
// ProvideXdgActivationToken. Without that token a Wayland desktop does not let a
// window come to the front, and a click on the icon only makes the taskbar flash.
const (
	itemPath  = dbus.ObjectPath("/StatusNotifierItem")
	menuPath  = dbus.ObjectPath("/MenuBar")
	itemIface = "org.kde.StatusNotifierItem"
	menuIface = "com.canonical.dbusmenu"
	watcher   = "org.kde.StatusNotifierWatcher"
)

const (
	menuOpen = iota + 1
	menuBrowser
	menuSeparator
	menuExit
)

type tray struct {
	conn       *dbus.Conn
	name       string
	registered atomic.Bool
	click      func(item int32)
}

// theTray is the running tray, for the window to ask whether it may hide.
var theTray atomic.Pointer[tray]

// activationToken is the desktop's permission to raise a window, handed over just
// before the click it belongs to. Good for one use.
var activationToken atomic.Pointer[string]

func takeActivationToken() string {
	if t := activationToken.Swap(nil); t != nil {
		return *t
	}
	return ""
}

// runTray shows the icon and blocks until the server shuts down. A desktop
// without a tray is not an error: closing the window then ends it.
func runTray(openURL string, onOpenApp func(), onExit func(), exitChan <-chan struct{}) {
	if webkitgtk.HasDisplay() {
		t, err := startTray(func(item int32) {
			switch item {
			case menuOpen:
				onOpenApp()
			case menuBrowser:
				openInBrowser(openURL)
			case menuExit:
				onExit()
			}
		})
		if err != nil {
			slog.Warn("no tray icon", "error", err)
		} else {
			theTray.Store(t)
			defer t.conn.Close()
		}
	}
	<-exitChan
}

func startTray(click func(item int32)) (*tray, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	t := &tray{conn: conn, name: fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid()), click: click}
	if err := t.export(); err != nil {
		conn.Close()
		return nil, err
	}

	// The desktop's side can come later than ours (a login start) and can restart.
	changes := make(chan *dbus.Signal, 8)
	conn.Signal(changes)
	err = conn.AddMatchSignal(
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, watcher))
	if err != nil {
		conn.Close()
		return nil, err
	}
	t.register()
	go func() {
		for s := range changes {
			if s.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(s.Body) != 3 {
				continue
			}
			t.registered.Store(false)
			if owner, _ := s.Body[2].(string); owner != "" {
				t.register()
			}
		}
	}()
	return t, nil
}

func (t *tray) register() {
	err := t.conn.Object(watcher, "/StatusNotifierWatcher").Call(watcher+".RegisterStatusNotifierItem", 0, t.name).Err
	t.registered.Store(err == nil)
}

// trayVisible reports whether there is an icon on screen to bring a hidden window
// back with. Asked at the moment it matters: a panel can be removed at any time.
func trayVisible() bool {
	t := theTray.Load()
	if t == nil || !t.registered.Load() {
		return false
	}
	v, err := t.conn.Object(watcher, "/StatusNotifierWatcher").GetProperty(watcher + ".IsStatusNotifierHostRegistered")
	if err != nil {
		return false
	}
	shown, _ := v.Value().(bool)
	return shown
}

func (t *tray) export() error {
	icons, err := pixmaps(trayPixels)
	if err != nil {
		return err
	}
	iconName, iconDir := trayIconName, filepath.Join(apppaths.CacheDir(), "tray")
	if err := writeTrayIcon(iconDir); err != nil {
		slog.Warn("tray icon stays in colour", "error", err)
		iconName, iconDir = "", "" // a name without a file can show as an empty space
	}
	item, menu := trayItem{t}, trayMenu{t}
	err = errors.Join(
		t.exportInterface(itemPath, itemIface, map[string]any{
			"Activate":                  item.Activate,
			"SecondaryActivate":         item.Activate,
			"ContextMenu":               item.ContextMenu,
			"Scroll":                    item.Scroll,
			"ProvideXdgActivationToken": item.ProvideXdgActivationToken,
		}, map[string]dbus.Variant{
			"Category":      dbus.MakeVariant("ApplicationStatus"),
			"Id":            dbus.MakeVariant("quartermaster"),
			"Title":         dbus.MakeVariant("Quartermaster"),
			"Status":        dbus.MakeVariant("Active"),
			"WindowId":      dbus.MakeVariant(int32(0)),
			"IconName":      dbus.MakeVariant(iconName),
			"IconThemePath": dbus.MakeVariant(iconDir),
			"IconPixmap":    dbus.MakeVariant(icons),
			"ToolTip":       dbus.MakeVariant(tooltip{Title: "Quartermaster"}),
			"ItemIsMenu":    dbus.MakeVariant(false), // a left click opens the window
			"Menu":          dbus.MakeVariant(menuPath),
		}),
		t.exportInterface(menuPath, menuIface, map[string]any{
			"GetLayout":          menu.GetLayout,
			"GetGroupProperties": menu.GetGroupProperties,
			"GetProperty":        menu.GetProperty,
			"Event":              menu.Event,
			"EventGroup":         menu.EventGroup,
			"AboutToShow":        menu.AboutToShow,
			"AboutToShowGroup":   menu.AboutToShowGroup,
		}, map[string]dbus.Variant{
			"Version":       dbus.MakeVariant(uint32(3)),
			"TextDirection": dbus.MakeVariant("ltr"),
			"Status":        dbus.MakeVariant("normal"),
			"IconThemePath": dbus.MakeVariant([]string{}),
		}))
	if err != nil {
		return err
	}
	_, err = t.conn.RequestName(t.name, dbus.NameFlagDoNotQueue)
	return err
}

func writeTrayIcon(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, trayIconName+".svg"), trayIcon, 0o644)
}

// exportInterface publishes functions and fixed properties.
//
// Through method tables, not conn.Export or the library's prop package: those find
// methods by reflection, which makes the linker keep every exported method in the
// program, 1.7 MB of them.
func (t *tray) exportInterface(path dbus.ObjectPath, iface string, methods map[string]any, props map[string]dbus.Variant) error {
	noSuch := func() *dbus.Error { return dbus.MakeFailedError(errors.New("no such property")) }
	return errors.Join(
		t.conn.ExportMethodTable(methods, path, iface),
		t.conn.ExportMethodTable(map[string]any{
			"Get": func(from, name string) (dbus.Variant, *dbus.Error) {
				v, ok := props[name]
				if !ok || from != iface {
					return dbus.MakeVariant(""), noSuch()
				}
				return v, nil
			},
			"GetAll": func(from string) (map[string]dbus.Variant, *dbus.Error) {
				if from != iface {
					return nil, noSuch()
				}
				return props, nil
			},
		}, path, "org.freedesktop.DBus.Properties"))
}

// pixmap is one size of the icon, in ARGB with the highest byte first.
type pixmap struct {
	Width, Height int32
	Pixels        []byte
}

type tooltip struct {
	Icon        string
	Pixmaps     []pixmap
	Title, Text string
}

// pixmaps reads the sizes a panel can use from an .ico whose images are PNGs.
func pixmaps(ico []byte) ([]pixmap, error) {
	const header, entry, largest = 6, 16, 64
	var out []pixmap
	if len(ico) < header {
		return nil, errors.New("not an icon")
	}
	for i := range int(binary.LittleEndian.Uint16(ico[4:])) {
		at := header + i*entry
		if len(ico) < at+entry {
			return nil, errors.New("icon cut short")
		}
		size, offset := binary.LittleEndian.Uint32(ico[at+8:]), binary.LittleEndian.Uint32(ico[at+12:])
		if uint64(offset)+uint64(size) > uint64(len(ico)) {
			return nil, errors.New("icon cut short")
		}
		img, err := png.Decode(bytes.NewReader(ico[offset : offset+size]))
		if err != nil {
			return nil, err
		}
		if img.Bounds().Dx() <= largest {
			out = append(out, toPixmap(img))
		}
	}
	return out, nil
}

func toPixmap(img image.Image) pixmap {
	b := img.Bounds()
	p := pixmap{Width: int32(b.Dx()), Height: int32(b.Dy()), Pixels: make([]byte, 0, 4*b.Dx()*b.Dy())}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			p.Pixels = append(p.Pixels, c.A, c.R, c.G, c.B)
		}
	}
	return p
}

// trayItem is the icon.
type trayItem struct{ t *tray }

func (i trayItem) Activate(_, _ int32) *dbus.Error {
	i.t.click(menuOpen)
	return nil
}

func (i trayItem) ProvideXdgActivationToken(token string) *dbus.Error {
	activationToken.Store(&token)
	return nil
}

// ContextMenu is for desktops that do not draw the menu themselves.
func (i trayItem) ContextMenu(_, _ int32) *dbus.Error   { return nil }
func (i trayItem) Scroll(_ int32, _ string) *dbus.Error { return nil }

// trayMenu is the right-click menu, the same one as on Windows.
type trayMenu struct{ t *tray }

type menuNode struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type menuProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

type menuEvent struct {
	ID    int32
	Event string
	Data  dbus.Variant
	Time  uint32
}

func menuItem(id int32) menuNode {
	label := map[int32]string{
		menuOpen:    "Open Quartermaster",
		menuBrowser: "Open dashboard in browser",
		menuExit:    "Exit",
	}[id]
	n := menuNode{ID: id, Props: map[string]dbus.Variant{}, Children: []dbus.Variant{}}
	switch {
	case label != "":
		n.Props["label"] = dbus.MakeVariant(label)
	case id == menuSeparator:
		n.Props["type"] = dbus.MakeVariant("separator")
	case id == 0:
		n.Props["children-display"] = dbus.MakeVariant("submenu")
	}
	return n
}

func (trayMenu) GetLayout(parent, _ int32, _ []string) (uint32, menuNode, *dbus.Error) {
	const revision = 1 // the menu never changes
	n := menuItem(parent)
	if parent == 0 {
		for id := int32(menuOpen); id <= menuExit; id++ {
			n.Children = append(n.Children, dbus.MakeVariant(menuItem(id)))
		}
	}
	return revision, n, nil
}

func (trayMenu) GetGroupProperties(ids []int32, _ []string) ([]menuProps, *dbus.Error) {
	if len(ids) == 0 { // means all of them
		ids = []int32{0, menuOpen, menuBrowser, menuSeparator, menuExit}
	}
	out := []menuProps{}
	for _, id := range ids {
		out = append(out, menuProps{ID: id, Props: menuItem(id).Props})
	}
	return out, nil
}

func (trayMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	v, ok := menuItem(id).Props[name]
	if !ok {
		return dbus.MakeVariant(""), dbus.MakeFailedError(errors.New("no such property"))
	}
	return v, nil
}

func (m trayMenu) Event(id int32, event string, _ dbus.Variant, _ uint32) *dbus.Error {
	if event == "clicked" {
		m.t.click(id)
	}
	return nil
}

func (m trayMenu) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	for _, e := range events {
		_ = m.Event(e.ID, e.Event, e.Data, e.Time)
	}
	return []int32{}, nil
}

func (trayMenu) AboutToShow(int32) (bool, *dbus.Error) { return false, nil }

func (trayMenu) AboutToShowGroup([]int32) ([]int32, []int32, *dbus.Error) {
	return []int32{}, []int32{}, nil
}
