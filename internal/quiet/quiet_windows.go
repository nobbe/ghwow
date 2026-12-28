package quiet

import (
	"os/exec"
	"syscall"
)

// createNoWindow is CREATE_NO_WINDOW of CreateProcess: the program gets no console at all.
const createNoWindow = 0x08000000

// Hide makes cmd start without a console window. Without it, a program of the command line that
// ghwow starts (tasklist, powershell, gh) gets a window of its own when ghwow has no console, and
// the window takes the focus from what the person is doing.
func Hide(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}
