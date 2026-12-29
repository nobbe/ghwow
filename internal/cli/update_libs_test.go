package cli

import (
	"bytes"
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
