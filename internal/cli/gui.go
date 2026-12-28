package cli

import (
	"context"
	"errors"
)

// cmdGUI opens the window; its options (--font, --size, --light, --accent) are the window's own.
func (a *App) cmdGUI(ctx context.Context, args []string) error {
	if a.GUI == nil {
		return errors.New("this program was built without the window (build with `make build`, which uses -tags gui)")
	}
	return a.GUI(ctx, args)
}
