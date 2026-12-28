package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/github"
)

// fakeSource is GitHub with a fixed answer per repo.
type fakeSource struct {
	sha      map[string]string
	release  map[string]github.Release
	tarballs map[string][]byte
	assets   map[int64][]byte
	commits  []github.Commit
	failFor  map[string]error // repo -> error on any call
	compareE error
	calls    []string
	files    map[string]github.File
	putErr   error
	public   bool  // the sync repo is not private
	privErr  error // asking whether it is private fails
}

func (f *fakeSource) IsPrivate(context.Context, string) (bool, error) {
	return !f.public, f.privErr
}

func (f *fakeSource) GetFile(_ context.Context, _, path, _ string) (github.File, error) {
	file, ok := f.files[path]
	if !ok {
		return github.File{}, &github.APIError{Status: 404}
	}
	return file, nil
}

func (f *fakeSource) PutFile(_ context.Context, _, path, _ string, data []byte, _, _ string) error {
	if f.putErr != nil {
		return f.putErr
	}
	if f.files == nil {
		f.files = map[string]github.File{}
	}
	f.files[path] = github.File{Data: data, SHA: "s"}
	return nil
}

func (f *fakeSource) bad(repo string) error { return f.failFor[repo] }

func (f *fakeSource) DefaultBranch(_ context.Context, repo string) (string, error) {
	return "main", f.bad(repo)
}
func (f *fakeSource) HeadSHA(_ context.Context, repo, _ string) (string, error) {
	return f.sha[repo], f.bad(repo)
}
func (f *fakeSource) LatestRelease(_ context.Context, repo string) (github.Release, error) {
	r, ok := f.release[repo]
	if !ok {
		return r, &github.APIError{Status: 404, Message: "Not Found"}
	}
	return r, f.bad(repo)
}
func (f *fakeSource) Tarball(_ context.Context, repo, _ string) ([]byte, error) {
	f.calls = append(f.calls, "tarball "+repo)
	return f.tarballs[repo], f.bad(repo)
}
func (f *fakeSource) ReleaseAsset(_ context.Context, repo string, id int64) ([]byte, error) {
	f.calls = append(f.calls, "asset "+repo)
	return f.assets[id], f.bad(repo)
}
func (f *fakeSource) Compare(_ context.Context, _, _, _ string) ([]github.Commit, error) {
	return f.commits, f.compareE
}

func tarOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	tw.WriteHeader(&tar.Header{Name: "top/", Typeflag: tar.TypeDir, Mode: 0o755})
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: "top/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))})
		tw.Write([]byte(body))
	}
	tw.Close()
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	zw.Write(raw.Bytes())
	zw.Close()
	return out.Bytes()
}

func zipFiles(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

const toc = "## Interface: 16001, 11508, 110105\n"

// world is a config with prefix "p1" (clients forever and classic) and prefix "p2" (client solo),
// and a GitHub that has one addon per mode.
type world struct {
	t         *testing.T
	dir       string
	app       *App
	out, errW *bytes.Buffer
	src       *fakeSource
	forever   string // AddOns folders
	classic   string
	solo      string
}

func newWorld(t *testing.T, addonsToml string) *world {
	t.Helper()
	dir := t.TempDir()
	w := &world{t: t, dir: dir, out: &bytes.Buffer{}, errW: &bytes.Buffer{}}
	w.forever = filepath.Join(dir, "p1", "_forever_", "Interface", "AddOns")
	w.classic = filepath.Join(dir, "p1", "_classic_era_", "Interface", "AddOns")
	w.solo = filepath.Join(dir, "p2", "_retail_", "Interface", "AddOns")
	cfg := strings.NewReplacer("@FOREVER@", w.forever, "@CLASSIC@", w.classic, "@SOLO@", w.solo).Replace(addonsToml)
	cfgPath := filepath.Join(dir, "addons.toml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	w.src = &fakeSource{
		sha:      map[string]string{"o/main-addon": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		tarballs: map[string][]byte{"o/main-addon": tarOf(t, map[string]string{"Main/Main.toc": toc, "Main/m.lua": "m"})},
		release: map[string]github.Release{
			"o/rel-addon": {TagName: "v2", Assets: []github.Asset{{ID: 1, Name: "Rel.zip"}}},
			"o/other":     {TagName: "v9", Assets: []github.Asset{{ID: 2, Name: "Other.zip"}}},
		},
		assets: map[int64][]byte{
			1: zipFiles(t, map[string]string{"Rel/Rel.toc": toc}),
			2: zipFiles(t, map[string]string{"Other/Other.toc": toc}),
		},
		failFor: map[string]error{},
	}
	w.app = &App{
		Out: w.out, Err: w.errW, Source: w.src, Version: "test",
		Paths:  config.Paths{Config: cfgPath, State: filepath.Join(dir, "state.json")},
		Access: func(context.Context) string { return "test-token" },
	}
	return w
}

// run runs a command and returns the exit status, with the output of it kept in w.out and w.errW.
func (w *world) run(args ...string) int { return w.runCtx(context.Background(), args...) }

func (w *world) runCtx(ctx context.Context, args ...string) int {
	w.out.Reset()
	w.errW.Reset()
	return w.app.Run(ctx, args)
}

func (w *world) must(args ...string) {
	w.t.Helper()
	if code := w.run(args...); code != 0 {
		w.t.Fatalf("ghwow %v: exit %d\nout: %s\nerr: %s", args, code, w.out, w.errW)
	}
}

func (w *world) exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func (w *world) config() *config.Root {
	w.t.Helper()
	r, err := config.Load(w.app.Paths.Config)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

var errBoom = errors.New("boom")

const twoPrefixes = `
[[prefix]]
name = "p1"

[[prefix.client]]
name = "forever"
addons_dir = "@FOREVER@"
interface = 16001

[[prefix.client]]
name = "classic"
addons_dir = "@CLASSIC@"
interface = 11508

[[prefix.addon]]
repo = "o/main-addon"
mode = "main"

[[prefix.addon]]
repo = "o/rel-addon"
mode = "release"

[[prefix]]
name = "p2"

[[prefix.client]]
name = "solo"
addons_dir = "@SOLO@"
interface = 110105

[[prefix.addon]]
repo = "o/other"
mode = "release"
`

const onePrefixOneClient = `
[[prefix]]
name = "p1"

[[prefix.client]]
name = "forever"
addons_dir = "@FOREVER@"
interface = 16001

[[prefix.addon]]
repo = "o/main-addon"
mode = "main"

[[prefix.addon]]
repo = "o/rel-addon"
mode = "release"
`

func contains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

func lacks(t *testing.T, got string, nots ...string) {
	t.Helper()
	for _, n := range nots {
		if strings.Contains(got, n) {
			t.Errorf("unexpected %q in:\n%s", n, got)
		}
	}
}

func writeFile(path, text string) error { return os.WriteFile(path, []byte(text), 0o644) }

func lockFile(t *testing.T, f *os.File) {
	t.Helper()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
}

// offer makes repo a release of its own, with a folder of its own (not Rel's: two addons that bring
// the same folder are a conflict).
func (w *world) offer(t *testing.T, repo string) {
	t.Helper()
	name := strings.Title(strings.TrimPrefix(repo, "o/"))
	id := int64(1000 + len(w.src.assets))
	w.src.release[repo] = github.Release{TagName: "v1", Assets: []github.Asset{{ID: id, Name: name + ".zip"}}}
	w.src.assets[id] = zipFiles(t, map[string]string{name + "/" + name + ".toc": toc})
}
