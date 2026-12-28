//go:build !linux && !windows

package watch

import "errors"

// Snapshot is not supported on this system.
func Snapshot() ([]string, error) { return nil, errors.New("not supported on this system") }
