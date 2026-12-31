package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ghwow/internal/lock"
)

// lockWait is how long a command that changes things waits for another run to finish.
var lockWait = 30 * time.Second

// takesLock says whether a command changes addons or saved state, and so must not run beside
// another run that does. Commands that only look, and a request for help, do not.
func takesLock(cmd string, args []string) bool {
	if slices.ContainsFunc(args, func(s string) bool {
		return s == "-h" || s == "--help" || s == "-help" || s == "status" || s == "--dry-run" || s == "-dry-run"
	}) {
		return false
	}
	switch cmd {
	case "update", "add", "remove", "remove-client", "sync":
		return true
	case "search", "modules": // it changes things only when asked to install what it finds
		return slices.ContainsFunc(args, func(s string) bool { return strings.HasPrefix(strings.TrimLeft(s, "-"), "install") })
	}
	return false
}

// lockFor takes the shared lock for a command that needs it, waiting for the run that holds it. The
// hooks and the watcher take it themselves and give up at once instead.
func (a *App) lockFor(ctx context.Context, cmd string, args []string) (func(), error) {
	if !takesLock(cmd, args) {
		return nil, nil
	}
	unlock, err := a.lock(ctx, 0)
	if err == nil || !errors.Is(err, lock.ErrBusy) {
		return unlock, err
	}
	fmt.Fprintf(a.Err, "Another ghwow is updating; waiting for it to finish (up to %s)...\n", lockWait)
	return a.lock(ctx, lockWait)
}
