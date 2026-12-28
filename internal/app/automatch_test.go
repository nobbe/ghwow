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

func TestAutoMatchAddsOnlyWhatItIsSureOf(t *testing.T) {
	e := newEnv(t)
	e.finding()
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
