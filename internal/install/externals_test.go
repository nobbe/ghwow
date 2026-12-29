package install

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ghwow/internal/config"
)

func TestGitHubRepo(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/o/r":                     "o/r",
		"https://github.com/o/r.git":                 "o/r",
		"http://www.github.com/o/r/":                 "o/r",
		"git://github.com/o/r.git":                   "o/r",
		"git@github.com:o/r.git":                     "o/r",
		"ssh://git@github.com/o/r":                   "o/r",
		"https://github.com/o":                       "",
		"https://github.com/o/r/tree/main":           "",
		"https://github.com/o/..":                    "",
		"https://github.com/./r":                     "",
		"https://github.com/o/.hidden":               "",
		"https://githubxcom/o/r":                     "",
		"https://github.com.evil.example/o/r":        "",
		"https://repos.wowace.com/wow/libstub/trunk": "",
		"": "",
	} {
		if got := GitHubRepo(url); got != want {
			t.Errorf("%q: %q, want %q", url, got, want)
		}
	}
}

func TestParseExternals(t *testing.T) {
	text := "package-as: A\r\n" +
		"externals:\r\n" +
		"  # a comment\r\n" +
		"  Libs/LibStub: https://github.com/o/stub  # trailing\r\n" +
		"  \"Libs/Ace\":\r\n" +
		"    url: 'https://github.com/o/ace.git'\r\n" +
		"    tag: v3\r\n" +
		"    branch: dev\r\n" +
		"  Libs/Pinned:\r\n" +
		"    url: https://github.com/o/pin\r\n" +
		"    tag: v1\r\n" +
		"    commit: abc123\r\n" +
		"    other: ignored\r\n" +
		"  Libs/Svn: https://repos.wowace.com/wow/x/trunk\r\n" +
		"  Libs/Typed:\r\n" +
		"    url: https://github.com/o/typed\r\n" +
		"    type: svn\r\n" +
		"  Libs/Weird:\r\n" +
		"    url: https://github.com/o/w\r\n" +
		"    type: \"x\\u001b[2Jy\"\r\n" +
		"  Libs/Bare:\r\n" +
		"  Libs/Odd:\r\n" +
		"    url: https://github.com/o/odd\r\n" +
		"    tag: \"a b\"\r\n" +
		"  Libs/Dots:\r\n" +
		"    url: https://github.com/o/dots\r\n" +
		"    tag: a/../b\r\n" +
		"move-folders:\r\n" +
		"  A/Libs: Libs\r\n"
	want := []External{
		{Dir: "Libs/LibStub", Repo: "o/stub"},
		{Dir: "Libs/Ace", Repo: "o/ace", Ref: "v3"},
		{Dir: "Libs/Pinned", Repo: "o/pin", Ref: "abc123"},
		{Dir: "Libs/Svn", Why: "not on GitHub"},
		{Dir: "Libs/Typed", Why: "svn"},
		{Dir: "Libs/Weird", Why: "not git"},
		{Dir: "Libs/Bare", Why: "no url"},
		{Dir: "Libs/Odd", Ref: "a b", Why: "odd version"},
		{Dir: "Libs/Dots", Ref: "a/../b", Why: "odd version"},
	}
	if got := ParseExternals(text); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v\nwant %+v", got, want)
	}
	if got := ParseExternals("package-as: A\n"); got != nil {
		t.Fatalf("%+v", got)
	}
	if got := ParseExternals("externals:\n    url: x\n"); len(got) != 1 {
		t.Fatalf("a line below nothing: %+v", got)
	}
}

func rootAddon(t *testing.T, pkgmeta string, more ...entry) *fake {
	t.Helper()
	f := mainFake()
	list := []entry{
		{Name: "o-r-c51fa88/"},
		{Name: "o-r-c51fa88/A.toc", Body: "## Interface: 16001\n"},
		{Name: "o-r-c51fa88/.pkgmeta", Body: pkgmeta},
	}
	f.tarballs["o/r"] = tarGz(t, append(list, more...)...)
	f.tarballs["l/stub"] = tarGz(t, entry{Name: "l-stub-1/"}, entry{Name: "l-stub-1/LibStub.lua", Body: "stub"})
	f.tarballs["l/ace"] = tarGz(t, entry{Name: "l-ace-1/"}, entry{Name: "l-ace-1/Ace.lua", Body: "ace"})
	f.branch["l/stub"], f.branch["l/ace"], f.branch["l/bad"] = "master", "master", "master"
	return f
}

func TestInstallFromTheRepositoryFetchesGitHubExternals(t *testing.T) {
	f := rootAddon(t, "package-as: A\nexternals:\n"+
		"  Libs/LibStub: https://github.com/l/stub\n"+
		"  Libs/Ace:\n    url: https://github.com/l/ace\n    tag: v3\n"+
		"  Libs/Kept: https://github.com/l/stub\n"+
		"  Libs/Empty: https://github.com/l/stub\n"+
		"  Libs/Svn: https://repos.wowace.com/wow/x/trunk\n"+
		"  Libs/SvnKept: https://repos.wowace.com/wow/y/trunk\n"+
		"  ../Escape: https://github.com/l/stub\n"+
		"  Libs/Gone: https://github.com/l/gone\n"+
		"  Libs/Unreadable: https://github.com/l/bad\n",
		entry{Name: "o-r-c51fa88/Libs/Kept/mine.lua", Body: "mine"},
		entry{Name: "o-r-c51fa88/Libs/SvnKept/own.lua", Body: "own"},
		entry{Name: "o-r-c51fa88/Libs/Empty/"})
	f.repoErr = map[string]error{"l/gone": errors.New("404")}
	f.tarballs["l/bad"] = []byte("not a tarball")
	e := newEnv(t, f)
	res, err := e.install(config.Addon{Repo: "o/r", Mode: "main"}, false)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.target.AddonsDir, "A")
	for p, body := range map[string]string{"Libs/LibStub/LibStub.lua": "stub", "Libs/Ace/Ace.lua": "ace", "Libs/Empty/LibStub.lua": "stub", "Libs/Kept/mine.lua": "mine"} {
		if got := readFile(t, filepath.Join(dir, filepath.FromSlash(p))); got != body {
			t.Errorf("%s: %q", p, got)
		}
	}
	if exists(filepath.Join(dir, "Libs", "Kept", "LibStub.lua")) {
		t.Error("a folder the repository carries is not replaced")
	}
	wantFetched := []string{"Libs/LibStub (l/stub)", "Libs/Ace (l/ace)", "Libs/Empty (l/stub)"}
	wantMissing := []string{"Libs/Svn (not on GitHub)", `"../Escape" (unsafe folder)`, "Libs/Gone (not found)", "Libs/Unreadable (not readable)"}
	if !reflect.DeepEqual(res.Libs.Fetched, wantFetched) || !reflect.DeepEqual(res.Libs.Missing, wantMissing) {
		t.Fatalf("%+v", res.Libs)
	}
	if got := strings.Join(f.calls, " "); !strings.Contains(got, "Tarball:v3") || !strings.Contains(got, "Tarball:master") {
		t.Fatalf("a named tag is asked for, else the default branch: %s", got)
	}
	// what was fetched is recorded with the rest, so Verify covers it
	reread, _ := e.store.Client("battlenet/forever")
	if _, ok := reread["o/r"].Files["A/Libs/Ace/Ace.lua"]; !ok {
		t.Fatalf("%v", reread["o/r"].Files)
	}
}

func TestExternalsEdgeCases(t *testing.T) {
	// no default branch to be had
	f := rootAddon(t, "externals:\n  Libs/LibStub: https://github.com/l/stub\n")
	f.repoErr = map[string]error{"l/stub": errors.New("nope")}
	res, err := newEnv(t, f).install(config.Addon{Repo: "o/r", Mode: "main"}, false)
	if err != nil || len(res.Libs.Fetched) != 0 || !reflect.DeepEqual(res.Libs.Missing, []string{"Libs/LibStub (not found)"}) {
		t.Fatalf("%+v %v", res, err)
	}
	// more than are fetched for one addon
	var sb strings.Builder
	sb.WriteString("externals:\n")
	for n := range maxExternals + 1 {
		fmt.Fprintf(&sb, "  Libs/L%d: https://github.com/l/stub\n", n)
	}
	res, err = newEnv(t, rootAddon(t, sb.String())).install(config.Addon{Repo: "o/r", Mode: "main"}, false)
	if err != nil || len(res.Libs.Fetched) != maxExternals || !reflect.DeepEqual(res.Libs.Missing, []string{fmt.Sprintf("Libs/L%d (too many)", maxExternals)}) {
		t.Fatalf("%+v %v", res.Libs, err)
	}
	// a file where the folder would go
	f = rootAddon(t, "externals:\n  Libs/LibStub: https://github.com/l/stub\n", entry{Name: "o-r-c51fa88/Libs/LibStub", Body: "file"})
	if res, err = newEnv(t, f).install(config.Addon{Repo: "o/r", Mode: "main"}, false); err != nil || len(res.Libs.Fetched) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	// no .pkgmeta, or one that is too big
	f = mainFake()
	f.tarballs["o/r"] = tarGz(t, entry{Name: "o-r-c51fa88/"}, entry{Name: "o-r-c51fa88/A.toc", Body: "## Interface: 16001\n"})
	if res, err = newEnv(t, f).install(config.Addon{Repo: "o/r", Mode: "main"}, false); err != nil || res.Libs.Fetched != nil || res.Libs.Missing != nil {
		t.Fatalf("%+v %v", res, err)
	}
	big := "externals:\n  Libs/LibStub: https://github.com/l/stub\n#" + strings.Repeat("x", maxPkgmetaLen)
	e := newEnv(t, rootAddon(t, big))
	e.inst.Limits = Limits{MaxBytes: 4 << 20, MaxFiles: 100}
	if res, err = e.install(config.Addon{Repo: "o/r", Mode: "main"}, false); err != nil || res.Libs.Fetched != nil {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestExternalsAreNotFetchedForAnAddonThatDoesNotFit(t *testing.T) {
	f := rootAddon(t, "externals:\n  Libs/LibStub: https://github.com/l/stub\n")
	f.tarballs["o/r"] = tarGz(t, entry{Name: "o-r-c51fa88/"}, entry{Name: "o-r-c51fa88/A.toc", Body: "## Interface: 11508\n"},
		entry{Name: "o-r-c51fa88/.pkgmeta", Body: "externals:\n  Libs/LibStub: https://github.com/l/stub\n"})
	_, err := newEnv(t, f).install(config.Addon{Repo: "o/r", Mode: "main"}, false)
	var inc *IncompatibleError
	if !errors.As(err, &inc) {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if c == "Tarball:master" {
			t.Fatal("a library was fetched for nothing")
		}
	}
}

func TestExternalsShareOneBudget(t *testing.T) {
	f := rootAddon(t, "externals:\n  Libs/A: https://github.com/l/stub\n  Libs/B: https://github.com/l/stub\n  Libs/C: https://github.com/l/ace\n")
	e := newEnv(t, f)
	e.inst.Limits = Limits{MaxBytes: 1 << 20, MaxFiles: 100}
	old := externalsBudget
	externalsBudget = Limits{MaxBytes: 1 << 20, MaxFiles: 2} // two files for all of them
	defer func() { externalsBudget = old }()
	res, err := e.install(config.Addon{Repo: "o/r", Mode: "main"}, false)
	if err != nil || len(res.Libs.Fetched) != 2 || len(res.Libs.Missing) != 1 || !strings.Contains(res.Libs.Missing[0], "Libs/C (not readable)") {
		t.Fatalf("%+v %v", res.Libs, err)
	}
	// a library that fails leaves nothing of its own behind
	if exists(filepath.Join(e.target.AddonsDir, "A", "Libs", "C")) {
		t.Fatal("left behind")
	}
}
