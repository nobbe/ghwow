package app

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/icon"
	"ghwow/internal/lock"
	"ghwow/internal/search"
)

type fake struct {
	tarballs map[string][]byte
	sha      map[string]string
	release  map[string]github.Release
	assets   map[int64][]byte
	fail     map[string]error
}

func (f *fake) DefaultBranch(_ context.Context, r string) (string, error) { return "main", f.fail[r] }
func (f *fake) HeadSHA(_ context.Context, r, _ string) (string, error)    { return f.sha[r], f.fail[r] }
func (f *fake) LatestRelease(_ context.Context, r string) (github.Release, error) {
	if e := f.fail[r]; e != nil {
		return github.Release{}, e
	}
	rel, ok := f.release[r]
	if !ok {
		return rel, &github.APIError{Status: 404}
	}
	return rel, nil
}
func (f *fake) Tarball(_ context.Context, r, _ string) ([]byte, error) {
	if b, ok := f.tarballs[r]; ok {
		return b, nil
	}
	return nil, errors.New("no tarball")
}
func (f *fake) ReleaseAsset(_ context.Context, _ string, id int64) ([]byte, error) {
	return f.assets[id], nil
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for n, body := range files {
		w, _ := zw.Create(n)
		w.Write([]byte(body))
	}
	zw.Close()
	return b.Bytes()
}

const cfg = `
[[prefix]]
name = "p"
[[prefix.client]]
name = "forever"
addons_dir = "@F@"
interface = 16001
[[prefix.client]]
name = "retail"
addons_dir = "@R@"
interface = 110105
[[prefix.client]]
name = "broken"
addons_dir = "@B@"
[[prefix.addon]]
repo = "o/a"
mode = "release"
[[prefix.addon]]
repo = "o/b"
mode = "main"
[[prefix.addon]]
repo = "o/c"
mode = "release"
`

type env struct {
	t   *testing.T
	dir string
	s   *Service
	f   *fake
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	text := strings.NewReplacer("@F@", filepath.Join(dir, "f"), "@R@", filepath.Join(dir, "r"), "@B@", filepath.Join(dir, "b")).Replace(cfg)
	os.WriteFile(filepath.Join(dir, "addons.toml"), []byte(text), 0o644)
	f := &fake{
		sha: map[string]string{"o/b": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
		release: map[string]github.Release{
			"o/a": {TagName: "v1", Assets: []github.Asset{{ID: 1, Name: "A.zip"}}},
			"o/c": {TagName: "v3", Assets: []github.Asset{{ID: 3, Name: "C.zip"}}},
		},
		assets: map[int64][]byte{
			1: zipOf(t, map[string]string{"A/A.toc": "## Interface: 16001\n"}),
			3: zipOf(t, map[string]string{"C/C.toc": "## Interface: 110105\n"}), // not for forever
		},
		fail: map[string]error{},
	}
	return &env{t, dir, &Service{Paths: config.Paths{Config: filepath.Join(dir, "addons.toml"), State: filepath.Join(dir, "state", "state.json")}, Source: f}, f}
}

func TestClients(t *testing.T) {
	e := newEnv(t)
	cs, err := e.s.Clients()
	if err != nil || len(cs) != 3 {
		t.Fatalf("%v %v", cs, err)
	}
	if cs[0].Key != "p/forever" || cs[0].Interface != 16001 || cs[0].Err != "" || cs[0].Prefix != "p" || cs[0].Name != "forever" {
		t.Fatalf("%+v", cs[0])
	}
	if cs[2].Key != "p/broken" || !strings.Contains(cs[2].Err, "Interface") {
		t.Fatalf("a client that cannot be used says why: %+v", cs[2])
	}
	e.s.Paths.Config += ".none"
	if _, err := e.s.Clients(); err == nil {
		t.Fatal("no config")
	}
}

func TestRowsBeforeAndAfterInstall(t *testing.T) {
	e := newEnv(t)
	rows, err := e.s.Rows("p/forever")
	if err != nil || len(rows) != 3 || rows[0].Installed != "-" || rows[0].Kind != NotChecked || rows[0].Text() != "not checked" {
		t.Fatalf("%+v %v", rows, err)
	}
	if _, err := e.s.Rows("p/nope"); err == nil || !strings.Contains(err.Error(), "no client") {
		t.Fatalf("%v", err)
	}
	if _, err := e.s.Rows("p/broken"); err == nil {
		t.Fatal("a client without an Interface number cannot be opened")
	}
	if _, err := e.s.Update(context.Background(), "p/forever", nil, false); err != nil {
		t.Fatal(err)
	}
	rows, _ = e.s.Rows("p/forever")
	if rows[0].Installed != "v1" || rows[0].Folders[0] != "A" || rows[2].Kind != NotForClient || rows[2].Text() != "not for this client" {
		t.Fatalf("%+v", rows)
	}
}

func TestCheck(t *testing.T) {
	e := newEnv(t)
	rows, err := e.s.Check(context.Background(), "p/forever")
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Kind != Update || rows[0].Latest != "v1" || rows[0].Text() != "update -> v1" || rows[1].Latest != "bbbbbbb" {
		t.Fatalf("%+v", rows)
	}
	e.s.Update(context.Background(), "p/forever", nil, false)
	rows, _ = e.s.Check(context.Background(), "p/forever")
	if rows[0].Kind != UpToDate || rows[0].Text() != "up to date" {
		t.Fatalf("%+v", rows[0])
	}
	if rows[2].Kind != NotForClient {
		t.Fatalf("what was found to hold nothing for the client stays so: %+v", rows[2])
	}
	e.f.fail["o/a"] = errors.New("boom\nsecond line")
	rows, _ = e.s.Check(context.Background(), "p/forever")
	if rows[0].Kind != Failed || rows[0].Err != "boom" || rows[0].Text() != "error: boom" || rows[1].Kind == Failed {
		t.Fatalf("one failure is one row: %+v", rows)
	}
	if _, err := e.s.Check(context.Background(), "p/nope"); err == nil {
		t.Fatal("no such client")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.s.Check(ctx, "p/forever"); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
}

func TestUpdateSomeAndReport(t *testing.T) {
	e := newEnv(t)
	rep, err := e.s.Update(context.Background(), "p/forever", []string{"O/A"}, false)
	if err != nil || len(rep.Updated) != 1 || rep.Summary() != "1 updated" {
		t.Fatalf("%+v %v", rep, err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "f", "A")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "f", "C")); err == nil {
		t.Fatal("only the named addon")
	}
	e.f.fail["o/b"] = errors.New("boom")
	rep, _ = e.s.Update(context.Background(), "p/forever", nil, false)
	if len(rep.Updated) != 0 || len(rep.NotForClient) != 1 || len(rep.Failed) != 1 || rep.Summary() != "0 updated, 1 not for this client, 1 failed: o/b: boom" {
		t.Fatalf("%+v %q", rep, rep.Summary())
	}
	rep, _ = e.s.Update(context.Background(), "p/forever", []string{"o/c"}, false)
	if len(rep.NotForClient) != 1 {
		t.Fatalf("already known to be nothing for this client: %+v", rep)
	}
	rep, _ = e.s.Update(context.Background(), "p/forever", []string{"o/a"}, true)
	if len(rep.Updated) != 1 {
		t.Fatalf("force reinstalls: %+v", rep)
	}
	if _, err := e.s.Update(context.Background(), "p/nope", nil, false); err == nil {
		t.Fatal("no such client")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.s.Update(ctx, "p/forever", nil, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
}

func TestChooseAndRemember(t *testing.T) {
	e := newEnv(t)
	cs := []Client{{Key: "p/broken", Err: "x"}, {Key: "p/forever"}, {Key: "p/retail"}}
	if got := e.s.Choose(cs); got != "p/forever" {
		t.Fatalf("the first client that can be used: %q", got)
	}
	if err := e.s.Remember("p/retail"); err != nil {
		t.Fatal(err)
	}
	if got := e.s.Choose(cs); got != "p/retail" {
		t.Fatalf("what was chosen: %q", got)
	}
	e.s.Remember("p/broken")
	if got := e.s.Choose(cs); got != "p/forever" {
		t.Fatalf("a saved client that cannot be used is passed over: %q", got)
	}
	e.s.Remember("p/gone")
	if got := e.s.Choose(cs); got != "p/forever" {
		t.Fatalf("%q", got)
	}
	os.WriteFile(e.s.choiceFile(), []byte("{broken"), 0o644)
	if got := e.s.Choose(cs); got != "p/forever" {
		t.Fatalf("a damaged file is no choice: %q", got)
	}
	if got := e.s.Choose(nil); got != "" {
		t.Fatalf("%q", got)
	}
	e.s.Paths.State = filepath.Join(e.dir, "file", "sub", "state.json")
	os.WriteFile(filepath.Join(e.dir, "file"), nil, 0o644)
	if err := e.s.Remember("x"); err == nil {
		t.Fatal("cannot write")
	}
}

func TestStateErrorsAreReported(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(filepath.Dir(e.s.Paths.State), 0o755)
	os.WriteFile(e.s.Paths.State, []byte("{"), 0o644)
	if _, err := e.s.Rows("p/forever"); err == nil {
		t.Fatal("a broken state file")
	}
}

func TestUpdateWaitsForAnotherRunAndGivesUp(t *testing.T) {
	e := newEnv(t)
	old := updateWait
	defer func() { updateWait = old }()
	updateWait = 200 * time.Millisecond
	hold, err := lock.Take(context.Background(), filepath.Dir(e.s.Paths.State), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Update(context.Background(), "p/forever", nil, false); !errors.Is(err, lock.ErrBusy) {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "f", "A")); err == nil {
		t.Fatal("nothing is installed while another run holds the lock")
	}
	hold()
	if rep, err := e.s.Update(context.Background(), "p/forever", []string{"O/A"}, false); err != nil || len(rep.Updated) != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
}

// finder is GitHub's search with two repositories: one with an addon for forever, one without.
type finder struct {
	failSearch error
	stars      map[string]int // GetRepo; a repository that is not here is not found
	asked      atomic.Int32
}

func (f *finder) SearchRepos(context.Context, string, int, bool) ([]github.Repo, error) {
	return []github.Repo{
		{FullName: "o/new", Name: "new", DefaultBranch: "main", Stars: 40, Description: "wow addon"},
		{FullName: "o/a", Name: "a", DefaultBranch: "main", Stars: 9, Description: "wow addon"},
		{FullName: "o/old", Name: "old", DefaultBranch: "main", Stars: 1, Description: "wow addon"},
	}, f.failSearch
}
func (f *finder) SearchCode(context.Context, string) ([]github.CodeHit, error) {
	return nil, errors.New("x")
}
func (f *finder) GetRepo(_ context.Context, r string) (github.Repo, error) {
	f.asked.Add(1)
	if n, ok := f.stars[r]; ok {
		return github.Repo{FullName: r, Stars: n, DefaultBranch: "main"}, nil
	}
	return github.Repo{}, errors.New("x")
}
func (f *finder) Tree(_ context.Context, r, _ string) ([]github.TreeEntry, error) {
	n := strings.ToUpper(r[2:3]) + r[3:]
	return []github.TreeEntry{{Path: n + "/" + n + ".toc", Type: "blob"}}, nil
}
func (f *finder) RawFile(_ context.Context, r, _, _ string) ([]byte, error) {
	if r == "o/old" {
		return []byte("## Interface: 11508\n"), nil
	}
	return []byte("## Interface: 16001\n"), nil
}
func (f *finder) LatestRelease(context.Context, string) (github.Release, error) {
	return github.Release{}, &github.APIError{Status: 404}
}

type stars struct {
	set map[string]bool
	err error
}

func (s *stars) Starred(context.Context, int) (map[string]bool, error) { return s.set, s.err }
func (s *stars) Star(_ context.Context, r string) error {
	s.set[strings.ToLower(r)] = true
	return s.err
}
func (s *stars) Unstar(_ context.Context, r string) error {
	delete(s.set, strings.ToLower(r))
	return s.err
}

// find is a first-page search, the way the old window asked.
func (e *env) find(key, terms string, fresh bool) ([]Found, int, error) {
	r, err := e.s.Search(context.Background(), key, terms, 0, PageSize, fresh)
	return r.Found, r.Hidden, err
}

func (e *env) finding() *stars {
	st := &stars{set: map[string]bool{"o/new": true}}
	e.s.Finder, e.s.Starring = &finder{}, st
	e.s.Paths.Cache = filepath.Join(e.dir, "cache")
	return st
}

func TestSearchShowsWhatFitsMarksStarsAndInstalled(t *testing.T) {
	e := newEnv(t)
	e.finding()
	found, hidden, err := e.find("p/forever", "fine", false)
	if err != nil || len(found) != 2 || hidden != 1 {
		t.Fatalf("%+v %d %v", found, hidden, err)
	}
	if found[0].Repo != "o/new" || !found[0].Starred || found[0].Installed || found[0].Stars != 40 {
		t.Fatalf("%+v", found[0])
	}
	if found[1].Repo != "o/a" || found[1].Starred || !found[1].Installed {
		t.Fatalf("already on the list: %+v", found[1])
	}
	e.s.Starring = nil
	if found, _, _ := e.find("p/forever", "fine", true); found[0].Starred {
		t.Fatal("no marks without starring")
	}
	e.s.Starring = &stars{set: map[string]bool{}, err: errors.New("no login")}
	if found, _, err := e.find("p/forever", "fine", true); err != nil || found[0].Starred {
		t.Fatalf("a failing star list is no failing search: %v", err)
	}
}

func TestSearchErrors(t *testing.T) {
	e := newEnv(t)
	if _, _, err := e.find("p/forever", "x", false); err == nil {
		t.Fatal("no finder")
	}
	e.finding()
	for _, key := range []string{"p/nope", "p/broken"} {
		if _, _, err := e.find(key, "x", false); err == nil {
			t.Fatalf("%s", key)
		}
	}
	e.s.Finder = &finder{failSearch: errors.New("rate limit")}
	if _, _, err := e.find("p/forever", "x", true); err == nil {
		t.Fatal("a failed search says so")
	}
	e.s.Paths.Config += ".missing"
	if _, _, err := e.find("p/forever", "x", true); err == nil {
		t.Fatal("no config")
	}
}

func TestAddFoundInstallsAndPutsItOnTheList(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.f.sha["o/new"] = "cccccccccccccccccccccccccccccccccccccccc"
	e.f.tarballs = map[string][]byte{"o/new": tarOf(t, map[string]string{"New/New.toc": "## Interface: 16001\n"})}
	found, _, _ := e.find("p/forever", "x", false)
	if err := e.s.AddFound(context.Background(), "p/forever", found[0].Info, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "f", "New")); err != nil {
		t.Fatal("installed")
	}
	root, _ := config.Load(e.s.Paths.Config)
	if !hasAddon(root.Prefixes[0].Addons, "o/new") {
		t.Fatal("it is on the list")
	}
	if err := e.s.AddFound(context.Background(), "p/forever", found[0].Info, nil); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("twice: %v", err)
	}
	e.f.fail["o/gone"] = errors.New("gone")
	for _, tc := range []struct {
		key  string
		info search.Info
	}{{"p/nope", found[0].Info}, {"p/broken", found[0].Info}, {"p/forever", search.Info{Repo: "bad", Mode: "main"}}, {"p/forever", search.Info{Repo: "o/gone", Mode: "main", Branch: "main"}}} {
		if err := e.s.AddFound(context.Background(), tc.key, tc.info, nil); err == nil {
			t.Fatalf("%+v", tc)
		}
	}
	e.s.Paths.Config += ".missing"
	if err := e.s.AddFound(context.Background(), "p/forever", found[0].Info, nil); err == nil {
		t.Fatal("no config")
	}
}

func hasAddon(list []config.Addon, repo string) bool {
	for _, a := range list {
		if a.Repo == repo {
			return true
		}
	}
	return false
}

func TestSetStar(t *testing.T) {
	e := newEnv(t)
	if err := e.s.SetStar(context.Background(), "o/a", true); err == nil {
		t.Fatal("no starring here")
	}
	st := e.finding()
	if err := e.s.SetStar(context.Background(), "O/A", true); err != nil || !st.set["o/a"] {
		t.Fatalf("%v %v", err, st.set)
	}
	if err := e.s.SetStar(context.Background(), "o/a", false); err != nil || st.set["o/a"] {
		t.Fatalf("%v %v", err, st.set)
	}
}

func tarOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	tw.WriteHeader(&tar.Header{Name: "top/", Typeflag: tar.TypeDir, Mode: 0o755})
	for n, body := range files {
		tw.WriteHeader(&tar.Header{Name: "top/" + n, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))})
		tw.Write([]byte(body))
	}
	tw.Close()
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(raw.Bytes())
	zw.Close()
	return gz.Bytes()
}

func pngOf(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	return icon.PNG(img)
}

func TestRowsShowWhatTheTocSaysAndItsIcon(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.Update(context.Background(), "p/forever", nil, false); err != nil {
		t.Fatal(err)
	}
	addons := filepath.Join(e.dir, "f")
	toc := "## Interface: 16001\n## Title: |cff00ff00Fine|r\n## Author: Someone\n## Notes: Does it all.\n## Version: 1.2\n" +
		"## IconTexture: Interface\\AddOns\\a\\ART\\Logo\n"
	os.WriteFile(filepath.Join(addons, "A", "A.toc"), []byte(toc), 0o644)
	os.MkdirAll(filepath.Join(addons, "A", "art"), 0o755)
	os.WriteFile(filepath.Join(addons, "A", "art", "logo.png"), pngOf(100, 50), 0o644)
	rows, err := e.s.Rows("p/forever")
	if err != nil {
		t.Fatal(err)
	}
	r := rows[0]
	if r.Title != "Fine" || r.Author != "Someone" || r.Notes != "Does it all." || r.Version != "1.2" {
		t.Fatalf("%+v", r.Details)
	}
	img, err := png.Decode(bytes.NewReader(r.Icon))
	if err != nil || img.Bounds().Dx() != iconSide || img.Bounds().Dy() != iconSide/2 {
		t.Fatalf("a small icon: %v %v", img, err)
	}
	if rows[1].Title != "" || rows[1].Icon != nil {
		t.Fatalf("an addon that is not installed has no details: %+v", rows[1])
	}
	checked, _ := e.s.Check(context.Background(), "p/forever")
	if checked[0].Title != "Fine" {
		t.Fatal("checked rows have the details too")
	}
}

func TestLocalDetailsStayInTheAddonsFolder(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "X"), 0o755)
	os.WriteFile(filepath.Join(dir, "X", "X.toc"), []byte("## Title: X\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "outside.toc"), []byte("## Title: outside\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "X", "big.toc"), make([]byte, 2<<20), 0o644)
	if d := localDetails(filepath.Join(dir, "X"), []string{"..", ".", "", "a/b"}); d.Title != "" {
		t.Fatalf("odd folder names are skipped: %+v", d)
	}
	if d := localDetails(dir, []string{"Gone", "X"}); d.Title != "X" {
		t.Fatalf("the first folder with a toc: %+v", d)
	}
	os.Remove(filepath.Join(dir, "X", "X.toc"))
	if d := localDetails(dir, []string{"X"}); d.Title != "" {
		t.Fatalf("a toc that is too big is not read: %+v", d)
	}
	if tocOf(filepath.Join(dir, "none"), "none") != "" || tocOf(filepath.Join(dir, "empty"), "x") != "" {
		t.Fatal("no folder, no toc")
	}
}

func TestStarsOfWhatIsInstalled(t *testing.T) {
	e := newEnv(t)
	if got := e.s.Stars(context.Background(), []string{"o/a"}); len(got) != 0 {
		t.Fatalf("without GitHub there is nothing: %v", got)
	}
	st := e.finding()
	fd := &finder{stars: map[string]int{"o/a": 9, "o/new": 40}}
	e.s.Finder = fd
	got := e.s.Stars(context.Background(), []string{"o/a", "o/new", "o/gone"})
	if len(got) != 2 || got["o/a"] != (RepoStars{9, false}) || got["o/new"] != (RepoStars{40, true}) {
		t.Fatalf("%v", got)
	}
	asked := fd.asked.Load()
	fd.stars["o/a"] = 10
	if got := e.s.Stars(context.Background(), []string{"o/a"}); got["o/a"].Count != 9 || fd.asked.Load() != asked {
		t.Fatalf("the count is kept for a while: %v", got)
	}
	st.err = errors.New("no")
	if got := e.s.Stars(context.Background(), []string{"o/new"}); got["o/new"].Starred {
		t.Fatal("when the stars cannot be read, nothing is marked")
	}
}

func TestSubAddonsKnowWhatTheyNeed(t *testing.T) {
	dir := t.TempDir()
	put := func(folder, toc string) {
		os.MkdirAll(filepath.Join(dir, folder), 0o755)
		os.WriteFile(filepath.Join(dir, folder, folder+".toc"), []byte(toc), 0o644)
	}
	put("Core", "## Title: Core\n")
	put("Core-GUI", "## Dependencies: Core\n") // its own addon's folder: not a need
	put("Sub", "## RequiredDeps: core, Missing\n## OptionalDeps: Lone\n")
	put("Lone", "## Title: Lone\n")
	rows := []Row{{Repo: "o/core", Folders: []string{"Core", "Core-GUI"}}, {Repo: "o/sub", Folders: []string{"Sub", "../Sub", ""}}, {Repo: "o/lone", Folders: []string{"Lone"}}}
	fillNeeds(rows, dir)
	if len(rows[0].Needs) != 0 || len(rows[2].Needs) != 0 || strings.Join(rows[1].Needs, ",") != "o/core" {
		t.Fatalf("%+v", rows)
	}
}

func TestGroupPutsSubAddonsUnderTheirParent(t *testing.T) {
	names := func(rows []Row) string {
		var out []string
		for _, r := range rows {
			out = append(out, r.Repo)
		}
		return strings.Join(out, " ")
	}
	rows := []Row{{Repo: "sub1", Needs: []string{"core"}}, {Repo: "x"}, {Repo: "core"}, {Repo: "sub2", Needs: []string{"core"}},
		{Repo: "deep", Needs: []string{"sub2"}}, {Repo: "away", Needs: []string{"not-in-the-list"}}}
	if got := names(Group(rows)); got != "x core sub1 sub2 deep away" {
		t.Fatal(got)
	}
	if (Row{Repo: "o/r"}).Name() != "o/r" || (Row{Repo: "o/r", Title: "T"}).Name() != "T" {
		t.Fatal("a row is called by its title, else its repository")
	}
	cycle := []Row{{Repo: "a", Needs: []string{"b"}}, {Repo: "b", Needs: []string{"a"}}}
	if got := names(Group(cycle)); got != "a b" {
		t.Fatalf("a cycle still shows everything once: %s", got)
	}
}

func TestSearchPagesKnowWhetherThereIsMore(t *testing.T) {
	e := newEnv(t)
	e.finding()
	ctx := context.Background()
	first, err := e.s.Search(ctx, "p/forever", "fine", 0, 2, false)
	if err != nil || !first.More || len(first.Found) != 2 || first.Found[0].Repo != "o/new" {
		t.Fatalf("%+v %v", first, err)
	}
	next, err := e.s.Search(ctx, "p/forever", "fine", 2, 2, false)
	if err != nil || next.More || len(next.Found) != 0 || next.Hidden != 1 {
		t.Fatalf("the last page has only what did not fit: %+v %v", next, err)
	}
}

func TestRemoveUninstallsAndForgets(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.s.Update(ctx, "p/forever", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "f", "A")); err != nil {
		t.Fatalf("installed first: %v", err)
	}
	if err := e.s.Remove(ctx, "p/forever", "o/a"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "f", "A")); err == nil {
		t.Fatal("its folder is gone")
	}
	rows, _ := e.s.Rows("p/forever")
	repos := ""
	for _, r := range rows {
		repos += r.Repo + " "
	}
	if repos != "o/b o/c " {
		t.Fatalf("off the list, the others stay: %q", repos)
	}
	if err := e.s.Remove(ctx, "p/forever", "o/a"); err == nil {
		t.Fatal("it is not there any more")
	}
	if err := e.s.Remove(ctx, "p/nope", "o/b"); err == nil {
		t.Fatal("no such client")
	}
	e.s.Paths.Config += ".missing"
	if err := e.s.Remove(ctx, "p/forever", "o/b"); err == nil {
		t.Fatal("no config")
	}
}

func TestAnAddedAddonIsInTheRowsAtOnceAndLast(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.f.sha["o/new"] = "cccccccccccccccccccccccccccccccccccccccc"
	e.f.tarballs = map[string][]byte{"o/new": tarOf(t, map[string]string{"New/New.toc": "## Interface: 16001\n"})}
	found, _, _ := e.find("p/forever", "x", false)
	if err := e.s.AddFound(context.Background(), "p/forever", found[0].Info, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := e.s.Rows("p/forever")
	if err != nil || len(rows) != 4 || rows[3].Repo != "o/new" || rows[3].Installed == "" {
		t.Fatalf("%+v %v", rows, err)
	}
}

func TestFoundIsCalledByItsTitleElseItsRepository(t *testing.T) {
	f := Found{Info: search.Info{Repo: "o/x"}}
	if f.Name() != "o/x" {
		t.Fatal(f.Name())
	}
	f.Title = "Fine Addon"
	if f.Name() != "Fine Addon" {
		t.Fatal(f.Name())
	}
}

func TestAddonsNotFromGitHubAreListedAndFlagged(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.Update(context.Background(), "p/forever", nil, false); err != nil { // A is installed by ghwow
		t.Fatal(err)
	}
	add := filepath.Join(e.dir, "f")
	for name, toc := range map[string]string{
		"Handmade":     "## Title: Handmade\n## Version: 2.1\n## Author: me\n",
		"HandmadeSub":  "## Title: Sub\n## RequiredDeps: Handmade\n",
		"Blizzard_Foo": "## Title: Blizzard\n",
		"NoToc":        "",
	} {
		os.MkdirAll(filepath.Join(add, name), 0o755)
		if toc != "" {
			os.WriteFile(filepath.Join(add, name, name+".toc"), []byte(toc), 0o644)
		}
	}
	check := func(rows []Row) {
		t.Helper()
		var local []Row
		for _, r := range rows {
			if r.Local {
				local = append(local, r)
			}
		}
		if len(rows) != 5 || len(local) != 2 || local[0].Repo != "Handmade" || local[1].Repo != "HandmadeSub" {
			t.Fatalf("%+v", rows)
		}
		h := local[0]
		if h.Kind != LocalOnly || h.Text() != "no GitHub source known" || h.Title != "Handmade" || h.Installed != "2.1" || h.Mode != "local" || h.Folders[0] != "Handmade" {
			t.Errorf("%+v", h)
		}
		if len(local[1].Needs) != 1 || local[1].Needs[0] != "Handmade" {
			t.Errorf("a sub-addon is grouped under what it needs: %+v", local[1])
		}
	}
	rows, err := e.s.Rows("p/forever")
	if err != nil {
		t.Fatal(err)
	}
	check(rows)
	rows, err = e.s.Check(context.Background(), "p/forever")
	if err != nil {
		t.Fatal(err)
	}
	check(rows)
	for _, r := range rows { // what ghwow installed is not one of them
		if r.Repo == "o/a" && r.Local {
			t.Error("o/a is from GitHub")
		}
	}
}

func TestAddFoundAsksBeforeReplacingAFolderThatIsNotGhwows(t *testing.T) {
	e := newEnv(t)
	e.finding()
	e.f.sha["o/new"] = "cccccccccccccccccccccccccccccccccccccccc"
	e.f.tarballs = map[string][]byte{"o/new": tarOf(t, map[string]string{"New/New.toc": "## Interface: 16001\n"})}
	found, _, _ := e.find("p/forever", "x", false)
	hand := filepath.Join(e.dir, "f", "New")
	os.MkdirAll(hand, 0o755)
	os.WriteFile(filepath.Join(hand, "mine.lua"), []byte("mine"), 0o644)

	err := e.s.AddFound(context.Background(), "p/forever", found[0].Info, nil)
	var ce *ConflictError
	if !errors.As(err, &ce) || len(ce.Folders) != 1 || ce.Folders[0] != "New" {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(hand, "mine.lua")); err != nil {
		t.Fatal("the folder was touched")
	}
	root, _ := config.Load(e.s.Paths.Config)
	if hasAddon(root.Prefixes[0].Addons, "o/new") {
		t.Fatal("not on the list when it was not installed")
	}
	if err := e.s.AddFound(context.Background(), "p/forever", found[0].Info, []string{"Other"}); err == nil {
		t.Fatal("a yes to other folders is not a yes to this one")
	}
	if err := e.s.AddFound(context.Background(), "p/forever", found[0].Info, []string{"New"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(hand, "mine.lua")); err == nil {
		t.Fatal("replaced after the user said so")
	}
}

func TestUpdateReportsAFolderItWouldHaveToTakeFromSomeoneElse(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(filepath.Join(e.dir, "f", "A"), 0o755) // o/a brings A, and A is there by hand
	rep, err := e.s.Update(context.Background(), "p/forever", []string{"o/a"}, false)
	if err != nil || len(rep.Failed) != 1 || !strings.Contains(rep.Failed[0], "would replace A") || !strings.Contains(rep.Failed[0], "--overwrite") {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestLocalRowsSayWhereTheTocPointsAndLookupChecksIt(t *testing.T) {
	e := newEnv(t)
	add := filepath.Join(e.dir, "f")
	os.MkdirAll(filepath.Join(add, "Hand"), 0o755)
	os.WriteFile(filepath.Join(add, "Hand", "Hand.toc"), []byte("## Title: Hand\n## X-Website: https://github.com/o/new\n"), 0o644)
	os.MkdirAll(filepath.Join(add, "Plain"), 0o755)
	os.WriteFile(filepath.Join(add, "Plain", "Plain.toc"), []byte("## Title: Plain\n"), 0o644)
	rows, err := e.s.Rows("p/forever")
	if err != nil {
		t.Fatal(err)
	}
	guess := map[string]string{}
	for _, r := range rows {
		if r.Local {
			guess[r.Repo] = r.Guess
		}
	}
	if guess["Hand"] != "o/new" || guess["Plain"] != "" || len(guess) != 2 {
		t.Fatalf("%v", guess)
	}

	ctx := context.Background()
	if _, err := e.s.Lookup(ctx, "p/forever", "o/new"); err == nil {
		t.Fatal("no search in this program")
	}
	fd := e.finding()
	_ = fd
	e.s.Finder = &finder{stars: map[string]int{"o/new": 40, "o/old": 1, "o/a": 9}}
	f, err := e.s.Lookup(ctx, "p/forever", "o/new")
	if err != nil || f.Repo != "o/new" || f.Stars != 40 || !f.Starred || f.Installed || !f.Compat {
		t.Fatalf("%+v %v", f, err)
	}
	if f, err := e.s.Lookup(ctx, "p/forever", "o/a"); err != nil || !f.Installed {
		t.Fatalf("already on the list: %+v %v", f, err)
	}
	if _, err := e.s.Lookup(ctx, "p/forever", "o/nowhere"); err == nil || !strings.Contains(err.Error(), "o/nowhere") {
		t.Fatalf("not there: %v", err)
	}
	if _, err := e.s.Lookup(ctx, "p/forever", "o/old"); err == nil || !strings.Contains(err.Error(), "no addon for this client") {
		t.Fatalf("nothing for the client: %v", err)
	}
	if _, err := e.s.Lookup(ctx, "p/nope", "o/new"); err == nil {
		t.Fatal("unknown client")
	}
	if _, err := e.s.Lookup(ctx, "p/broken", "o/new"); err == nil {
		t.Fatal("a client that cannot be used")
	}
	e.s.Paths.Config += ".none"
	if _, err := e.s.Lookup(ctx, "p/forever", "o/new"); err == nil {
		t.Fatal("no config")
	}
}

func TestGuessOfWithoutAReadableToc(t *testing.T) {
	dir := t.TempDir()
	if guessOf(dir, "Nope") != "" {
		t.Error("no folder")
	}
	os.MkdirAll(filepath.Join(dir, "Locked"), 0o755)
	toc := filepath.Join(dir, "Locked", "Locked.toc")
	os.WriteFile(toc, []byte("## X-Website: https://github.com/o/x\n"), 0o000)
	if os.Geteuid() != 0 && guessOf(dir, "Locked") != "" {
		t.Error("a .toc that cannot be read points nowhere")
	}
}

func TestUpdateReportsLibrariesItCouldNotFetch(t *testing.T) {
	e := newEnv(t)
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for n, body := range map[string]string{"o-b-1/B/B.toc": "## Interface: 16001\n", "o-b-1/.pkgmeta": "externals:\n  B/Libs/Old: https://repos.wowace.com/wow/old/trunk\n"} {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(raw.Bytes())
	zw.Close()
	e.f.tarballs = map[string][]byte{"o/b": gz.Bytes()}
	rep, err := e.s.Update(context.Background(), "p/forever", []string{"o/b"}, false)
	if err != nil || len(rep.Updated) != 1 || len(rep.LibsMissing) != 1 || !strings.Contains(rep.LibsMissing[0], "B/Libs/Old (not on GitHub)") {
		t.Fatalf("%+v %v", rep, err)
	}
	if got := rep.Summary(); !strings.HasPrefix(got, "1 updated, libraries missing: o/b: ") {
		t.Fatal(got)
	}
}
