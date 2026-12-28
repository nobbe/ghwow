package app

import (
	"context"
	"strings"
	"testing"

	"ghwow/internal/github"
	"ghwow/internal/search"
)

func found(repo, author string, archived bool, subdirs ...string) Found {
	return Found{Info: search.Info{Repo: repo, Author: author, Archived: archived, Subdirs: subdirs}}
}

func TestMatchScoreWantsTheFolderTheRepositoryBrings(t *testing.T) {
	for _, c := range []struct {
		name   string
		f      Found
		folder string
		author string
		want   int
	}{
		{"a folder of the repository", found("o/Suite", "", false, "DBM-Core", "DBM-PvP"), "dbm-pvp", "", 100},
		{"a folder deeper in the repository", found("o/Suite", "", false, "src/DBM-PvP"), "DBM-PvP", "", 100},
		{"an addon in the root is named like the repository", found("o/BetterFishing", "", false), "betterfishing", "", 100},
		{"only the name is alike, the layout is not known", found("o/BetterFishing", "", false, "Other"), "BetterFishing", "", 60},
		{"a name alone proves nothing", found("o/Suite", "", false, "Core"), "DBM-PvP", "", 0},
		{"the same author counts for more", found("o/BetterFishing", "Pat", false), "BetterFishing", "pat", 120},
		{"an author among several", found("o/BetterFishing", "Pat", false), "BetterFishing", "Sam, Pat", 120},
		{"the owner of the repository is the author", found("pat/BetterFishing", "", false), "BetterFishing", "Pat", 120},
		{"another author does not count against it", found("o/BetterFishing", "Lee", false), "BetterFishing", "Pat", 100},
		{"archived counts for less", found("o/BetterFishing", "", true), "BetterFishing", "", 90},
	} {
		if got := matchScore(c.f, c.folder, c.author); got != c.want {
			t.Errorf("%s: %d, wanted %d", c.name, got, c.want)
		}
	}
}

func TestMatchFindsTheRepositoryThatBringsTheFolder(t *testing.T) {
	e := newEnv(t)
	e.finding() // GitHub knows o/new (folder New), o/a (installed already) and o/old (nothing for forever)
	ctx := context.Background()
	got, err := e.s.Match(ctx, "p/forever", Row{Repo: "New", Local: true, Details: Details{Title: "A new one", Author: "o"}})
	if err != nil || len(got) != 1 || got[0].Repo != "o/new" {
		t.Fatalf("%+v %v", got, err)
	}
	// a folder that no repository brings, an addon already on the list, and what has nothing for the client
	for _, folder := range []string{"Nothing", "A", "Old"} {
		if got, err := e.s.Match(ctx, "p/forever", Row{Repo: folder, Local: true}); err != nil || len(got) != 0 {
			t.Errorf("%s: %+v %v", folder, got, err)
		}
	}
	// the title is looked for too, when it is another word; one hit is not told twice
	got, _ = e.s.Match(ctx, "p/forever", Row{Repo: "New", Local: true, Details: Details{Title: "new"}})
	if len(got) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestMatchSortsByFitThenStars(t *testing.T) {
	e := newEnv(t)
	e.finding()
	// both repositories bring a folder called like the search term: the author decides, then the stars
	e.s.Finder = &twins{finder: &finder{}}
	got, err := e.s.Match(context.Background(), "p/forever", Row{Repo: "Twin", Local: true, Details: Details{Author: "small"}})
	if err != nil || len(got) != 2 || got[0].Repo != "small/twin" || got[1].Repo != "big/twin" {
		t.Fatalf("%+v %v", got, err)
	}
	got, _ = e.s.Match(context.Background(), "p/forever", Row{Repo: "Twin", Local: true})
	if len(got) != 2 || got[0].Repo != "big/twin" {
		t.Errorf("without an author the stars decide: %+v", got)
	}
}

func TestMatchOnlyLooksForWhatIsNotFromGitHub(t *testing.T) {
	e := newEnv(t)
	e.finding()
	for _, r := range []Row{{Repo: "o/a"}, {Local: true}} {
		if _, err := e.s.Match(context.Background(), "p/forever", r); err == nil {
			t.Errorf("%+v", r)
		}
	}
	if _, err := e.s.Match(context.Background(), "p/nope", Row{Repo: "New", Local: true}); err == nil {
		t.Error("an unknown client was searched")
	}
	e.s.Finder = nil
	if _, err := e.s.Match(context.Background(), "p/forever", Row{Repo: "New", Local: true}); err == nil || !strings.Contains(err.Error(), "search") {
		t.Errorf("%v", err)
	}
}

// twins is GitHub with two repositories that bring the same folder.
type twins struct{ *finder }

func (twins) SearchRepos(context.Context, string, int, bool) ([]github.Repo, error) {
	return []github.Repo{
		{FullName: "big/twin", Name: "twin", DefaultBranch: "main", Stars: 50, Description: "wow addon"},
		{FullName: "small/twin", Name: "twin", DefaultBranch: "main", Stars: 5, Description: "wow addon"},
	}, nil
}

func (twins) Tree(context.Context, string, string) ([]github.TreeEntry, error) {
	return []github.TreeEntry{{Path: "Twin/Twin.toc", Type: "blob"}}, nil
}
