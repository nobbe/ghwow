package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/github"
)

func TestHelpVersionAndUnknown(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("version")
	contains(t, w.out.String(), "ghwow test")
	for _, a := range []string{"help", "--help", "-h"} {
		w.must(a)
		contains(t, w.out.String(), "usage: ghwow", "--all")
	}
	if code := w.run("frobnicate"); code != 2 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), `unknown command "frobnicate"`, "usage: ghwow")
	if code := w.run("update", "--nope"); code != 2 {
		t.Fatalf("a bad flag is a usage error: %d", code)
	}
	w.must("update", "--help") // -h is not an error
}

func TestNoArgumentsIsCheck(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must()
	contains(t, w.out.String(), "o/main-addon: - -> aaaaaaa", "o/rel-addon: - -> v2", "2 update(s) available - run: ghwow update")
}

func TestMissingConfig(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.app.Paths.Config += ".missing"
	if code := w.run("list"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "error: no config at", "ghwow init")
}

func TestListShowsEachClient(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("update", "--all")
	w.must("list")
	out := w.out.String()
	contains(t, out, "[p1/forever] addons dir: "+w.forever, "(via test-token)", "[p2/solo] addons dir: "+w.solo,
		"client: forever  build ?  interface 16001  (from config)", "client: retail", "interface 110105",
		"o/main-addon", "aaaaaaa", "Main", "o/rel-addon", "v2", "Rel", "o/other", "v9")
	w.must("list", "--client", "solo")
	lacks(t, w.out.String(), "[p1/", "[p2/") // one client: no labels
	contains(t, w.out.String(), "o/other")
	w.must("list", "--prefix", "p1", "--client", "classic")
	contains(t, w.out.String(), "interface 11508")
}

func TestListWithoutAccessAndWithNoInterface(t *testing.T) {
	w := newWorld(t, `
[[prefix]]
name = "p1"
[[prefix.client]]
name = "forever"
addons_dir = "@FOREVER@"
`)
	w.app.Access = nil
	w.must("list")
	contains(t, w.out.String(), "cannot detect the client's Interface number")
	lacks(t, w.out.String(), "(via")
}

func TestListMarksIncompatible(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.src.tarballs["o/main-addon"] = tarOf(t, map[string]string{"Retail/Retail.toc": "## Interface: 110105\n"})
	w.must("update")
	w.must("list")
	contains(t, w.out.String(), "not for this client")
}

func TestSelectionFromEnvironmentAndFlags(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.app.Sel = config.Selector{Prefix: "p2"}
	w.must("list")
	contains(t, w.out.String(), "o/other")
	lacks(t, w.out.String(), "o/main-addon")
	w.must("list", "--prefix", "p1", "--client", "forever") // flags win over the environment
	contains(t, w.out.String(), "o/main-addon")
	if code := w.run("list", "--client", "nope"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "no client matches")
}

func TestCheck(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("check")
	out := w.out.String()
	contains(t, out, "[p1/forever] interface 16001", "[p1/classic] interface 11508", "[p2/solo] interface 110105", "o/other: - -> v9")
	w.must("update", "--all")
	w.must("check", "--client", "forever")
	contains(t, w.out.String(), "all 2 addon(s) up to date")
	lacks(t, w.out.String(), "o/main-addon")
	w.must("check", "--client", "forever", "--up-to-date")
	contains(t, w.out.String(), "o/main-addon: up to date (aaaaaaa)", "o/rel-addon: up to date (v2)")
	w.must("check", "--client", "forever", "rel-addon")
	contains(t, w.out.String(), "all 1 addon(s) up to date")
	if code := w.run("check", "--client", "forever", "nothing"); code != 1 {
		t.Fatalf("an unknown name: exit %d", code)
	}
	contains(t, w.errW.String(), "nothing: not in config")
}

func TestCheckShowsCommitsAndSurvivesErrors(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("update")
	w.src.sha["o/main-addon"] = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	for i := 0; i < 12; i++ {
		w.src.commits = append(w.src.commits, github.Commit{SHA: "c0ffee" + strings.Repeat("0", i), Message: strings.Repeat("m", 100)})
	}
	w.must("check")
	out := w.out.String()
	contains(t, out, "o/main-addon: aaaaaaa -> bbbbbbb", "      c0ffee0 "+strings.Repeat("m", 90), "1 update(s) available")
	if strings.Count(out, "      c0ffee") != 10 || strings.Contains(out, strings.Repeat("m", 91)) {
		t.Fatalf("the last 10 commits, cut at 90 characters:\n%s", out)
	}
	w.src.compareE = errBoom
	w.must("check")
	lacks(t, w.out.String(), "c0ffee")
	contains(t, w.out.String(), "aaaaaaa -> bbbbbbb")
	w.src.failFor["o/rel-addon"] = errBoom
	if code := w.run("check"); code != 1 {
		t.Fatalf("a failed lookup is exit 1: %d", code)
	}
	contains(t, w.out.String(), "o/rel-addon: ERROR boom")
	lacks(t, w.out.String(), "up to date\n")
	contains(t, w.errW.String(), "1 addon(s) could not be checked")
}

func TestCheckClientWithoutInterface(t *testing.T) {
	w := newWorld(t, `
[[prefix]]
name = "p1"
[[prefix.client]]
name = "forever"
addons_dir = "@FOREVER@"
`)
	w.must("check")
	contains(t, w.out.String(), "cannot detect the client's Interface number")
}

func TestUpdateNeedsAChoiceWhenThereAreSeveralClients(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	if code := w.run("update"); code != 2 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "several clients (p1/forever, p1/classic, p2/solo)", "--client NAME", "--all")
	if w.exists(w.forever) {
		t.Fatal("nothing may be installed when the choice is missing")
	}
	if code := w.run("update", "--prefix", "p1"); code != 2 {
		t.Fatalf("a prefix with two clients still needs a choice: %d", code)
	}
	if w.src.calls != nil {
		t.Fatalf("no download without a choice: %v", w.src.calls)
	}
}

func TestUpdateOneClientLeavesTheOthers(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("update", "--client", "forever")
	contains(t, w.out.String(), "o/main-addon: - -> aaaaaaa  (Main)", "o/rel-addon: - -> v2  (Rel)", "2 updated")
	if !w.exists(w.forever+"/Main/m.lua") || w.exists(w.classic) || w.exists(w.solo) {
		t.Fatal("only the chosen client may be changed")
	}
	w.must("update", "--client", "forever")
	contains(t, w.out.String(), "o/main-addon: up to date (aaaaaaa)", "0 updated")
	w.must("update", "--client", "forever", "--force", "rel-addon")
	contains(t, w.out.String(), "o/rel-addon: v2 -> v2", "1 updated")
	w.must("update", "rel-addon", "--client", "forever", "--force") // flags after the name
	contains(t, w.out.String(), "1 updated")
}

func TestUpdateAll(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.must("update", "--all")
	contains(t, w.out.String(), "[p1/forever] o/main-addon", "[p1/classic] o/rel-addon", "[p2/solo] o/other", "5 updated")
	for _, p := range []string{w.forever + "/Main", w.classic + "/Rel", w.solo + "/Other"} {
		if !w.exists(p) {
			t.Errorf("missing %s", p)
		}
	}
	w.must("update", "--all", "--prefix", "p1")
	contains(t, w.out.String(), "0 updated")
}

func TestUpdateReportsFailuresAndIncompatible(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.src.failFor["o/rel-addon"] = errBoom
	w.src.tarballs["o/main-addon"] = tarOf(t, map[string]string{"Retail/Retail.toc": "## Interface: 110105\n"})
	if code := w.run("update"); code != 1 {
		t.Fatalf("a failed addon is exit 1: %d", code)
	}
	contains(t, w.out.String(), "o/main-addon: not for this client", "0 updated")
	contains(t, w.errW.String(), "o/rel-addon: boom", "1 addon(s) failed")
	w.must("update", "main-addon")
	contains(t, w.out.String(), "o/main-addon: not for this client (aaaaaaa)")
	if code := w.run("update", "nothing"); code != 1 {
		t.Fatalf("exit %d", code)
	}
}

func TestUpdateWithAClientThatCannotBeUsed(t *testing.T) {
	w := newWorld(t, `
[[prefix]]
name = "p1"
[[prefix.client]]
name = "forever"
addons_dir = "@FOREVER@"
`)
	if code := w.run("update"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "cannot detect the client's Interface number")
}

func TestStateErrorsAreReported(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	if err := writeFile(w.app.Paths.State, "{broken"); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"list", "check", "update"} {
		if code := w.run(cmd); code != 1 {
			t.Errorf("%s: exit %d", cmd, code)
		}
		contains(t, w.errW.String(), "state.json")
	}
	if code := w.run("remove", "o/rel-addon"); code != 1 {
		t.Errorf("remove: exit %d", code)
	}
	if code := w.run("add", "x/y"); code != 1 {
		t.Errorf("add: exit %d", code)
	}
}

func TestVerifyReportsChangedAndMissingFiles(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.must("update")
	w.must("verify")
	contains(t, w.out.String(), "addon(s) checked, 0 with changed or missing files")
	main := filepath.Join(w.forever, "Main")
	os.WriteFile(filepath.Join(main, "m.lua"), []byte("changed"), 0o644)
	os.Remove(filepath.Join(main, "Main.toc"))
	if code := w.run("verify"); code != 1 {
		t.Fatalf("exit %d: %s | %s", code, w.out, w.errW)
	}
	contains(t, w.out.String(), "! o/main-addon: 1 changed, 1 missing")
	contains(t, w.out.String(), "missing  Main/Main.toc")
	contains(t, w.out.String(), "changed  Main/m.lua")
	// the named addon only; one that is not on the list is an error
	if code := w.run("verify", "nothing/here"); code == 0 {
		t.Error("an unknown addon")
	}
	// reinstalled, it is as recorded
	w.must("update", "--force", "o/main-addon")
	w.must("verify")
	// an addon recorded before files were kept has nothing to compare with
	st := filepath.Join(w.dir, "state.json")
	text := read(t, st)
	if !strings.Contains(text, `"files"`) {
		t.Fatalf("no files recorded: %s", text)
	}
	var doc any
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	dropFiles(doc)
	b, _ := json.Marshal(doc)
	os.WriteFile(st, b, 0o644)
	w.must("verify")
	contains(t, w.out.String(), "have no record yet")
}

// dropFiles takes the "files" key out of every object in a decoded JSON document.
func dropFiles(v any) {
	switch x := v.(type) {
	case map[string]any:
		delete(x, "files")
		for _, c := range x {
			dropFiles(c)
		}
	case []any:
		for _, c := range x {
			dropFiles(c)
		}
	}
}

func TestVerifyListsAFewFilesAndSaysHowManyMore(t *testing.T) {
	if got := firstN([]string{"a", "b", "c", "d", "e"}, 3); strings.Join(got, "|") != "a|b|c|... and 2 more" {
		t.Fatalf("%v", got)
	}
	if got := firstN([]string{"a"}, 3); len(got) != 1 {
		t.Fatalf("%v", got)
	}
	if shown("plain/name.lua") != "plain/name.lua" || shown("a\x1b[2Jb") != `"a\x1b[2Jb"` || shown("a\u0085b") == "a\u0085b" {
		t.Error("a name with control characters is quoted, a plain one is not")
	}
	w := newWorld(t, onePrefixOneClient)
	if code := w.run("verify", "--no-such-flag"); code == 0 {
		t.Error("a bad flag")
	}
	if code := w.run("verify", "--prefix", "nope"); code == 0 {
		t.Error("a prefix that is not there")
	}
}
