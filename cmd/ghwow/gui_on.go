//go:build gui

package main

import (
	"context"

	"ghwow/internal/app"
	"ghwow/internal/window"
)

// guiFor is the window, in a program built with -tags gui (make build). background runs beside it,
// for as long as the window is open.
func guiFor(svc *app.Service, background func(context.Context)) func(context.Context, []string) error {
	return func(ctx context.Context, args []string) error {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		go background(ctx)
		releaseConsole() // no terminal window beside the window when started from the desktop
		return window.Run(ctx, svc, args)
	}
}
