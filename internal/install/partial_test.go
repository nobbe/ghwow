package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/progress"
)

// partialFake is a Source that can also list a repository and hand out single files.
type partialFake struct {
	*fake
	mu        sync.Mutex
	tree      []github.TreeEntry
	truncated bool
	files     map[string]string
	treeErr   error
	fileErr   map[string]error
	reads     []string
}

func (p *partialFake) TreeFull(context.Context, string, string) ([]github.TreeEntry, bool, error) {
	return p.tree, p.truncated, p.treeErr
}

func (p *partialFake) RawFile(_ context.Context, _, path, _ string) ([]byte, error) {
	p.mu.Lock()
	p.reads = append(p.reads, path)
	p.mu.Unlock()
	return []byte(p.files[path]), p.fileErr[path]
}

func blob(path string, size int64) github.TreeEntry {
	return github.TreeEntry{Path: path, Type: "blob", Size: size}
}

// bigRepo has two addons, and a tarball that holds both.
func bigRepo(t *testing.T) *partialFake {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t,
		entry{Name: "o-r-c51fa88/"},
		entry{Name: "o-r-c51fa88/Fish/Fish.toc", Body: "## Interface: 16001\n"},
		entry{Name: "o-r-c51fa88/Fish/from-the-tarball.lua", Body: "tar"},
		entry{Name: "o-r-c51fa88/Huge/Huge.toc", Body: "## Interface: 16001\n"})
	return &partialFake{fake: f, fileErr: map[string]error{},
		tree:  []github.TreeEntry{{Path: "Fish", Type: "tree"}, blob("Fish/Fish.toc", 20), blob("Fish/fish.lua", 5), blob("Huge/Huge.toc", 20), blob("Huge/world.db", 900000)},
		files: map[string]string{"Fish/Fish.toc": "## Interface: 16001\n", "Fish/fish.lua": "fish"}}
}

var fishOnly = config.Addon{Repo: "o/r", Mode: "main", Branch: "main", Subdir: []string{"Fish"}}

func TestOnlyTheWantedFoldersAreFetchedWhenTheSourceCanList(t *testing.T) {
	p := bigRepo(t)
	e := newEnv(t, p.fake)
	e.inst = New(p)
	e.inst.Limits = big
	var stages []string
	var lastDone, lastTotal int64
	ctx := progress.With(context.Background(), func(stage string, done, total int64) {
		if len(stages) == 0 || stages[len(stages)-1] != stage {
			stages = append(stages, stage)
		}
		lastDone, lastTotal = done, total
	})
	res, err := e.inst.Install(ctx, e.sess, fishOnly, e.target, false)
	if err != nil || strings.Join(res.Folders, ",") != "Fish" {
		t.Fatalf("%+v %v", res, err)
	}
	for _, c := range p.calls {
		if strings.HasPrefix(c, "Tarball") {
			t.Fatalf("the whole repository was fetched: %v", p.calls)
		}
	}
	if len(p.reads) != 2 {
		t.Fatalf("only the two files of the folder: %v", p.reads)
	}
	got, _ := os.ReadFile(filepath.Join(e.target.AddonsDir, "Fish", "fish.lua"))
	if string(got) != "fish" {
		t.Fatalf("%q", got)
	}
	if _, err := os.Stat(filepath.Join(e.target.AddonsDir, "Huge")); err == nil {
		t.Fatal("the other addon was not installed")
	}
	if strings.Join(stages, ",") != "Downloading,Installing" || lastDone != 0 || lastTotal != 0 {
		t.Fatalf("%v %d/%d", stages, lastDone, lastTotal)
	}
}

func TestThePartialFetchReportsHowFarItIs(t *testing.T) {
	p := bigRepo(t)
	i := New(p)
	var done, total int64
	ctx := progress.With(context.Background(), func(stage string, d, tot int64) { done, total = d, tot })
	root, ok, err := i.fetchFolders(ctx, fishOnly, "sha", t.TempDir())
	if err != nil || !ok || done != 25 || total != 25 {
		t.Fatalf("%s %v %v %d/%d", root, ok, err, done, total)
	}
}

func TestTheWholeRepositoryIsFetchedWhenAPartialFetchIsNotPossible(t *testing.T) {
	cases := map[string]func(p *partialFake, a *config.Addon){
		"the listing was cut short": func(p *partialFake, _ *config.Addon) { p.truncated = true },
		"the listing failed":        func(p *partialFake, _ *config.Addon) { p.treeErr = errors.New("rate limit") },
		"no subdir asked for":       func(_ *partialFake, a *config.Addon) { a.Subdir = nil },
		"nothing in that folder":    func(_ *partialFake, a *config.Addon) { a.Subdir = []string{"Missing"} },
		"a file could not be had":   func(p *partialFake, _ *config.Addon) { p.fileErr["Fish/fish.lua"] = errors.New("boom") },
		"a file is too big":         func(p *partialFake, _ *config.Addon) { p.tree = append(p.tree, blob("Fish/big.tga", 5<<20)) },
		"too many files": func(p *partialFake, _ *config.Addon) {
			for n := 0; n <= partialMaxFiles; n++ {
				p.tree = append(p.tree, blob("Fish/f"+strings.Repeat("x", n%5)+string(rune('a'+n%26))+string(rune('a'+n/26))+".lua", 1))
			}
		},
		"an unsafe name": func(p *partialFake, _ *config.Addon) { p.tree = append(p.tree, blob("Fish/../../evil", 1)) },
	}
	for name, change := range cases {
		p := bigRepo(t)
		a := fishOnly
		change(p, &a)
		root, ok, err := New(p).fetchFolders(context.Background(), a, "sha", t.TempDir())
		if ok || err != nil || root != "" {
			t.Fatalf("%s: %q %v %v", name, root, ok, err)
		}
	}
	// and the install then goes on with the tarball
	p := bigRepo(t)
	p.truncated = true
	e := newEnv(t, p.fake)
	e.inst = New(p)
	e.inst.Limits = big
	if res, err := e.inst.Install(context.Background(), e.sess, fishOnly, e.target, false); err != nil || strings.Join(res.Folders, ",") != "Fish" {
		t.Fatalf("%+v %v", res, err)
	}
	if got, _ := os.ReadFile(filepath.Join(e.target.AddonsDir, "Fish", "from-the-tarball.lua")); string(got) != "tar" {
		t.Fatal("it came from the tarball")
	}
}

func TestAPartialFetchStopsWhenTheContextEnds(t *testing.T) {
	p := bigRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := New(p).fetchFolders(ctx, fishOnly, "sha", t.TempDir()); ok || err == nil {
		t.Fatalf("%v %v", ok, err)
	}
	p.treeErr = errors.New("x")
	if _, ok, err := New(p).fetchFolders(ctx, fishOnly, "sha", t.TempDir()); ok || err == nil {
		t.Fatalf("a listing that fails because the context ended says so: %v %v", ok, err)
	}
}

func TestAFolderThatCannotBeMadeIsAnError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, nil, 0o644)
	if _, ok, err := New(bigRepo(t)).fetchFolders(context.Background(), fishOnly, "sha", file); ok || err == nil {
		t.Fatalf("%v %v", ok, err)
	}
	if err := fetchOne(context.Background(), bigRepo(t), "o/r", "sha", t.TempDir(), "../out"); err == nil {
		t.Fatal("a path outside the folder is refused")
	}
	if err := fetchOne(context.Background(), bigRepo(t), "o/r", "sha", file, "Fish/fish.lua"); err == nil {
		t.Fatal("a folder cannot be made inside a file")
	}
}

func TestPathsFromAListingAreChecked(t *testing.T) {
	for p, want := range map[string]bool{
		"Fish/Fish.toc": true, "Fish/media/a b.tga": true, "": false, "/etc/passwd": false, "Fish/../x": false,
		"Fish//x": false, "./Fish": false, "Fish\\x": false, "Fish/\x00": false,
	} {
		if plainPath(p) != want {
			t.Fatalf("%q should be %v", p, want)
		}
	}
	if !under("Fish/a", []string{"Fish/"}) || under("Fisher/a", []string{"Fish"}) || !under("Any/thing", []string{""}) {
		t.Fatal("under")
	}
}
