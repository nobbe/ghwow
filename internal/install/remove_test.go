package install

import (
	"os"
	"path/filepath"
	"testing"

	"ghwow/internal/state"
)

func TestRemove(t *testing.T) {
	e := newEnv(t, mainFake())
	dir := e.target.AddonsDir
	tree(t, dir, map[string]string{"A/A.toc": "x", "B/B.toc": "x", "Keep/K.toc": "x"})
	target := t.TempDir()
	tree(t, target, map[string]string{"dev.lua": "my checkout"})
	os.Symlink(target, filepath.Join(dir, "Linked"))
	e.sess.put("o/r", state.Entry{Version: "1", Mode: "main", Folders: []string{"A", "B", "Linked", "Missing", "../Keep", ".hidden"}})
	e.sess.put("p/q", state.Entry{Version: "1", Mode: "main", Folders: []string{"Keep"}})
	if err := e.sess.Remove(dir, "o/r"); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"A", "B", "Linked"} {
		if exists(filepath.Join(dir, gone)) {
			t.Errorf("%s should be removed", gone)
		}
	}
	if !exists(filepath.Join(dir, "Keep")) || !exists(filepath.Join(target, "dev.lua")) {
		t.Fatal("what is not the addon's, and a link's target, stay")
	}
	if _, ok := e.sess.Get("o/r"); ok {
		t.Fatal("forgotten")
	}
	reread, _ := e.store.Client("battlenet/forever")
	if _, ok := reread["o/r"]; ok || len(reread["p/q"].Folders) != 1 {
		t.Fatalf("state file: %+v", reread)
	}
	if err := e.sess.Remove(dir, "never/installed"); err != nil {
		t.Fatalf("removing what is not installed is no error: %v", err)
	}
}

func TestRemoveFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can delete anything")
	}
	e := newEnv(t, mainFake())
	dir := e.target.AddonsDir
	tree(t, dir, map[string]string{"A/inner/f": "x"})
	os.Chmod(filepath.Join(dir, "A", "inner"), 0o500)
	defer os.Chmod(filepath.Join(dir, "A", "inner"), 0o700)
	e.sess.put("o/r", state.Entry{Version: "1", Mode: "main", Folders: []string{"A"}})
	if err := e.sess.Remove(dir, "o/r"); err == nil {
		t.Fatal("a folder that cannot be deleted should fail the removal")
	}
	if _, ok := e.sess.Get("o/r"); !ok {
		t.Fatal("a failed removal must not forget the addon")
	}
}

func TestSessionEntriesIsACopy(t *testing.T) {
	e := newEnv(t, mainFake())
	e.sess.put("o/r", state.Entry{Version: "1", Mode: "main"})
	got := e.sess.Entries()
	delete(got, "o/r")
	if _, ok := e.sess.Get("o/r"); !ok {
		t.Fatal("changing the copy changed the session")
	}
	if _, err := OpenSession(state.New(t.TempDir()), "a/b"); err == nil {
		t.Fatal("a state file that cannot be read should fail")
	}
}
