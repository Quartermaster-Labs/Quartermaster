//go:build !windows

package server

import "errors"

// osFilesSupported: the open/clipboard endpoints are Windows-only for now. The
// browser path (a new tab, a download) covers every other platform.
const osFilesSupported = false

var errOSFiles = errors.New("not supported on this platform")

func openWithDefaultApp(string) error  { return errOSFiles }
func copyFileToClipboard(string) error { return errOSFiles }
