package cli

import (
	"testing"

	"ghwow/internal/github"
)

func TestSelfUpdateCheckSaysWhatIsOut(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.src.release["nobbe/ghwow"] = github.Release{TagName: "v0.2.1"}

	w.app.Version = "v0.2.0"
	w.must("self-update", "--check")
	contains(t, w.out.String(), "ghwow v0.2.1 is out (this is v0.2.0): https://github.com/nobbe/ghwow/releases/tag/v0.2.1")

	w.app.Version = "v0.2.1"
	w.must("self-update", "--check")
	contains(t, w.out.String(), "ghwow v0.2.1 is the newest release")

	w.app.Version = "dev"
	w.must("self-update", "--check")
	contains(t, w.out.String(), "development build (dev)", "v0.2.1")

	w.app.Version = ""
	w.must("self-update", "--check")
	contains(t, w.out.String(), "development build (dev)")
}

func TestSelfUpdateNeedsCheckAndFailsOpenly(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	for _, args := range [][]string{{"self-update"}, {"self-update", "--check", "extra"}} {
		if code := w.run(args...); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
		contains(t, w.errW.String(), "self-update only has --check")
	}
	if code := w.run("self-update", "--nope"); code != 2 {
		t.Errorf("a bad flag: %d", code)
	}
	// no release published: said, not hidden
	if code := w.run("self-update", "--check"); code != 1 {
		t.Errorf("exit %d", code)
	}
	contains(t, w.errW.String(), "looking for a newer ghwow")
}
