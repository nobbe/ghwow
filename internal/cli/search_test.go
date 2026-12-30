package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ghwow/internal/github"
)

// fakeFind is GitHub's search with a few repositories.
type fakeFind struct {
	repos   []github.Repo
	calls   int
	failAll error
}

func (f *fakeFind) SearchRepos(context.Context, string, int, bool) ([]github.Repo, error) {
	f.calls++
	return f.repos, f.failAll
}
func (f *fakeFind) SearchCode(context.Context, string) ([]github.CodeHit, error) {
	return nil, errors.New("code search needs a login")
}
func (f *fakeFind) GetRepo(context.Context, string) (github.Repo, error) {
	return github.Repo{}, errBoom
}
func (f *fakeFind) Tree(_ context.Context, repo, _ string) ([]github.TreeEntry, error) {
	name := repo[strings.Index(repo, "/")+1:]
	name = strings.ToUpper(name[:1]) + name[1:]
	return []github.TreeEntry{{Path: name + "/" + name + ".toc", Type: "blob"}}, nil
}
func (f *fakeFind) RawFile(_ context.Context, repo, _, _ string) ([]byte, error) {
	if repo == "o/nope" {
		return []byte("## Interface: 11508\n"), nil
	}
	return []byte("## Interface: 16001\n"), nil
}
func (f *fakeFind) LatestRelease(context.Context, string) (github.Release, error) {
	return github.Release{}, &github.APIError{Status: 404}
}

type fakeStars struct {
	starred map[string]bool
	err     error
	listErr error
}

func (f *fakeStars) Starred(context.Context, int) (map[string]bool, error) {
	return f.starred, f.listErr
}
func (f *fakeStars) Star(_ context.Context, r string) error {
	if f.err == nil {
		f.starred[strings.ToLower(r)] = true
	}
	return f.err
}
func (f *fakeStars) Unstar(_ context.Context, r string) error {
	if f.err == nil {
		delete(f.starred, strings.ToLower(r))
	}
	return f.err
}

func searchWorld(t *testing.T) (*world, *fakeFind, *fakeStars) {
	w := newWorld(t, onePrefixOneClient)
	w.app.Paths.Cache = t.TempDir()
	f := &fakeFind{repos: []github.Repo{
		{FullName: "o/found", Name: "found", DefaultBranch: "main", Stars: 120, Description: "A fine addon", Language: "Lua"},
		{FullName: "o/nope", Name: "nope", DefaultBranch: "main", Stars: 3, Description: "wow addon for an old client"},
		{FullName: "o/rel-addon", Name: "rel-addon", DefaultBranch: "main", Stars: 7, Description: "wow addon", Archived: true},
	}}
	s := &fakeStars{starred: map[string]bool{"o/found": true}}
	w.app.Search, w.app.Stars = f, s
	w.src.sha["o/found"] = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	w.src.tarballs["o/found"] = tarOf(t, map[string]string{"Found/Found.toc": toc, "Found/f.lua": "f"})
	return w, f, s
}

func TestSearchListsWhatFitsWithStars(t *testing.T) {
	w, _, _ := searchWorld(t)
	w.must("search", "fine")
	out := w.out.String()
	contains(t, out, "stars", "o/found", " 120★", "ok 16001", "A fine addon", "[installed]", "  7☆")
	if strings.Contains(out, "o/nope") {
		t.Fatalf("what does not fit is left out:\n%s", out)
	}
	w.must("search", "fine", "--show-all", "--interface", "11508")
	contains(t, w.out.String(), "o/nope", "ok 11508")
}

func TestSearchWithoutStarsOrResults(t *testing.T) {
	w, f, s := searchWorld(t)
	s.listErr = errors.New("no login")
	w.must("search", "fine")
	if strings.ContainsAny(w.out.String(), "★☆") {
		t.Fatal("no marks when the stars cannot be read")
	}
	w.app.Stars = nil
	w.must("search", "fine", "--refresh")
	f.repos = nil
	w.must("search", "nothing", "--refresh")
	contains(t, w.out.String(), "no repositories found")
	f.repos = []github.Repo{{FullName: "o/nope", Name: "nope", DefaultBranch: "main", Description: "wow addon"}}
	w.must("search", "old", "--refresh")
	contains(t, w.out.String(), "none with a .toc for Interface 16001")
}

func TestSearchInstallsTheChosenOnes(t *testing.T) {
	w, _, _ := searchWorld(t)
	w.must("search", "fine", "--install", "1")
	if !w.exists(w.forever + "/Found") {
		t.Fatalf("installed: %s | %s", w.out, w.errW)
	}
	found := false
	for _, ad := range w.config().Prefixes[0].Addons {
		found = found || (ad.Repo == "o/found" && ad.Mode == "main")
	}
	if !found {
		t.Fatal("it is on the list")
	}
	w.must("search", "fine", "--install", "1,2")
	contains(t, w.errW.String(), "o/found: already added", "o/rel-addon: already added")
	if code := w.run("search", "fine", "--install", "9"); code != 2 {
		t.Fatalf("a number that is not in the list: %d", code)
	}
	if code := w.run("search", "fine", "--install", "x"); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestSearchSkipsWhatDoesNotFitAndReportsFailedInstalls(t *testing.T) {
	w, _, _ := searchWorld(t)
	w.must("search", "fine", "--show-all", "--interface", "11508", "--install", "1")
	contains(t, w.errW.String(), "o/found: no .toc for Interface 11508, skipping")
	delete(w.src.tarballs, "o/found")
	w.must("search", "fine", "--install", "1", "--refresh", "--interface", "16001")
	contains(t, w.errW.String(), "o/found")
}

func TestSearchErrors(t *testing.T) {
	w, f, _ := searchWorld(t)
	if code := w.run("search"); code != 2 {
		t.Fatalf("nothing to look for: %d", code)
	}
	w.must("search", "owner:Someone")
	f.failAll = errBoom
	if code := w.run("search", "x", "--refresh"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	w.app.Search = nil
	if code := w.run("search", "x"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if code := w.run("search", "x", "--client", "nope"); code != 1 && code != 2 {
		t.Fatalf("exit %d", code)
	}
	if code := w.run("search", "--bogus"); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestSearchNeedsAClientThatCanBeSearchedFor(t *testing.T) {
	w, _, _ := searchWorld(t)
	w2 := newWorld(t, `
[[prefix]]
name = "p1"
[[prefix.client]]
name = "forever"
addons_dir = "@FOREVER@"
`)
	w2.app.Search = w.app.Search
	if code := w2.run("search", "fine"); code != 1 {
		t.Fatalf("a client with no Interface number: %d", code)
	}
	w2.must("search", "fine", "--interface", "16001")
}

func TestStarAndUnstar(t *testing.T) {
	w, _, s := searchWorld(t)
	w.must("star", "o/new", "https://github.com/O/Other")
	contains(t, w.out.String(), "starred o/new", "starred O/Other")
	if !s.starred["o/new"] || !s.starred["o/other"] {
		t.Fatalf("%v", s.starred)
	}
	w.must("unstar", "o/new")
	contains(t, w.out.String(), "unstarred o/new")
	if s.starred["o/new"] {
		t.Fatal("the star is gone")
	}
	s.err = &github.APIError{Status: 403, Message: "Resource not accessible"}
	if code := w.run("star", "o/x", "o/y"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "public_repo", "2 of 2 could not be done")
	s.err = errBoom
	w.run("star", "o/x")
	if strings.Contains(w.errW.String(), "public_repo") {
		t.Fatal("the hint is for refusals only")
	}
	for _, args := range [][]string{{"star"}, {"star", "bad"}, {"unstar", "--bogus"}} {
		if code := w.run(args...); code != 2 {
			t.Fatalf("%v: %d", args, code)
		}
	}
	w.app.Stars = nil
	if code := w.run("star", "o/x"); code != 1 {
		t.Fatalf("exit %d", code)
	}
}

func TestInstallByNameAndCleanText(t *testing.T) {
	w, f, _ := searchWorld(t)
	w.must("search", "fine", "--install", "O/FOUND")
	contains(t, w.out.String(), "installing #1 o/found")
	if !w.exists(w.forever + "/Found") {
		t.Fatal("installed by name")
	}
	if code := w.run("search", "fine", "--install", "o/not-in-the-list"); code != 2 {
		t.Fatalf("a name that is not a result: %d", code)
	}
	// text from GitHub cannot write on the terminal
	f.repos[0].Description = "nice\x1b]0;owned\x07 addon\r\nnext\u202eline"
	w.must("search", "fine", "--refresh")
	if strings.ContainsAny(w.out.String(), "\x1b\x07\r\u202e") || !strings.Contains(w.out.String(), "nice]0;owned addonnextline") {
		t.Fatalf("%q", w.out.String())
	}
	if clean("a b\tc") != "a bc" {
		t.Fatal(clean("a b\tc"))
	}
}

// modulesFind is a GitHub whose code search finds a .toc that needs the addon Bee.
type modulesFind struct {
	*fakeFind
	codeErr error
	hits    []github.CodeHit
}

func (m *modulesFind) SearchCode(context.Context, string) ([]github.CodeHit, error) {
	return m.hits, m.codeErr
}
func (m *modulesFind) GetRepo(_ context.Context, r string) (github.Repo, error) {
	return github.Repo{FullName: r, Name: r[2:], DefaultBranch: "main", Stars: 11}, nil
}
func (m *modulesFind) RawFile(_ context.Context, _, _, _ string) ([]byte, error) {
	return []byte("## Interface: 16001\n## Dependencies: Bee\n"), nil
}

func TestModulesListsWhatNeedsAnAddonAndInstallsPicks(t *testing.T) {
	w, f, _ := searchWorld(t)
	m := &modulesFind{fakeFind: f, hits: []github.CodeHit{{Repo: "o/found", Path: "Found/Found.toc"}}}
	w.app.Search = m
	w.must("modules", "Bee")
	contains(t, w.out.String(), "o/found", "ok 16001")
	w.must("modules", "Bee", "--install", "1")
	if !w.exists(w.forever + "/Found") {
		t.Fatalf("installed: %s | %s", w.out, w.errW)
	}
	contains(t, w.out.String(), "tip: some addons have modules")
	m.hits = nil
	w.must("modules", "Bee")
	contains(t, w.out.String(), "no addons found that need Bee")
	m.codeErr = errors.New("needs a login")
	if code := w.run("modules", "Bee"); code == 0 {
		t.Fatal("a search that fails is an error")
	}
	for _, args := range [][]string{{"modules"}, {"modules", "a", "b"}} {
		if code := w.run(args...); code != 2 {
			t.Fatalf("%v: exit %d", args, code)
		}
	}
	w.app.Search = nil
	if code := w.run("modules", "Bee"); code == 0 {
		t.Fatal("no search in this program")
	}
}

func TestModulesAnswerCutOffIsSaid(t *testing.T) {
	w, f, _ := searchWorld(t)
	var hits []github.CodeHit
	for i := range github.CodePageSize {
		hits = append(hits, github.CodeHit{Repo: "o/found", Path: "Found/" + strings.Repeat("x", i) + ".toc"})
	}
	w.app.Search = &modulesFind{fakeFind: f, hits: hits}
	w.must("modules", "Bee")
	contains(t, w.errW.String(), "cut off")
}

func TestAddSaysThatAddonsCanHaveModules(t *testing.T) {
	w, _, _ := searchWorld(t)
	if names := folderNames([]string{"", "A/B", "C"}); strings.Join(names, ",") != "(top folder),B,C" {
		t.Fatalf("%v", names)
	}
	w.must("search", "fine", "--install", "1")
	contains(t, w.out.String(), "tip: some addons have modules")
}
