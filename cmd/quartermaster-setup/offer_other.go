//go:build !linux

package main

import "context"

// Only Linux has to install the engine its window needs.
func offerWindow(string, func(context.Context) error, func(string)) windowAnswer {
	return windowNotAsked
}

func closeWindowDir() {}
