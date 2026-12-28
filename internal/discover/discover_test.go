package discover

import (
	"os"
	"path/filepath"
	"testing"
)

func mk(t *testing.T, parts ...string) string {
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFindsWineLutrisBottlesAndWindows(t *testing.T) {
	home := t.TempDir()
	// a Lutris game in ~/Games, with a client that has an AddOns folder and one that was never started
	games := filepath.Join(home, "Games", "battlenet", "drive_c", "Program Files (x86)", "World of Warcraft")
	mk(t, games, "_forever_", "Interface", "AddOns")
	mk(t, games, "_retail_", "WTF")
	mk(t, games, "_unrelated_") // not a client: nothing of the game in it
	mk(t, games, "Data")        // not a client folder at all
	// Bottles
	mk(t, home, ".local", "share", "bottles", "bottles", "wow", "drive_c", "Program Files", "World of Warcraft", "_classic_era_", "Interface")
	// a prefix that only the Lutris config knows about
	odd := filepath.Join(home, "elsewhere", "pfx")
	mk(t, odd, "drive_c", "Program Files (x86)", "World of Warcraft", "_classic_", "Logs")
	mk(t, home, ".config", "lutris", "games")
	os.WriteFile(filepath.Join(home, ".config", "lutris", "games", "wow-1.yml"), []byte("game:\n  prefix: "+odd+"\n  exe: x\n"), 0o644)
	// Windows
	pf := t.TempDir()
	mk(t, pf, "World of Warcraft", "_retail_", "Interface", "AddOns")
	// the same folder reached twice (a symlink) counts once
	os.Symlink(filepath.Join(home, "Games", "battlenet"), filepath.Join(home, "Games", "zz-alias"))

	got := Find(Env{Home: home, ProgramFiles: []string{pf, filepath.Join(pf, "missing")}})
	want := map[string]bool{
		filepath.Join(games, "_forever_", "Interface", "AddOns"): true,
		filepath.Join(games, "_retail_", "Interface", "AddOns"):  true,
		filepath.Join(home, ".local", "share", "bottles", "bottles", "wow", "drive_c", "Program Files", "World of Warcraft", "_classic_era_", "Interface", "AddOns"): true,
		filepath.Join(odd, "drive_c", "Program Files (x86)", "World of Warcraft", "_classic_", "Interface", "AddOns"):                                                true,
		filepath.Join(pf, "World of Warcraft", "_retail_", "Interface", "AddOns"):                                                                                    true,
	}
	if len(got) != len(want) {
		t.Fatalf("found %d, wanted %d: %+v", len(got), len(want), got)
	}
	for _, f := range got {
		if !want[f.AddonsDir] {
			t.Errorf("unexpected %+v", f)
		}
		if f.Name == "" || f.Prefix == "" || f.Key() != f.AddonsDir {
			t.Errorf("badly described: %+v", f)
		}
	}
	// the order is steady: by prefix, then client
	again := Find(Env{Home: home, ProgramFiles: []string{pf}})
	for i := range got {
		if got[i] != again[i] {
			t.Fatalf("the order changed: %+v vs %+v", got, again)
		}
	}
}

func TestFindsNothingWhereThereIsNothing(t *testing.T) {
	if got := Find(Env{}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	if got := Find(Env{Home: t.TempDir()}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestAClientIsRecognisedByTheGameFiles(t *testing.T) {
	dir := t.TempDir()
	if looksLikeAClient(dir) {
		t.Error("an empty folder is not a client")
	}
	os.WriteFile(filepath.Join(dir, "WowClassic.exe"), nil, 0o644)
	if !looksLikeAClient(dir) {
		t.Error("a folder with the game is a client")
	}
	if clientsIn(filepath.Join(dir, "missing")) != nil {
		t.Error("a missing install has no clients")
	}
}
