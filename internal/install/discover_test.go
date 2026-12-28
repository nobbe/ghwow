package install

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ghwow/internal/config"
)

func TestTocInterfaces(t *testing.T) {
	cases := map[string][]int{
		"## Interface: 11508\n":                      {11508},
		"## Interface:11508, 20505\r\n":              {11508, 20505},
		"## Interface-Classic: 11508\n## Title: x\n": {11508},
		"\ufeff## Interface: 90001":                  {90001},
		"## interface: 1":                            nil, // the key is case-sensitive, as in the game's own tools here
		"#Interface: 1\n  ## Interface: 2\n":         nil,
		"## Title: Interface: 5\n":                   nil,
		"":                                           nil,
	}
	for text, want := range cases {
		got := TocInterfaces(text)
		var nums []int
		for n := range got {
			nums = append(nums, n)
		}
		if len(nums) != len(want) {
			t.Errorf("%q: got %v, want %v", text, nums, want)
			continue
		}
		for _, w := range want {
			if !got[w] {
				t.Errorf("%q: missing %d", text, w)
			}
		}
	}
}

func TestTocMeta(t *testing.T) {
	dir := t.TempDir()
	tree(t, dir, map[string]string{
		"A.toc":         "## Interface: 11508\n## Dependencies: Lib, Other\n## OptionalDeps: Opt\r\n",
		"A-Vanilla.toc": "## Interface-Classic: 20505\n## RequiredDeps: Req\n## Dep1: First\n",
		"notes.txt":     "## Interface: 99999\n",
		"sub/B.toc":     "## Interface: 77777\n",
	})
	nums, deps := tocMeta(dir)
	if !nums[11508] || !nums[20505] || nums[99999] || nums[77777] {
		t.Fatalf("nums %v", nums)
	}
	for _, d := range []string{"Lib", "Other", "Opt", "Req", "First"} {
		if !deps[d] {
			t.Errorf("missing dependency %s in %v", d, deps)
		}
	}
	if n, d := tocMeta(filepath.Join(dir, "missing")); len(n) != 0 || len(d) != 0 {
		t.Fatal("a missing folder has no metadata")
	}
	if !hasToc(dir) || hasToc(filepath.Join(dir, "sub", "none")) {
		t.Fatal("hasToc")
	}
	os.Mkdir(filepath.Join(dir, "dir.toc"), 0o755)
	if hasToc(filepath.Join(dir, "sub")) != true || hasToc(t.TempDir()) {
		t.Fatal("hasToc on sub / empty")
	}
}

func names(f []Folder) []string {
	out := make([]string, len(f))
	for i, x := range f {
		out[i] = x.Name
	}
	return out
}

func TestAddonDirsKinds(t *testing.T) {
	entry := config.Addon{Repo: "o/Repo", Mode: "main"}
	// one addon at the top
	top := t.TempDir()
	tree(t, top, map[string]string{"Repo.toc": "x", "Core.lua": "x"})
	if f, err := AddonDirs(top, entry); err != nil || !reflect.DeepEqual(names(f), []string{"Repo"}) || f[0].Path != top {
		t.Fatalf("%v %v", f, err)
	}
	entry.Name = "Custom Name"
	if f, _ := AddonDirs(top, entry); f[0].Name != "Custom Name" {
		t.Fatalf("the entry's name wins: %v", f)
	}
	// addons below the top, in name order, only those with a .toc
	multi := t.TempDir()
	tree(t, multi, map[string]string{"Zed/Zed.toc": "x", "Alpha/Alpha.toc": "x", "Libs/lib.lua": "x", "Docs/readme": "x"})
	if f, err := AddonDirs(multi, config.Addon{Repo: "o/r"}); err != nil || !reflect.DeepEqual(names(f), []string{"Alpha", "Zed"}) {
		t.Fatalf("%v %v", f, err)
	}
	// named subdirs, in the order given; a repeated name is kept once
	sub := t.TempDir()
	tree(t, sub, map[string]string{"x/One/One.toc": "x", "y/Two/Two.toc": "x", "z/One/One.toc": "other"})
	f, err := AddonDirs(sub, config.Addon{Repo: "o/r", Subdir: []string{"y/Two", "x/One", "z/One"}})
	if err != nil || !reflect.DeepEqual(names(f), []string{"Two", "One"}) || !strings.HasSuffix(f[1].Path, filepath.Join("z", "One")) {
		t.Fatalf("%v %v", f, err)
	}
}

func TestAddonDirsErrors(t *testing.T) {
	empty := t.TempDir()
	if _, err := AddonDirs(empty, config.Addon{Repo: "o/r"}); err == nil || !strings.Contains(err.Error(), "no addon folders") {
		t.Fatalf("%v", err)
	}
	if _, err := AddonDirs(filepath.Join(empty, "missing"), config.Addon{Repo: "o/r"}); err == nil {
		t.Fatal("a missing root should fail")
	}
	sub := t.TempDir()
	tree(t, sub, map[string]string{"A/A.toc": "x", "file": "x"})
	for _, bad := range []string{"nope", "file", "../outside", "A/.."} {
		if _, err := AddonDirs(sub, config.Addon{Repo: "o/r", Subdir: []string{bad}}); err == nil || !strings.Contains(err.Error(), "not found in o/r") {
			t.Errorf("subdir %q: %v", bad, err)
		}
	}
	if _, err := AddonDirs(filepath.Join(sub, "missing"), config.Addon{Repo: "o/r", Subdir: []string{"A"}}); err == nil {
		t.Fatal("a missing root with subdirs should fail")
	}
	// a link that leads out of the unpacked repo
	outside := t.TempDir()
	tree(t, outside, map[string]string{"X/X.toc": "x"})
	if err := os.Symlink(outside, filepath.Join(sub, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := AddonDirs(sub, config.Addon{Repo: "o/r", Subdir: []string{"escape/X"}}); err == nil {
		t.Fatal("a symlink out of the repo must be refused")
	}
	// folder names that must not reach AddOns
	for _, name := range []string{".hidden", "-dash", "a b/../c"} {
		d := t.TempDir()
		tree(t, d, map[string]string{"ok.toc": "x"})
		if _, err := AddonDirs(d, config.Addon{Repo: "o/r", Name: name}); err == nil || !strings.Contains(err.Error(), "unsafe folder name") {
			t.Errorf("name %q: %v", name, err)
		}
	}
}

func TestFilterCompatible(t *testing.T) {
	root := t.TempDir()
	tree(t, root, map[string]string{
		"Main/Main.toc":     "## Interface: 11508\n## Dependencies: lib-core\n",
		"LibCore/x.toc":     "## Interface: 99999\n",
		"lib-core/x.toc":    "## Interface: 99999\n## OptionalDeps: Deep\n",
		"Deep/x.toc":        "## Interface: 99999\n",
		"Other/Other.toc":   "## Interface: 20505\n",
		"Nothing/x.toc":     "## Title: no interface at all\n",
		"Retail/Retail.toc": "## Interface: 110105\n## Dependencies: Main\n",
	})
	found, err := AddonDirs(root, config.Addon{Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	kept := FilterCompatible(found, 11508)
	if got, want := names(kept), []string{"Deep", "Main", "Nothing", "lib-core"}; !reflect.DeepEqual(sorted(got), want) {
		t.Fatalf("kept %v, want %v", got, want)
	}
	if got := FilterCompatible(found, 1); !reflect.DeepEqual(names(got), []string{"Nothing"}) {
		t.Fatalf("only the one without numbers fits an unknown client: %v", names(got))
	}
	if got := leftOut(found, kept); !reflect.DeepEqual(got, []string{"LibCore", "Other", "Retail"}) {
		t.Fatalf("left out %v", got)
	}
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func TestTocFields(t *testing.T) {
	text := "\ufeff## Interface: 11508\r\n## Title: |cff00ff00Nice|r |TInterface\\Icons\\x:16|t Addon\r\n## Title-deDE: Hübsch\r\n" +
		"## Author:  Some  Body \r\n## Notes: Does things.|nSecond line \x1b]0;pwned\x07 end \u202e\r\n## Notes: ignored second\r\n" +
		"## IconTexture: Interface\\AddOns\\Nice\\icon\r\n## Version: @project-version@\r\n#comment\r\n## X-Website: https://example.org\r\n"
	f := TocFields(text)
	want := map[string]string{"interface": "11508", "title": "Nice Addon", "title-dede": "", "author": "Some Body",
		"notes": "Does things. Second line ]0;pwned end", "icontexture": `Interface\AddOns\Nice\icon`, "version": "@project-version@"}
	for k, v := range want {
		if k == "title-dede" {
			if _, ok := f[k]; ok {
				t.Errorf("a key with a language is left out")
			}
			continue
		}
		if f[k] != v {
			t.Errorf("%s = %q, want %q", k, f[k], v)
		}
	}
	long := TocFields("## Notes: " + strings.Repeat("x", 2000))["notes"]
	if len([]rune(long)) != maxTocText+3 {
		t.Errorf("long text is cut: %d", len(long))
	}
	if len(TocFields("")) != 0 {
		t.Error("empty")
	}
}

func TestTocRequiresLeavesOutWhatIsOptional(t *testing.T) {
	f := TocFields("## Dependencies: DBM-Core, Other \n## RequiredDeps: dbm-core\n## Dep1: Third\n## Dep2: \n## OptionalDeps: Nice\n## Title: x\n")
	got := strings.Join(TocRequires(f), ",")
	if got != "dbm-core,other,third" {
		t.Fatal(got)
	}
	if len(TocRequires(TocFields(""))) != 0 {
		t.Fatal("nothing needed")
	}
}

func TestARootAddonIsCalledWhatItsPkgmetaSays(t *testing.T) {
	entry := config.Addon{Repo: "o/Magic-Eraser", Mode: "main"}
	for text, want := range map[string]string{
		"package-as: MagicEraser\nenable-nolib-creation: no\n": "MagicEraser",
		"externals:\n  x: y\npackage-as: \"Quoted Name\"\r\n":  "Quoted Name",
		"package-as: ../escape\n":                              "Magic-Eraser", // not a folder name: the repo's
		"package-as: Magic.\n":                                 "Magic-Eraser", // Windows would drop the dot
		"package-as: \"Magic \"\n":                             "Magic-Eraser",
		"package-as: NUL\n":                                    "Magic-Eraser",
		"package-as: com1.txt\n":                               "Magic-Eraser",
		"package-as: ..\n":                                     "Magic-Eraser",
		"enable-nolib-creation: no\n":                          "Magic-Eraser",
	} {
		root := t.TempDir()
		tree(t, root, map[string]string{"MagicEraser_Vanilla.toc": "x", ".pkgmeta": text})
		f, err := AddonDirs(root, entry)
		if err != nil || f[0].Name != want {
			t.Errorf("%q: %v %v", text, f, err)
		}
	}
	root := t.TempDir()
	tree(t, root, map[string]string{"A.toc": "x", ".pkgmeta": "package-as: Other\n"})
	if f, _ := AddonDirs(root, config.Addon{Repo: "o/r", Name: "Mine"}); f[0].Name != "Mine" {
		t.Errorf("the entry's name wins: %v", f)
	}
	if PackageAs(t.TempDir()) != "" {
		t.Error("no .pkgmeta, no name")
	}
}
