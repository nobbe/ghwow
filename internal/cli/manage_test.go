package cli

import (
	"ghwow/internal/github"
	"os"
	"path/filepath"
	"testing"
)

func TestAddInstallsInTheChosenClientAndSavesTheList(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.src.release["o/new"] = w.src.release["o/rel-addon"]
	w.must("add", "https://github.com/o/new.git", "--prefix", "p1", "--client", "forever", "--subdir", "Rel", "--all-modules")
	contains(t, w.out.String(), "o/new: - -> v2")
	if !w.exists(w.forever+"/Rel") || w.exists(w.classic) {
		t.Fatal("only the chosen client may get it")
	}
	var found bool
	for _, a := range w.config().Prefixes[0].Addons {
		if a.Repo == "o/new" {
			found = a.AllModules && len(a.Subdir) == 1 && a.Mode == "release"
		}
	}
	if !found {
		t.Fatal("the addon is not on the list with its options")
	}
}

func TestAddToEveryClientOfAPrefixSkipsThoseItDoesNotFit(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.src.release["o/new"] = github.Release{TagName: "v1", Assets: []github.Asset{{ID: 5, Name: "N.zip"}}}
	w.src.assets[5] = zipFiles(t, map[string]string{"N/N.toc": "## Interface: 16001\n"})
	w.must("add", "o/new", "--prefix", "p1", "--all", "--mode", "release", "--asset", `N\.zip`, "--branch", "dev")
	contains(t, w.out.String(), "[p1/forever] o/new")
	contains(t, w.errW.String(), "p1/classic: not for this client")
	if !w.exists(w.forever+"/N") || w.exists(w.classic+"/N") {
		t.Fatal("installed where it fits only")
	}
}

func TestAddErrors(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	cases := []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"add"}, 2, "add takes one repo"},
		{[]string{"add", "nonsense"}, 2, "owner/name"},
		{[]string{"add", "o/x", "--mode", "weird"}, 2, "mode"},
		{[]string{"add", "o/x"}, 2, "several prefixes"},
		{[]string{"add", "o/x", "--prefix", "p1"}, 2, "several clients"},
		{[]string{"add", "O/REL-ADDON", "--prefix", "p1", "--client", "forever"}, 1, "already added"},
		{[]string{"add", "o/none", "--prefix", "p2"}, 1, "could not be installed anywhere"},
	}
	for _, c := range cases {
		if code := w.run(c.args...); code != c.code {
			t.Errorf("%v: exit %d, want %d (%s)", c.args, code, c.code, w.errW)
		}
		contains(t, w.errW.String(), c.msg)
	}
	w.src.release["o/new"] = w.src.release["o/other"]
	w.src.failFor["o/new"] = errBoom
	if code := w.run("add", "o/new", "--prefix", "p2"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "p2/solo: boom")
	for _, a := range w.config().Prefixes[1].Addons {
		if a.Repo == "o/new" {
			t.Fatal("a failed install must not reach the list")
		}
	}
}

func TestAddSkipsAClientThatCannotBeUsed(t *testing.T) {
	w := newWorld(t, `
[[prefix]]
name = "p1"
[[prefix.client]]
name = "forever"
addons_dir = "@FOREVER@"
interface = 16001
[[prefix.client]]
name = "broken"
addons_dir = "@CLASSIC@"
`)
	w.src.release["o/new"] = w.src.release["o/rel-addon"]
	w.must("add", "o/new", "--all")
	contains(t, w.errW.String(), "p1/broken: skipped")
}

func TestRemove(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("update", "--all")
	if code := w.run("remove", "rel-addon", "--prefix", "p1"); code != 2 {
		t.Fatalf("two clients need --all: %d", code)
	}
	contains(t, w.errW.String(), "pass --all", "forever, classic")
	if code := w.run("remove", "rel-addon", "--prefix", "p1", "--client", "forever"); code != 2 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "whole prefix")
	w.must("remove", "rel-addon", "--prefix", "p1", "--all")
	contains(t, w.out.String(), "removed o/rel-addon")
	if w.exists(w.forever + "/Rel") {
		t.Fatal("the folder must go")
	}
	if !w.exists(w.forever + "/Main") {
		t.Fatal("others stay")
	}
	if len(w.config().Prefixes[0].Addons) != 1 {
		t.Fatal("off the list")
	}
	w.must("remove", "other", "--prefix", "p2") // one client: no --all needed
	for _, args := range [][]string{{"remove"}, {"remove", "a", "b"}, {"remove", "x"}, {"remove", "nope", "--prefix", "p1"}} {
		if code := w.run(args...); code == 0 {
			t.Errorf("%v must fail", args)
		}
	}
}

func TestRemoveFailsWhenAFolderCannotBeRemoved(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("update")
	if err := os.Chmod(w.forever, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(w.forever, 0o755)
	if os.Geteuid() == 0 {
		t.Skip("root can remove anything")
	}
	if code := w.run("remove", "rel-addon"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "p1/forever")
	if len(w.config().Prefixes[0].Addons) != 2 {
		t.Fatal("a failed removal must leave the list alone")
	}
}

func TestInit(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	cfg := filepath.Join(w.dir, "new.toml")
	w.app.Paths.Config = cfg
	dir := filepath.Join(w.dir, "Games", "battlenet", "drive_c", "WoW", "_forever_", "Interface", "AddOns")
	w.must("init", "--dir", dir)
	contains(t, w.out.String(), "wrote "+cfg, "client forever")
	w.must("init", "--dir", filepath.Join(w.dir, "Games", "battlenet", "drive_c", "WoW", "_classic_era_", "Interface", "AddOns"))
	r := w.config()
	if len(r.Prefixes) != 1 || len(r.Prefixes[0].Clients) != 2 {
		t.Fatalf("%+v", r.Prefixes)
	}
	w.must("init", "--dir", dir, "--prefix", "other", "--name", "x")
	if len(w.config().Prefixes) != 2 {
		t.Fatal("a new prefix")
	}
	for _, args := range [][]string{
		{"init"},
		{"init", "--dir", dir},
		{"init", "--dir", filepath.Join(w.dir, "Games", "battlenet", "drive_c", "WoW", "_forever_", "x", "AddOns")},
	} {
		if code := w.run(args...); code == 0 {
			t.Errorf("%v must fail", args)
		}
	}
	w.must("init", "--dir", dir, "--force")
	if len(w.config().Prefixes) != 1 || len(w.config().Prefixes[0].Clients) != 1 {
		t.Fatal("--force starts over")
	}
	if err := os.WriteFile(cfg, []byte("= broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := w.run("init", "--dir", dir); code != 1 {
		t.Fatalf("a broken config is not overwritten: %d", code)
	}
}

func TestInitCannotWrite(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.app.Paths.Config = filepath.Join(w.dir, "file", "x.toml")
	os.WriteFile(filepath.Join(w.dir, "file"), nil, 0o644)
	if code := w.run("init", "--dir", w.forever); code != 1 {
		t.Fatalf("exit %d", code)
	}
}
