package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/state"
)

func TestVerifySeesChangedAndMissingFilesButNotNewOnes(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t,
		entry{Name: "o-r-c51fa88/"},
		entry{Name: "o-r-c51fa88/Good/Good.toc", Body: "## Interface: 16001\n"},
		entry{Name: "o-r-c51fa88/Good/main.lua", Body: "ok"},
		entry{Name: "o-r-c51fa88/Good/sub/more.lua", Body: "more"},
	)
	e := newEnv(t, f)
	if _, err := e.install(config.Addon{Repo: "o/r", Mode: "main"}, false); err != nil {
		t.Fatal(err)
	}
	dir := e.target.AddonsDir
	if d, known := e.sess.Verify(dir, "o/r"); !known || !d.None() {
		t.Fatalf("a fresh install is as recorded: %+v %v", d, known)
	}
	// an addon writes a file of its own: not damage
	os.WriteFile(filepath.Join(dir, "Good", "cache.db"), []byte("x"), 0o644)
	if d, _ := e.sess.Verify(dir, "o/r"); !d.None() {
		t.Fatalf("a new file is not damage: %+v", d)
	}
	os.WriteFile(filepath.Join(dir, "Good", "main.lua"), []byte("broken"), 0o644)
	os.Remove(filepath.Join(dir, "Good", "sub", "more.lua"))
	d, _ := e.sess.Verify(dir, "o/r")
	if strings.Join(d.Modified, ",") != "Good/main.lua" || strings.Join(d.Missing, ",") != "Good/sub/more.lua" || d.None() {
		t.Fatalf("%+v", d)
	}
	// a file that was replaced by a link counts as changed
	os.Remove(filepath.Join(dir, "Good", "Good.toc"))
	if err := os.Symlink(filepath.Join(dir, "Good", "main.lua"), filepath.Join(dir, "Good", "Good.toc")); err == nil {
		if d, _ := e.sess.Verify(dir, "o/r"); !strings.Contains(strings.Join(d.Modified, ","), "Good/Good.toc") {
			t.Errorf("%+v", d)
		}
	}
	res := e.sess.VerifyAddons(dir, []config.Addon{{Repo: "o/r"}, {Repo: "o/never-installed"}})
	if len(res) != 1 || res[0].Fine() || res[0].Unknown {
		t.Fatalf("%+v", res)
	}
	// reinstalled: as recorded again
	if _, err := e.install(config.Addon{Repo: "o/r", Mode: "main"}, true); err != nil {
		t.Fatal(err)
	}
	if res := e.sess.VerifyAddons(dir, []config.Addon{{Repo: "o/r"}}); len(res) != 1 || !res[0].Fine() {
		t.Fatalf("%+v", res)
	}
}

func TestVerifyHasNothingToCompareWithBeforeFilesWereRecorded(t *testing.T) {
	e := newEnv(t, mainFake())
	if err := e.sess.put("o/old", stateEntryWithoutFiles()); err != nil {
		t.Fatal(err)
	}
	if d, known := e.sess.Verify(e.target.AddonsDir, "o/old"); known || !d.None() {
		t.Fatalf("%+v %v", d, known)
	}
	res := e.sess.VerifyAddons(e.target.AddonsDir, []config.Addon{{Repo: "o/old"}})
	if len(res) != 1 || !res[0].Unknown || res[0].Fine() {
		t.Fatalf("%+v", res)
	}
	if _, known := e.sess.Verify(e.target.AddonsDir, "o/missing"); known {
		t.Error("an addon that is not recorded at all")
	}
}

func TestManifestAndRecordedPathsStayInsideAddonFolders(t *testing.T) {
	dir := t.TempDir()
	tree(t, dir, map[string]string{"A/A.toc": "x", "A/sub/f.lua": "y", "B/B.toc": "z"})
	m, err := Manifest(dir, []string{"A", "../B", "Missing"})
	if err != nil || len(m) != 2 || m["A/A.toc"] == "" || m["A/sub/f.lua"] == "" || len(m["A/A.toc"]) != hashLen {
		t.Fatalf("%v %v", m, err)
	}
	for rel, want := range map[string]bool{"A/x.lua": true, "x.lua": false, "../A/x": false, "A//x": false, "A/../x": false, "A/b\\x": filepath.Separator != '\\', "Blizzard./x": false, "A/x\x1b[2Jy.lua": true, "A/x\ny": true, "A/x\x00y": false, "": false} {
		if plainRel(rel) != want {
			t.Errorf("%q: %v", rel, !want)
		}
	}
}

func stateEntryWithoutFiles() state.Entry {
	return state.Entry{Version: "v1", Folders: []string{"Old"}, Mode: "release"}
}

func TestAPathThatCannotBeCheckedIsReportedNotPassedOver(t *testing.T) {
	e := newEnv(t, mainFake())
	if err := e.sess.put("o/odd", state.Entry{Version: "v1", Folders: []string{"Odd"}, Mode: "release",
		Files: map[string]string{"Odd/ok.lua": "0000000000000000", "Odd/../../etc/passwd": "0000000000000000"}}); err != nil {
		t.Fatal(err)
	}
	d, known := e.sess.Verify(e.target.AddonsDir, "o/odd")
	if !known || strings.Join(d.Modified, ",") != "Odd/../../etc/passwd" || strings.Join(d.Missing, ",") != "Odd/ok.lua" {
		t.Fatalf("%+v %v", d, known)
	}
}
