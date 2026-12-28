package app

import (
	"context"
	"errors"
	"net/http"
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
		{"a repository name with separators is the folder", found("o/Magic-Eraser", "", false), "MagicEraser", "", 100},
		{"separators and case are not told apart", found("o/Magic_Eraser", "", false, "Other"), "magic eraser", "", 60},
		{"a name of only separators is nothing", found("o/---", "", false), "-", "", 0},
		{"a root addon is packaged under another name", Found{Info: search.Info{Repo: "o/Thanks-for-the-Buff", Folder: "TFTB"}}, "tftb", "", 100},
		{"packaged under a name that is not the folder's", Found{Info: search.Info{Repo: "o/Thanks-for-the-Buff", Folder: "Other"}}, "TFTB", "", 0},
		{"a name alone proves nothing", found("o/Suite", "", false, "Core"), "DBM-PvP", "", 0},
		{"the owner is the author", found("pat/BetterFishing", "", false), "BetterFishing", "Pat", 120},
		{"the owner is one of several authors", found("pat/BetterFishing", "", false), "BetterFishing", "Sam, Pat & Lee", 120},
		{"a whole name, not a part of one", found("pat/BetterFishing", "", false), "BetterFishing", "Patrick", 100},
		{"an owner that is not an author", found("lee/BetterFishing", "", false), "BetterFishing", "Pat", 100},
		{"what the repository says about its author is only its own word", found("o/BetterFishing", "Pat", false), "BetterFishing", "Pat", 100},
		{"no author, no owner to compare", found("/BetterFishing", "", false), "BetterFishing", "Pat", 100},
		{"stars count, up to a limit", found("o/BetterFishing", "", false), "BetterFishing", "", 100},
		{"archived counts for less", found("o/BetterFishing", "", true), "BetterFishing", "", 90},
	} {
		if got := matchScore(c.f, c.folder, c.author); got != c.want {
			t.Errorf("%s: %d, wanted %d", c.name, got, c.want)
		}
	}
	popular := found("o/BetterFishing", "", false)
	popular.Stars = 1000
	few := popular
	few.Stars = 49
	many := popular
	many.Stars = 5000
	for f, want := range map[*Found]int{&few: 100, &popular: 120, &many: 120} {
		if got := matchScore(*f, "BetterFishing", ""); got != want {
			t.Errorf("%d stars: %d, wanted %d", f.Stars, got, want)
		}
	}
}

func TestMatchFindsTheRepositoryThatBringsTheFolder(t *testing.T) {
	e := newEnv(t)
	e.finding() // GitHub knows o/new (folder New), o/a (installed already) and o/old (nothing for forever)
	ctx := context.Background()
	res, err := e.s.Match(ctx, "p/forever", Row{Repo: "New", Local: true, Details: Details{Title: "A new one", Author: "o"}})
	if err != nil || len(res.Found) != 1 || res.Found[0].Repo != "o/new" {
		t.Fatalf("%+v %v", res, err)
	}
	if !strings.Contains(res.Note, "search for file names did not work") {
		t.Errorf("the failed file search is told: %q", res.Note)
	}
	// a folder that no repository brings, an addon already on the list, and what has nothing for the client
	for _, folder := range []string{"Nothing", "A", "Old"} {
		if got, err := e.s.Match(ctx, "p/forever", Row{Repo: folder, Local: true}); err != nil || len(got.Found) != 0 {
			t.Errorf("%s: %+v %v", folder, got, err)
		}
	}
	// the title is looked for too, when it is another word; one hit is not told twice
	got, _ := e.s.Match(ctx, "p/forever", Row{Repo: "New", Local: true, Details: Details{Title: "new"}})
	if len(got.Found) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestMatchSortsByFitThenStars(t *testing.T) {
	e := newEnv(t)
	e.finding()
	// both repositories bring a folder called like the search term: the author decides, then the stars
	e.s.Finder = &twins{finder: &finder{}}
	got, err := e.s.Match(context.Background(), "p/forever", Row{Repo: "Twin", Local: true, Details: Details{Author: "small"}})
	if err != nil || len(got.Found) != 2 || got.Found[0].Repo != "small/twin" || got.Found[1].Repo != "big/twin" {
		t.Fatalf("%+v %v", got, err)
	}
	got, _ = e.s.Match(context.Background(), "p/forever", Row{Repo: "Twin", Local: true})
	if len(got.Found) != 2 || got.Found[0].Repo != "big/twin" {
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

// coded is GitHub where a suite is in a repository that is named for something else, and is found
// only by the name of a file in it.
type coded struct {
	*finder
	codeErr error
}

func (coded) SearchRepos(context.Context, string, int, bool) ([]github.Repo, error) { return nil, nil }

func (c coded) SearchCode(context.Context, string) ([]github.CodeHit, error) {
	if c.codeErr != nil {
		return nil, c.codeErr
	}
	return []github.CodeHit{
		{Repo: "d/Suite", Path: "DBM-Core/DBM-Core.toc"},
		{Repo: "x/Misplaced", Path: "Elsewhere/DBM-Core.toc"}, // not in a folder of that name
	}, nil
}

func (coded) GetRepo(_ context.Context, r string) (github.Repo, error) {
	return github.Repo{FullName: r, Name: "suite", DefaultBranch: "main", Stars: 300, Description: "wow addon"}, nil
}

func (coded) Tree(context.Context, string, string) ([]github.TreeEntry, error) {
	return []github.TreeEntry{{Path: "DBM-Core/DBM-Core.toc", Type: "blob"}}, nil
}

func TestMatchFindsASuiteByTheNameOfItsFile(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.s.Finder = coded{finder: &finder{}}
	res, err := e.s.Match(context.Background(), "p/forever", Row{Repo: "DBM-Core", Local: true})
	if err != nil || len(res.Found) != 1 || res.Found[0].Repo != "d/Suite" || res.Note != "" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestMatchSaysWhenTheSearchForFilesNeedsALogin(t *testing.T) {
	e := newEnv(t)
	e.finding()
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		e.s.Finder = coded{finder: &finder{}, codeErr: apiErr(status)}
		res, err := e.s.Match(context.Background(), "p/forever", Row{Repo: "DBM-Core", Local: true})
		if err != nil || len(res.Found) != 0 || !strings.Contains(res.Note, "logged in user") {
			t.Fatalf("%d: %+v %v", status, res, err)
		}
	}
}

func TestMatchGivesUpOnlyWhenNothingCouldBeSearched(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.s.Finder = &finder{failSearch: errors.New("rate limit")}
	if _, err := e.s.Match(context.Background(), "p/forever", Row{Repo: "New", Local: true}); err == nil || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("%v", err)
	}
	if note := searchNote(nil, errors.New("rate limit")); !strings.Contains(note, "by name did not work") {
		t.Errorf("%q", note)
	}
	if note := searchNote(nil, nil); note != "" {
		t.Errorf("%q", note)
	}
}
