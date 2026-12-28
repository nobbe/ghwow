package app

import (
	"os"
	"path/filepath"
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

func TestAccountsAreChosenForAClientWithSeveral(t *testing.T) {
	e := newEnv(t)
	wtf := filepath.Join(wtfOf(filepath.Join(e.dir, "f")), "Account")
	for _, d := range []string{"101#1", "MYREF", "SavedVariables"} {
		os.MkdirAll(filepath.Join(wtf, d), 0o755)
	}
	st, err := e.s.Settings()
	// the two clients of the test share one folder tree, so both have the choice
	if err != nil || len(st.Accounts) != 2 || st.Accounts[0].Client != "p/forever" || len(st.Accounts[0].Folders) != 2 || st.Accounts[0].Chosen != "" {
		t.Fatalf("%+v %v", st.Accounts, err)
	}
	if err := e.s.SetAccount("p/forever", "MYREF"); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.s.Settings(); st.Accounts[0].Chosen != "MYREF" || st.Accounts[1].Chosen != "" {
		t.Fatalf("%+v", st.Accounts)
	}
	for _, bad := range []string{"", "nope", "../x", "SavedVariables"} {
		if err := e.s.SetAccount("p/forever", bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if err := e.s.SetAccount("p/none", "MYREF"); err == nil {
		t.Error("no such client")
	}
	// one account folder: nothing to choose
	os.RemoveAll(filepath.Join(wtf, "MYREF"))
	if st, _ := e.s.Settings(); len(st.Accounts) != 0 {
		t.Errorf("%+v", st.Accounts)
	}
}
