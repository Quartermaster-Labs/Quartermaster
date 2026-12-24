package main

// windowAnswer is how offerWindow ended.
type windowAnswer int

const (
	windowNotAsked  windowAnswer = iota // no dialog to ask with; the wizard has to
	windowAnswered                      // installed, or the user prefers the browser
	windowCancelled                     // the dialog was closed: do not install at all
)
