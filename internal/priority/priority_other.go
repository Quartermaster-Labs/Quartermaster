//go:build !windows

package priority

// Raise does nothing outside Windows.
func Raise() (string, error) { return "", nil }
