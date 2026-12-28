//go:build !windows

package cli

import (
	"os"
	"syscall"
)

// lockExclusive takes the lock on f without waiting; it fails when another run holds it.
func lockExclusive(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
