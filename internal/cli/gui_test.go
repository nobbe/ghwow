package cli

import (
	"context"
	"strings"
	"testing"
)

func TestNoCommandOpensTheWindowWhenThereIsOne(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	var got [][]string
	w.app.GUI = func(_ context.Context, args []string) error { got = append(got, args); return nil }
	w.app.HasDisplay = func() bool { return true }
	w.must()
	w.must("gui", "--light", "--size", "15")
	if len(got) != 2 || len(got[0]) != 0 || strings.Join(got[1], " ") != "--light --size 15" {
		t.Fatalf("%q", got)
	}
	if w.out.Len() != 0 {
		t.Fatalf("no check output when the window opens: %q", w.out)
	}
}

func TestNoCommandChecksWithoutADisplayOrWindow(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	opened := false
	w.app.GUI = func(context.Context, []string) error { opened = true; return nil }
	w.app.HasDisplay = func() bool { return false } // over ssh
	w.must()
	contains(t, w.out.String(), "rel-addon")
	w.app.HasDisplay = nil
	w.must()
	w.app.GUI = nil
	w.app.HasDisplay = func() bool { return true } // a build without the window
	w.must()
	if opened {
		t.Fatal("the window opened although it should not")
	}
}

func TestGUICommandErrors(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	if code := w.run("gui"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "built without the window")
	w.app.GUI = func(context.Context, []string) error { return errBoom }
	if code := w.run("gui"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "boom")
}
