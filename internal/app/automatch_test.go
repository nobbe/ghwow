package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/search"
)

func brings(repo string, installed bool, subdirs ...string) Found {
	return Found{Info: search.Info{Repo: repo, Subdirs: subdirs}, Installed: installed}
}

func TestProvenWantsTheTocToPointToARepositoryWithTheFolder(t *testing.T) {
	r := Row{Repo: "New", Local: true, Guess: "o/Whatever"}
	for name, c := range map[string]struct {
		f    Found
		r    Row
		want bool
	}{
		"the toc points there and it has the folder":    {brings("o/Whatever", false, "New"), r, true},
		"the case of the name is not compared":          {brings("O/whatever", false, "new"), r, true},
		"a root addon named like the folder":            {brings("o/New", false, ""), Row{Repo: "New", Guess: "o/New"}, true},
		"the toc points somewhere else":                 {brings("x/Other", false, "New"), r, false},
		"the repository lacks the folder":               {brings("o/Whatever", false, "Other"), r, false},
		"a root addon of another name":                  {brings("o/Whatever", false, ""), r, false},
		"nothing compatible at all":                     {brings("o/New", false), Row{Repo: "New", Guess: "o/New"}, false},
		"the toc says nothing":                          {brings("o/Whatever", false, "New"), Row{Repo: "New"}, false},
		"a root addon packaged under the folder's name": {packaged("o/Thanks-for-the-Buff", "TFTB"), Row{Repo: "TFTB", Guess: "o/Thanks-for-the-Buff"}, true},
		"a root addon packaged under another name":      {packaged("o/Thanks-for-the-Buff", "Other"), Row{Repo: "TFTB", Guess: "o/Thanks-for-the-Buff"}, false},
		"it is on the list already":                     {brings("o/Whatever", true, "New"), r, false},
	} {
		if got := Proven(c.f, c.r); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func (e *env) localAddon(name, toc string) {
	e.t.Helper()
	d := filepath.Join(e.dir, "f", name)
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, name+".toc"), []byte(toc), 0o644)
}

// searchable is GitHub for a logged in user: the search for file names works, and finds nothing.
type searchable struct{ *finder }

func (searchable) SearchCode(context.Context, string) ([]github.CodeHit, error) { return nil, nil }

func TestAutoMatchAddsWhatTheTocProvesAndOffersTheRest(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.f.sha["o/new"] = "cccccccccccccccccccccccccccccccccccccccc"
	e.f.tarballs = map[string][]byte{"o/new": tarOf(t, map[string]string{"New/New.toc": "## Interface: 16001\n"})}
	e.s.Finder = searchable{&finder{stars: map[string]int{"o/new": 40, "o/old": 5}}}
	now := time.Unix(1_800_000_000, 0)
	e.s.Now = func() time.Time { return now }
	e.localAddon("New", "## Title: New\n## Author: o\n## X-Website: https://github.com/o/new\n")
	e.localAddon("Named", "## Title: x\n## Author: o\n")                         // nothing proves where it is from
	e.localAddon("Lie", "## Title: y\n## X-Website: https://github.com/o/old\n") // points to a repository without the folder

	// not logged in: GitHub's limits are too small, nothing is done
	if got, err := e.s.AutoMatch(context.Background(), "p/forever"); err != nil || got.Summary() != "" {
		t.Fatalf("%+v %v", got, err)
	}
	e.s.Whence = func(context.Context) string { return "gh" }
	got, err := e.s.AutoMatch(context.Background(), "p/forever")
	if err != nil || len(got.Added) != 1 || got.Added[0] != "o/new" {
		t.Fatalf("%+v %v", got, err)
	}
	root, _ := config.Load(e.s.Paths.Config)
	if !hasAddon(root.Prefixes[0].Addons, "o/new") || hasAddon(root.Prefixes[0].Addons, "o/old") {
		t.Fatalf("only what the .toc proves: %+v", root.Prefixes[0].Addons)
	}
	if s := got.Summary(); !strings.Contains(s, "Added o/new") || !strings.Contains(s, "say it comes from there") {
		t.Errorf("%q", s)
	}
	// asked again at once, nothing is looked into again
	if got, _ := e.s.AutoMatch(context.Background(), "p/forever"); got.Summary() != "" {
		t.Errorf("%+v", got)
	}
	// a week later it is tried again
	now = now.Add(matchRetry + time.Hour)
	if _, err := e.s.AutoMatch(context.Background(), "p/forever"); err != nil {
		t.Error(err)
	}
}

func TestAutoMatchNeverSearches(t *testing.T) {
	e := newEnv(t)
	e.finding()
	f := &counting{finder: &finder{}}
	e.s.Finder = f
	e.s.Whence = func(context.Context) string { return "gh" }
	// o/new brings a folder called New, but nothing says so: ghwow leaves it to the person's button
	e.localAddon("New", "## Title: New\n## Author: o\n")
	got, err := e.s.AutoMatch(context.Background(), "p/forever")
	if err != nil || len(got.Added) != 0 || f.searches != 0 {
		t.Fatalf("%+v %v, %d searches", got, err, f.searches)
	}
	root, _ := config.Load(e.s.Paths.Config)
	if hasAddon(root.Prefixes[0].Addons, "o/new") {
		t.Fatal("a name is never added unasked")
	}
}

// counting counts the searches that are made, which have the small quota.
type counting struct {
	*finder
	searches int
}

func (c *counting) SearchRepos(ctx context.Context, q string, n int, b bool) ([]github.Repo, error) {
	c.searches++
	return c.finder.SearchRepos(ctx, q, n, b)
}

func (c *counting) SearchCode(ctx context.Context, q string) ([]github.CodeHit, error) {
	c.searches++
	return c.finder.SearchCode(ctx, q)
}

// limited is GitHub when the rate limit is used up.
type limited struct{ *finder }

func (limited) GetRepo(context.Context, string) (github.Repo, error) {
	return github.Repo{}, &github.APIError{Status: 403, Limited: true}
}

func TestAutoMatchStopsWhenTheLimitIsUsedUp(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.s.Finder = limited{&finder{}}
	e.s.Whence = func(context.Context) string { return "gh" }
	e.localAddon("New", "## Title: New\n## X-Website: https://github.com/o/new\n")
	if got, err := e.s.AutoMatch(context.Background(), "p/forever"); err != nil || got.Summary() != "" {
		t.Fatalf("%+v %v", got, err)
	}
	// it was not tried, so it is tried again at the next start
	if !e.s.dueForMatch("p/forever|New") {
		t.Error("a failure is not remembered")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestAutoMatchSummaryTellsWhatHappened(t *testing.T) {
	for _, c := range []struct {
		a    AutoMatched
		want string
	}{
		{AutoMatched{}, ""},
		{AutoMatched{Added: []string{"a/b"}}, "Added a/b from GitHub"},
		{AutoMatched{Added: []string{"a/b", "c/d"}}, "a/b, c/d from GitHub (the addon's .toc or your other clients' lists say it comes from there)."},
	} {
		if got := c.a.Summary(); !strings.Contains(got, c.want) || (c.want == "") != (got == "") {
			t.Errorf("%q: %q", c.want, got)
		}
	}
}

func TestAutoMatchTrustsTheListOfAnotherClient(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.f.sha["o/new"] = "cccccccccccccccccccccccccccccccccccccccc"
	e.f.tarballs = map[string][]byte{"o/new": tarOf(t, map[string]string{"New/New.toc": "## Interface: 16001\n"})}
	e.s.Finder = searchable{&finder{stars: map[string]int{"o/new": 40}}}
	e.s.Whence = func(context.Context) string { return "gh" }
	// another prefix of the (synced) config has o/new on its list; nothing in the .toc says anything
	root, _ := config.Load(e.s.Paths.Config)
	root.Prefixes = append(root.Prefixes, &config.Prefix{Name: "other", Clients: []*config.Client{{Name: "retail", AddonsDir: filepath.Join(e.dir, "g")}}, Addons: []config.Addon{{Repo: "o/new", Mode: "release"}}})
	if err := config.Save(e.s.Paths.Config, root); err != nil {
		t.Fatal(err)
	}
	e.localAddon("New", "## Title: New\n")
	got, err := e.s.AutoMatch(context.Background(), "p/forever")
	if err != nil || len(got.Added) != 1 || got.Added[0] != "o/new" {
		t.Fatalf("%+v %v", got, err)
	}
	// it is on this client's list now, so it is not offered again from the other one
	if p := e.s.pointers("p/forever", Row{}); len(p) != 0 {
		t.Errorf("%v", p)
	}
	// a .toc that names a repository is the only thing looked at: another client's list does not outweigh it
	if p := e.s.pointers("p/forever", Row{Guess: "x/y"}); len(p) != 1 || p[0].repo != "x/y" || !strings.Contains(p[0].why, ".toc") {
		t.Errorf("%v", p)
	}
}

func TestAutoMatchBringsTheOtherModulesOfTheSameRepositoryAlong(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.f.sha["o/new"] = "cccccccccccccccccccccccccccccccccccccccc"
	e.f.tarballs = map[string][]byte{"o/new": tarOf(t, map[string]string{"New/New.toc": "## Interface: 16001\n"})}
	e.s.Finder = searchable{&finder{stars: map[string]int{"o/new": 40}}}
	e.s.Whence = func(context.Context) string { return "gh" }
	e.localAddon("New", "## Title: New\n## X-Website: https://github.com/o/new\n")
	e.localAddon("Other", "## Title: another\n") // not brought by the repository
	rows, _ := e.s.Rows("p/forever")
	f := brings("o/new", false, "New", "NewSub")
	if got := withFolders(f, rows, nil); len(got) != 1 || got[0] != "New" {
		t.Fatalf("only a local folder the repository brings: %v", got)
	}
	// a module whose own .toc points to another repository is not replaced along with it
	two := []Row{{Repo: "New", Local: true, Folders: []string{"New"}, Guess: "o/new"},
		{Repo: "NewSub", Local: true, Folders: []string{"NewSub"}, Guess: "x/else"},
		{Repo: "NewMore", Local: true, Folders: []string{"NewMore"}, Guess: "O/New"}}
	if got := withFolders(brings("o/new", false, "New", "NewSub", "NewMore"), two, nil); len(got) != 2 || got[0] != "New" || got[1] != "NewMore" {
		t.Fatalf("%v", got)
	}
	// a folder that an earlier add of this round took is not approved again
	if got := withFolders(brings("o/new", false, "New", "NewMore"), two, map[string]bool{"newmore": true}); len(got) != 1 || got[0] != "New" {
		t.Fatalf("%v", got)
	}
	// both folders are the repository's: the second is not looked into on its own
	e.localAddon("NewSub", "## Title: sub\n")
	got, err := e.s.AutoMatch(context.Background(), "p/forever")
	if err != nil || len(got.Added) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestALocalAddonForAnotherVersionIsSaidSoAndLeftAlone(t *testing.T) {
	e := newEnv(t) // the client is 16001
	e.finding()
	e.s.Finder = searchable{&finder{stars: map[string]int{"o/new": 40}}}
	e.s.Whence = func(context.Context) string { return "gh" }
	e.localAddon("Fits", "## Title: a\n## Interface: 11508, 16001\n")
	e.localAddon("NoNumber", "## Title: b\n")
	e.localAddon("Midnight", "## Title: c\n## Interface: 120100, 120105\n## X-Website: https://github.com/o/new\n")
	rows, err := e.s.Rows("p/forever")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		if r.Local {
			got[r.Repo] = r.Text()
		}
	}
	if got["Fits"] != "no GitHub source known" || got["NoNumber"] != "no GitHub source known" || got["Midnight"] != "not for this client" {
		t.Fatalf("%v", got)
	}
	// it is not matched to a repository either
	if res, err := e.s.AutoMatch(context.Background(), "p/forever"); err != nil || len(res.Added) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if e.s.dueForMatch("p/forever|Midnight") == false {
		t.Error("an addon for another version is not looked into")
	}
}

func TestRemoveLocalGoesThroughTheService(t *testing.T) {
	e := newEnv(t)
	e.localAddon("Handmade", "## Title: h\n")
	if err := e.s.RemoveLocal(context.Background(), "p/forever", "Handmade"); err != nil {
		t.Fatal(err)
	}
	rows, _ := e.s.Rows("p/forever")
	for _, r := range rows {
		if r.Repo == "Handmade" {
			t.Error("it is still listed")
		}
	}
	if err := e.s.RemoveLocal(context.Background(), "p/forever", "o/a"); err == nil {
		t.Error("an addon of the list is not removed this way")
	}
	if err := e.s.RemoveLocal(context.Background(), "p/nope", "Handmade"); err == nil {
		t.Error("an unknown client")
	}
}

// packaged is a compatible addon that is the whole repository, packaged under a folder name.
func packaged(repo, folder string) Found {
	f := brings(repo, false)
	f.Folder = folder
	return f
}

func TestVerifyThroughTheService(t *testing.T) {
	e := newEnv(t)
	e.finding()
	if _, err := e.s.Update(context.Background(), "p/forever", nil, false); err != nil {
		t.Fatal(err)
	}
	res, err := e.s.Verify("p/forever")
	if err != nil || len(res) == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, r := range res {
		if r.Unknown || !r.Fine() {
			t.Errorf("a fresh install is as recorded: %+v", r)
		}
	}
	if some, _ := e.s.Verify("p/forever", "no/such"); len(some) != 0 {
		t.Errorf("only the named: %+v", some)
	}
	if one, _ := e.s.Verify("p/forever", res[0].Repo); len(one) != 1 {
		t.Errorf("%+v", one)
	}
	if _, err := e.s.Verify("p/nope"); err == nil {
		t.Error("an unknown client")
	}
}
