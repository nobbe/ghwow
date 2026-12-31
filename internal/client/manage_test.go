package client

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/state"
	"ghwow/internal/syncer"
)

func TestRemoveKeepsTheAddonListForLater(t *testing.T) {
	_, addons := install(t, "_forever_")
	dir := t.TempDir()
	conf := filepath.Join(dir, "addons.toml")
	store := state.New(filepath.Join(dir, "state.json"))
	root := &config.Root{Prefixes: []*config.Prefix{{
		Name:    "battlenet",
		Clients: []*config.Client{{Name: "forever", AddonsDir: addons}},
		Addons:  []config.Addon{{Repo: "o/a", Mode: "release"}},
	}}}
	if err := config.Save(conf, root); err != nil {
		t.Fatal(err)
	}
	if err := Remove(conf, store, "battlenet/forever"); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(conf)
	if !errors.Is(err, config.ErrEmpty) || got == nil || len(got.Idle) != 1 || len(got.Idle[0].Addons) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	base, err := store.SettingsBase("battlenet/forever")
	if err != nil || base[syncer.Restore] == "" {
		t.Fatalf("base %v, %v", base, err)
	}
	// added again: the prefix comes back with its list
	if err := config.AddClient(got, "battlenet", &config.Client{Name: "forever", AddonsDir: addons}); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(conf, got); err != nil {
		t.Fatal(err)
	}
	back, err := config.Load(conf)
	if err != nil || len(back.Idle) != 0 || len(back.Prefixes) != 1 || len(back.Prefixes[0].Addons) != 1 {
		t.Fatalf("got %+v, %v", back, err)
	}
}

func TestForgetOnlyWhatIsNotThere(t *testing.T) {
	addons := t.TempDir()
	if err := os.Mkdir(filepath.Join(addons, "Here"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := state.New(filepath.Join(t.TempDir(), "state.json"))
	err := store.SaveClient("p/c", map[string]state.Entry{"o/here": {Folders: []string{"Here"}}, "o/gone": {Folders: []string{"Gone"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := Forget(store, "p/c", addons); err != nil {
		t.Fatal(err)
	}
	got, err := store.Client("p/c")
	if _, here := got["o/here"]; err != nil || !here || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestRemoveReportsWhatItCannotRead(t *testing.T) {
	_, addons := install(t, "_forever_")
	dir := t.TempDir()
	conf := filepath.Join(dir, "addons.toml")
	broken := filepath.Join(dir, "state.json")
	put(t, broken, "broken")
	store := state.New(broken)
	if err := Remove(conf, store, "p/forever"); err == nil {
		t.Error("no config")
	}
	root := &config.Root{Prefixes: []*config.Prefix{{Name: "p", Clients: []*config.Client{{Name: "forever", AddonsDir: addons}}}}}
	if err := config.Save(conf, root); err != nil {
		t.Fatal(err)
	}
	if err := Remove(conf, store, "p/other"); err == nil {
		t.Error("no such client")
	}
	if err := Remove(conf, store, "p/forever"); err == nil {
		t.Error("the state cannot be written")
	}
	if err := Forget(store, "p/forever", addons); err == nil {
		t.Error("the state cannot be read")
	}
}
