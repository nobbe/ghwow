package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/state"
)

func TestRemoveClientAndAddItAgain(t *testing.T) {
	s := setupService(t)
	dir := wowClient(t, t.TempDir(), "_forever_")
	if err := s.AddClients([]string{dir}); err != nil {
		t.Fatal(err)
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	p := root.Prefixes[0]
	p.Addons = []config.Addon{{Repo: "o/a", Mode: "release"}}
	if err := config.Save(s.Paths.Config, root); err != nil {
		t.Fatal(err)
	}
	key := p.Name + "/forever"
	store := state.New(s.Paths.State)
	if err := store.SaveClient(key, map[string]state.Entry{"o/a": {Folders: []string{"A"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveClient("no/such"); err == nil {
		t.Error("a client that is not there")
	}
	if err := s.RemoveClient(key); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(s.Paths.Config); !errors.Is(err, config.ErrEmpty) || !s.NeedsSetup() {
		t.Fatalf("no client is left: %v", err)
	}
	if err := s.AddClients([]string{dir}); err != nil {
		t.Fatal(err)
	}
	back, err := config.Load(s.Paths.Config)
	if err != nil || len(back.Prefixes) != 1 || len(back.Prefixes[0].Addons) != 1 {
		t.Fatalf("the list comes back: %+v, %v", back, err)
	}
	if got, err := store.Client(key); err != nil || len(got) != 0 {
		t.Errorf("the folders are gone, so is the record: %v, %v", got, err)
	}
	if err := os.WriteFile(s.Paths.State, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.AddClients([]string{wowClient(t, filepath.Dir(s.Paths.State), "_retail_")}); err == nil {
		t.Error("a state that cannot be read is reported")
	}
}
