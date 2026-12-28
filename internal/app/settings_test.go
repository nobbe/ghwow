package app

import (
	"os"
	"strings"
	"testing"
)

func TestSettingsAreReadAndChanged(t *testing.T) {
	e := newEnv(t)
	st, err := e.s.Settings()
	if err != nil || st.Sync != "" || st.AutoUpdate {
		t.Fatalf("%+v %v", st, err)
	}
	if err := e.s.SetSyncSettings(false); err == nil {
		t.Fatal("there is no sync to change")
	}
	text, _ := os.ReadFile(e.s.Paths.Config)
	os.WriteFile(e.s.Paths.Config, append([]byte("[sync]\nrepo = \"o/cfg\"\n\n"), text...), 0o644)
	if st, _ = e.s.Settings(); st.Sync != "o/cfg" || !st.SyncSettings {
		t.Fatalf("settings are synced unless said otherwise: %+v", st)
	}
	if err := e.s.SetSyncSettings(false); err != nil {
		t.Fatal(err)
	}
	if st, _ = e.s.Settings(); st.SyncSettings {
		t.Fatal("turned off")
	}
	if b, _ := os.ReadFile(e.s.Paths.Config); !strings.Contains(string(b), "settings = false") || !strings.Contains(string(b), "forever") {
		t.Fatalf("the rest of the config stays:\n%s", b)
	}
	if err := e.s.SetSyncSettings(true); err != nil {
		t.Fatal(err)
	}
	if st, _ = e.s.Settings(); !st.SyncSettings {
		t.Fatal("turned on again")
	}
}

func TestAutoUpdateKeepsTheChosenClient(t *testing.T) {
	e := newEnv(t)
	if err := e.s.Remember("p/forever"); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SetAutoUpdate(true); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.s.Settings(); !st.AutoUpdate {
		t.Fatal("on")
	}
	cs, _ := e.s.Clients()
	if got := e.s.Choose(cs); got != "p/forever" {
		t.Fatalf("the choice survived: %q", got)
	}
	if err := e.s.Remember("p/other"); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.s.Settings(); !st.AutoUpdate {
		t.Fatal("choosing a client does not turn it off")
	}
	e.s.SetAutoUpdate(false)
	if st, _ := e.s.Settings(); st.AutoUpdate {
		t.Fatal("off")
	}
}

func TestSettingsNeedTheConfig(t *testing.T) {
	e := newEnv(t)
	e.s.Paths.Config += ".missing"
	if _, err := e.s.Settings(); err == nil {
		t.Fatal("no config")
	}
	if err := e.s.SetSyncSettings(true); err == nil {
		t.Fatal("no config")
	}
}

func TestSettingsShowAFolderSync(t *testing.T) {
	e := newEnv(t)
	text, _ := os.ReadFile(e.s.Paths.Config)
	os.WriteFile(e.s.Paths.Config, append([]byte("[sync]\ndir = \"/srv/cfg\"\n\n"), text...), 0o644)
	if st, err := e.s.Settings(); err != nil || st.Sync != "/srv/cfg" {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestUpdateOnLaunchIsOnUnlessTurnedOff(t *testing.T) {
	e := newEnv(t)
	if st, _ := e.s.Settings(); !st.UpdateOnLaunch {
		t.Fatal("what ghwow always did: update")
	}
	if err := e.s.SetUpdateOnLaunch(false); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.s.Settings(); st.UpdateOnLaunch {
		t.Fatal("off")
	}
	e.s.SetUpdateOnLaunch(true)
	if st, _ := e.s.Settings(); !st.UpdateOnLaunch {
		t.Fatal("on again")
	}
}
