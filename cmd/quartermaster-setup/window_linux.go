package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/quartermaster-labs/quartermaster/internal/appwindow"
)

// wizardSize matches the Windows wizard's window.
const wizardSize = "940x660"

// windowDir holds the unpacked window program and the wizard page's storage.
// Nothing in it is worth keeping: closeWindowDir removes it on the way out.
//
// Not the temporary directory, which some systems mount so that programs in it
// cannot run.
func windowDir() string {
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	return filepath.Join(cache, "quartermaster-setup")
}

func closeWindowDir() { _ = os.RemoveAll(windowDir()) }

// offerWindow asks for WebKitGTK in a dialog that does not need it, and installs
// it on a yes. A failed install puts the question back, so that a mistyped
// password can be tried again.
func offerWindow(pkg string, install func(context.Context) error, logf func(string)) windowAnswer {
	p, err := appwindow.Start(windowDir(), "-ask", pkg)
	if err != nil {
		logf("could not ask about WebKitGTK (" + err.Error() + ")")
		return windowNotAsked
	}
	defer p.Close()
	for line := range p.Lines() {
		switch line {
		case "browser":
			return windowAnswered
		case "install":
			logf("installing " + pkg)
			err := install(context.Background())
			if err == nil {
				return windowAnswered
			}
			logf("installing " + pkg + " failed: " + err.Error())
			p.Send("fail " + err.Error())
		}
	}
	if err := p.Err(); err != nil {
		logf("the WebKitGTK dialog crashed (" + err.Error() + ")")
		return windowNotAsked
	}
	closeWindowDir()
	return windowCancelled
}

// runWindow shows the wizard in the same window program the app uses and blocks
// until the user closes it or the wizard is finished.
func runWindow(url string, done <-chan struct{}) error {
	dir := windowDir()
	p, err := appwindow.Start(dir, "-url", url, "-dir", dir, "-title", "Quartermaster Setup", "-size", wizardSize)
	if err != nil {
		return err
	}
	select {
	case <-done:
		p.Close()
		return nil
	case <-p.Done():
		// Closed by the user, unless it crashed: then the wizard, which is still
		// running, carries on in the browser.
		if err := p.Err(); err != nil {
			return errors.New("the window crashed: " + err.Error())
		}
		return nil
	}
}
