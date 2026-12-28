//go:build !gui

package main

import (
	"context"

	"ghwow/internal/app"
)

// guiFor is nothing in a program built without -tags gui: it has no window (tests and the quality
// gate build it this way, as they have no display).
func guiFor(*app.Service, func(context.Context)) func(context.Context, []string) error { return nil }
