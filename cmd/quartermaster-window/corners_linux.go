package main

import (
	"fmt"
	"unsafe"
)

// corners rounds the window like the other windows on this desktop. GTK cuts the
// shadow to the theme's corner radius but not what is inside the window, so the
// page has to leave its own corners transparent (ui-svelte/src/index.css), over a
// window background that is rounded the same way.
//
// The page does it rather than a clip on the GTK side, because GTK can only apply
// a round clip by copying every frame out of the graphics card.
type corners struct {
	radius  int32 // 0: this window stays square
	style   ptr
	css     ptr
	rounded bool // false while maximized or tiled
}

// init runs after the title bar is set: that decides whether the window can have
// see-through corners at all. Without a compositor GTK marks it "solid-csd".
func (c *corners) init(win ptr) {
	c.style = gtkStyle(win)
	if !gtkClassHas(c.style, "csd") {
		return
	}
	if c.radius = themeRadius(); c.radius == 0 {
		return
	}
	const priorityApplication = 600
	c.css = gtkCSSNew()
	gtkStyleSheet(gdkScreenDefault(), c.css, priorityApplication)
	gtkClassAdd(c.style, "qm-page")
}

// themeRadius asks the GTK theme how round the frame of a window is. KDE and GNOME
// disagree, and every other window follows the theme.
func themeRadius() int32 {
	const last, normal = -1, 0
	path := gtkPathNew()
	defer gtkPathUnref(path)
	gtkPathAdd(path, gtkWindowType())
	gtkPathName(path, last, "window")
	gtkPathClass(path, last, "background")
	gtkPathClass(path, last, "csd")
	gtkPathAdd(path, gtkWindowType())
	gtkPathName(path, last, "decoration")

	style := gtkStyleNew()
	defer gObjectUnref(style)
	gtkStylePath(style, path)
	var value [3]uint64 // GValue: the type, then the data
	gtkStyleValue(style, "border-radius", normal, unsafe.Pointer(&value))
	return min(max(int32(value[1]), 0), 24)
}

func (c *corners) paint(color [3]float64) {
	css := fmt.Sprintf(`
.qm-page { background: rgb(%.0f,%.0f,%.0f); }
.qm-page.qm-round, .qm-page.qm-round decoration { border-radius: %dpx; }
.qm-page:not(.qm-round) decoration { border-radius: 0; }`, color[0], color[1], color[2], c.radius)
	gtkCSSLoad(c.css, css, -1, 0)
}

// updateCorners makes the window square while it touches an edge of the screen.
func (w *window) updateCorners() {
	c := &w.corners
	if c.radius == 0 {
		return
	}
	const maximized, fullscreen, tiled = 1 << 2, 1 << 4, 1 << 8
	const tiledTop, tiledRight, tiledBottom, tiledLeft = 1 << 9, 1 << 11, 1 << 13, 1 << 15
	const square = maximized | fullscreen | tiled | tiledTop | tiledRight | tiledBottom | tiledLeft
	rounded := gdkWindowState(gtkGdkWindow(w.win))&square == 0
	if rounded == c.rounded {
		return
	}
	c.rounded = rounded
	if rounded {
		gtkClassAdd(c.style, "qm-round")
	} else {
		gtkClassRemove(c.style, "qm-round")
	}
	w.sendCorners()
}

func (w *window) sendCorners() {
	radius := int32(0)
	if w.corners.rounded {
		radius = w.corners.radius
	}
	wkViewRunScript(w.view, fmt.Sprintf("window.qmCorners?.(%d)", radius), 0, 0, 0)
}
