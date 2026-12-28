//go:build !windows

package lock

import (
	"os"
	"syscall"
)

// try takes the lock on f without waiting.
func try(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }
