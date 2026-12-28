//go:build windows

package cli

import "os"

// lockExclusive does nothing on Windows: the hooks that need it are run by Lutris, which is a
// Linux program.
func lockExclusive(*os.File) error { return nil }
