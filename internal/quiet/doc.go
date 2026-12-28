// Package quiet starts programs without a window popping up (on Windows).
package quiet

import (
	"context"
	"os/exec"
)

// Command is exec.Command, started without a console window.
func Command(name string, args ...string) *exec.Cmd { return Hide(exec.Command(name, args...)) }

// CommandContext is exec.CommandContext, started without a console window.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	return Hide(exec.CommandContext(ctx, name, args...))
}
