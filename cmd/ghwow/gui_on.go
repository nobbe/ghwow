//go:build gui

package main

import (
	"context"

	"ghwow/internal/app"
	"ghwow/internal/window"
)

// guiFor is the window, in a program built with -tags gui (make build).
func guiFor(svc *app.Service) func(context.Context, []string) error {
	return func(_ context.Context, args []string) error { return window.Run(svc, args) }
}
