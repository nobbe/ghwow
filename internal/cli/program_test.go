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
