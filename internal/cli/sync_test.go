package cli

import (
	"context"
	"errors"
	"ghwow/internal/syncer"
	"time"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/lock"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (w *world) remoteList() string {
	b, _ := os.ReadFile(filepath.Join(w.dir, "remote", "p1.json"))
	return string(b)
}

func TestSyncSetupAndErrors(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	if code := w.run("sync"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "sync is not set up")
	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"sync", "setup"}, "give --repo"},
		{[]string{"sync", "setup", "--repo", "o/n", "--dir", "/x"}, "not both"},
		{[]string{"sync", "setup", "--repo", "nonsense"}, "owner/name"},
		{[]string{"sync", "dance"}, "sync takes one of"},
		{[]string{"sync", "a", "b"}, "sync takes one of"},
	} {
		if code := w.run(c.args...); code != 2 {
			t.Errorf("%v: exit %d", c.args, code)
		}
		contains(t, w.errW.String(), c.msg)
	}
	w.must("sync", "setup", "--repo", "o/n", "--branch", "dev", "--client-id", "Iv1.x")
	contains(t, w.out.String(), "sync target: github.com/o/n  (saved in "+w.app.Paths.Config)
	if s := w.config().Sync; s.Repo != "o/n" || s.Branch != "dev" || s.ClientID != "Iv1.x" {
		t.Fatalf("%+v", s)
	}
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	if s := w.config().Sync; s.Repo != "" || s.Dir == "" {
		t.Fatalf("%+v", s)
	}
}

func TestSyncPushesAndPullsAnAddonList(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	w.must("sync", "--prefix", "p1")
	contains(t, w.out.String(), "[p1] "+filepath.Join(w.dir, "remote")+"/p1.json: 2 here, 0 there, 0 to add here, 0 removed there, will push", "pushed 2 addon(s)")
	contains(t, w.remoteList(), `"repo": "o/main-addon"`, `"repo": "o/rel-addon"`)
	w.must("sync", "status", "--prefix", "p1")
	contains(t, w.out.String(), "nothing to push")

	// another machine added an addon: it arrives here, installed in every client of the prefix
	w.src.release["o/new"] = w.src.release["o/rel-addon"] // Rel is not installed in this test
	list := strings.Replace(w.remoteList(), `"addons": [`, `"addons": [{"repo": "o/new", "mode": "release"},`, 1)
	os.WriteFile(filepath.Join(w.dir, "remote", "p1.json"), []byte(list), 0o644)
	w.must("sync", "status", "--prefix", "p1")
	contains(t, w.out.String(), "1 to add here", "+ o/new (release)")
	if w.exists(w.forever + "/Rel") {
		t.Fatal("status installs nothing")
	}
	w.must("sync", "--prefix", "p1", "--dry-run")
	if w.exists(w.forever + "/Rel") {
		t.Fatal("dry-run installs nothing")
	}
	w.must("sync", "pull", "--prefix", "p1")
	if !w.exists(w.forever+"/Rel") || !w.exists(w.classic+"/Rel") {
		t.Fatal("installed in both clients")
	}
	found := false
	for _, a := range w.config().Prefixes[0].Addons {
		found = found || a.Repo == "o/new"
	}
	if !found {
		t.Fatal("on the list, and the list is saved")
	}
}

func TestSyncPruneAndChangedAndFailed(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	w.must("update", "--all")
	w.must("sync", "--prefix", "p1")
	// the other side drops rel-addon and changes main-addon
	list := `{"format":1,"addons":[{"repo":"o/main-addon","mode":"main","branch":"dev"}]}`
	os.WriteFile(filepath.Join(w.dir, "remote", "p1.json"), []byte(list), 0o644)
	w.must("sync", "pull", "--prefix", "p1")
	contains(t, w.out.String(), "- o/rel-addon  (removed on the other side; kept here, use --prune to remove)", "~ o/main-addon", "ghwow update --force")
	if !w.exists(w.forever + "/Rel") {
		t.Fatal("kept without --prune")
	}
	w.must("sync", "pull", "--prefix", "p1", "--prune")
	contains(t, w.out.String(), "removing")
	if w.exists(w.forever+"/Rel") || w.exists(w.classic+"/Rel") {
		t.Fatal("pruned from every client")
	}
	if as := w.config().Prefixes[0].Addons; len(as) != 1 || as[0].Branch != "dev" {
		t.Fatalf("%+v", as)
	}
	// an addon that cannot be installed is reported, and the run is a failure
	list = `{"format":1,"addons":[{"repo":"o/main-addon","mode":"main","branch":"dev"},{"repo":"o/missing","mode":"release"}]}`
	os.WriteFile(filepath.Join(w.dir, "remote", "p1.json"), []byte(list), 0o644)
	if code := w.run("sync", "pull", "--prefix", "p1"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "o/missing", "1 addon(s) could not be synced")
}

func TestSyncErrors(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	if code := w.run("sync", "--prefix", "nope"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), `no prefix named "nope"`)
	os.MkdirAll(filepath.Join(w.dir, "remote"), 0o755)
	os.WriteFile(filepath.Join(w.dir, "remote", "p1.json"), []byte("junk"), 0o644)
	if code := w.run("sync", "--prefix", "p1"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "not JSON")
	w.app.Paths.Config += ".none"
	if code := w.run("sync"); code != 1 {
		t.Fatal("no config")
	}
	if code := w.run("sync", "setup", "--repo", "o/n"); code != 1 {
		t.Fatal("no config")
	}
}

func TestSyncThroughGitHubAndSaveFailure(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("sync", "setup", "--repo", "o/cfg")
	w.must("sync")
	if _, ok := w.src.files["p1.json"]; !ok {
		t.Fatal("pushed to the repo")
	}
	w2 := newWorld(t, onePrefixOneClient)
	w2.must("sync", "setup", "--repo", "o/cfg")
	w2.src.putErr = errBoom
	if code := w2.run("sync"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w2.errW.String(), "run the sync again")
	// a config that cannot be saved after a pull
	w.src.putErr = nil
	w.src.files = map[string]github.File{"p1.json": {Data: []byte(`{"format":1,"addons":[{"repo":"o/other","mode":"release"}]}`), SHA: "x"}}
	w.offer(t, "o/other")
	if os.Geteuid() != 0 {
		os.Chmod(w.dir, 0o500)
		defer os.Chmod(w.dir, 0o755)
		if code := w.run("sync", "pull"); code != 1 {
			t.Fatalf("exit %d: %s | %s", code, w.out, w.errW)
		}
	}
}

// svFile is the path of an account-wide settings file of a world's forever client.
func (w *world) svFile(name string) string {
	return filepath.Join(w.forever, "..", "..", "WTF", "Account", "ACCT", "SavedVariables", name)
}

func TestSettingsTravelWithTheSync(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote")
	a := newWorld(t, onePrefixOneClient)
	a.must("sync", "setup", "--dir", remote)
	a.must("update")
	os.MkdirAll(filepath.Dir(a.svFile("x")), 0o755)
	os.WriteFile(a.svFile("Main.lua"), []byte("Main = {1}\n"), 0o644)
	os.WriteFile(a.svFile("Stranger.lua"), []byte("not an addon of ours"), 0o644)
	a.must("sync", "status")
	contains(t, a.out.String(), "[p1] settings (forever): 0 to pull, 1 to push")
	if _, err := os.Stat(filepath.Join(remote, "p1.forever.settings.json")); err == nil {
		t.Fatal("status sends nothing")
	}
	a.must("sync")
	contains(t, a.out.String(), "[p1] settings (forever): 0 pulled, 1 pushed")
	if b, _ := os.ReadFile(filepath.Join(remote, "p1.forever.settings.json")); strings.Contains(string(b), "Stranger") || !strings.Contains(string(b), "Main = {1}") {
		t.Fatalf("%s", b)
	}

	b := newWorld(t, onePrefixOneClient)
	b.must("sync", "setup", "--dir", remote)
	b.must("update")
	os.MkdirAll(filepath.Dir(b.svFile("x")), 0o755)
	b.must("sync", "pull")
	contains(t, b.out.String(), "settings (forever): 1 pulled, 0 pushed")
	if got, _ := os.ReadFile(b.svFile("Main.lua")); string(got) != "Main = {1}\n" {
		t.Fatalf("%q", got)
	}
	// while the game runs, settings are not written
	os.WriteFile(a.svFile("Main.lua"), []byte("Main = {2}\n"), 0o644)
	os.Chtimes(a.svFile("Main.lua"), time.Now(), time.Now().Add(time.Hour))
	a.must("sync")
	b.app.WoWRunning = func() bool { return true }
	b.must("sync", "pull")
	contains(t, b.out.String(), "not written here: WoW is running")
	if got, _ := os.ReadFile(b.svFile("Main.lua")); string(got) != "Main = {1}\n" {
		t.Fatalf("%q", got)
	}
	b.app.WoWRunning = nil
	b.must("sync", "pull")
	if got, _ := os.ReadFile(b.svFile("Main.lua")); string(got) != "Main = {2}\n" {
		t.Fatalf("%q", got)
	}
}

func TestSettingsAreLeftOutWhenSwitchedOff(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	root := w.config()
	off := false
	root.Sync.Settings = &off
	if err := config.Save(w.app.Paths.Config, root); err != nil {
		t.Fatal(err)
	}
	w.must("sync")
	lacks(t, w.out.String(), "settings (")
}

func TestSettingsErrorsFailTheSync(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	w.must("update")
	os.MkdirAll(filepath.Dir(w.svFile("x")), 0o755)
	os.WriteFile(w.svFile("Main.lua"), []byte("Main = {1}\n"), 0o644)
	os.MkdirAll(filepath.Join(w.dir, "remote", "p1.forever.settings.json"), 0o755) // a bundle that cannot be read
	if code := w.run("sync"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "settings (forever): ")
	// a client whose state is unreadable
	os.WriteFile(w.app.Paths.State, []byte("{"), 0o644)
	if code := w.run("sync"); code != 1 {
		t.Fatalf("exit %d", code)
	}
}

func TestWTFDirAndInstalledFolders(t *testing.T) {
	if got := wtfDir("/g/wow/_forever_/Interface/AddOns"); got != "/g/wow/_forever_/WTF" {
		t.Fatal(got)
	}
}

func TestSettingsStayHomeWhenTheRepoIsNotPrivate(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("sync", "setup", "--repo", "o/cfg")
	contains(t, w.out.String(), "only to a private repo")
	w.must("update")
	os.MkdirAll(filepath.Dir(w.svFile("x")), 0o755)
	os.WriteFile(w.svFile("Main.lua"), []byte("Main = {1}\n"), 0o644)
	w.src.public = true
	if code := w.run("sync"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "not private")
	if _, ok := w.src.files["p1.forever.settings.json"]; ok {
		t.Fatal("the settings were uploaded to a public repo")
	}
	w.must("postexit") // a hook says nothing, it only logs
	contains(t, read(t, filepath.Join(w.dir, "postexit.log")), "not private")
	if _, ok := w.src.files["p1.forever.settings.json"]; ok {
		t.Fatal("not by the hook either")
	}
	w.must("sync", "--allow-public")
	if _, ok := w.src.files["p1.forever.settings.json"]; !ok {
		t.Fatal("explicitly allowed")
	}
	w.src.public, w.src.privErr = false, errBoom
	os.WriteFile(w.svFile("Main.lua"), []byte("Main = {2}\n"), 0o644)
	os.Chtimes(w.svFile("Main.lua"), time.Now(), time.Now().Add(time.Hour))
	if code := w.run("sync"); code != 1 {
		t.Fatalf("a check that fails stops the upload: %d", code)
	}
}

func TestSyncNowDoesTheSyncForTheWindow(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	ctx := context.Background()
	if _, err := w.app.SyncNow(ctx); err == nil {
		t.Error("with no sync set up there is nothing to run")
	}
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	w.out.Reset()
	out, err := w.app.SyncNow(ctx)
	if err != nil || out == "" {
		t.Fatalf("%q %v", out, err)
	}
	if w.out.Len() != 0 {
		t.Errorf("the sync printed to the program's own output: %q", w.out.String())
	}
	if _, err := os.Stat(filepath.Join(w.dir, "remote")); err != nil {
		t.Errorf("the sync wrote nothing to the folder: %v", err)
	}
}

func TestSyncNowWaitsForAnotherRunAndGivesUp(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	old := lockWait
	lockWait = 50 * time.Millisecond
	t.Cleanup(func() { lockWait = old })
	unlock, err := w.app.lock(context.Background(), 0) // another run holds the lock
	if err != nil {
		t.Fatal(err)
	}
	if out, err := w.app.SyncNow(context.Background()); err == nil || !errors.Is(err, lock.ErrBusy) {
		t.Fatalf("it ran beside another run: %q %v", out, err)
	}
	unlock()
	if out, err := w.app.SyncNow(context.Background()); err != nil {
		t.Fatalf("%q %v", out, err)
	}
}

func TestABigSettingsFileIsLeftOutAndSaid(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote")
	a := newWorld(t, onePrefixOneClient)
	a.must("sync", "setup", "--dir", remote)
	a.must("update")
	os.MkdirAll(filepath.Dir(a.svFile("x")), 0o755)
	os.WriteFile(a.svFile("Main.lua"), []byte(strings.Repeat("x", syncer.MaxSyncFile+1)), 0o644)
	a.must("sync")
	contains(t, a.out.String(), "too big to sync (over 2 MB), left out: account/Main.lua (")
	if b, _ := os.ReadFile(filepath.Join(remote, "p1.forever.settings.json")); strings.Contains(string(b), "xxxx") {
		t.Fatal("the big file was sent")
	}
}
