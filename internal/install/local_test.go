package install

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func mkAddon(t *testing.T, dir, name, toc string) {
	t.Helper()
	d := filepath.Join(dir, name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if toc != "" {
		if err := os.WriteFile(filepath.Join(d, name+".toc"), []byte(toc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocalFoldersAreWhatGhwowDidNotInstall(t *testing.T) {
	dir := t.TempDir()
	mkAddon(t, dir, "Mine", "## Title: x\n")
	mkAddon(t, dir, "Managed", "## Title: y\n")
	mkAddon(t, dir, "Blizzard_Foo", "## Title: z\n")
	mkAddon(t, dir, "NoToc", "")
	mkAddon(t, dir, ".hidden", "## Title: h\n")
	mkAddon(t, dir, "Another", "## Title: a\n")
	os.WriteFile(filepath.Join(dir, "README.txt"), []byte("x"), 0o644)
	real := filepath.Join(t.TempDir(), "Linked")
	mkAddon(t, filepath.Dir(real), "Linked", "## Title: l\n")
	if err := os.Symlink(real, filepath.Join(dir, "Linked")); err != nil {
		t.Skip("no symlinks here")
	}
	os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "Dangling"))
	got := LocalFolders(dir, []string{"managed"}) // case does not matter
	if want := []string{"Another", "Linked", "Mine"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if LocalFolders(filepath.Join(dir, "nothing"), nil) != nil {
		t.Error("a missing AddOns folder has no addons")
	}
}

func TestSettingsNamesFollowTheToc(t *testing.T) {
	dir := t.TempDir()
	mkAddon(t, dir, "Details", "## SavedVariables: _detalhes_global, Other\n## SavedVariablesPerCharacter: _detalhes_database\n")
	mkAddon(t, dir, "Plain", "## Title: p\n")
	os.WriteFile(filepath.Join(dir, "Plain", "notes.txt"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(dir, "Plain", "sub.toc"), 0o755) // a folder named like a .toc is not one
	os.WriteFile(filepath.Join(dir, "Details", "Locked.toc"), nil, 0o000)
	mkAddon(t, dir, "Evil", "## SavedVariables: ../../../etc/passwd, a/b, ..x, ok_name, "+strings.Repeat("x", 200)+"\n")
	got := SettingsNames(dir, []string{"Details", "Plain", "Gone", "../x", "", "Details", "Evil"})
	want := []string{"Details", "Evil", "Gone", "Other", "Plain", "_detalhes_database", "_detalhes_global", "ok_name"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestGuessRepo(t *testing.T) {
	cases := []struct {
		fields map[string]string
		want   string
	}{
		{map[string]string{"x-website": "https://github.com/Zhorax/Gargul"}, "Zhorax/Gargul"},
		{map[string]string{"x-website": "https://github.com/me/thing.git"}, "me/thing"},
		{map[string]string{"x-website": "https://github.com/me/thing/issues"}, "me/thing"},
		{map[string]string{"x-github": "me/thing"}, "me/thing"},
		{map[string]string{"x-website": "me/thing"}, ""}, // bare owner/repo only counts in an X-GitHub field
		{map[string]string{"x-website": "https://github.com/sponsors/me"}, ""},
		{map[string]string{"x-website": "https://www.curseforge.com/wow/addons/thing"}, ""},
		{map[string]string{"x-website": "https://curseforge.com/x", "url": "git@github.com:me/thing.git"}, "me/thing"},
		{map[string]string{"x-website": "https://github.com/me/"}, ""},
		{map[string]string{"title": "github.com/me/thing"}, ""}, // only the fields that name a home
		{nil, ""},
	}
	for _, c := range cases {
		if got := GuessRepo(c.fields); got != c.want {
			t.Errorf("%v: got %q, want %q", c.fields, got, c.want)
		}
	}
}

func TestTocFieldsReadKeysWithAHyphen(t *testing.T) {
	f := TocFields("## Title: Plain\n## Title-deDE: Schlicht\n## X-Website: https://github.com/me/thing\n")
	if f["title"] != "Plain" || f["title-dede"] != "" || f["x-website"] != "https://github.com/me/thing" {
		t.Errorf("%v", f)
	}
}
