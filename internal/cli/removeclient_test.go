package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveClientAndInitItAgain(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	if code := w.run("remove-client"); code != 2 {
		t.Fatalf("which client? %d", code)
	}
	if code := w.run("remove-client", "--nope"); code != 2 {
		t.Fatalf("a bad flag: %d", code)
	}
	if code := w.run("remove-client", "p1/none"); code != 1 {
		t.Fatalf("no such client: %d", code)
	}
	w.must("remove-client", "p1/forever")
	contains(t, w.out.String(), "removed p1/forever", "the addon list is kept")
	if code := w.run("list"); code != 1 {
		t.Fatalf("no client is left: %d", code)
	}
	w.must("init", "--dir", w.forever, "--prefix", "p1")
	// init sets no interface: the game says it, as on a real computer
	wtf := filepath.Join(filepath.Dir(filepath.Dir(w.forever)), "WTF")
	if err := os.MkdirAll(wtf, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{filepath.Join(wtf, "Config.wtf"): "SET engineSurveyPatch \"16001\"\n", filepath.Join(wtf, "..", "Wow.exe"): ""} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.must("list")
	contains(t, w.out.String(), "o/main-addon", "o/rel-addon")

	if err := os.WriteFile(w.app.Paths.State, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := w.run("init", "--dir", filepath.Join(filepath.Dir(w.forever), "other"), "--prefix", "p2"); code != 1 {
		t.Fatalf("a state that cannot be read is reported: %d", code)
	}
}
