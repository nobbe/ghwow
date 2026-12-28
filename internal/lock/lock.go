// Package lock keeps two runs of ghwow from changing the addons and the saved state at the same
// time: the hook of Lutris, the watcher, a command typed in a terminal and the window all take the
// same lock, so only one of them works at once. The lock belongs to the open file, so it goes away
// by itself when the program ends, however it ends; there is never a stale one to clean up.
package lock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Name is the lock file, in ghwow's state folder.
const Name = "ghwow.lock"

// ErrBusy says another run holds the lock.
var ErrBusy = errors.New("another ghwow is already updating")

// poll is how often a waiting run looks again.
const poll = 200 * time.Millisecond

// Take gets the lock, waiting up to wait for whoever holds it (0 is not waiting). unlock gives it
// back. It fails with ErrBusy when the wait ends, or with ctx's error if that comes first.
func Take(ctx context.Context, dir string, wait time.Duration) (unlock func(), err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, Name), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		if try(f) == nil {
			return func() { f.Close() }, nil
		}
		if !time.Now().Before(deadline) {
			f.Close()
			return nil, ErrBusy
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(poll):
		}
	}
}
