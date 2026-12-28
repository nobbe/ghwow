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

func TestRemoveLocalDeletesOnlyALocalAddonFolder(t *testing.T) {
	dir := t.TempDir()
	tree(t, dir, map[string]string{
		"Mine/Mine.toc": "x", "Mine/Core.lua": "x",
		"Managed/Managed.toc":           "x",
		"Blizzard_Foo/Blizzard_Foo.toc": "x",
		"NotAnAddon/readme.txt":         "x",
	})
	managed := []string{"Managed"}
	for _, bad := range []string{"Managed", "Blizzard_Foo", "NotAnAddon", "Missing", "../Mine", "Mine/Core.lua", "", ".", "Mine."} {
		if err := RemoveLocal(dir, bad, managed); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, kept := range []string{"Mine", "Managed", "Blizzard_Foo", "NotAnAddon"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Errorf("%s was touched: %v", kept, err)
		}
	}
	if err := RemoveLocal(dir, "Mine", managed); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Mine")); err == nil {
		t.Error("it is still there")
	}
	// a link to a folder is unlinked: what it points to stays
	target := t.TempDir()
	tree(t, target, map[string]string{"Real.toc": "x"})
	if err := os.Symlink(target, filepath.Join(dir, "Linked")); err == nil {
		if err := RemoveLocal(dir, "Linked", managed); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(target, "Real.toc")); err != nil {
			t.Error("the link was followed")
		}
	}
}
