package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"ghwow/internal/install"
)

func TestUpdatePrintsTheLibrariesOfAnAddonFromTheRepository(t *testing.T) {
	var out bytes.Buffer
	a := &App{Out: &out}
	a.printResult("", install.Result{Repo: "o/r", To: "abcdef0123", Folders: []string{"R"},
		Libs: install.Extra{Fetched: []string{"Libs/A (l/a)"}, Missing: []string{"Libs/B (not on GitHub)"}}})
	got := out.String()
	for _, want := range []string{"libraries from its .pkgmeta: Libs/A (l/a)", "could not fetch (the addon may not work): Libs/B (not on GitHub)"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q not in %q", want, got)
		}
	}
}

func TestAHookMessageSaysThereIsANewGhwow(t *testing.T) {
	var shown []string
	a := &App{Notify: func(_, body string) { shown = append(shown, body) }}
	a.notifyHook(outcome{}, true)
	a.NewVersion = func(context.Context) string { return "" }
	a.notifyHook(outcome{}, true)
	if len(shown) != 0 {
		t.Fatalf("nothing to say: %v", shown)
	}
	a.NewVersion = func(context.Context) string { return "v0.9.0" }
	a.notifyHook(outcome{notes: []string{"a note"}}, true)
	if len(shown) != 1 || shown[0] != "a note\nghwow v0.9.0 is out: run ghwow self-update" {
		t.Fatalf("%q", shown)
	}
	a.notifyHook(outcome{}, true)
	if len(shown) != 2 || shown[1] != "ghwow v0.9.0 is out: run ghwow self-update" {
		t.Fatalf("a message of its own: %q", shown)
	}
}

func TestASyncIsToldInTheMessageThatFollowsIt(t *testing.T) {
	var shown []string
	a := &App{Notify: func(_, body string) { shown = append(shown, body) }}
	a.notifyHook(outcome{synced: []string{settingsMoved("forever", 3, 0), "addon list sent"}}, false)
	a.notifyHook(outcome{synced: []string{settingsMoved("forever", 0, 2)}}, false)
	a.notifyHook(outcome{}, false)
	want := []string{"Synced: forever settings: 3 sent, addon list sent", "Synced: forever settings: 2 received"}
	if len(shown) != 2 || shown[0] != want[0] || shown[1] != want[1] {
		t.Fatalf("%q", shown)
	}
	var o outcome
	o.add(outcome{synced: []string{"x"}})
	if len(o.synced) != 1 {
		t.Fatal("outcome.add keeps it")
	}
}
