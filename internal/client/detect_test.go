package client

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const hdr = "Branch!STRING:0|Active!DEC:1|Version!STRING:0|KeyRing!HEX:16|Product!STRING:0\n"

func row(version, product string) string { return "eu|1|" + version + "||" + product + "\n" }

// install builds <tmp>/Program Files (x86)/World of Warcraft/_flavor_/Interface/AddOns and returns
// the install folder and the AddOns folder.
func install(t *testing.T, flavor string) (string, string) {
	t.Helper()
	inst := filepath.Join(t.TempDir(), "Program Files (x86)", "World of Warcraft")
	addons := filepath.Join(inst, flavor, "Interface", "AddOns")
	if err := os.MkdirAll(addons, 0o755); err != nil {
		t.Fatal(err)
	}
	return inst, addons
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func patch(n string) string { return "SET locale \"enUS\"\nSET engineSurveyPatch \"" + n + "\"\n" }

func TestSingleRowIsCheckedAgainstTheClient(t *testing.T) {
	inst, addons := install(t, "_forever_")
	put(t, filepath.Join(inst, ".build.info"), hdr+row("1.60.1.71619", "wowf"))
	put(t, filepath.Join(inst, "_forever_", "Wow.exe"), "")
	put(t, filepath.Join(inst, "_forever_", "WTF", "Config.wtf"), patch("16001"))
	want := Info{Flavor: "forever", Version: "1.60.1.71619", Interface: 16001, Source: ".build.info"}
	if got := Detect(addons); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// without a Config.wtf the single row is trusted as soon as there is a game binary
	if err := os.Remove(filepath.Join(inst, "_forever_", "WTF", "Config.wtf")); err != nil {
		t.Fatal(err)
	}
	if got := Detect(addons); got != want {
		t.Fatalf("no Config.wtf: got %+v, want %+v", got, want)
	}
}

func TestSingleRowOfAnotherClientIsRejected(t *testing.T) {
	inst, addons := install(t, "_forever_")
	put(t, filepath.Join(inst, ".build.info"), hdr+row("1.15.8.66000", "wow_classic_era"))
	put(t, filepath.Join(inst, "_forever_", "Wow.exe"), "")
	put(t, filepath.Join(inst, "_forever_", "WTF", "Config.wtf"), patch("16001"))
	got := Detect(addons)
	if got.Interface != 16001 || got.Source != "Config.wtf" || got.Version != "" {
		t.Fatalf("a row with another major.minor must give way to Config.wtf: %+v", got)
	}
}

func TestSingleRowNeedsAGameBinary(t *testing.T) {
	inst, addons := install(t, "_forever_")
	put(t, filepath.Join(inst, ".build.info"), hdr+row("1.60.1.71619", "wowf"))
	if got := Detect(addons); got.Interface != 0 || got.Flavor != "forever" {
		t.Fatalf("no game binary and no Config.wtf: %+v", got)
	}
	put(t, filepath.Join(inst, "_forever_", "WTF", "Config.wtf"), patch("16001"))
	if got := Detect(addons); got.Source != "Config.wtf" {
		t.Fatalf("no game binary: only Config.wtf is left: %+v", got)
	}
}

func TestRowChosenByProductName(t *testing.T) {
	inst, addons := install(t, "_classic_era_")
	put(t, filepath.Join(inst, ".build.info"), hdr+row("2.5.5.65000", "wow_anniversary")+row("1.15.8.66000", "wow_classic_era"))
	// no game binary, no Config.wtf: a name match needs neither
	want := Info{Flavor: "classic_era", Version: "1.15.8.66000", Interface: 11508, Source: ".build.info"}
	if got := Detect(addons); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSeveralRowsWithoutAMatchGiveNothing(t *testing.T) {
	inst, addons := install(t, "_retail_")
	put(t, filepath.Join(inst, ".build.info"), hdr+row("1.15.8.66000", "wow_classic_era")+row("2.5.5.65000", "wow_anniversary"))
	put(t, filepath.Join(inst, "_retail_", "Wow.exe"), "")
	if got := Detect(addons); got.Interface != 0 {
		t.Fatalf("ambiguous: %+v", got)
	}
}

func TestBuildInfoInsideTheClientFolder(t *testing.T) {
	inst, addons := install(t, "_retail_")
	put(t, filepath.Join(inst, "_retail_", ".build.info"), hdr+row("11.1.5.99999", "wow"))
	put(t, filepath.Join(inst, "_retail_", "Wow.exe"), "")
	if got := Detect(addons); got.Interface != 110105 || got.Source != ".build.info" {
		t.Fatalf("got %+v", got)
	}
}

func TestUnusableRowsAreSkipped(t *testing.T) {
	inst, addons := install(t, "_forever_")
	put(t, filepath.Join(inst, "_forever_", "Wow.exe"), "")
	put(t, filepath.Join(inst, "_forever_", "WTF", "Config.wtf"), patch("16001"))
	// one row without a version, one with a version that is not one: neither is an answer
	put(t, filepath.Join(inst, ".build.info"), hdr+row("", "wowf")+row("garbage", "wowf"))
	if got := Detect(addons); got.Source != "Config.wtf" || got.Interface != 16001 {
		t.Fatalf("got %+v", got)
	}
}

func TestNotAnAddonsFolder(t *testing.T) {
	for _, d := range []string{"/x/_retail_/Interface/Other", "/x/_retail_/Sub/AddOns", "/"} {
		if got := Detect(d); got != (Info{}) {
			t.Errorf("%s: %+v", d, got)
		}
	}
	// the folder names are matched without regard to case; a client folder without _ _ has no flavor
	inst, _ := install(t, "Retail")
	lower := filepath.Join(inst, "Retail", "interface", "addons")
	if err := os.MkdirAll(lower, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(inst, "Retail", "WTF", "Config.wtf"), patch("110105"))
	if got := Detect(lower); got.Flavor != "" || got.Interface != 110105 {
		t.Fatalf("got %+v", got)
	}
}

func TestReadBuildInfo(t *testing.T) {
	dir := t.TempDir()
	if readBuildInfo(filepath.Join(dir, "none")) != nil {
		t.Fatal("a missing file has no rows")
	}
	p := filepath.Join(dir, ".build.info")
	put(t, p, "A!STRING:0|B!DEC:1\n")
	if readBuildInfo(p) != nil {
		t.Fatal("a header alone has no rows")
	}
	put(t, p, "A!STRING:0|B!DEC:1\r\n\r\nx|y|extra\r\nonly\r\n")
	rows := readBuildInfo(p)
	want := []map[string]string{{"A": "x", "B": "y"}, {"A": "only"}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %v, want %v", rows, want)
	}
	put(t, p, "A\xff|B\nv|w\n")
	if r := readBuildInfo(p); len(r) != 1 || r[0]["B"] != "w" {
		t.Fatalf("invalid bytes must not stop the reading: %v", r)
	}
}

func TestGameBinaryNames(t *testing.T) {
	for name, want := range map[string]bool{"Wow.exe": true, "WowClassic.exe": true, "wow-64.exe": true, "BlizzardError.exe": false, "Wow.dll": false, "wow": false} {
		d := t.TempDir()
		put(t, filepath.Join(d, name), "")
		if hasGameBinary(d) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
	if hasGameBinary(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("a missing folder has no game binary")
	}
}

func TestConfigPatch(t *testing.T) {
	d := t.TempDir()
	if _, ok := configPatch(d); ok {
		t.Fatal("no Config.wtf")
	}
	put(t, filepath.Join(d, "WTF", "Config.wtf"), "SET locale \"enUS\"\n")
	if _, ok := configPatch(d); ok {
		t.Fatal("no engineSurveyPatch line")
	}
	put(t, filepath.Join(d, "WTF", "Config.wtf"), patch("99999999999999999999999"))
	if _, ok := configPatch(d); ok {
		t.Fatal("a number too big is no answer")
	}
	put(t, filepath.Join(d, "WTF", "Config.wtf"), patch("20505"))
	if n, ok := configPatch(d); !ok || n != 20505 {
		t.Fatalf("%d %v", n, ok)
	}
}

func TestInterfaceFromVersion(t *testing.T) {
	for in, want := range map[string]int{"1.60.1.71619": 16001, "11.1.5.99999": 110105, "2.5.5": 20505, "1.15.8.x": 11508} {
		if got, err := InterfaceFromVersion(in); err != nil || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "1.2", "abc", "99999999999999999999.1.1"} {
		if _, err := InterfaceFromVersion(bad); err == nil || !strings.Contains(err.Error(), "cannot read") {
			t.Errorf("%q should fail: %v", bad, err)
		}
	}
}

func TestFlavorWords(t *testing.T) {
	if FlavorWords("") != nil {
		t.Fatal("no flavor, no words")
	}
	want := []string{"classic_era", "classic-era", "classic era", "classicera"}
	if got := FlavorWords("classic_era"); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
