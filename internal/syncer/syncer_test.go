package syncer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/state"
)

func add(repo string) config.Addon { return config.Addon{Repo: repo, Mode: "release"} }

func repos(list []config.Addon) string {
	var r []string
	for _, a := range list {
		r = append(r, a.Repo)
	}
	return strings.Join(r, ",")
}

func TestMerge(t *testing.T) {
	a, b, c := add("o/a"), add("o/b"), add("o/c")
	b2 := config.Addon{Repo: "o/b", Mode: "main", Branch: "dev"}
	cases := []struct {
		name                string
		base, local, remote []config.Addon
		want                string
	}{
		{"nothing", nil, nil, nil, ""},
		{"added here", nil, []config.Addon{a}, nil, "o/a"},
		{"added there", nil, nil, []config.Addon{a}, "o/a"},
		{"added on both", nil, []config.Addon{a}, []config.Addon{b}, "o/a,o/b"},
		{"removed here", []config.Addon{a, b}, []config.Addon{a}, []config.Addon{a, b}, "o/a"},
		{"removed there", []config.Addon{a, b}, []config.Addon{a, b}, []config.Addon{a}, "o/a"},
		{"removed here but changed there", []config.Addon{b}, nil, []config.Addon{b2}, "o/b"},
		{"removed there but changed here", []config.Addon{b}, []config.Addon{b2}, nil, "o/b"},
		{"changed there", []config.Addon{b}, []config.Addon{b}, []config.Addon{b2}, "o/b"},
		{"order: local first", nil, []config.Addon{c, a}, []config.Addon{b, a}, "o/c,o/a,o/b"},
		{"case", nil, []config.Addon{add("O/A")}, []config.Addon{a}, "O/A"},
	}
	for _, tc := range cases {
		if got := repos(Merge(tc.base, tc.local, tc.remote)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	got := Merge([]config.Addon{b}, []config.Addon{b}, []config.Addon{b2})
	if got[0].Mode != "main" {
		t.Fatal("a change made on one side only goes through")
	}
	both := Merge([]config.Addon{b}, []config.Addon{{Repo: "o/b", Mode: "release", Asset: "x"}}, []config.Addon{b2})
	if both[0].Asset != "x" {
		t.Fatal("when both changed it, the local one wins")
	}
}

func TestSame(t *testing.T) {
	a := config.Addon{Repo: "o/a", Mode: "release", Subdir: []string{"x"}}
	if !same(a, a) || same(a, config.Addon{Repo: "o/a", Mode: "release", Subdir: []string{"y"}}) || same(a, config.Addon{Repo: "o/a", Mode: "main", Subdir: []string{"x"}}) {
		t.Fatal("same")
	}
	for _, f := range []func(*config.Addon){
		func(x *config.Addon) { x.AllModules = true }, func(x *config.Addon) { x.Asset = "a" },
		func(x *config.Addon) { x.Branch = "b" }, func(x *config.Addon) { x.Name = "n" }, func(x *config.Addon) { x.Repo = "o/z" },
	} {
		b := a
		f(&b)
		if same(a, b) {
			t.Fatalf("%+v", b)
		}
	}
}

func TestListFileRoundTripAndValidation(t *testing.T) {
	in := []config.Addon{{Repo: "o/a", Mode: "main", Branch: "dev", Subdir: []string{"A"}, AllModules: true}, add("o/b")}
	data, err := EncodeList(in)
	if err != nil || !strings.HasPrefix(string(data), "{\n  \"format\": 1,\n  \"addons\": [") || !strings.HasSuffix(string(data), "\n") {
		t.Fatalf("%q %v", data, err)
	}
	out, err := ParseList(data)
	if err != nil || !sameLists(in, out) {
		t.Fatalf("%+v %v", out, err)
	}
	if d, _ := EncodeList(nil); !strings.Contains(string(d), `"addons": []`) {
		t.Fatalf("%s", d)
	}
	for text, want := range map[string]string{
		`nonsense`:     "not JSON",
		`{"format":1}`: "no addons",
		`{"addons":[{"repo":"nonsense","mode":"main"}]}`: "repo",
		`{"addons":[{"repo":"o/a","mode":"evil"}]}`:      "mode",
	} {
		if _, err := ParseList([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
	if !sameLists(nil, nil) || sameLists(in, in[:1]) || sameLists(in, []config.Addon{in[0], add("o/c")}) {
		t.Fatal("sameLists")
	}
}

func (f *fakeFiles) IsPrivate(context.Context, string) (bool, error) {
	return !f.public, f.privErr
}

type fakeFiles struct {
	files   map[string]github.File
	public  bool
	privErr error
	putErr  error
	getErr  error
	puts    []string
	lastSHA string
}

func (f *fakeFiles) GetFile(_ context.Context, _, path, _ string) (github.File, error) {
	if f.getErr != nil {
		return github.File{}, f.getErr
	}
	file, ok := f.files[path]
	if !ok {
		return github.File{}, &github.APIError{Status: 404}
	}
	return file, nil
}

func (f *fakeFiles) PutFile(_ context.Context, _, path, _ string, data []byte, sha, _ string) error {
	if f.putErr != nil {
		return f.putErr
	}
	f.puts = append(f.puts, path)
	f.lastSHA = sha
	f.files[path] = github.File{Data: data, SHA: "new"}
	return nil
}

func TestTransports(t *testing.T) {
	ctx := context.Background()
	if _, err := New(config.Sync{}, nil); !errors.Is(err, ErrNotSetUp) {
		t.Fatalf("%v", err)
	}
	ff := &fakeFiles{files: map[string]github.File{"x": {Data: []byte("d"), SHA: "s"}}}
	tr, err := New(config.Sync{Repo: "o/n", Branch: "b"}, ff)
	if err != nil || tr.Where() != "github.com/o/n" {
		t.Fatalf("%v %v", tr, err)
	}
	if d, tok, ok, err := tr.Get(ctx, "x"); err != nil || !ok || string(d) != "d" || tok != "s" {
		t.Fatalf("%q %q %v %v", d, tok, ok, err)
	}
	if _, _, ok, err := tr.Get(ctx, "none"); ok || err != nil {
		t.Fatalf("a missing file is not an error: %v %v", ok, err)
	}
	ff.getErr = errBoom
	if _, _, _, err := tr.Get(ctx, "x"); !errors.Is(err, errBoom) {
		t.Fatalf("%v", err)
	}
	ff.putErr = errBoom
	if err := tr.Put(ctx, "x", nil, "s", "m"); err == nil || !strings.Contains(err.Error(), "run the sync again") || !errors.Is(err, errBoom) {
		t.Fatalf("%v", err)
	}
	ff.putErr = nil
	if err := tr.Put(ctx, "y", []byte("z"), "", "m"); err != nil || ff.files["y"].SHA != "new" {
		t.Fatalf("%v", err)
	}

	dir := t.TempDir()
	tr, _ = New(config.Sync{Dir: dir}, nil)
	if tr.Where() != dir {
		t.Fatal(tr.Where())
	}
	if _, _, ok, err := tr.Get(ctx, "a.json"); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if err := tr.Put(ctx, "sub/a.json", []byte("hi"), "", ""); err != nil {
		t.Fatal(err)
	}
	if d, tok, ok, err := tr.Get(ctx, "sub/a.json"); err != nil || !ok || string(d) != "hi" || tok == "" {
		t.Fatalf("%q %q %v %v", d, tok, ok, err)
	}
	os.WriteFile(filepath.Join(dir, "d"), nil, 0o644)
	os.Mkdir(filepath.Join(dir, "isdir"), 0o755)
	if _, _, _, err := tr.Get(ctx, "isdir"); err == nil {
		t.Fatal("a folder is not a file")
	}
}

var errBoom = errors.New("boom")

type fakeApplier struct {
	installed, removed []string
	failInstall        map[string]bool
	failUninstall      bool
}

func (f *fakeApplier) Install(_ context.Context, a config.Addon) error {
	if f.failInstall[a.Repo] {
		return errBoom
	}
	f.installed = append(f.installed, a.Repo)
	return nil
}

func (f *fakeApplier) Uninstall(_ context.Context, a config.Addon) error {
	if f.failUninstall {
		return errBoom
	}
	f.removed = append(f.removed, a.Repo)
	return nil
}

type world struct {
	t     *testing.T
	dir   string
	tr    *Dir
	store *state.Store
	ap    *fakeApplier
}

func newWorld(t *testing.T) *world {
	dir := t.TempDir()
	return &world{t, dir, &Dir{Path: filepath.Join(dir, "remote")}, state.New(filepath.Join(dir, "state.json")), &fakeApplier{failInstall: map[string]bool{}}}
}

func (w *world) run(p *config.Prefix, o Options) Result {
	w.t.Helper()
	o.Host = "h"
	r, err := List(context.Background(), w.tr, w.store, p, w.ap, o)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

func (w *world) remote() []config.Addon {
	data, _, ok, err := w.tr.Get(context.Background(), "p.json")
	if err != nil || !ok {
		w.t.Fatalf("%v %v", ok, err)
	}
	l, err := ParseList(data)
	if err != nil {
		w.t.Fatal(err)
	}
	return l
}

func (w *world) base() string {
	b, err := w.store.SyncBase("p")
	if err != nil {
		w.t.Fatal(err)
	}
	return repos(b)
}

func prefix(addons ...config.Addon) *config.Prefix { return &config.Prefix{Name: "p", Addons: addons} }

func TestFirstSyncPushesAndSecondMachinePulls(t *testing.T) {
	w := newWorld(t)
	p1 := prefix(add("o/a"), add("o/b"))
	r := w.run(p1, Options{Action: Both})
	if !r.Pushed || r.Remote != 0 || r.Local != 2 || repos(w.remote()) != "o/a,o/b" || w.base() != "o/a,o/b" {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(r.Describe(), "[p] "+w.tr.Path+"/p.json: 2 here, 0 there, 0 to add here, 0 removed there, will push") {
		t.Fatal(r.Describe())
	}
	// a second machine: its own state
	w2 := &world{t, w.dir, w.tr, state.New(filepath.Join(w.dir, "state2.json")), &fakeApplier{failInstall: map[string]bool{}}}
	p2 := prefix(add("o/c"))
	r = w2.run(p2, Options{Action: Both})
	if strings.Join(w2.ap.installed, ",") != "o/a,o/b" || repos(p2.Addons) != "o/c,o/a,o/b" || !r.Dirty || !r.Pushed || repos(w.remote()) != "o/c,o/a,o/b" {
		t.Fatalf("%+v %v %v", r, w2.ap.installed, repos(p2.Addons))
	}
	// the first machine gets o/c
	r = w.run(p1, Options{Action: Both})
	if strings.Join(w.ap.installed, ",") != "o/c" || repos(p1.Addons) != "o/a,o/b,o/c" || r.Pushed || r.WillPush {
		t.Fatalf("%+v", r)
	}
	r = w.run(p1, Options{Action: Both})
	if r.Dirty || len(r.Added) != 0 || r.WillPush {
		t.Fatalf("nothing more to do: %+v", r)
	}
}

func TestStatusAndDryRunChangeNothing(t *testing.T) {
	w := newWorld(t)
	w.tr.Put(context.Background(), "p.json", mustEncode(t, add("o/x")), "", "")
	for _, o := range []Options{{Action: Status}, {Action: Both, DryRun: true}} {
		p := prefix(add("o/a"))
		r := w.run(p, o)
		if len(r.Added) != 1 || !r.WillPush || r.Pushed || r.Dirty || repos(p.Addons) != "o/a" || w.ap.installed != nil || w.base() != "" {
			t.Fatalf("%+v", r)
		}
	}
	if repos(w.remote()) != "o/x" {
		t.Fatal("remote untouched")
	}
}

func mustEncode(t *testing.T, a ...config.Addon) []byte {
	d, err := EncodeList(a)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRemovedOnTheOtherSideIsOnlyOfferedUnlessPruned(t *testing.T) {
	w := newWorld(t)
	p := prefix(add("o/a"), add("o/b"))
	w.run(p, Options{Action: Both})
	// the other machine removes o/b
	w.tr.Put(context.Background(), "p.json", mustEncode(t, add("o/a")), "", "")
	r := w.run(p, Options{Action: Both})
	if repos(r.Dropped) != "o/b" || repos(p.Addons) != "o/a,o/b" || w.ap.removed != nil || r.Pushed {
		t.Fatalf("kept without --prune: %+v", r)
	}
	if w.base() != "o/a,o/b" {
		t.Fatalf("still offered next time: %q", w.base())
	}
	r = w.run(p, Options{Action: Both, Prune: true})
	if strings.Join(w.ap.removed, ",") != "o/b" || repos(p.Addons) != "o/a" || !r.Pruned || !r.Dirty || w.base() != "o/a" {
		t.Fatalf("%+v base=%q", r, w.base())
	}
	// a failed uninstall leaves it on the list
	w.run(p, Options{Action: Both})
	p.Addons = append(p.Addons, add("o/z"))
	w.tr.Put(context.Background(), "p.json", mustEncode(t, add("o/a")), "", "")
	w.store.SaveSyncBase("p", []config.Addon{add("o/a"), add("o/z")})
	w.ap.failUninstall = true
	r = w.run(p, Options{Action: Pull, Prune: true})
	if r.Failed["o/z"] == nil || repos(p.Addons) != "o/a,o/z" {
		t.Fatalf("%+v", r)
	}
}

func TestChangedOnTheOtherSideIsTaken(t *testing.T) {
	w := newWorld(t)
	p := prefix(add("o/a"))
	w.run(p, Options{Action: Both})
	w.tr.Put(context.Background(), "p.json", mustEncode(t, config.Addon{Repo: "o/a", Mode: "main", Branch: "dev"}), "", "")
	r := w.run(p, Options{Action: Both})
	if len(r.Changed) != 1 || p.Addons[0].Mode != "main" || !r.Dirty || w.ap.installed != nil {
		t.Fatalf("%+v %+v", r, p.Addons)
	}
}

func TestFailedInstallIsRetried(t *testing.T) {
	w := newWorld(t)
	w.tr.Put(context.Background(), "p.json", mustEncode(t, add("o/a"), add("o/b")), "", "")
	w.ap.failInstall["o/b"] = true
	p := prefix()
	r := w.run(p, Options{Action: Both})
	if repos(p.Addons) != "o/a" || r.Failed["o/b"] == nil || w.base() != "o/a" || r.Pushed {
		t.Fatalf("%+v base=%q", r, w.base())
	}
	w.ap.failInstall["o/b"] = false
	r = w.run(p, Options{Action: Both})
	if repos(p.Addons) != "o/a,o/b" || len(r.Failed) != 0 || w.base() != "o/a,o/b" {
		t.Fatalf("%+v", r)
	}
}

func TestPushOnlyAndPullOnly(t *testing.T) {
	w := newWorld(t)
	w.tr.Put(context.Background(), "p.json", mustEncode(t, add("o/x")), "", "")
	p := prefix(add("o/a"))
	r := w.run(p, Options{Action: Push})
	if repos(p.Addons) != "o/a" || w.ap.installed != nil || !r.Pushed || repos(w.remote()) != "o/a,o/x" {
		t.Fatalf("push does not install: %+v %v", r, repos(w.remote()))
	}
	// pull only: a removal made here and not pushed must not come back
	w2 := newWorld(t)
	w2.tr.Put(context.Background(), "p.json", mustEncode(t, add("o/a"), add("o/b")), "", "")
	p2 := prefix(add("o/a"), add("o/b"))
	w2.run(p2, Options{Action: Both})
	p2.Addons = p2.Addons[:1] // removed here
	r = w2.run(p2, Options{Action: Pull})
	if r.Pushed || len(p2.Addons) != 1 || w2.base() != "o/a,o/b" {
		t.Fatalf("%+v base=%q", r, w2.base())
	}
	r = w2.run(p2, Options{Action: Push})
	if !r.Pushed || repos(w2.remote()) != "o/a" {
		t.Fatalf("the removal goes out when pushed: %+v", r)
	}
}

func TestErrorsAreReturned(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.tr.Put(ctx, "p.json", []byte("junk"), "", "")
	if _, err := List(ctx, w.tr, w.store, prefix(), w.ap, Options{Action: Both}); err == nil {
		t.Fatal("a bad remote file")
	}
	os.WriteFile(filepath.Join(w.dir, "state.json"), []byte("{"), 0o644)
	if _, err := List(ctx, w.tr, w.store, prefix(), w.ap, Options{Action: Both}); err == nil {
		t.Fatal("a bad state file")
	}
	ff := &fakeFiles{files: map[string]github.File{}, getErr: errBoom}
	w2 := newWorld(t)
	if _, err := List(ctx, &Repo{Files: ff, Name: "o/n"}, w2.store, prefix(), w2.ap, Options{Action: Both}); !errors.Is(err, errBoom) {
		t.Fatalf("%v", err)
	}
	ff.getErr, ff.putErr = nil, errBoom
	if _, err := List(ctx, &Repo{Files: ff, Name: "o/n"}, w2.store, prefix(add("o/a")), w2.ap, Options{Action: Both}); !errors.Is(err, errBoom) {
		t.Fatalf("%v", err)
	}
	if w2.base() != "" {
		t.Fatal("nothing is agreed when the push failed")
	}
	if _, err := List(ctx, &Repo{Files: ff, Name: "o/n"}, w2.store, prefix(), w2.ap, Options{Action: Status}); err != nil {
		t.Fatalf("an empty prefix and no file is fine: %v", err)
	}
}

func TestRepoTransportWritesWithTheTokenItWasGiven(t *testing.T) {
	ff := &fakeFiles{files: map[string]github.File{"p.json": {Data: mustEncode(t, add("o/x")), SHA: "abc"}}}
	w := newWorld(t)
	p := prefix(add("o/a"))
	r, err := List(context.Background(), &Repo{Files: ff, Name: "o/n"}, w.store, p, w.ap, Options{Action: Both, Host: "h"})
	if err != nil || !r.Pushed || ff.lastSHA != "abc" || len(ff.puts) != 1 {
		t.Fatalf("%+v %v %q", r, err, ff.lastSHA)
	}
}

// otherMachine is a second machine on the same sync target: it has its own state.
func otherMachine(w *world) *world {
	m := newWorld(w.t)
	m.tr = w.tr
	return m
}

func TestReleasesOnlyLeavesBranchAddonsFromTheOtherSideForLater(t *testing.T) {
	w := newWorld(t)
	w.run(prefix(add("o/rel"), config.Addon{Repo: "o/branch", Mode: "main"}), Options{Action: Push})

	m := otherMachine(w)
	mine := prefix()
	r := m.run(mine, Options{Action: Pull, ReleasesOnly: true})
	if got := strings.Join(m.ap.installed, ","); got != "o/rel" {
		t.Fatalf("only the release addon is installed: %q", got)
	}
	if len(r.Skipped) != 1 || r.Skipped[0].Repo != "o/branch" || len(r.Added) != 1 {
		t.Fatalf("%+v", r)
	}
	if len(mine.Addons) != 1 || mine.Addons[0].Repo != "o/rel" {
		t.Fatalf("the branch addon is not on the list: %+v", mine.Addons)
	}
	if m.base() != "o/rel" {
		t.Fatalf("what was held back stays out of the base: %q", m.base())
	}
	// a sync that pushes too does not lose it on the other side
	m.run(mine, Options{Action: Both, ReleasesOnly: true})
	if got := repos(m.remote()); !strings.Contains(got, "o/branch") {
		t.Fatalf("the list there lost the branch addon: %q", got)
	}
	// a normal run takes it
	m.run(mine, Options{Action: Pull})
	if got := strings.Join(m.ap.installed, ","); got != "o/rel,o/branch" {
		t.Fatalf("%q", got)
	}
}

func TestReleasesOnlyHoldsBackAChangeToABranchToo(t *testing.T) {
	w := newWorld(t)
	theirs := prefix(add("o/x"))
	w.run(theirs, Options{Action: Push})
	m := otherMachine(w)
	mine := prefix()
	m.run(mine, Options{Action: Pull})
	theirs.Addons[0].Mode = "main" // the other side now follows the branch
	w.run(theirs, Options{Action: Push})
	r := m.run(mine, Options{Action: Pull, ReleasesOnly: true})
	if len(r.Skipped) != 1 || mine.Addons[0].Mode != "release" {
		t.Fatalf("%+v %+v", r, mine.Addons)
	}
	m.run(mine, Options{Action: Both, ReleasesOnly: true})
	if m.remote()[0].Mode != "main" {
		t.Fatal("our old mode was sent back over theirs")
	}
	m.run(mine, Options{Action: Pull})
	if mine.Addons[0].Mode != "main" {
		t.Fatal("a normal run follows the change")
	}
}

func TestSettingsAreOnlyUploadedToAPrivateRepo(t *testing.T) {
	m := newMachine(t, "DBM")
	m.write("SavedVariables/DBM.lua", "DBM = {1}\n", 1000)
	ctx := context.Background()
	opt := SettingsOptions{Pull: true, Push: true, BackupDir: m.backup, Host: "h"}
	try := func(ff *fakeFiles, o SettingsOptions) error {
		_, err := Settings(ctx, &Repo{Files: ff, Name: "o/n"}, m.store, m.spec, o)
		return err
	}

	pub := &fakeFiles{files: map[string]github.File{}, public: true}
	if err := try(pub, opt); err == nil || !strings.Contains(err.Error(), "not private") || len(pub.puts) != 0 {
		t.Fatalf("a public repo gets nothing: %v %v", err, pub.puts)
	}
	unsure := &fakeFiles{files: map[string]github.File{}, privErr: errBoom}
	if err := try(unsure, opt); !errors.Is(err, errBoom) || len(unsure.puts) != 0 {
		t.Fatalf("when it cannot be checked nothing is sent: %v %v", err, unsure.puts)
	}
	allow := opt
	allow.AllowPublic = true
	if err := try(pub, allow); err != nil || len(pub.puts) != 1 {
		t.Fatalf("explicitly allowed: %v %v", err, pub.puts)
	}
	priv := &fakeFiles{files: map[string]github.File{}}
	if err := try(priv, opt); err != nil || len(priv.puts) != 1 {
		t.Fatalf("a private repo: %v %v", err, priv.puts)
	}
	// reading and the dry run never ask
	dry := opt
	dry.DryRun = true
	if err := try(&fakeFiles{files: map[string]github.File{}, privErr: errBoom}, dry); err != nil {
		t.Fatal(err)
	}
}
