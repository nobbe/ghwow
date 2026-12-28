package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/search"
)

func candidate(repo, author string, stars int, archived bool) Found {
	return Found{Info: search.Info{Repo: repo, Stars: stars, Archived: archived, Subdirs: []string{"New"}}}
}

func TestSureWantsEverythingToHold(t *testing.T) {
	r := Row{Repo: "New", Local: true, Details: Details{Author: "Sam, Pat"}}
	good := candidate("pat/Whatever", "", 20, false)
	for name, c := range map[string]struct {
		in   []Found
		want bool
	}{
		"all holds":                 {[]Found{good}, true},
		"too few stars":             {[]Found{candidate("pat/x", "", 19, false)}, false},
		"archived":                  {[]Found{candidate("pat/x", "", 90, true)}, false},
		"owner is not an author":    {[]Found{candidate("lee/x", "", 90, false)}, false},
		"a part of a name":          {[]Found{candidate("pa/x", "", 90, false)}, false},
		"two repositories qualify":  {[]Found{good, candidate("sam/y", "", 50, false)}, false},
		"others do not count":       {[]Found{good, candidate("lee/z", "", 900, false)}, true},
		"nothing found":             {nil, false},
		"already on the list":       {[]Found{{Info: good.Info, Installed: true}}, false},
		"it does not bring the dir": {[]Found{{Info: search.Info{Repo: "pat/x", Stars: 90, Subdirs: []string{"Other"}}}}, false},
	} {
		if _, ok := Sure(c.in, r); ok != c.want {
			t.Errorf("%s: %v", name, ok)
		}
	}
	got, _ := Sure([]Found{good}, r)
	if got.Repo != "pat/Whatever" {
		t.Errorf("%+v", got)
	}
}

func (e *env) localAddon(name, toc string) {
	e.t.Helper()
	d := filepath.Join(e.dir, "f", name)
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, name+".toc"), []byte(toc), 0o644)
}

// searchable is GitHub for a logged in user: the search for file names works, and finds nothing.
// The fake search by name hands over three repositories, so the answer is whole.
type searchable struct{ *finder }

func (searchable) SearchCode(context.Context, string) ([]github.CodeHit, error) { return nil, nil }

func TestAutoMatchAddsOnlyWhatItIsSureOf(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.s.Finder = searchable{&finder{}}
	e.f.sha["o/new"] = "cccccccccccccccccccccccccccccccccccccccc"
	e.f.tarballs = map[string][]byte{"o/new": tarOf(t, map[string]string{"New/New.toc": "## Interface: 16001\n"})}
	now := time.Unix(1_800_000_000, 0)
	e.s.Now = func() time.Time { return now }
	e.localAddon("New", "## Title: New\n## Author: o\n")
	e.localAddon("Nothing", "## Title: x\n## Author: o\n") // no repository brings it
	e.localAddon("NoAuthor", "## Title: y\n")              // nothing to be sure by

	// not logged in: GitHub's limits are too small, nothing is done
	if got, err := e.s.AutoMatch(context.Background(), "p/forever"); err != nil || got.Summary() != "" {
		t.Fatalf("%+v %v", got, err)
	}
	e.s.Whence = func(context.Context) string { return "gh" }
	got, err := e.s.AutoMatch(context.Background(), "p/forever")
	if err != nil || len(got.Added) != 1 || got.Added[0] != "o/new" || got.Maybe != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	root, _ := config.Load(e.s.Paths.Config)
	if !hasAddon(root.Prefixes[0].Addons, "o/new") {
		t.Fatal("it is on the list")
	}
	if !strings.Contains(got.Summary(), "added o/new") {
		t.Errorf("%q", got.Summary())
	}
	// asked a second time at once, nothing is looked into again
	if got, _ := e.s.AutoMatch(context.Background(), "p/forever"); got.Summary() != "" {
		t.Errorf("%+v", got)
	}
	// and again after a week: only what was not found is tried
	now = now.Add(matchRetry + time.Hour)
	if got, err := e.s.AutoMatch(context.Background(), "p/forever"); err != nil || len(got.Added) != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestAutoMatchStopsWhenGitHubSaysNo(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.s.Finder = &finder{failSearch: errors.New("rate limit")}
	e.s.Whence = func(context.Context) string { return "gh" }
	e.localAddon("New", "## Title: New\n## Author: o\n")
	if got, err := e.s.AutoMatch(context.Background(), "p/forever"); err != nil || got.Summary() != "" {
		t.Fatalf("%+v %v", got, err)
	}
	// it was not tried, so it is tried again at the next start
	if !e.s.dueForMatch("p/forever|New") {
		t.Error("a failure is not remembered")
	}
}

func TestAutoMatchSummaryTellsWhatHappened(t *testing.T) {
	for _, c := range []struct {
		a    AutoMatched
		want string
	}{
		{AutoMatched{}, ""},
		{AutoMatched{Maybe: 2}, "2 addon(s) may be on GitHub"},
		{AutoMatched{Added: []string{"a/b"}}, "added a/b."},
		{AutoMatched{Added: []string{"a/b", "c/d"}, Maybe: 1}, "a/b, c/d. 1 more"},
	} {
		if got := c.a.Summary(); !strings.Contains(got, c.want) || (c.want == "") != (got == "") {
			t.Errorf("%q: %q", c.want, got)
		}
	}
}

func TestAutoMatchDoesNotAddWhenTheSearchWasIncomplete(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.s.Whence = func(context.Context) string { return "gh" }
	// the file-name search fails (the fake has no code search): the note says so, so nothing is sure
	e.localAddon("New", "## Title: New\n## Author: o\n")
	got, err := e.s.AutoMatch(context.Background(), "p/forever")
	if err != nil || len(got.Added) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSureLooksAtEveryFitNotOnlyTheBestFew(t *testing.T) {
	r := Row{Repo: "New", Local: true, Details: Details{Author: "pat, sam"}}
	all := []Found{candidate("pat/x", "", 50, false)}
	for i := 0; i < matchShown+1; i++ {
		all = append(all, candidate("lee/y", "", 1, false)) // fits worse, comes after
	}
	all = append(all, candidate("sam/z", "", 30, false)) // beyond the few that are shown
	if _, ok := Sure(all, r); ok {
		t.Error("a second repository of an author qualifies")
	}
}

func TestJudgeCountsWhatCouldNotBeRead(t *testing.T) {
	good := candidate("pat/x", "", 50, false).Info
	good.Compat = true
	broken := good
	broken.Repo, broken.Error = "sam/y", "rate limit"
	notForClient := good
	notForClient.Repo, notForClient.Compat = "lee/z", false
	best, unread := (&Service{}).judge([]search.Info{good, broken, notForClient}, Row{Repo: "New", Local: true}, nil, map[string]bool{"pat/x": true})
	if unread != 1 || len(best) != 1 || best[0].f.Repo != "pat/x" || !best[0].f.Starred {
		t.Fatalf("%d %+v", unread, best)
	}
}

func TestMatchIsCompleteOnlyWhenNothingWasLeftOut(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.s.Finder = searchable{&finder{}}
	res, err := e.s.Match(context.Background(), "p/forever", Row{Repo: "New", Local: true})
	if err != nil || !res.Complete || res.Note != "" {
		t.Fatalf("%+v %v", res, err)
	}
	e.s.Finder = &finder{} // the search for file names fails
	if res, _ := e.s.Match(context.Background(), "p/forever", Row{Repo: "New", Local: true}); res.Complete {
		t.Error("a search that failed leaves it incomplete")
	}
}

// plenty is GitHub when more repositories have the name than a search hands over.
type plenty struct{ searchable }

func (plenty) SearchRepos(context.Context, string, int, bool) ([]github.Repo, error) {
	var out []github.Repo
	for i := 0; i < 2*matchLimit; i++ { // more than a search by name hands over
		out = append(out, github.Repo{FullName: "o/r" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Name: "x", DefaultBranch: "main", Description: "wow addon"})
	}
	return out, nil
}

func TestMatchIsNotCompleteWhenTheSearchByNameWasCutShort(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.s.Finder = plenty{searchable{&finder{}}}
	res, err := e.s.Match(context.Background(), "p/forever", Row{Repo: "New", Local: true})
	if err != nil || res.Complete {
		t.Fatalf("%+v %v", res, err)
	}
}
