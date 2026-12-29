package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ghwow/internal/lock"
	"ghwow/internal/lutris"
)

// syncedPair is two machines of the same prefix that share one sync folder.
func syncedPair(t *testing.T) (a, b *world, remote string) {
	remote = filepath.Join(t.TempDir(), "remote")
	a, b = newWorld(t, onePrefixOneClient), newWorld(t, onePrefixOneClient)
	for _, w := range []*world{a, b} {
		w.must("sync", "setup", "--dir", remote)
		w.must("update")
		os.MkdirAll(filepath.Dir(w.svFile("x")), 0o755)
	}
	return a, b, remote
}

func TestPostexitSendsUpAndPrelaunchBringsDown(t *testing.T) {
	a, b, _ := syncedPair(t)
	var shown []string
	a.app.Notify = func(_, body string) { shown = append(shown, body) }
	b.app.Notify = a.app.Notify
	os.WriteFile(a.svFile("Main.lua"), []byte("Main = {9}\n"), 0o644)
	a.must("postexit")
	if a.out.Len() != 0 || a.errW.Len() != 0 {
		t.Fatalf("a hook is silent: %q %q", a.out, a.errW)
	}
	contains(t, read(t, filepath.Join(a.dir, "postexit.log")), `updated=[] errors=[]`, "forever settings: 0 pulled, 1 pushed")
	if len(shown) != 1 || shown[0] != "Synced: addon list sent, forever settings: 1 sent" {
		t.Fatalf("a sync that moved something is told in one line: %v", shown)
	}
	shown = nil
	b.must("prelaunch")
	if got := read(t, b.svFile("Main.lua")); got != "Main = {9}\n" {
		t.Fatalf("the settings came down before the game started: %q", got)
	}
	contains(t, read(t, filepath.Join(b.dir, "prelaunch.log")), "forever settings: 1 pulled")
	if len(shown) != 1 || shown[0] != "Synced: forever settings: 1 received" {
		t.Fatalf("what came down is told too: %v", shown)
	}
	shown = nil
	b.must("postexit")
	if shown != nil {
		t.Fatalf("a sync that moved nothing says nothing: %v", shown)
	}
}

func TestPrelaunchInstallsAddonsAddedOnTheOtherMachine(t *testing.T) {
	a, b, remote := syncedPair(t)
	a.offer(t, "o/new")
	b.offer(t, "o/new")
	a.must("add", "o/new")
	a.must("postexit")
	var shown []string
	b.app.Notify = func(_, body string) { shown = append(shown, body) }
	b.must("prelaunch")
	if !b.exists(b.forever + "/Rel") {
		t.Fatal("installed")
	}
	found := false
	for _, ad := range b.config().Prefixes[0].Addons {
		found = found || ad.Repo == "o/new"
	}
	if !found || len(shown) != 1 || !strings.Contains(shown[0], "Updated: new (new)") {
		t.Fatalf("%v %v", found, shown)
	}
	if _, err := os.Stat(filepath.Join(remote, "p1.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAConflictInSettingsIsAnnounced(t *testing.T) {
	a, b, _ := syncedPair(t)
	os.WriteFile(a.svFile("Main.lua"), []byte("v1\n"), 0o644)
	a.must("postexit")
	b.must("prelaunch")
	os.WriteFile(a.svFile("Main.lua"), []byte("from a\n"), 0o644)
	os.Chtimes(a.svFile("Main.lua"), time.Now(), time.Now().Add(2*time.Hour))
	a.must("postexit")
	os.WriteFile(b.svFile("Main.lua"), []byte("from b\n"), 0o644)
	var shown []string
	b.app.Notify = func(_, body string) { shown = append(shown, body) }
	b.must("prelaunch")
	if got := read(t, b.svFile("Main.lua")); got != "from a\n" {
		t.Fatalf("the newer one won: %q", got)
	}
	if len(shown) != 1 || !strings.Contains(shown[0], "Settings replaced by a newer copy from another machine: acct/de05d0472ebbabc9/account/Main.lua") {
		t.Fatalf("%v", shown)
	}
	kept, _ := filepath.Glob(filepath.Join(b.dir, "settings-backup", "*", "*account_Main.lua"))
	if len(kept) != 1 || read(t, kept[0]) != "from b\n" {
		t.Fatalf("what was replaced is kept: %v", kept)
	}
}

func TestHooksWithoutSyncOrWithTroubleStaySilent(t *testing.T) {
	w := newWorld(t, onePrefixOneClient) // no sync target
	w.must("postexit")
	contains(t, read(t, filepath.Join(w.dir, "postexit.log")), "updated=[] errors=[]")
	var shown []string
	w.app.Notify = func(_, body string) { shown = append(shown, body) }
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	os.MkdirAll(filepath.Join(w.dir, "remote"), 0o755)
	os.WriteFile(filepath.Join(w.dir, "remote", "p1.json"), []byte("junk"), 0o644)
	w.must("postexit")
	contains(t, read(t, filepath.Join(w.dir, "postexit.log")), "not JSON")
	if len(shown) != 1 || !strings.HasPrefix(shown[0], "Problem:") {
		t.Fatalf("%v", shown)
	}
	w.must("prelaunch")
	contains(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "not JSON")
	w.app.Paths.Config += ".none"
	w.must("postexit")
	contains(t, read(t, filepath.Join(w.dir, "postexit.log")), "no config")
	if code := w.run("postexit", "--bogus"); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestPostexitTimesOutAndRespectsTheLock(t *testing.T) {
	a, _, _ := syncedPair(t)
	a.app.Source = &slowSource{fakeSource: a.src}
	w := a
	w.must("postexit", "--timeout", "5")                                               // generous: a slow CI machine must not hit it
	contains(t, read(t, filepath.Join(w.dir, "postexit.log")), "updated=[] errors=[]") // a Dir transport does not wait for the network
	os.MkdirAll(w.dir, 0o755)
	f, _ := os.OpenFile(filepath.Join(w.dir, lock.Name), os.O_CREATE|os.O_WRONLY, 0o600)
	defer f.Close()
	lockFile(t, f)
	before := read(t, filepath.Join(w.dir, "postexit.log"))
	w.must("postexit")
	if read(t, filepath.Join(w.dir, "postexit.log")) != before {
		t.Fatal("a run that finds another one going does nothing")
	}
}

func TestSettingsErrorsInAHookAreReported(t *testing.T) {
	a, _, remote := syncedPair(t)
	os.WriteFile(a.svFile("Main.lua"), []byte("Main = {1}\n"), 0o644)
	os.MkdirAll(filepath.Join(remote, "p1.forever.settings.json"), 0o755) // a bundle that cannot be read
	a.must("postexit")
	contains(t, read(t, filepath.Join(a.dir, "postexit.log")), "settings (forever): ")
	os.WriteFile(a.app.Paths.State, []byte("{"), 0o644)
	a.must("postexit")
	a.must("prelaunch")
}

func TestHookInstallAndKeepingItIncludePostexitWhenSyncIsSet(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	game, _ := withLutris(w)
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	w.must("hook", "install", "--prefix", "p1")
	text := read(t, game)
	if got := lutris.GetPost(text); got != "/bin/ghwow postexit --timeout 60 --prefix p1" {
		t.Fatalf("%q", got)
	}
	w.must("hook", "status", "--prefix", "p1")
	contains(t, w.out.String(), "post-exit command:  /bin/ghwow postexit --timeout 60 --prefix p1   <- ghwow")
	os.WriteFile(game, []byte(lutris.UnsetPost(text)), 0o644)
	w.must("list", "--client", "solo") // every run puts it back
	if lutris.GetPost(read(t, game)) == "" {
		t.Fatal("the post-exit command is kept in step")
	}
	w.must("hook", "remove", "--prefix", "p1")
	if lutris.GetPost(read(t, game)) != "" {
		t.Fatal("removed with the hook")
	}
	w.must("hook", "status", "--prefix", "p1")
	contains(t, w.out.String(), "post-exit command:  (none)")
}

func TestNotifyHookOnlyWhenThereIsSomethingToSay(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	var shown []string
	w.app.Notify = func(_, body string) { shown = append(shown, body) }
	w.app.notifyHook(outcome{updated: []string{"a"}}, false)
	w.app.notifyHook(outcome{}, true)
	if shown != nil {
		t.Fatalf("%v", shown)
	}
	w.app.notifyHook(outcome{updated: []string{"a"}, notes: []string{"n"}, errors: []string{"e"}}, true)
	if len(shown) != 1 || shown[0] != "Updated: a\nn\nProblem: e" {
		t.Fatalf("%q", shown)
	}
	w.app.Notify = nil
	w.app.notifyHook(outcome{errors: []string{"e"}}, true)
}

func TestPrelaunchReleasesOnlyAlsoHoldsBackBranchAddonsFromTheList(t *testing.T) {
	a, b, remote := syncedPair(t)
	a.must("postexit")
	list := filepath.Join(remote, "p1.json")
	data, _ := os.ReadFile(list)
	data = []byte(strings.Replace(string(data), `"addons": [`, `"addons": [{"repo":"o/branchy","mode":"main"},`, 1))
	if !strings.Contains(string(data), "branchy") {
		t.Fatalf("the test edit did not apply: %s", data)
	}
	os.WriteFile(list, data, 0o644)
	b.src.sha["o/branchy"] = b.src.sha["o/main-addon"]
	b.src.tarballs["o/branchy"] = tarOf(t, map[string]string{"Branchy/Branchy.toc": "## Interface: 16001\n"})
	b.must("prelaunch", "--releases-only")
	for _, ad := range b.config().Prefixes[0].Addons {
		if ad.Repo == "o/branchy" {
			t.Fatal("a branch addon came in through the list although releases only was asked")
		}
	}
	contains(t, read(t, filepath.Join(b.dir, "prelaunch.log")), "branchy waits")
	b.must("prelaunch")
	found := false
	for _, ad := range b.config().Prefixes[0].Addons {
		found = found || ad.Repo == "o/branchy"
	}
	if !found {
		t.Fatal("a normal prelaunch takes it")
	}
}

func TestSettingsOfAddonsNotFromGitHubTravelToClientsThatHaveThem(t *testing.T) {
	a, b, _ := syncedPair(t)
	for _, w := range []*world{a, b} { // installed by hand, on both
		os.MkdirAll(filepath.Join(w.forever, "Handmade"), 0o755)
		os.WriteFile(filepath.Join(w.forever, "Handmade", "Handmade.toc"), []byte("## Title: H\n## SavedVariables: HandmadeDB\n"), 0o644)
	}
	os.MkdirAll(filepath.Join(a.forever, "OnlyHere"), 0o755) // on a only
	os.WriteFile(filepath.Join(a.forever, "OnlyHere", "OnlyHere.toc"), []byte("## Title: O\n"), 0o644)
	os.WriteFile(a.svFile("HandmadeDB.lua"), []byte("HandmadeDB = {1}\n"), 0o644)
	os.WriteFile(a.svFile("OnlyHere.lua"), []byte("OnlyHere = {2}\n"), 0o644)
	a.must("postexit")
	b.must("prelaunch")
	if got := read(t, b.svFile("HandmadeDB.lua")); got != "HandmadeDB = {1}\n" {
		t.Fatalf("settings by the name the .toc gives: %q", got)
	}
	if b.exists(b.svFile("OnlyHere.lua")) {
		t.Fatal("an addon that is not installed here gets no settings")
	}
	a.must("list")
	contains(t, a.out.String(), "not from GitHub", "Handmade", "OnlyHere")
	lacks(t, a.out.String(), "Blizzard")
}

func TestAPrefixWithAnotherNameJoinsTheListOfTheOtherComputer(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote")
	a := newWorld(t, onePrefixOneClient)
	a.must("sync", "setup", "--dir", remote)
	a.must("update")
	a.must("sync") // the list goes up as p1.json
	b := newWorld(t, strings.Replace(onePrefixOneClient, `name = "p1"`, `name = "q1"`, 1))
	b.must("sync", "setup", "--dir", remote)
	b.must("sync")
	contains(t, b.out.String(), "prefix q1 now shares the list p1")
	if text := read(t, b.app.Paths.Config); !strings.Contains(text, `sync_name = "p1"`) {
		t.Fatalf("%s", text)
	}
	if _, err := os.Stat(filepath.Join(remote, "q1.json")); err == nil {
		t.Fatal("it did not start a list of its own")
	}
	// the window does the same when it starts; there is nothing more to join then
	if told, err := b.app.JoinSync(context.Background()); err != nil || len(told) != 0 {
		t.Fatalf("%v %v", told, err)
	}
	// a computer that has not set up the sync has nothing to join
	c := newWorld(t, onePrefixOneClient)
	if told, err := c.app.JoinSync(context.Background()); err != nil || told != nil {
		t.Fatalf("%v %v", told, err)
	}
}

func TestAHookJoinsToo(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote")
	a := newWorld(t, onePrefixOneClient)
	a.must("sync", "setup", "--dir", remote)
	a.must("update")
	a.must("sync")
	b := newWorld(t, strings.Replace(onePrefixOneClient, `name = "p1"`, `name = "q1"`, 1))
	b.must("sync", "setup", "--dir", remote)
	b.must("prelaunch")
	if text := read(t, b.app.Paths.Config); !strings.Contains(text, `sync_name = "p1"`) {
		t.Fatalf("%s", text)
	}
	if b.out.Len() != 0 {
		t.Fatalf("a hook is silent: %q", b.out)
	}
}

func TestAStatusOrDryRunDoesNotJoinForReal(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote")
	a := newWorld(t, onePrefixOneClient)
	a.must("sync", "setup", "--dir", remote)
	a.must("update")
	a.must("sync")
	b := newWorld(t, strings.Replace(onePrefixOneClient, `name = "p1"`, `name = "q1"`, 1))
	b.must("sync", "setup", "--dir", remote)
	b.must("sync", "--dry-run")
	contains(t, b.out.String(), "prefix q1 would share the list p1")
	if text := read(t, b.app.Paths.Config); strings.Contains(text, "sync_name") {
		t.Fatalf("a dry run changed the config:\n%s", text)
	}
}
