package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallFoldersFreshAndReplace(t *testing.T) {
	src := t.TempDir()
	tree(t, src, map[string]string{
		"A/A.toc": "new", "A/new.lua": "n", "A/.git/config": "secret", "A/.github/ci.yml": "x", "A/.gitignore": "x", "A/sub/.git": "file form",
		"B/B.toc": "b",
	})
	os.Symlink("/etc/passwd", filepath.Join(src, "A", "link"))
	addons := filepath.Join(t.TempDir(), "Interface", "AddOns")
	found := []Folder{{"A", filepath.Join(src, "A")}, {"B", filepath.Join(src, "B")}}
	if err := InstallFolders(addons, found); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(addons, "A", "new.lua")) != "n" || readFile(t, filepath.Join(addons, "B", "B.toc")) != "b" {
		t.Fatal("content")
	}
	for _, gone := range []string{"A/.git", "A/.github", "A/.gitignore", "A/sub/.git", "A/link"} {
		if exists(filepath.Join(addons, filepath.FromSlash(gone))) {
			t.Errorf("%s should not be copied", gone)
		}
	}
	// a second install replaces: files that are gone upstream are gone here, and nothing is left over
	os.Remove(filepath.Join(src, "A", "new.lua"))
	tree(t, src, map[string]string{"A/other.lua": "o"})
	tree(t, addons, map[string]string{"A/user-added.lua": "mine"}) // local edits do not survive an update
	if err := InstallFolders(addons, found[:1]); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(addons, "A", "new.lua")) || exists(filepath.Join(addons, "A", "user-added.lua")) || !exists(filepath.Join(addons, "A", "other.lua")) {
		t.Fatal("the folder must be replaced as a whole")
	}
	entries, _ := os.ReadDir(addons)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("left over: %s", e.Name())
		}
	}
}

func TestInstallFoldersOverASymlinkAndLeftovers(t *testing.T) {
	src := t.TempDir()
	tree(t, src, map[string]string{"A/A.toc": "new"})
	addons := t.TempDir()
	target := t.TempDir()
	tree(t, target, map[string]string{"keep.txt": "dev checkout"})
	os.Symlink(target, filepath.Join(addons, "A"))
	tree(t, addons, map[string]string{".A.new/stale": "x", ".A.old/stale": "x"})
	if err := InstallFolders(addons, []Folder{{"A", filepath.Join(src, "A")}}); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(filepath.Join(addons, "A")); st.Mode()&os.ModeSymlink != 0 || readFile(t, filepath.Join(addons, "A", "A.toc")) != "new" {
		t.Fatal("a symlinked addon is replaced by a real folder")
	}
	if !exists(filepath.Join(target, "keep.txt")) {
		t.Fatal("the link's target must be left alone")
	}
	if exists(filepath.Join(addons, ".A.new")) || exists(filepath.Join(addons, ".A.old")) {
		t.Fatal("leftovers of an earlier run are removed")
	}
}

func TestInstallFoldersFailures(t *testing.T) {
	src := t.TempDir()
	tree(t, src, map[string]string{"A/A.toc": "x"})
	good := Folder{"A", filepath.Join(src, "A")}
	base := t.TempDir()
	// AddOns cannot be made: a file is in the way
	os.WriteFile(filepath.Join(base, "file"), nil, 0o600)
	if err := InstallFolders(filepath.Join(base, "file", "AddOns"), []Folder{good}); err == nil {
		t.Fatal("AddOns below a file")
	}
	// a source that is gone
	addons := t.TempDir()
	if err := InstallFolders(addons, []Folder{{"A", filepath.Join(src, "gone")}}); err == nil || !strings.Contains(err.Error(), "install A") {
		t.Fatalf("%v", err)
	}
	if exists(filepath.Join(addons, ".A.new")) {
		t.Fatal("a failed copy leaves nothing behind")
	}
	// leftovers that cannot be removed: a non-empty folder with no write permission
	locked := filepath.Join(addons, ".A.new")
	tree(t, addons, map[string]string{".A.new/inner/f": "x"})
	os.Chmod(filepath.Join(locked, "inner"), 0o500)
	defer os.Chmod(filepath.Join(locked, "inner"), 0o700)
	if os.Geteuid() != 0 {
		if err := InstallFolders(addons, []Folder{good}); err == nil {
			t.Fatal("an undeletable leftover should fail the install")
		}
	}
}

func TestSwapRollsBackWhenTheRenameFails(t *testing.T) {
	src := t.TempDir()
	tree(t, src, map[string]string{"A/A.toc": "new"})
	addons := t.TempDir()
	tree(t, addons, map[string]string{"A/A.toc": "OLD"})
	calls := 0
	real := rename
	rename = func(a, b string) error {
		calls++
		if calls == 2 { // the move of the new folder into place
			return errors.New("disk says no")
		}
		return real(a, b)
	}
	defer func() { rename = real }()
	err := InstallFolders(addons, []Folder{{"A", filepath.Join(src, "A")}})
	if err == nil || !strings.Contains(err.Error(), "disk says no") {
		t.Fatalf("%v", err)
	}
	if readFile(t, filepath.Join(addons, "A", "A.toc")) != "OLD" {
		t.Fatal("the old addon must be put back")
	}
	if exists(filepath.Join(addons, ".A.new")) || exists(filepath.Join(addons, ".A.old")) {
		t.Fatal("no leftovers after a rollback")
	}
	// the very first rename failing (moving the old one away)
	calls = 0
	rename = func(a, b string) error { return errors.New("no move") }
	if err := InstallFolders(addons, []Folder{{"A", filepath.Join(src, "A")}}); err == nil || readFile(t, filepath.Join(addons, "A", "A.toc")) != "OLD" {
		t.Fatalf("%v", err)
	}
	if exists(filepath.Join(addons, ".A.new")) {
		t.Fatal("no leftovers")
	}
}
