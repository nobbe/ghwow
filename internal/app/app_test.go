package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/lock"
)

type fake struct {
	sha     map[string]string
	release map[string]github.Release
	assets  map[int64][]byte
	fail    map[string]error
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
func (f *fake) Tarball(context.Context, string, string) ([]byte, error) {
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
