package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/prefs"
)

func (w *world) prefsPath() string { return prefs.Path(w.app.Paths.State) }

func TestProgramSettingsTravelWithTheSync(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	remote := filepath.Join(w.dir, "remote")
	w.must("sync", "setup", "--dir", remote)
	if err := prefs.Save(w.prefsPath(), prefs.Prefs{Client: "p1/forever", Shared: prefs.Shared{AutoUpdate: true}}); err != nil {
		t.Fatal(err)
	}
	w.must("sync", "status")
	contains(t, w.out.String(), "program settings: would be pushed")
	if _, err := os.Stat(filepath.Join(remote, "ghwow.program.json")); err == nil {
		t.Fatal("status changes nothing")
	}
	w.out.Reset()
	w.must("sync")
	contains(t, w.out.String(), "program settings: pushed")
	b, _ := os.ReadFile(filepath.Join(remote, "ghwow.program.json"))
	contains(t, string(b), `"auto_update": true`)
	w.out.Reset()
	w.must("sync")
	if strings.Contains(w.out.String(), "program settings") {
		t.Fatalf("nothing to say when in step: %s", w.out.String())
	}

	// another machine turned it off: a pull takes it, and this machine's chosen client stays
	os.WriteFile(filepath.Join(remote, "ghwow.program.json"), []byte("{\"auto_update\": false}\n"), 0o644)
	w.out.Reset()
	w.must("sync", "status")
	contains(t, w.out.String(), "program settings: would be pulled")
	if !prefs.Load(w.prefsPath()).AutoUpdate {
		t.Fatal("status changes nothing here either")
	}
	w.out.Reset()
	w.must("sync", "pull")
	contains(t, w.out.String(), "program settings: pulled")
	got := prefs.Load(w.prefsPath())
	if got.AutoUpdate || got.Client != "p1/forever" {
		t.Fatalf("taken, and the client is this machine's own: %+v", got)
	}
}

func TestHooksSyncTheProgramSettingsToo(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	remote := filepath.Join(w.dir, "remote")
	w.must("sync", "setup", "--dir", remote)
	prefs.Save(w.prefsPath(), prefs.Prefs{Shared: prefs.Shared{AutoUpdate: true}})
	w.must("postexit")
	b, _ := os.ReadFile(filepath.Join(remote, "ghwow.program.json"))
	contains(t, string(b), `"auto_update": true`)
	// a damaged file is reported, not fatal for the hook
	os.WriteFile(filepath.Join(remote, "ghwow.program.json"), []byte("{nope"), 0o644)
	if w.run("sync") == 0 {
		t.Fatal("the sync command fails on a damaged file")
	}
}

func TestPrelaunchLeavesTheAddonsAloneWhenTheSettingIsOff(t *testing.T) {
	a, b, remote := syncedPair(t)
	a.src.release["o/new"] = a.src.release["o/rel-addon"]
	b.src.release["o/new"] = b.src.release["o/rel-addon"]
	a.must("add", "o/new")
	a.must("postexit")
	os.WriteFile(a.svFile("Main.lua"), []byte("Main = {7}\n"), 0o644)
	a.must("postexit")
	// the other machine has turned the setting off, and says so in the sync target
	os.WriteFile(filepath.Join(remote, "ghwow.program.json"), []byte("{\"auto_update\": true, \"skip_launch_update\": true}\n"), 0o644)
	b.must("prelaunch") // the setting is read before the work, so this run still updates; it brings the setting down
	if got := prefs.Load(b.prefsPath()); !got.SkipLaunchUpdate || !got.AutoUpdate {
		t.Fatalf("the settings came down: %+v", got)
	}
	a.src.release["o/later"] = a.src.release["o/rel-addon"]
	b.src.release["o/later"] = b.src.release["o/rel-addon"]
	a.must("add", "o/later")
	a.must("postexit")
	b.must("prelaunch")
	for _, ad := range b.config().Prefixes[0].Addons {
		if ad.Repo == "o/later" {
			t.Fatal("no new addon is installed while the setting is off")
		}
	}
	contains(t, read(t, filepath.Join(b.dir, "prelaunch.log")), "forever settings")
	if err := prefs.Save(b.prefsPath(), prefs.Prefs{}); err != nil {
		t.Fatal(err)
	}
	b.must("prelaunch")
	found := false
	for _, ad := range b.config().Prefixes[0].Addons {
		found = found || ad.Repo == "o/later"
	}
	if !found {
		t.Fatal("with the setting on, it is taken")
	}
}

func TestPrelaunchWithTheSettingOffReportsAProblemWithTheSyncTarget(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("sync", "setup", "--dir", filepath.Join(w.dir, "remote"))
	prefs.Save(w.prefsPath(), prefs.Prefs{Shared: prefs.Shared{SkipLaunchUpdate: true}})
	os.MkdirAll(filepath.Join(w.dir, "remote"), 0o755)
	os.WriteFile(filepath.Join(w.dir, "remote", "ghwow.program.json"), []byte("{nope"), 0o644)
	w.must("prelaunch")
	contains(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "program settings")
}
