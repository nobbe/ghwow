package search

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"sort"
	"strings"
	"sync"
	"testing"

	"ghwow/internal/cache"
	"ghwow/internal/github"
	"ghwow/internal/icon"
)

var errBoom = errors.New("boom")

type fake struct {
	mu       sync.Mutex
	repos    map[string][]github.Repo // query -> answer
	repoErr  map[string]error         // query -> error
	code     []github.CodeHit
	codeErr  error
	lastCode string // the last query of a code search
	details  map[string]github.Repo
	trees    map[string][]github.TreeEntry
	treeErr  map[string]error
	files    map[string]string // repo|path -> text
	releases map[string]github.Release
	queries  []string
	reads    int
	trees_   int
}

func (f *fake) SearchRepos(_ context.Context, q string, _ int, _ bool) ([]github.Repo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, q)
	return f.repos[q], f.repoErr[q]
}
func (f *fake) SearchCode(_ context.Context, q string) ([]github.CodeHit, error) {
	f.lastCode = q
	return f.code, f.codeErr
}
func (f *fake) GetRepo(_ context.Context, r string) (github.Repo, error) {
	d, ok := f.details[r]
	if !ok {
		return d, errBoom
	}
	return d, nil
}
func (f *fake) Tree(_ context.Context, r, _ string) ([]github.TreeEntry, error) {
	f.mu.Lock()
	f.trees_++
	f.mu.Unlock()
	return f.trees[r], f.treeErr[r]
}
func (f *fake) RawFile(_ context.Context, r, p, _ string) ([]byte, error) {
	f.mu.Lock()
	f.reads++
	f.mu.Unlock()
	t, ok := f.files[r+"|"+p]
	if !ok {
		return nil, errBoom
	}
	return []byte(t), nil
}
func (f *fake) LatestRelease(_ context.Context, r string) (github.Release, error) {
	rel, ok := f.releases[r]
	if !ok {
		return rel, &github.APIError{Status: 404}
	}
	return rel, nil
}

func repo(name string, stars int, extra ...string) github.Repo {
	r := github.Repo{FullName: name, Name: name[strings.Index(name, "/")+1:], DefaultBranch: "main", Stars: stars, PushedAt: "2026-01-01"}
	if len(extra) > 0 {
		r.Description = extra[0]
	}
	if len(extra) > 1 {
		r.Language = extra[1]
	}
	return r
}

func names(hits []Hit) string {
	var n []string
	for _, h := range hits {
		n = append(n, h.Repo.FullName)
	}
	return strings.Join(n, ",")
}

func TestQueriesAreAskedInTheRightOrder(t *testing.T) {
	q := queries("fish", nil, Query{Flavor: "classic_era"})
	want := []string{"fish in:name", "fish topic:wow-classic-era", "fish wow language:Lua", "fish classic language:Lua", "fish classic_era language:Lua"}
	if fmt.Sprint(q) != fmt.Sprint(want) {
		t.Fatalf("%q", q)
	}
	if q := queries("", nil, Query{}); fmt.Sprint(q) != "[topic:world-of-warcraft]" {
		t.Fatalf("%q", q)
	}
	if q := queries("x", []string{"A", "B"}, Query{}); fmt.Sprint(q) != "[x user:A x user:B]" {
		t.Fatalf("%q", q)
	}
	if q := queries("x", nil, Query{Broad: true, Flavor: "forever"}); !strings.Contains(strings.Join(q, "|"), "x wow forever addon in:name,description,readme") {
		t.Fatalf("%q", q)
	}
	if q := queries("x", nil, Query{Flavor: "classic"}); strings.Count(strings.Join(q, "|"), "language:Lua") != 2 {
		t.Fatalf("a word is not asked twice: %q", q)
	}
}

func TestFindTakesTurnsAndDropsWhatIsNotWoW(t *testing.T) {
	f := &fake{repos: map[string][]github.Repo{
		"fish in:name":              {repo("o/fishing-game", 900, "a game about boats"), repo("o/OneKeyFishing", 5, "wow addon")},
		"fish topic:wow-forever":    {repo("o/Fishy", 50, "", "Lua"), repo("o/OneKeyFishing", 5)},
		"fish wow language:Lua":     {repo("o/Third", 1, "", "Lua")},
		"fish classic language:Lua": {},
		"fish forever language:Lua": {repo("o/Fourth", 1, "", "Lua")},
	}}
	s := &Searcher{Src: f}
	hits, err := s.Find(context.Background(), Query{Terms: "fish", Limit: 4, Flavor: "forever"})
	if err != nil {
		t.Fatal(err)
	}
	if names(hits) != "o/Fishy,o/OneKeyFishing,o/Third,o/Fourth" {
		t.Fatalf("%s", names(hits))
	}
	// owner: lists a user's repositories, whatever they are called
	f.repos["x user:Dbm"] = []github.Repo{repo("Dbm/Thing", 1)}
	hits, _ = s.Find(context.Background(), Query{Terms: "x owner:Dbm", Limit: 5, Broad: true})
	if names(hits) != "Dbm/Thing" {
		t.Fatalf("%s", names(hits))
	}
}

func TestOneFailingQueryKeepsTheOthersButNoAnswerIsAnError(t *testing.T) {
	f := &fake{
		repos:   map[string][]github.Repo{"a topic:world-of-warcraft": {repo("o/A", 1, "wow")}},
		repoErr: map[string]error{"a in:name": errBoom},
	}
	s := &Searcher{Src: f}
	if _, err := s.Find(context.Background(), Query{Terms: "a", Limit: 5}); !errors.Is(err, errBoom) {
		t.Fatalf("the first query failing with nothing else is an error: %v", err)
	}
	f.repoErr = map[string]error{"a topic:world-of-warcraft": errBoom}
	f.repos["a in:name"] = []github.Repo{repo("o/B", 1, "wow")}
	if hits, err := s.Find(context.Background(), Query{Terms: "a", Limit: 5}); err != nil || names(hits) != "o/B" {
		t.Fatalf("%s %v", names(hits), err)
	}
}

func TestCodeSearchFindsRepositoriesByTheirTocFiles(t *testing.T) {
	f := &fake{
		code:    []github.CodeHit{{Repo: "o/Rare", Path: "Rare/Rare.toc"}, {Repo: "o/Rare", Path: "Rare_Opt/Rare_Opt.toc"}, {Repo: "o/Gone", Path: "G.toc"}},
		details: map[string]github.Repo{"o/Rare": repo("o/Rare", 3, "rare addon")},
		repos:   map[string][]github.Repo{"fish in:name": {repo("o/Rare", 3, "wow"), repo("o/Other", 2, "wow")}},
	}
	var said []string
	s := &Searcher{Src: f, Say: func(m string) { said = append(said, m) }}
	hits, err := s.Find(context.Background(), Query{Terms: "fish", Limit: 10, Interface: 16001})
	if err != nil {
		t.Fatal(err)
	}
	if names(hits) != "o/Rare,o/Other" || len(hits[0].KnownTocs) != 2 {
		t.Fatalf("%s %+v", names(hits), hits[0].KnownTocs)
	}
	if !strings.Contains(strings.Join(said, "|"), "looking up 2 repositories") {
		t.Fatalf("%q", said)
	}
	// a code search that fails (not logged in) is only skipped
	f.codeErr = errBoom
	hits, err = s.Find(context.Background(), Query{Terms: "fish", Limit: 10, Interface: 16001, Fresh: true})
	if err != nil || names(hits) != "o/Rare,o/Other" || len(hits[0].KnownTocs) != 0 {
		t.Fatalf("%s %v", names(hits), err)
	}
}

func TestFindIsCachedUntilRefreshed(t *testing.T) {
	f := &fake{repos: map[string][]github.Repo{"a topic:world-of-warcraft": {repo("o/A", 1, "wow")}}}
	s := &Searcher{Src: f, Cache: &cache.Store{Dir: t.TempDir()}}
	q := Query{Terms: "a", Limit: 5}
	s.Find(context.Background(), q)
	n := len(f.queries)
	var said []string
	s.Say = func(m string) { said = append(said, m) }
	if hits, _ := s.Find(context.Background(), q); len(hits) != 1 || len(f.queries) != n || len(said) != 1 {
		t.Fatalf("%d %d %v", len(hits), len(f.queries), said)
	}
	q.Fresh = true
	s.Find(context.Background(), q)
	if len(f.queries) == n {
		t.Fatal("a refresh searches again")
	}
}

func tree(paths ...string) []github.TreeEntry {
	var out []github.TreeEntry
	for _, p := range paths {
		typ := "blob"
		if !strings.Contains(p, ".") {
			typ = "tree"
		}
		out = append(out, github.TreeEntry{Path: p, Type: typ})
	}
	return out
}

func TestInspectReadsTocsAndPicksTheFoldersForTheClient(t *testing.T) {
	f := &fake{
		trees: map[string][]github.TreeEntry{"o/Multi": tree("README.md", "Multi", "Multi/Multi.toc", "Multi_Classic", "Multi_Classic/Multi_Classic.toc",
			"Multi_Classic/Multi_Classic_Wrath.toc", "Multi/Libs/Lib/Lib.toc", "docs/x.toc")},
		files: map[string]string{
			"o/Multi|Multi/Multi.toc":                       "## Interface: 110105\n",
			"o/Multi|Multi_Classic/Multi_Classic.toc":       "## Interface: 11508\n",
			"o/Multi|Multi_Classic/Multi_Classic_Wrath.toc": "## Interface: 16001, 30403\n",
		},
	}
	s := &Searcher{Src: f}
	info := s.Inspect(context.Background(), Hit{Repo: repo("o/Multi", 12, " an addon ")}, Query{Interface: 16001, Flavor: "forever"})
	if !info.Compat || info.Mode != "main" || fmt.Sprint(info.Subdirs) != "[Multi_Classic]" || info.Desc != "an addon" || info.Stars != 12 {
		t.Fatalf("%+v", info)
	}
	if fmt.Sprint(info.Interfaces) != "[11508 16001 30403 110105]" {
		t.Fatalf("every number seen is kept: %v", info.Interfaces)
	}
}

func TestInspectRootAddonKnownTocsReleasesAndErrors(t *testing.T) {
	f := &fake{
		trees: map[string][]github.TreeEntry{
			"o/Root":   tree("Root.toc"),
			"o/Known":  tree("A/A.toc", "B/B.toc"),
			"o/Rel":    tree("Rel/Rel.toc"),
			"o/None":   tree("README.md"),
			"o/Wrong":  tree("W/W.toc"),
			"o/Broken": nil,
		},
		treeErr: map[string]error{"o/Broken": errors.New("API rate limit exceeded\nsecond line")},
		files: map[string]string{
			"o/Root|Root.toc": "## Interface: 16001\n", "o/Rel|Rel/Rel.toc": "## Interface: 99\n", "o/Wrong|W/W.toc": "## Interface: 1\n",
		},
		releases: map[string]github.Release{
			"o/Rel":   {Assets: []github.Asset{{Name: "Rel-forever.zip"}, {Name: "notes.txt"}}},
			"o/Known": {Assets: []github.Asset{{Name: "Known.zip"}}},
		},
	}
	s := &Searcher{Src: f}
	q := Query{Interface: 16001, Flavor: "forever"}
	ctx := context.Background()
	if i := s.Inspect(ctx, Hit{Repo: repo("o/Root", 1)}, q); !i.Compat || i.Subdirs != nil {
		t.Fatalf("a root addon needs no subdir: %+v", i)
	}
	reads := f.reads
	if i := s.Inspect(ctx, Hit{Repo: repo("o/Known", 1), KnownTocs: []string{"B/B.toc"}}, q); !i.Compat || fmt.Sprint(i.Subdirs) != "[B]" || i.Mode != "release" || i.ReleaseFlavor || f.reads > reads+1 {
		t.Fatalf("known tocs are only read once more, for the details: %+v", i)
	}
	if i := s.Inspect(ctx, Hit{Repo: repo("o/Rel", 1)}, q); !i.Compat || !i.ReleaseFlavor || i.Mode != "release" {
		t.Fatalf("a zip made for the flavor counts: %+v", i)
	}
	if i := s.Inspect(ctx, Hit{Repo: repo("o/None", 1)}, q); i.Compat || i.Error != "" {
		t.Fatalf("%+v", i)
	}
	if i := s.Inspect(ctx, Hit{Repo: repo("o/Wrong", 1)}, q); i.Compat || fmt.Sprint(i.Interfaces) != "[1]" {
		t.Fatalf("%+v", i)
	}
	if i := s.Inspect(ctx, Hit{Repo: repo("o/Broken", 1)}, q); i.Error != "API rate limit exceeded" {
		t.Fatalf("%+v", i)
	}
}

func TestRunInspectsEverythingAndCachesWhatWorked(t *testing.T) {
	f := &fake{
		repos:   map[string][]github.Repo{"a topic:world-of-warcraft": {repo("o/A", 9, "wow"), repo("o/B", 4, "wow")}},
		trees:   map[string][]github.TreeEntry{"o/A": tree("A/A.toc"), "o/B": tree("B/B.toc")},
		treeErr: map[string]error{"o/B": errBoom},
		files:   map[string]string{"o/A|A/A.toc": "## Interface: 16001\n"},
	}
	s := &Searcher{Src: f, Cache: &cache.Store{Dir: t.TempDir()}}
	var last [2]int
	infos, err := s.Run(context.Background(), Query{Terms: "a", Limit: 5, Interface: 16001}, func(d, n int) { last = [2]int{d, n} })
	if err != nil || len(infos) != 2 || infos[0].Repo != "o/A" || !infos[0].Compat || infos[1].Error == "" || last != [2]int{2, 2} {
		t.Fatalf("%+v %v %v", infos, err, last)
	}
	trees := f.trees_
	s.Run(context.Background(), Query{Terms: "a", Limit: 5, Interface: 16001}, nil)
	if f.trees_ != trees+1 {
		t.Fatalf("only the failed one is looked at again: %d -> %d", trees, f.trees_)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Run(ctx, Query{Terms: "a", Limit: 5, Interface: 16001, Fresh: true}, nil); err == nil {
		t.Fatal("a stopped search says so")
	}
	f.repoErr = map[string]error{"a in:name": errBoom, "a topic:world-of-warcraft": errBoom}
	if _, err := s.Run(context.Background(), Query{Terms: "a", Limit: 5, Fresh: true}, nil); err == nil {
		t.Fatal("a failed search says so")
	}
}

func TestEntryForWhatWasFound(t *testing.T) {
	e, err := Info{Repo: "o/A", Mode: "main", Branch: "dev", Subdirs: []string{"A", "A_Opt"}}.Entry()
	if err != nil || e.Branch != "dev" || len(e.Subdir) != 2 || e.Mode != "main" {
		t.Fatalf("%+v %v", e, err)
	}
	e, _ = Info{Repo: "o/A", Mode: "release", Branch: "dev", Subdirs: []string{"A"}}.Entry()
	if e.Branch != "" || e.Subdir != nil || e.Mode != "release" {
		t.Fatalf("a release zip has its own layout: %+v", e)
	}
	if _, err := (Info{Repo: "bad", Mode: "main"}).Entry(); err == nil {
		t.Fatal("a bad repo is no entry")
	}
}

func TestInterleaveAndLimit(t *testing.T) {
	a := []Hit{{Repo: repo("o/a1", 1)}, {Repo: repo("o/a2", 1)}}
	b := []Hit{{Repo: repo("o/b1", 1)}}
	if names(interleave([][]Hit{a, b}, 10)) != "o/a1,o/b1,o/a2" || names(interleave([][]Hit{a, b}, 2)) != "o/a1,o/b1" || interleave(nil, 3) != nil {
		t.Fatal(names(interleave([][]Hit{a, b}, 10)))
	}
}

func TestSortByStarsKeepsTheOrderOfEqualOnes(t *testing.T) {
	in := []Info{{Repo: "a", Stars: 1}, {Repo: "b", Stars: 9}, {Repo: "c", Stars: 1}, {Repo: "d", Stars: 5}}
	SortByStars(in)
	var got []string
	for _, i := range in {
		got = append(got, i.Repo)
	}
	if strings.Join(got, "") != "bdac" {
		t.Fatal(got)
	}
}

func TestDescribeReadsTheTocAndTheIcon(t *testing.T) {
	pic := image.NewNRGBA(image.Rect(0, 0, 100, 60))
	for i := range pic.Pix {
		pic.Pix[i] = 255
	}
	toc := "## Interface: 16001\n## Title: |cff00ff00Fine|r Addon\n## Author: Someone\n## Notes: Does it all.\n## Version: 2.1\n" +
		"## IconTexture: Interface\\AddOns\\A\\art\\logo\n"
	f := &fake{
		repos: map[string][]github.Repo{"a topic:world-of-warcraft": {repo("o/A", 9, "wow"), repo("o/B", 4, "wow"), repo("o/C", 1, "wow")}},
		trees: map[string][]github.TreeEntry{
			"o/A": tree("A/A.toc", "A/art/logo.png"), "o/B": tree("B/B.toc"), "o/C": tree("C/C.toc", "C/art/logo.png")},
		files: map[string]string{
			"o/A|A/A.toc": toc, "o/A|A/art/logo.png": string(icon.PNG(pic)),
			"o/B|B/B.toc": "## Interface: 16001\n## IconTexture: Interface\\Icons\\Trade_Fishing\n## Title: B\n",
			"o/C|C/C.toc": strings.Replace(toc, "AddOns\\A\\", "AddOns\\C\\", 1), "o/C|C/art/logo.png": "not a picture",
		},
	}
	s := &Searcher{Src: f}
	infos, err := s.Run(context.Background(), Query{Terms: "a", Limit: 5, Interface: 16001}, nil)
	if err != nil || len(infos) != 3 {
		t.Fatal(infos, err)
	}
	a := infos[0]
	if a.Title != "Fine Addon" || a.Author != "Someone" || a.Notes != "Does it all." || a.Version != "2.1" {
		t.Fatalf("%+v", a)
	}
	img, err := png.Decode(bytes.NewReader(a.Icon))
	if err != nil || img.Bounds().Dx() != iconSide || img.Bounds().Dy() != iconSide*60/100 {
		t.Fatalf("a small picture of the icon: %v %v", img, err)
	}
	if infos[1].Title != "B" || infos[1].Icon != nil {
		t.Fatalf("the game's own icons are not in a repository: %+v", infos[1])
	}
	if infos[2].Title != "Fine Addon" || infos[2].Icon != nil {
		t.Fatalf("a picture that cannot be read is no icon: %+v", infos[2])
	}
	// a missing .toc file and a missing icon file are no errors either
	delete(f.files, "o/A|A/art/logo.png")
	delete(f.files, "o/B|B/B.toc")
	infos, _ = s.Run(context.Background(), Query{Terms: "a", Limit: 5, Interface: 16001, Fresh: true}, nil)
	if infos[0].Title == "" || infos[0].Icon != nil || infos[1].Compat {
		t.Fatalf("%+v %+v", infos[0], infos[1])
	}
}

func TestPagesComeMostStarredFirstAndCostNoNewSearch(t *testing.T) {
	f := &fake{repos: map[string][]github.Repo{
		"fish in:name":           {repo("o/Low", 1, "wow addon"), repo("o/Top", 90, "wow addon")},
		"fish topic:wow-forever": {repo("o/Mid", 20, "", "Lua"), repo("o/Low", 1)},
	}}
	cache := &cache.Store{Dir: t.TempDir()}
	s := &Searcher{Src: f, Cache: cache}
	ctx := context.Background()
	q := Query{Terms: "fish", Limit: 2, Flavor: "forever"}
	p, err := s.FindPage(ctx, q)
	if err != nil || names(p.Hits) != "o/Top,o/Mid" || !p.More {
		t.Fatalf("first page %s more=%v err=%v", names(p.Hits), p.More, err)
	}
	asked := len(f.queries)
	q.Offset = 2
	p, err = s.FindPage(ctx, q)
	if err != nil || names(p.Hits) != "o/Low" || p.More {
		t.Fatalf("second page %s more=%v err=%v", names(p.Hits), p.More, err)
	}
	if len(f.queries) != asked {
		t.Fatalf("the next page asked GitHub again: %d -> %d", asked, len(f.queries))
	}
	q.Offset = 50
	if p, _ = s.FindPage(ctx, q); len(p.Hits) != 0 || p.More {
		t.Fatalf("past the end: %v", p)
	}
	q.Offset, q.Limit = -3, 0
	if p, _ = s.FindPage(ctx, q); len(p.Hits) != 3 {
		t.Fatalf("no limit means everything: %v", p)
	}
}

func TestFindByFolderFindsASuiteInARepositoryOfAnotherName(t *testing.T) {
	f := &fake{
		code: []github.CodeHit{
			{Repo: "d/Suite", Path: "DBM-Core/DBM-Core.toc"},
			{Repo: "d/Suite", Path: "Other/DBM-Core/DBM-Core.toc"},                      // the same repository twice
			{Repo: "e/Backup", Path: "_retail_/Interface/AddOns/dbm-core/DBM-Core.toc"}, // a folder in a copy of somebody's AddOns
			{Repo: "x/Misplaced", Path: "Elsewhere/DBM-Core.toc"},                       // the .toc is not in a folder of that name
			{Repo: "y/Named", Path: "DBM-Core/Other.toc"},                               // another file
			{Repo: "z/Gone", Path: "DBM-Core/DBM-Core.toc"},                             // cannot be read
		},
		details: map[string]github.Repo{"d/Suite": {FullName: "d/Suite"}, "e/Backup": {FullName: "e/Backup"}},
	}
	hits, whole, err := (&Searcher{Src: f}).FindByFolder(context.Background(), "DBM-Core")
	if err != nil || len(hits) != 2 || hits[0].Repo.FullName != "d/Suite" || hits[1].Repo.FullName != "e/Backup" {
		t.Fatalf("%+v %v", hits, err)
	}
	if whole {
		t.Error("z/Gone could not be read: the answer is not whole")
	}
}

func TestFindByFolderSaysWhenTheAnswerIsWhole(t *testing.T) {
	f := &fake{
		code:    []github.CodeHit{{Repo: "d/Suite", Path: "DBM-Core/DBM-Core.toc"}},
		details: map[string]github.Repo{"d/Suite": {FullName: "d/Suite"}},
	}
	if hits, whole, err := (&Searcher{Src: f}).FindByFolder(context.Background(), "DBM-Core"); err != nil || !whole || len(hits) != 1 {
		t.Fatalf("%+v %v %v", hits, whole, err)
	}
	// a full page of results may have more behind it
	f.code = nil
	for i := 0; i < github.CodePageSize; i++ {
		f.code = append(f.code, github.CodeHit{Repo: "d/Suite", Path: "DBM-Core/DBM-Core.toc"})
	}
	if _, whole, _ := (&Searcher{Src: f}).FindByFolder(context.Background(), "DBM-Core"); whole {
		t.Error("GitHub may have had more")
	}
}

func TestFindByFolderHandsOnTheMostStarredOfManyCopies(t *testing.T) {
	f := &fake{details: map[string]github.Repo{}}
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("u%02d/Suite", i)
		f.code = append(f.code, github.CodeHit{Repo: name, Path: "DBM-Core/DBM-Core.toc"})
		f.details[name] = github.Repo{FullName: name, Stars: i}
	}
	hits, whole, err := (&Searcher{Src: f}).FindByFolder(context.Background(), "DBM-Core")
	if err != nil || len(hits) != maxFolderHits || whole {
		t.Fatalf("%d %v %v: cut short, so not whole", len(hits), whole, err)
	}
	// only the first maxFolderRepos were read, and of those the most starred come first
	if hits[0].Repo.Stars != maxFolderRepos-1 || hits[0].Repo.Stars < hits[1].Repo.Stars {
		t.Errorf("%d then %d", hits[0].Repo.Stars, hits[1].Repo.Stars)
	}
}

func TestFindByFolderSaysWhyItCouldNotSearch(t *testing.T) {
	f := &fake{codeErr: errBoom}
	if _, _, err := (&Searcher{Src: f}).FindByFolder(context.Background(), "Gargul"); !errors.Is(err, errBoom) {
		t.Errorf("%v", err)
	}
	// a name that could not be a folder is not sent to GitHub at all
	f.codeErr = errors.New("must not be asked")
	for _, name := range []string{"", "a b", "x y:z", "../x", "-x", "a\nb"} {
		if hits, whole, err := (&Searcher{Src: f}).FindByFolder(context.Background(), name); hits != nil || whole || err != nil {
			t.Errorf("%q: %v %v", name, hits, err)
		}
	}
}

func TestInspectAllKeepsTheOrderAndTellsTheProgress(t *testing.T) {
	f := &fake{trees: map[string][]github.TreeEntry{}}
	var hits []Hit
	for _, n := range []string{"o/a", "o/b", "o/c"} {
		hits = append(hits, Hit{Repo: github.Repo{FullName: n, DefaultBranch: "main"}})
	}
	last := 0
	infos := (&Searcher{Src: f}).InspectAll(context.Background(), hits, Query{}, func(done, total int) {
		if total != 3 || done < 1 || done > 3 {
			t.Errorf("%d of %d", done, total)
		}
		last = max(last, done)
	})
	if len(infos) != 3 || infos[0].Repo != "o/a" || infos[2].Repo != "o/c" || last != 3 {
		t.Fatalf("%+v %d", infos, last)
	}
}

func TestFindByFolderKnowsTheTocOfEachVersionOfTheGame(t *testing.T) {
	f := &fake{
		code: []github.CodeHit{
			{Repo: "g/Magic-Eraser", Path: "MagicEraser_Vanilla.toc"},            // the repository is the folder
			{Repo: "h/Pack", Path: "MagicEraser/MagicEraser-Mainline.toc"},       // in a folder of that name
			{Repo: "i/Other", Path: "MagicEraser_Extras/MagicEraser_Extras.toc"}, // another addon
			{Repo: "j/Longer", Path: "MagicEraserPlus.toc"},                      // another name
			{Repo: "k/Elsewhere", Path: "Stuff/MagicEraser_TBC.toc"},             // in a folder of another name
			{Repo: "l/Words", Path: "MagicEraser_Some Words.toc"},                // not a version suffix
			{Repo: "m/Long", Path: "MagicEraser_ThirteenChars1.toc"},             // too long to be one
			{Repo: "n/Plain", Path: "MAGICERASER.TOC"},                           // the case is no matter
		},
		details: map[string]github.Repo{
			"g/Magic-Eraser": {FullName: "g/Magic-Eraser"}, "h/Pack": {FullName: "h/Pack"}, "n/Plain": {FullName: "n/Plain"},
		},
	}
	hits, _, err := (&Searcher{Src: f}).FindByFolder(context.Background(), "MagicEraser")
	var got []string
	for _, h := range hits {
		got = append(got, h.Repo.FullName)
	}
	sort.Strings(got)
	if err != nil || strings.Join(got, ",") != "g/Magic-Eraser,h/Pack,n/Plain" {
		t.Fatalf("%v %v", got, err)
	}
	if f.lastCode != "filename:MagicEraser extension:toc" {
		t.Errorf("the query: %q", f.lastCode)
	}
}

func TestInspectReadsWhatAPkgmetaSaysTheRootAddonIsCalled(t *testing.T) {
	f := &fake{
		trees: map[string][]github.TreeEntry{
			"o/Thanks-for-the-Buff": tree("TFTB_Vanilla.toc", ".pkgmeta"),
			"o/Plain":               tree("Plain.toc"),
			"o/Big":                 tree("Big.toc", ".pkgmeta"),
			"o/Gone":                tree("Gone.toc", ".pkgmeta"),
		},
		files: map[string]string{
			"o/Thanks-for-the-Buff|TFTB_Vanilla.toc": "## Interface: 16001\n", "o/Plain|Plain.toc": "## Interface: 16001\n",
			"o/Big|Big.toc": "## Interface: 16001\n", "o/Gone|Gone.toc": "## Interface: 16001\n",
			"o/Thanks-for-the-Buff|.pkgmeta": "enable-nolib-creation: no\npackage-as: TFTB\n",
			"o/Big|.pkgmeta":                 strings.Repeat("x", 1<<20+1),
		},
	}
	f.trees["o/Libs"] = tree("Libs.toc", ".pkgmeta")
	f.files["o/Libs|Libs.toc"] = "## Interface: 16001\n"
	f.files["o/Libs|.pkgmeta"] = "externals:\n  Libs/A: https://github.com/l/a\n  Libs/B: https://github.com/l/b\n  Libs/C: https://repos.wowace.com/x\n"
	s := &Searcher{Src: f}
	q := Query{Interface: 16001, Flavor: "forever"}
	ctx := context.Background()
	if i := s.Inspect(ctx, Hit{Repo: repo("o/Libs", 1)}, q); i.Libs != 2 || i.LibsLost != 1 {
		t.Errorf("libraries it can and cannot fetch: %+v", i)
	}
	for repoName, want := range map[string]string{"o/Thanks-for-the-Buff": "TFTB", "o/Plain": "", "o/Big": "", "o/Gone": ""} {
		if i := s.Inspect(ctx, Hit{Repo: repo(repoName, 1)}, q); !i.Compat || i.Folder != want {
			t.Errorf("%s: %+v", repoName, i)
		}
	}
}

func TestSeveralWordsAreAlsoAskedOneByOneAndTheBestMatchComesFirst(t *testing.T) {
	q := queries("bigwigs forever", nil, Query{Flavor: "forever"})
	if j := strings.Join(q, "|"); !strings.Contains(j, "bigwigs in:name") || !strings.Contains(j, "forever in:name") {
		t.Fatalf("each word is asked on its own: %q", q)
	}
	if j := strings.Join(queries("fish", nil, Query{}), "|"); strings.Count(j, "in:name") != 1 {
		t.Fatalf("one word is asked once: %s", j)
	}
	f := &fake{repos: map[string][]github.Repo{
		"bigwigs forever in:name": {repo("o/BigWigs_Forever", 1, "modules for forever")},
		"bigwigs in:name":         {repo("BigWigsMods/BigWigs", 281, "boss warnings for wow")},
		"forever in:name":         {repo("o/ElvUI-Forever", 700, "ElvUI port for forever")},
	}}
	s := &Searcher{Src: f}
	hits, err := s.Find(context.Background(), Query{Terms: "bigwigs forever", Limit: 10, Flavor: "forever"})
	if err != nil {
		t.Fatal(err)
	}
	if names(hits) != "o/BigWigs_Forever,o/ElvUI-Forever,BigWigsMods/BigWigs" {
		t.Fatalf("more matching words first, then stars: %s", names(hits))
	}
}

func TestFindModulesKeepsTheRepositoriesThatRequireTheAddon(t *testing.T) {
	f := &fake{
		code: []github.CodeHit{{Repo: "o/LittleWigs", Path: "LittleWigs/LittleWigs.toc"}, {Repo: "o/Mention", Path: "Mention.toc"},
			{Repo: "o/Opt", Path: "Opt.toc"}},
		details: map[string]github.Repo{"o/LittleWigs": repo("o/LittleWigs", 116), "o/Mention": repo("o/Mention", 900), "o/Opt": repo("o/Opt", 5)},
		files: map[string]string{
			"o/LittleWigs|LittleWigs/LittleWigs.toc": "## Interface: 16001\n## RequiredDeps: bigwigs\n",
			"o/Mention|Mention.toc":                  "## Interface: 16001\n## Notes: works with BigWigs\n",
			"o/Opt|Opt.toc":                          "## Interface: 16001\n## OptionalDeps: BigWigs\n",
		},
	}
	s := &Searcher{Src: f}
	hits, complete, err := s.FindModules(context.Background(), "BigWigs", Query{Interface: 16001})
	if err != nil || !complete {
		t.Fatalf("%v %v", complete, err)
	}
	if names(hits) != "o/LittleWigs" || len(hits[0].KnownTocs) != 1 {
		t.Fatalf("only a required dependency counts: %s", names(hits))
	}
	if f.lastCode != "BigWigs 16001 extension:toc" {
		t.Fatalf("%q", f.lastCode)
	}
	if hits, _, _ := s.FindModules(context.Background(), "bad name", Query{}); hits != nil {
		t.Fatal("a name that is no folder is not searched for")
	}
}
