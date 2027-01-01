package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ghwow/internal/github"
)

// modFinder is GitHub's code search with .toc files that need an addon.
type modFinder struct {
	*finder
	hits    []github.CodeHit
	codeErr error
}

func (m *modFinder) SearchCode(context.Context, string) ([]github.CodeHit, error) {
	return m.hits, m.codeErr
}

func (m *modFinder) RawFile(_ context.Context, r, p, b string) ([]byte, error) {
	if r == "o/new" || r == "o/a" {
		return []byte("## Interface: 16001\n## RequiredDeps: Bee\n"), nil
	}
	return m.finder.RawFile(context.Background(), r, p, b)
}

func modulesEnv(t *testing.T) (*env, *modFinder) {
	e := newEnv(t)
	e.finding()
	m := &modFinder{finder: &finder{stars: map[string]int{"o/new": 40, "o/a": 9}},
		hits: []github.CodeHit{{Repo: "o/a", Path: "A/A.toc"}, {Repo: "o/new", Path: "New/New.toc"}, {Repo: "o/b", Path: "B/B.toc"}}}
	e.s.Finder = m
	return e, m
}

func TestModulesFindsWhatNeedsTheAddonAndMarksWhatIsInstalled(t *testing.T) {
	e, _ := modulesEnv(t)
	res, err := e.s.Modules(context.Background(), "p/forever", Row{Repo: "o/b", Folders: []string{"Bee", "Bee_Core", "Bee_Options_Long"}})
	if err != nil || res.Note != "" {
		t.Fatalf("%v %q", err, res.Note)
	}
	if len(res.Found) != 2 || res.Found[0].Repo != "o/new" || res.Found[0].Installed || res.Found[1].Repo != "o/a" || !res.Found[1].Installed {
		t.Fatalf("the most starred first, the one on the list marked: %+v", res.Found)
	}
	if !res.Found[0].Starred {
		t.Fatal("starred marks come along")
	}
}

func TestModulesSaysWhyItCouldNotSearch(t *testing.T) {
	e, m := modulesEnv(t)
	m.codeErr = &github.APIError{Status: 401}
	res, err := e.s.Modules(context.Background(), "p/forever", Row{Repo: "o/b", Folders: []string{"Bee"}})
	if err != nil || !strings.Contains(res.Note, "logged in") || len(res.Found) != 0 {
		t.Fatalf("a missing login is told in words, not an error: %v %+v", err, res)
	}
	m.codeErr = &github.APIError{Status: 403, Limited: true}
	res, err = e.s.Modules(context.Background(), "p/forever", Row{Repo: "o/b", Folders: []string{"Bee"}})
	if err != nil || res.Note != limitNote {
		t.Fatalf("a used up quota is not a missing login: %v %q", err, res.Note)
	}
	m.codeErr = errors.New("boom")
	if _, err := e.s.Modules(context.Background(), "p/forever", Row{Repo: "o/b", Folders: []string{"Bee"}}); err == nil {
		t.Fatal("another failure is an error when nothing could be searched")
	}
}

func TestModulesKeepsWhatWorkedWhenOneFolderFails(t *testing.T) {
	e, m := modulesEnv(t)
	calls := 0
	e.s.Finder = &flaky{modFinder: m, fail: func() bool { calls++; return calls == 2 }}
	res, err := e.s.Modules(context.Background(), "p/forever", Row{Repo: "o/b", Folders: []string{"Bee", "Bee_Core"}})
	if err != nil || !strings.Contains(res.Note, "Not every folder") || len(res.Found) != 2 || res.Complete {
		t.Fatalf("%v %+v", err, res)
	}
}

// flaky fails some of the code searches.
type flaky struct {
	*modFinder
	fail func() bool
}

func (f *flaky) SearchCode(ctx context.Context, q string) ([]github.CodeHit, error) {
	if f.fail() {
		return nil, errors.New("boom")
	}
	return f.modFinder.SearchCode(ctx, q)
}

func TestModulesAsksOnlyAboutAnAddonFromGitHubWithFolders(t *testing.T) {
	e, _ := modulesEnv(t)
	for name, r := range map[string]Row{"local": {Repo: "X", Local: true, Folders: []string{"X"}}, "no folders": {Repo: "o/b"}} {
		if _, err := e.s.Modules(context.Background(), "p/forever", r); err == nil {
			t.Fatalf("%s", name)
		}
	}
	e.s.Finder = nil
	if _, err := e.s.Modules(context.Background(), "p/forever", Row{Repo: "o/b", Folders: []string{"Bee"}}); !errors.Is(err, errNoFinder) {
		t.Fatalf("%v", err)
	}
	e, _ = modulesEnv(t)
	if _, err := e.s.Modules(context.Background(), "p/none", Row{Repo: "o/b", Folders: []string{"Bee"}}); err == nil {
		t.Fatal("a client that is not in the config")
	}
	if got := moduleFolderList([]string{"Long_Name", "Bee", "Mid_Name", "B2", "Other_Name"}); strings.Join(got, ",") != "B2,Bee,Mid_Name,Long_Name" {
		t.Fatalf("the shortest names, at most four: %v", got)
	}
}

func TestModuleCountIsRememberedAndLeavesOutWhatIsInstalled(t *testing.T) {
	e, m := modulesEnv(t)
	e.s.Paths.Cache = t.TempDir()
	row := Row{Repo: "o/b", Folders: []string{"Bee"}}
	count := func() (int, error) { return e.s.ModuleCount(context.Background(), "p/forever", row) }

	m.codeErr = &github.APIError{Status: 401}
	if _, err := count(); err == nil || !strings.Contains(err.Error(), "logged in") {
		t.Fatalf("a search that could not be made is not \"none\": %v", err)
	}
	m.codeErr = errors.New("boom")
	if _, err := count(); err == nil {
		t.Fatal("nor is a failed one")
	}
	m.codeErr = nil
	if n, err := count(); err != nil || n != 1 { // o/new; o/a is on the list
		t.Fatalf("%d %v", n, err)
	}
	m.codeErr = errors.New("not to be asked again")
	if n, err := count(); err != nil || n != 1 {
		t.Fatalf("remembered: %d %v", n, err)
	}
	if _, err := e.s.ModuleCount(context.Background(), "p/forever", Row{Repo: "o/b", Local: true}); err == nil {
		t.Fatal("an addon that is not from GitHub")
	}
}
