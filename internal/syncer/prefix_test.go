package syncer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/state"
)

func TestTwoPrefixesWithOneSyncNameShareTheList(t *testing.T) {
	tr := &Dir{Path: t.TempDir()}
	a := &config.Prefix{Name: "battlenet", Addons: []config.Addon{{Repo: "o/a", Mode: "release"}}}
	res, err := List(context.Background(), tr, state.New(filepath.Join(t.TempDir(), "s.json")), a, nil, Options{Host: "h"})
	if err != nil || res.File != "battlenet.json" {
		t.Fatalf("%+v %v", res, err)
	}
	b := &config.Prefix{Name: "default", SyncName: "battlenet"}
	res, err = List(context.Background(), tr, state.New(filepath.Join(t.TempDir(), "s2.json")), b, nil, Options{Host: "h", Action: Pull})
	if err != nil || res.File != "battlenet.json" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestJoinTakesTheOneListThatNoPrefixOfThisComputerUses(t *testing.T) {
	dir := t.TempDir()
	tr := &Dir{Path: dir}
	put := func(names ...string) {
		for _, n := range names {
			os.WriteFile(filepath.Join(dir, n), []byte("{}"), 0o644)
		}
	}
	mine := &config.Prefix{Name: "default"}
	all := []*config.Prefix{mine}
	ctx := context.Background()
	if got, err := Join(ctx, tr, mine, all); got != "" || err != nil {
		t.Fatalf("nothing there: %q %v", got, err)
	}
	// other files that ghwow keeps there are not lists
	put("ghwow.program.json", "battlenet.forever.settings.json", "README.md", "notes.txt")
	if got, _ := Join(ctx, tr, mine, all); got != "" {
		t.Fatalf("not lists: %q", got)
	}
	put("battlenet.json")
	if got, err := Join(ctx, tr, mine, all); got != "battlenet" || err != nil {
		t.Fatalf("%q %v", got, err)
	}
	// several to choose from: nobody guesses
	put("other.json")
	if got, _ := Join(ctx, tr, mine, all); got != "" {
		t.Fatalf("two lists: %q", got)
	}
	// one of them is used by another prefix of this computer already
	all = append(all, &config.Prefix{Name: "other"})
	if got, _ := Join(ctx, tr, mine, all); got != "battlenet" {
		t.Fatalf("%q", got)
	}
	// a prefix that has a list of its own, or says what to share, is left alone
	put("default.json")
	if got, _ := Join(ctx, tr, mine, all); got != "" {
		t.Fatalf("own list: %q", got)
	}
	if got, _ := Join(ctx, tr, &config.Prefix{Name: "x", SyncName: "y"}, all); got != "" {
		t.Fatalf("says it: %q", got)
	}
	if got, err := Join(ctx, &Dir{Path: filepath.Join(dir, "nope")}, &config.Prefix{Name: "z"}, all); got != "" || err == nil {
		t.Fatalf("a folder that cannot be read: %q %v", got, err)
	}
}

type listingFiles struct {
	*fakeFiles
	names []string
}

func (l listingFiles) ListFiles(context.Context, string, string) ([]string, error) {
	return l.names, nil
}

func TestRepoListsFilesOnlyIfGitHubCan(t *testing.T) {
	plain := &Repo{Files: &fakeFiles{}, Name: "o/cfg"}
	if names, err := plain.Names(context.Background()); names != nil || err != nil {
		t.Fatalf("%v %v", names, err)
	}
	r := &Repo{Files: listingFiles{&fakeFiles{}, []string{"battlenet.json"}}, Name: "o/cfg"}
	if names, err := r.Names(context.Background()); err != nil || len(names) != 1 {
		t.Fatalf("%v %v", names, err)
	}
	if got, _ := Join(context.Background(), r, &config.Prefix{Name: "default"}, nil); got != "battlenet" {
		t.Fatalf("%q", got)
	}
}
