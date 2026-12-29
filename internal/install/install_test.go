package install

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

// fake is a Source with a fixed answer per repo.
type fake struct {
	branch   map[string]string
	sha      map[string]string
	release  map[string]github.Release
	tarballs map[string][]byte // by repo
	assets   map[int64][]byte
	err      map[string]error // by method name
	repoErr  map[string]error // by repo, for Tarball and DefaultBranch
	calls    []string
}

func (f *fake) fail(m string) error { return f.err[m] }

func (f *fake) DefaultBranch(_ context.Context, repo string) (string, error) {
	f.calls = append(f.calls, "DefaultBranch")
	if err := f.repoErr[repo]; err != nil {
		return "", err
	}
	return f.branch[repo], f.fail("DefaultBranch")
}
func (f *fake) HeadSHA(_ context.Context, repo, b string) (string, error) {
	f.calls = append(f.calls, "HeadSHA:"+b)
	return f.sha[repo], f.fail("HeadSHA")
}
func (f *fake) LatestRelease(_ context.Context, repo string) (github.Release, error) {
	f.calls = append(f.calls, "LatestRelease")
	return f.release[repo], f.fail("LatestRelease")
}
func (f *fake) Tarball(_ context.Context, repo, ref string) ([]byte, error) {
	f.calls = append(f.calls, "Tarball:"+ref)
	if err := f.repoErr[repo]; err != nil {
		return nil, err
	}
	return f.tarballs[repo], f.fail("Tarball")
}
func (f *fake) ReleaseAsset(_ context.Context, _ string, id int64) ([]byte, error) {
	f.calls = append(f.calls, "Asset")
	return f.assets[id], f.fail("ReleaseAsset")
}

type env struct {
	t      *testing.T
	f      *fake
	inst   *Installer
	store  *state.Store
	sess   *Session
	target Target
}

func newEnv(t *testing.T, f *fake) *env {
	t.Helper()
	store := state.New(filepath.Join(t.TempDir(), "state.json"))
	sess, err := OpenSession(store, "battlenet/forever")
	if err != nil {
		t.Fatal(err)
	}
	inst := New(f)
	inst.Limits = big
	return &env{t, f, inst, store, sess, Target{AddonsDir: filepath.Join(t.TempDir(), "AddOns"), Interface: 16001, Flavor: "forever"}}
}

func (e *env) install(entry config.Addon, force bool) (Result, error) {
	return e.inst.Install(context.Background(), e.sess, entry, e.target, force)
}

const sha1 = "c51fa8839565fc5312760536c443c3d1933bc17f"

func mainFake(files ...entry) *fake {
	return &fake{
		branch: map[string]string{"o/r": "main"}, sha: map[string]string{"o/r": sha1},
		tarballs: map[string][]byte{"o/r": nil},
	}
}

func TestInstallMainMode(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t,
		entry{Name: "o-r-c51fa88/"},
		entry{Name: "o-r-c51fa88/Good/Good.toc", Body: "## Interface: 16001\n## Dependencies: Lib\n"},
		entry{Name: "o-r-c51fa88/Lib/Lib.toc", Body: "## Interface: 11508\n"},
		entry{Name: "o-r-c51fa88/Old/Old.toc", Body: "## Interface: 11508\n"},
		entry{Name: "o-r-c51fa88/Good/main.lua", Body: "ok"},
	)
	e := newEnv(t, f)
	entry := config.Addon{Repo: "o/r", Mode: "main"}
	res, err := e.install(entry, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != Updated || res.From != "" || res.To != sha1 || strings.Join(res.Folders, ",") != "Good,Lib" || strings.Join(res.Skipped, ",") != "Old" {
		t.Fatalf("%+v", res)
	}
	if readFile(t, filepath.Join(e.target.AddonsDir, "Good", "main.lua")) != "ok" || exists(filepath.Join(e.target.AddonsDir, "Old")) {
		t.Fatal("files")
	}
	if got := strings.Join(f.calls, " "); got != "DefaultBranch HeadSHA:main Tarball:"+sha1 {
		t.Fatalf("calls: %s", got)
	}
	// it is on record, and on disk in the state file
	reread, _ := e.store.Client("battlenet/forever")
	if got := reread["o/r"]; got.Version != sha1 || got.Mode != "main" || strings.Join(got.Folders, ",") != "Good,Lib" {
		t.Fatalf("state %+v", got)
	}
	// nothing new: nothing done
	f.calls = nil
	if res, err = e.install(entry, false); err != nil || res.Outcome != UpToDate || res.From != sha1 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "Tarball") {
			t.Fatal("an up to date addon is not downloaded")
		}
	}
	// force installs again anyway
	if res, err = e.install(entry, true); err != nil || res.Outcome != Updated || res.From != sha1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestInstallUsesTheEntrysBranch(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t, entry{Name: "x/"}, entry{Name: "x/A/A.toc", Body: "x"})
	e := newEnv(t, f)
	if _, err := e.install(config.Addon{Repo: "o/r", Mode: "main", Branch: "dev"}, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(f.calls, " "), "DefaultBranch") || f.calls[0] != "HeadSHA:dev" {
		t.Fatalf("calls: %v", f.calls)
	}
}

func TestInstallReleaseModeAndLeftovers(t *testing.T) {
	f := &fake{
		release: map[string]github.Release{"o/r": {TagName: "v2", Assets: []github.Asset{{ID: 1, Name: "A-retail.zip"}, {ID: 2, Name: "A-forever.zip"}}}},
		assets: map[int64][]byte{
			1: zipOf(t, entry{Name: "WrongOne/WrongOne.toc", Body: "x"}),
			2: zipOf(t, entry{Name: "A/A.toc", Body: "## Interface: 16001"}, entry{Name: "A_Data/d.toc", Body: "x"}),
		},
	}
	e := newEnv(t, f)
	tree(t, e.target.AddonsDir, map[string]string{"Gone/Gone.toc": "old", "Shared/Shared.toc": "other addon's", "A/A.toc": "v1"})
	e.sess.put("o/r", state.Entry{Version: "v1", Mode: "release", Folders: []string{"A", "Gone", "Shared", "../evil", ".hidden"}})
	e.sess.put("p/q", state.Entry{Version: "1", Mode: "release", Folders: []string{"Shared"}})
	res, err := e.install(config.Addon{Repo: "o/r", Mode: "release"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.From != "v1" || res.To != "v2" || strings.Join(res.Folders, ",") != "A,A_Data" {
		t.Fatalf("%+v", res)
	}
	if exists(filepath.Join(e.target.AddonsDir, "Gone")) {
		t.Fatal("a folder of the old install that the new one lacks should go")
	}
	if !exists(filepath.Join(e.target.AddonsDir, "Shared")) {
		t.Fatal("a folder another addon has recorded must stay")
	}
	if exists(filepath.Join(e.target.AddonsDir, "WrongOne")) {
		t.Fatal("the zip for another flavor was installed")
	}
}

func TestInstallIncompatibleIsRememberedAndKept(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t, entry{Name: "x/"}, entry{Name: "x/Retail/Retail.toc", Body: "## Interface: 110105"}, entry{Name: "x/Other/o.toc", Body: "## Interface: 20505"})
	e := newEnv(t, f)
	e.sess.put("o/r", state.Entry{Version: "oldsha", Mode: "main", Folders: []string{"Retail"}})
	entry := config.Addon{Repo: "o/r", Mode: "main"}
	_, err := e.install(entry, false)
	var ie *IncompatibleError
	if !errors.As(err, &ie) || ie.Folders != 2 || ie.Interface != 16001 || !strings.Contains(err.Error(), "--all-modules") {
		t.Fatalf("%v", err)
	}
	got, _ := e.sess.Get("o/r")
	if got.Incompatible != sha1 || got.Version != "oldsha" || strings.Join(got.Folders, ",") != "Retail" {
		t.Fatalf("what was installed stays on record: %+v", got)
	}
	// the next time it is known not to fit, and nothing is downloaded
	f.calls = nil
	res, err := e.install(entry, false)
	if err != nil || res.Outcome != NotForClient || res.From != sha1 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "Tarball") {
			t.Fatal("downloaded again")
		}
	}
	// force, and all_modules, install it anyway
	entry.AllModules = true
	if res, err = e.install(entry, true); err != nil || res.Outcome != Updated || len(res.Folders) != 2 || len(res.Skipped) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if got, _ = e.sess.Get("o/r"); got.Incompatible != "" || got.Version != sha1 {
		t.Fatalf("a real install clears the mark: %+v", got)
	}
}

func TestInstallErrors(t *testing.T) {
	boom := errors.New("boom")
	run := func(f *fake, entry config.Addon) error {
		_, err := newEnv(t, f).install(entry, false)
		return err
	}
	main := config.Addon{Repo: "o/r", Mode: "main"}
	rel := config.Addon{Repo: "o/r", Mode: "release"}
	for _, m := range []string{"DefaultBranch", "HeadSHA", "Tarball"} {
		f := mainFake()
		f.tarballs["o/r"] = tarGz(t, entry{Name: "x/"}, entry{Name: "x/A/A.toc", Body: "x"})
		f.err = map[string]error{m: boom}
		if err := run(f, main); !errors.Is(err, boom) {
			t.Errorf("%s: %v", m, err)
		}
	}
	zipRel := github.Release{TagName: "v1", Assets: []github.Asset{{ID: 1, Name: "A.zip"}}}
	for _, m := range []string{"LatestRelease", "ReleaseAsset"} {
		f := &fake{release: map[string]github.Release{"o/r": zipRel}, assets: map[int64][]byte{1: zipOf(t, entry{Name: "A/A.toc", Body: "x"})}, err: map[string]error{m: boom}}
		if err := run(f, rel); !errors.Is(err, boom) {
			t.Errorf("%s: %v", m, err)
		}
	}
	noZip := &fake{release: map[string]github.Release{"o/r": {TagName: "v1", Assets: []github.Asset{{ID: 1, Name: "A.tar.gz"}}}}}
	if err := run(noZip, rel); err == nil || !strings.Contains(err.Error(), "release v1 has no .zip asset; use mode") {
		t.Errorf("%v", err)
	}
	rel.Asset = "^nope"
	if err := run(noZip, rel); err == nil || !strings.Contains(err.Error(), `matching "^nope"`) {
		t.Errorf("%v", err)
	}
	rel.Asset = "("
	if err := run(noZip, rel); err == nil || !strings.Contains(err.Error(), "not a valid regex") {
		t.Errorf("%v", err)
	}
	for name, data := range map[string][]byte{"not a tar": []byte("nope"), "no addons": tarGz(t, entry{Name: "x/"}, entry{Name: "x/readme", Body: "x"})} {
		f := mainFake()
		f.tarballs["o/r"] = data
		if err := run(f, main); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestInstallFailsWhenTheStateCannotBeWritten(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t, entry{Name: "x/"}, entry{Name: "x/A/A.toc", Body: "x"})
	e := newEnv(t, f)
	blocker := filepath.Join(t.TempDir(), "file")
	tree(t, filepath.Dir(blocker), map[string]string{"file": "x"})
	e.sess.store = state.New(filepath.Join(blocker, "state.json")) // below a regular file
	if _, err := e.install(config.Addon{Repo: "o/r", Mode: "main"}, false); err == nil {
		t.Fatal("want an error")
	}
}

func TestInstallBadTargetAndTempDir(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t, entry{Name: "x/"}, entry{Name: "x/A/A.toc", Body: "x"})
	e := newEnv(t, f)
	tree(t, filepath.Dir(e.target.AddonsDir), map[string]string{"AddOns": "a file"})
	if _, err := e.install(config.Addon{Repo: "o/r", Mode: "main"}, false); err == nil {
		t.Fatal("an AddOns path that is a file should fail")
	}
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	e2 := newEnv(t, f)
	if _, err := e2.install(config.Addon{Repo: "o/r", Mode: "main"}, false); err == nil {
		t.Fatal("no temp folder should fail")
	}
}

func TestCheck(t *testing.T) {
	f := mainFake()
	e := newEnv(t, f)
	st, err := e.inst.Check(context.Background(), e.sess, config.Addon{Repo: "o/r", Mode: "main"})
	if err != nil || st.Installed != "" || st.Latest != sha1 || st.Branch != "main" || st.UpToDate() {
		t.Fatalf("%+v %v", st, err)
	}
	f.release = map[string]github.Release{"o/r": {TagName: "v3"}}
	e.sess.put("o/r", state.Entry{Version: "v2", Mode: "release"})
	st, err = e.inst.Check(context.Background(), e.sess, config.Addon{Repo: "o/r", Mode: "release"})
	if err != nil || st.Installed != "v2" || st.Latest != "v3" || st.Release == nil || st.Release.TagName != "v3" {
		t.Fatalf("%+v %v", st, err)
	}
	e.sess.put("o/r", state.Entry{Version: "v2", Incompatible: "v3", Mode: "release"})
	if st, _ = e.inst.Check(context.Background(), e.sess, config.Addon{Repo: "o/r", Mode: "release"}); !st.UpToDate() {
		t.Fatalf("a version known not to fit counts as up to date: %+v", st)
	}
}

func TestInstallWontReplaceAFolderThatIsNotItsOwnUnlessToldTo(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t,
		entry{Name: "o-r-c51fa88/"},
		entry{Name: "o-r-c51fa88/Good/Good.toc", Body: "## Interface: 16001\n"},
		entry{Name: "o-r-c51fa88/Lib/Lib.toc", Body: "## Interface: 16001\n"},
	)
	e := newEnv(t, f)
	hand := filepath.Join(e.target.AddonsDir, "Lib")
	os.MkdirAll(hand, 0o755)
	os.WriteFile(filepath.Join(hand, "mine.lua"), []byte("mine"), 0o644)
	entry := config.Addon{Repo: "o/r", Mode: "main"}

	_, err := e.install(entry, false)
	var ce *ConflictError
	if !errors.As(err, &ce) || strings.Join(ce.Folders, ",") != "Lib" || !strings.Contains(err.Error(), "would replace Lib") {
		t.Fatalf("%v", err)
	}
	if exists(filepath.Join(e.target.AddonsDir, "Good")) || readFile(t, filepath.Join(hand, "mine.lua")) != "mine" {
		t.Fatal("nothing is installed or changed when one folder clashes")
	}
	if _, ok := e.sess.Get("o/r"); ok {
		t.Fatal("it is not on record")
	}

	e.target.Overwrite = true
	if _, err := e.install(entry, false); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(hand, "mine.lua")) || !exists(filepath.Join(e.target.AddonsDir, "Good", "Good.toc")) {
		t.Fatal("replaced when told to")
	}
	// the folders are its own now
	e.target.Overwrite = false
	if res, err := e.install(entry, true); err != nil || res.Outcome != Updated {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestAConflictIsNotAnsweredByAYesToOtherFoldersOrCase(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t,
		entry{Name: "o-r-c51fa88/"},
		entry{Name: "o-r-c51fa88/Good/Good.toc", Body: "## Interface: 16001\n"},
	)
	e := newEnv(t, f)
	os.MkdirAll(filepath.Join(e.target.AddonsDir, "GOOD"), 0o755) // only the case differs
	entry := config.Addon{Repo: "o/r", Mode: "main"}
	var ce *ConflictError
	if _, err := e.install(entry, false); !errors.As(err, &ce) {
		t.Fatalf("a folder that differs by case clashes: %v", err)
	}
	e.target.Approved = []string{"Lib"} // a yes to something else
	if _, err := e.install(entry, false); !errors.As(err, &ce) {
		t.Fatalf("%v", err)
	}
	e.target.Approved = []string{"Good"}
	if _, err := e.install(entry, false); err != nil {
		t.Fatal(err)
	}

	// a folder that the record gives to two addons is not the first one's own to replace
	e.sess.put("o/other", state.Entry{Version: "x", Folders: []string{"Good"}})
	e.target.Approved = nil
	if _, err := e.install(entry, true); !errors.As(err, &ce) {
		t.Fatalf("shared ownership: %v", err)
	}
}

func TestAnAddonsFolderThatCannotBeReadStopsTheInstall(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t, entry{Name: "o-r-c51fa88/"}, entry{Name: "o-r-c51fa88/Good/Good.toc", Body: "## Interface: 16001\n"})
	e := newEnv(t, f)
	os.WriteFile(e.target.AddonsDir, []byte("a file where the folder should be"), 0o644) // ReadDir: not a directory
	if _, err := e.install(config.Addon{Repo: "o/r", Mode: "main"}, false); err == nil {
		t.Fatal("what is there is not known, so nothing may be replaced")
	}
}

func TestOwnershipIsByNameOrByTheSameFolderUnderAnotherCase(t *testing.T) {
	f := mainFake()
	f.tarballs["o/r"] = tarGz(t, entry{Name: "o-r-c51fa88/"}, entry{Name: "o-r-c51fa88/Lib/Lib.toc", Body: "## Interface: 16001\n"})
	e := newEnv(t, f)
	// recorded as lib (its own), and somebody put a Lib next to it by hand: a different folder here
	os.MkdirAll(filepath.Join(e.target.AddonsDir, "lib"), 0o755)
	os.MkdirAll(filepath.Join(e.target.AddonsDir, "Lib"), 0o755)
	if err := e.sess.put("o/r", state.Entry{Version: "old", Folders: []string{"lib"}, Mode: "main"}); err != nil {
		t.Fatal(err)
	}
	var ce *ConflictError
	if _, err := e.install(config.Addon{Repo: "o/r", Mode: "main"}, false); !errors.As(err, &ce) {
		t.Fatalf("a recorded lib is not a hand-made Lib: %v", err)
	}

	// the same folder under two cases (a link stands in for a disk that ignores case)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "lib"), 0o755)
	if err := os.Symlink(filepath.Join(dir, "lib"), filepath.Join(dir, "LIB")); err != nil {
		t.Skip("no symlinks here")
	}
	if !ownsFolder(dir, []string{"lib"}, "LIB") || !ownsFolder(dir, []string{"lib"}, "lib") {
		t.Error("the same folder is the same, whatever the case")
	}
	if ownsFolder(dir, []string{"lib"}, "Other") || ownsFolder(dir, []string{"lib"}, "Lib") || ownsFolder(dir, nil, "lib") {
		t.Error("a name that is neither the recorded one nor the same folder is not its own")
	}
	if ownsFolder(dir, []string{"gone"}, "GONE") {
		t.Error("nothing there is nothing owned")
	}
}
