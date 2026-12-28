package quiet

import (
	"context"
	"runtime"
	"testing"
)

func TestCommandsRunAndAreHiddenOnWindows(t *testing.T) {
	name, args := "sh", []string{"-c", "echo hi"}
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/c", "echo hi"}
	}
	for _, cmd := range []interface{ Output() ([]byte, error) }{Command(name, args...), CommandContext(context.Background(), name, args...)} {
		if out, err := cmd.Output(); err != nil || len(out) == 0 {
			t.Fatalf("%q %v", out, err)
		}
	}
	c := Command(name, args...)
	if hidden := c.SysProcAttr != nil; hidden != (runtime.GOOS == "windows") {
		t.Errorf("hidden: %v on %s", hidden, runtime.GOOS)
	}
}
