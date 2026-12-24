// Package appwindow carries the Linux window program (cmd/quartermaster-window)
// and runs it as a child process. The server uses it for the app window, the
// setup program for the wizard and for the question that comes before it.
//
// A child, unlike the Windows window: loading GTK would make its parent depend on
// the C library, and a crash in WebKit would take the parent with it.
package appwindow
