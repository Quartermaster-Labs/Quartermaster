package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// ask is the dialog the setup program shows before its own window can open: the
// wizard needs WebKitGTK too, so asking for it inside the wizard is too late.
// Plain GTK, which most desktops have, and nothing here touches WebKit.
//
// It reports `install` or `browser`. After `install` it stays up as the progress
// display until its input closes, or until `fail <reason>` brings the question
// back.
type ask struct {
	win, note, spinner ptr
	install, browser   ptr
	installing         bool
}

func openAsk(pkg string) *ask {
	const (
		horizontal, vertical  = 0, 1
		centered, alignCenter = 1, 3
		borderWidth, spacing  = 24, 12
	)
	a := &ask{}
	a.win = gtkWindowNew(0)
	gtkWindowTitle(a.win, "Quartermaster Setup")
	gtkWindowIcon(a.win, "system-software-install")
	gtkWindowPosition(a.win, centered)
	gtkWindowResizable(a.win, false)
	gtkBorder(a.win, borderWidth)

	box := gtkBoxNew(vertical, spacing)
	gtkAdd(a.win, box)
	heading := newLabel("")
	gtkLabelMarkup(heading, `<span size="large" weight="bold">Quartermaster needs WebKitGTK for its window</span>`)
	gtkAdd(box, heading)
	gtkAdd(box, newLabel("It is not on this computer yet. Install it from your system's packages ("+pkg+")? "+
		"You will be asked for your password."))
	gtkAdd(box, newLabel("Without it, this installer and Quartermaster open in your browser."))
	a.note = newLabel("")
	gtkNoShowAll(a.note, true)
	gtkAdd(box, a.note)

	row := gtkBoxNew(horizontal, spacing)
	gtkMarginTop(row, spacing)
	gtkAdd(box, row)
	a.spinner = gtkSpinnerNew()
	gtkNoShowAll(a.spinner, true)
	gtkVAlign(a.spinner, alignCenter)
	gtkAdd(row, a.spinner)
	a.install = gtkButtonNew("Install")
	gtkClassAdd(gtkStyle(a.install), "suggested-action")
	a.browser = gtkButtonNew("Use the browser")
	gtkPackEnd(row, a.install, false, false, 0)
	gtkPackEnd(row, a.browser, false, false, 0)

	connect(a.install, "clicked", func(_, _ ptr) ptr {
		a.setInstalling(true)
		a.setNote("Installing. This can take a few minutes.")
		fmt.Println("install")
		return 0
	})
	connect(a.browser, "clicked", func(_, _ ptr) ptr {
		fmt.Println("browser")
		gtkMainQuit()
		return 0
	})
	// A package manager cannot be stopped halfway, so there is nothing for the
	// close button to do then.
	connect(a.win, "delete-event", func(_, _, _ ptr) ptr {
		if a.installing {
			return 1
		}
		return 0
	})
	connect(a.win, "destroy", func(_, _ ptr) ptr { gtkMainQuit(); return 0 })

	gtkShowAll(a.win)
	gtkGrabFocus(a.install)
	return a
}

func newLabel(text string) ptr {
	const widthChars = 56
	l := gtkLabelNew(text)
	gtkLabelWrap(l, true)
	gtkLabelMaxChars(l, widthChars)
	gtkLabelXAlign(l, 0)
	return l
}

func (a *ask) setNote(text string) {
	gtkLabelText(a.note, text)
	gtkVisible(a.note, true)
}

func (a *ask) setInstalling(on bool) {
	a.installing = on
	gtkVisible(a.spinner, on)
	if on {
		gtkSpinnerStart(a.spinner)
	}
	gtkSensitive(a.install, !on)
	gtkSensitive(a.browser, !on)
}

// readCommands follows the setup program. The end of input means it is done here.
func (a *ask) readCommands() {
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		if reason, ok := strings.CutPrefix(in.Text(), "fail "); ok {
			onMain(func() {
				a.setInstalling(false)
				a.setNote("That did not work: " + reason + ".")
				gtkGrabFocus(a.install)
			})
		}
	}
	os.Exit(0)
}
