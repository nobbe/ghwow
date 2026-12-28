package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/discover"
)

func setupService(t *testing.T) *Service {
	dir := t.TempDir()
	return &Service{Paths: config.Paths{Config: filepath.Join(dir, "cfg", "addons.toml"), State: filepath.Join(dir, "state", "state.json")}}
}

func wowClient(t *testing.T, base, flavor string) string {
	d := filepath.Join(base, "pfx", "drive_c", "Program Files (x86)", "World of Warcraft", flavor)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNeedsSetupUntilThereIsAClient(t *testing.T) {
	s := setupService(t)
	if !s.NeedsSetup() {
		t.Error("no config at all")
	}
	os.MkdirAll(filepath.Dir(s.Paths.Config), 0o755)
	config.Save(s.Paths.Config, &config.Root{Prefixes: []*config.Prefix{{Name: "p"}}})
	if !s.NeedsSetup() {
		t.Error("a prefix without a client")
	}
	os.WriteFile(s.Paths.Config, []byte("not [ toml"), 0o644)
	if s.NeedsSetup() {
		t.Error("a broken config is for the user to fix, not to start over")
	}
	config.Save(s.Paths.Config, &config.Root{Prefixes: []*config.Prefix{{Name: "p", Clients: []*config.Client{{Name: "c", AddonsDir: "/x"}}}}})
	if s.NeedsSetup() {
		t.Error("there is a client")
	}
}

func TestAddClientsMakesTheConfigAndTakesThreeKindsOfPath(t *testing.T) {
	s := setupService(t)
	base := t.TempDir()
	retail := wowClient(t, base, "_retail_")
	forever := wowClient(t, base, "_forever_")
	classic := wowClient(t, base, "_classic_")
	err := s.AddClients([]string{
		filepath.Join(retail, "Interface", "AddOns"), // the AddOns folder itself (the game has not made it)
		filepath.Join(forever, "Interface"),          // the folder above it
		classic,                                      // the client's own folder
	})
	if err != nil {
		t.Fatal(err)
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil || len(root.Prefixes) != 1 || len(root.Prefixes[0].Clients) != 3 {
		t.Fatalf("%+v %v", root, err)
	}
	for _, c := range root.Prefixes[0].Clients {
		if st, err := os.Stat(c.AddonsDir); err != nil || !st.IsDir() || filepath.Base(c.AddonsDir) != "AddOns" {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if s.NeedsSetup() {
		t.Error("still needs setup")
	}
	// the same folder twice is refused and changes nothing
	if err := s.AddClients([]string{retail}); err == nil || !strings.Contains(err.Error(), "already configured") {
		t.Errorf("%v", err)
	}
}

func TestAddClientsRefusesAPathThatIsNotAClient(t *testing.T) {
	s := setupService(t)
	home := t.TempDir()
	for _, bad := range []string{home, filepath.Join(home, "missing", "Interface", "AddOns"), filepath.Join(home, "Documents")} {
		if err := s.AddClients([]string{bad}); err == nil || !strings.Contains(err.Error(), "not a WoW client folder") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if _, err := os.Stat(s.Paths.Config); err == nil {
		t.Error("a config was written for nothing")
	}
}

func TestAddClientsCannotMakeTheFolderOrReadABrokenConfig(t *testing.T) {
	s := setupService(t)
	base := t.TempDir()
	c := wowClient(t, base, "_retail_")
	os.WriteFile(filepath.Join(c, "Interface"), []byte("a file"), 0o644) // Interface is a file: AddOns cannot be made
	if err := s.AddClients([]string{c}); err == nil {
		t.Error("a folder that cannot be made was accepted")
	}
	os.MkdirAll(filepath.Dir(s.Paths.Config), 0o755)
	os.WriteFile(s.Paths.Config, []byte("not [ toml"), 0o644)
	if err := s.AddClients([]string{wowClient(t, base, "_forever_")}); err == nil {
		t.Error("a broken config was overwritten")
	}
}

func TestFindClientsLooksUnderHome(t *testing.T) {
	old := systemEnv
	t.Cleanup(func() { systemEnv = old })
	systemEnv = func() discover.Env {
		env := old()
		env.Running, env.Prefixes = nil, nil // not the game that happens to run here
		return env
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	d := filepath.Join(home, "Games", "bnet", "drive_c", "Program Files (x86)", "World of Warcraft", "_forever_", "Interface", "AddOns")
	os.MkdirAll(d, 0o755)
	got := setupService(t).FindClients()
	if len(got) != 1 || got[0].AddonsDir != d || got[0].Name != "forever" {
		t.Fatalf("%+v", got)
	}
}

func TestAddClientsKeepsTheSyncOfAConfigWithoutClients(t *testing.T) {
	s := setupService(t)
	os.MkdirAll(filepath.Dir(s.Paths.Config), 0o755)
	os.WriteFile(s.Paths.Config, []byte("[sync]\nrepo = \"me/cfg\"\n"), 0o644)
	if !s.NeedsSetup() {
		t.Fatal("a config with only [sync] needs a client")
	}
	if err := s.AddClients([]string{wowClient(t, t.TempDir(), "_retail_")}); err != nil {
		t.Fatal(err)
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil || root.Sync.Repo != "me/cfg" {
		t.Fatalf("%+v %v", root, err)
	}
}
