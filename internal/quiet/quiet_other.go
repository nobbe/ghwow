//go:build !windows

package quiet

import "os/exec"

// Hide is for Windows, where a program that is started gets a console window; elsewhere it changes
// nothing.
func Hide(cmd *exec.Cmd) *exec.Cmd { return cmd }
