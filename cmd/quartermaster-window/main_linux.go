// Command quartermaster-window is the Linux app window: a chrome-less GTK window
// around the dashboard or the setup wizard, the counterpart of internal/nativewin
// on Windows. With -ask it is a small dialog instead (ask_linux.go).
//
// It is a separate process, embedded in the server and the setup program and
// started by them (internal/appwindow). It holds no state they need, so closing
// it, or WebKit crashing, never touches a loaded model.
//
// It talks to its parent over its own stdin and stdout, one message per line:
//
//	parent -> window   show            raise the window
//	                   fail <reason>   -ask only: the install failed, ask again
//	                   (end of input)  the parent is gone, exit
//	window -> parent   ready           the window exists
//	                   fail <reason>   it does not, and will not
//	                   install         -ask only: the user's answer
//	                   browser         -ask only: the user's answer
package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"
)

//go:embed bridge.js
var bridgeJS string

const (
	defaultWidth, defaultHeight = 1280, 820
	minWidth, minHeight         = 900, 600

	// Same grace and retry count as the Windows window, for the same reason: a
	// first load that never paints has no reload button.
	firstPaintGrace   = 12 * time.Second
	firstPaintRetries = 2

	// A web process that keeps dying is not going to be fixed by reloading.
	maxCrashReloads = 3

	// How long the server may take to say whether to hide or to close.
	closeAnswerWait = 2 * time.Second
)

func init() {
	// GTK belongs to the thread that initialised it, and that has to be main.
	runtime.LockOSThread()
}

func main() {
	appURL := flag.String("url", "", "dashboard URL to show")
	dir := flag.String("dir", "", "directory for browser storage and window state")
	title := flag.String("title", "Quartermaster", "window title")
	size := flag.String("size", "", "WxH to open at and never go below; default: the size it had last time")
	askFor := flag.String("ask", "", "instead of a page, show the dialog that offers to install this WebKitGTK package")
	askClose := flag.Bool("ask-close", false, "when the user closes the window, print \"closing\" and wait to be told \"hide\" or \"close\"")
	flag.Parse()

	w := &window{dir: *dir, title: *title, minWidth: minWidth, minHeight: minHeight, askClose: *askClose}
	if *askFor == "" {
		var err error
		if w.app, err = url.Parse(*appURL); err != nil || w.app.Host == "" || *dir == "" {
			fail("bad arguments")
		}
		if *size != "" {
			if _, err := fmt.Sscanf(*size, "%dx%d", &w.minWidth, &w.minHeight); err != nil {
				fail("bad -size")
			}
			w.fixedSize = true
		}
	}
	if err := loadGTK(); err != nil {
		fail(err.Error())
	}
	if *askFor == "" {
		if err := loadWebKit(); err != nil {
			fail(err.Error())
		}
	}
	// Before gtk_init: this is what a Wayland desktop matches against
	// quartermaster.desktop to find the taskbar icon.
	gSetPrgname("quartermaster")
	if !gtkInitCheck(0, 0) {
		fail("no display to open a window on")
	}
	gdkProgramClass("quartermaster")

	if *askFor != "" {
		go openAsk(*askFor).readCommands()
	} else {
		w.open()
		go w.readCommands()
	}
	fmt.Println("ready")
	gtkMain()
}

func fail(reason string) {
	fmt.Println("fail " + strings.ReplaceAll(reason, "\n", " "))
	os.Exit(1)
}

type window struct {
	app       *url.URL
	dir       string
	title     string
	fixedSize bool // -size: opens the same way every time, remembers nothing
	askClose  bool
	closing   bool // asked, not answered yet

	minWidth, minHeight int32

	win, view ptr
	corners   corners
	ctx       ptr
	state     state
	painted   bool
	crashes   int
}

// state is what the window remembers between runs. No position: Wayland neither
// reports nor accepts one.
type state struct {
	Width     int32      `json:"width"`
	Height    int32      `json:"height"`
	Maximized bool       `json:"maximized"`
	Color     [3]float64 `json:"color"` // last title bar colour, 0..255
}

func (w *window) stateFile() string { return filepath.Join(w.dir, "window.json") }

func (w *window) loadState() {
	w.state = state{Width: defaultWidth, Height: defaultHeight, Color: [3]float64{38, 37, 34}}
	if w.fixedSize {
		w.state.Width, w.state.Height = w.minWidth, w.minHeight
		return
	}
	b, err := os.ReadFile(w.stateFile())
	if err != nil {
		return
	}
	s := w.state
	if json.Unmarshal(b, &s) == nil && s.Width >= minWidth && s.Height >= minHeight {
		w.state = s
	}
}

func (w *window) saveState() {
	if w.fixedSize {
		return
	}
	w.state.Maximized = gtkWindowMaximized(w.win)
	// The size of a maximized window is the screen's; keep the last normal one.
	if !w.state.Maximized {
		var width, height int32
		gtkWindowSize(w.win, unsafe.Pointer(&width), unsafe.Pointer(&height))
		w.state.Width, w.state.Height = width, height
	}
	if b, err := json.Marshal(w.state); err == nil {
		_ = os.WriteFile(w.stateFile(), b, 0o644)
	}
}

func (w *window) open() {
	w.loadState()

	w.ctx = wkContextNew(newDataManager(w.dir))
	const cookiesSQLite = 1
	wkCookiesPersist(wkContextCookies(w.ctx), filepath.Join(w.dir, "cookies.sqlite"), cookiesSQLite)
	connect(w.ctx, "download-started", func(_, download, _ ptr) ptr {
		connect(download, "decide-destination", w.onDownload)
		return 0
	})
	w.view = wkViewNew(w.ctx)

	settings := wkViewSettings(w.view)
	wkSetMediaStream(settings, true) // microphone, off by default in WebKitGTK
	wkSetClipboard(settings, true)
	if os.Getenv("QM_APP_DEBUG") != "" {
		wkSetDevExtras(settings, true)
		wkSetConsoleStdout(settings, true)
	}

	const topFrameOnly, atDocumentStart = 1, 0
	content := wkViewContent(w.view)
	connect(content, "script-message-received::qm", func(_, result, _ ptr) ptr { w.onMessage(result); return 0 })
	wkContentHandler(content, "qm")
	wkContentAddScript(content, wkScriptNew(bridgeJS, topFrameOnly, atDocumentStart, 0, 0))

	connect(w.view, "load-changed", func(_, event, _ ptr) ptr { w.onLoad(int32(event)); return 0 })
	connect(w.view, "load-failed-with-tls-errors", func(_, uri, cert, _, _ ptr) ptr { return w.onTLSError(goString(uri), cert) })
	connect(w.view, "decide-policy", func(_, decision, kind, _ ptr) ptr { return w.onPolicy(decision, int32(kind)) })
	connect(w.view, "permission-request", func(_, request, _ ptr) ptr { return w.onPermission(request) })
	connect(w.view, "web-process-terminated", func(_, reason, _ ptr) ptr { w.onCrash(int32(reason)); return 0 })

	w.win = gtkWindowNew(0)
	gtkWindowTitle(w.win, w.title)
	gtkWindowIcon(w.win, "quartermaster")
	gtkWindowDefault(w.win, w.state.Width, w.state.Height)
	// A custom title bar that is never shown. The page draws its own, so GTK must
	// not; but an undecorated window would also lose its shadow and its resize
	// edges, and having a custom title bar is what makes GTK draw those itself.
	bar := gtkBoxNew(0, 0)
	gtkNoShowAll(bar, true)
	gtkWindowTitlebar(w.win, bar)

	gtkMinSize(w.view, w.minWidth, w.minHeight)
	gtkAdd(w.win, w.view)
	w.corners.init(w.win)
	w.paintBackground()
	connect(w.win, "window-state-event", func(_, _, _ ptr) ptr { onMain(w.updateCorners); return 0 })
	connect(w.win, "delete-event", func(_, _, _ ptr) ptr { return w.onClose() })
	connect(w.win, "destroy", func(_, _ ptr) ptr { gtkMainQuit(); return 0 })

	if w.state.Maximized {
		gtkWindowMaximize(w.win)
	}
	gtkShowAll(w.win)
	w.updateCorners()
	w.load()
	w.watchFirstPaint(firstPaintRetries)
}

func (w *window) load() { wkViewLoad(w.view, w.app.String()) }

func (w *window) watchFirstPaint(retries int) {
	time.AfterFunc(firstPaintGrace, func() {
		onMain(func() {
			if w.painted || retries == 0 {
				return
			}
			w.load()
			w.watchFirstPaint(retries - 1)
		})
	})
}

// paintBackground is what shows before the page has drawn, so a dark theme does
// not open with a white flash.
func (w *window) paintBackground() {
	c := w.state.Color
	rgba := [4]float64{c[0] / 255, c[1] / 255, c[2] / 255, 1}
	if w.corners.radius > 0 {
		w.corners.paint(c)
		rgba[3] = 0 // the window behind the page shows the colour, with its corners cut
	}
	wkViewBackground(w.view, unsafe.Pointer(&rgba))
}

// readCommands follows the server. The end of input means it exited or crashed,
// and a dashboard with nothing behind it is only an error page.
func (w *window) readCommands() {
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		command, arg, _ := strings.Cut(in.Text(), " ")
		switch command {
		case "show":
			onMain(func() { w.show(arg) })
		case "hide":
			onMain(func() { w.closing = false; gtkHide(w.win) })
		case "close":
			onMain(w.quit)
		}
	}
	onMain(w.quit)
	// In case the window is stuck: nobody is left to ask twice.
	time.Sleep(3 * time.Second)
	os.Exit(0)
}

// onClose is the X, Alt+F4 or the taskbar's Close. Only the server knows whether
// there is a tray icon to bring a hidden window back with, so it is asked. No
// answer closes, and so does a second try: a window must never refuse to go.
func (w *window) onClose() ptr {
	w.saveState()
	if !w.askClose || w.closing {
		return 0
	}
	w.closing = true
	fmt.Println("closing")
	time.AfterFunc(closeAnswerWait, func() {
		onMain(func() {
			if w.closing {
				w.quit()
			}
		})
	})
	return 1
}

func (w *window) show(token string) {
	useActivationToken(token)
	if !gtkIsVisible(w.win) {
		gtkWindowDefault(w.win, w.state.Width, w.state.Height)
		if w.state.Maximized {
			gtkWindowMaximize(w.win)
		}
	}
	gtkWindowPresent(w.win)
}

func (w *window) quit() {
	if gtkIsVisible(w.win) {
		w.saveState()
	}
	gtkDestroy(w.win)
}

func (w *window) onMessage(result ptr) {
	// Only the dashboard may drive the window. Nothing else should ever be the
	// top document (onLoad), but this is the side that can open programs.
	if !w.isApp(wkViewURI(w.view)) {
		return
	}
	s := jscToString(wkResultValue(result))
	var msg []any
	err := json.Unmarshal([]byte(goString(s)), &msg)
	gFree(s)
	if err != nil || len(msg) == 0 {
		return
	}
	switch msg[0] {
	case "ready":
		w.painted = true
	case "corners":
		w.sendCorners()
	case "drag":
		w.drag()
	case "minimize":
		gtkWindowIconify(w.win)
	case "maximize":
		if gtkWindowMaximized(w.win) {
			gtkWindowRestore(w.win)
		} else {
			gtkWindowMaximize(w.win)
		}
	case "close":
		gtkWindowClose(w.win)
	case "open":
		if len(msg) == 2 {
			if u, ok := msg[1].(string); ok {
				w.openExternal(u)
			}
		}
	case "pick":
		if len(msg) == 3 {
			title, _ := msg[1].(string)
			start, _ := msg[2].(string)
			// Not from inside WebKit's own message handler: the dialog runs a
			// nested main loop.
			onMain(func() { w.pickFolder(title, start) })
		}
	case "color":
		if len(msg) == 4 {
			for i := range w.state.Color {
				w.state.Color[i], _ = msg[i+1].(float64)
			}
			w.paintBackground()
		}
	}
}

func (w *window) drag() {
	const leftButton, currentTime = 1, 0
	var x, y int32
	pointer := gdkSeatPointer(gdkDefaultSeat(gdkDisplayDefault()))
	gdkDevicePosition(pointer, 0, unsafe.Pointer(&x), unsafe.Pointer(&y))
	gtkWindowDrag(w.win, leftButton, x, y, currentTime)
}

// openExternal hands a link to the user's browser. http and https only: anything
// else would launch whatever program is registered for the scheme.
func (w *window) openExternal(raw string) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return
	}
	if !gtkShowURI(w.win, u.String(), 0, 0) {
		fmt.Fprintln(os.Stderr, "quartermaster-window: could not open", u)
	}
}

// isApp reports whether raw is a page of the dashboard this window was opened for.
func (w *window) isApp(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == w.app.Scheme && u.Host == w.app.Host
}

// onLoad keeps the window on the dashboard. There is no address bar or back
// button, so a page from elsewhere would be a dead end: it goes to the browser.
func (w *window) onLoad(event int32) {
	const finished = 3
	// Every stage before that, because a page in another process only shows its
	// address once it is committed.
	if event == finished {
		return
	}
	uri := wkViewURI(w.view)
	if uri == "" || uri == "about:blank" || w.isApp(uri) {
		return
	}
	// Not from inside the load it is replacing. Checked again, because one load
	// gets here at several stages.
	onMain(func() {
		if w.isApp(wkViewURI(w.view)) {
			return
		}
		wkViewStop(w.view)
		w.openExternal(uri)
		w.load()
	})
}

// onPolicy sends links that ask for a new window to the browser.
func (w *window) onPolicy(decision ptr, kind int32) ptr {
	const newWindow = 1
	if kind != newWindow {
		return 0
	}
	w.openExternal(wkRequestURI(wkActionRequest(wkPolicyAction(decision))))
	wkPolicyIgnore(decision)
	return 1
}

// onPermission allows the microphone, for dictation and voice cloning. WebKit
// refuses whatever is not answered here. A frame from another origin cannot
// reach this unless the dashboard delegated the microphone to it.
func (w *window) onPermission(request ptr) ptr {
	if !gTypeIsA(request, wkMediaRequestType()) || wkMediaIsVideo(request) {
		return 0
	}
	wkPermissionAllow(request)
	return 1
}

// onTLSError accepts the server's own certificate, which is self-signed as a
// rule. Loopback only: there is no network in between to impersonate it.
func (w *window) onTLSError(uri string, cert ptr) ptr {
	host := w.app.Hostname()
	ip := net.ParseIP(host)
	if !w.isApp(uri) || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
		return 0
	}
	wkAllowCert(w.ctx, cert, host)
	onMain(w.load)
	return 1
}

// onDownload asks where to save. WebKit would otherwise put the file in the
// Downloads folder without showing anything.
func (w *window) onDownload(download, suggested, _ ptr) ptr {
	const save, accept = 1, -3
	dialog := gtkChooserNew("Save file", w.win, save, "_Save", "_Cancel")
	defer gObjectUnref(dialog)
	gtkChooserConfirm(dialog, true)
	if dir := gUserDir(userDirDownload); dir != "" {
		gtkChooserFolder(dialog, dir)
	}
	gtkChooserName(dialog, goString(suggested))
	if gtkDialogRun(dialog) != accept {
		wkDownloadCancel(download)
		return 1
	}
	uri := gtkChooserURI(dialog)
	wkDownloadOverwrite(download, true) // the dialog has already asked
	wkDownloadTo(download, goString(uri))
	gFree(uri)
	return 1
}

// pickFolder answers the page with the chosen path, or "" when cancelled.
func (w *window) pickFolder(title, start string) {
	const selectFolder, accept = 2, -3
	dialog := gtkChooserNew(title, w.win, selectFolder, "_Select", "_Cancel")
	defer gObjectUnref(dialog)
	if dir := nearestDir(start); dir != "" {
		gtkChooserFolder(dialog, dir)
	}
	picked := ""
	if gtkDialogRun(dialog) == accept {
		name := gtkChooserFilename(dialog)
		picked = goString(name)
		gFree(name)
	}
	arg, _ := json.Marshal(picked)
	wkViewRunScript(w.view, "qmPicked("+string(arg)+")", 0, 0, 0)
}

// nearestDir is path or its closest parent that exists: the wizard proposes
// folders it has yet to create.
func nearestDir(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	for {
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			return path
		}
		parent := filepath.Dir(path)
		if parent == path {
			return ""
		}
		path = parent
	}
}

func (w *window) onCrash(reason int32) {
	w.crashes++
	fmt.Fprintf(os.Stderr, "quartermaster-window: the web process ended (reason %d)\n", reason)
	if w.crashes <= maxCrashReloads {
		onMain(w.load)
	}
}
