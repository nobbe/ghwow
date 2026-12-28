//go:build !windows

package discover

import "os"

// usableDrive says whether a drive root exists (there are no drive letters here, so it is only
// used by tests).
func usableDrive(root string) bool {
	_, err := os.Stat(root)
	return err == nil
}
