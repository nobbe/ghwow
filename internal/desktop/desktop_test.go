package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureInstallsEntryAndIcons(t *testing.T) {
	data := t.TempDir()
	exe := "/home/u/bin/ghwow-gui"
	if err := Ensure(data, exe); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(data, "applications", ID+".desktop"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Exec=" + exe + " gui\n", "Icon=" + ID, "StartupWMClass=" + ID, "Terminal=false"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("entry lacks %q:\n%s", want, b)
		}
	}
	for _, p := range []string{"16x16/apps/" + ID + ".png", "48x48/apps/" + ID + ".png", "512x512/apps/" + ID + ".png"} {
		st, err := os.Stat(filepath.Join(data, "icons", "hicolor", p))
		if err != nil || st.Size() == 0 {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestEnsureIsIdempotentAndFollowsTheProgram(t *testing.T) {
	data := t.TempDir()
	if err := Ensure(data, "/a/ghwow-gui"); err != nil {
		t.Fatal(err)
	}
	icon := filepath.Join(data, "icons", "hicolor", "256x256", "apps", ID+".png")
	before, _ := os.Stat(icon)
	if err := Ensure(data, "/a/ghwow-gui"); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(icon); !after.ModTime().Equal(before.ModTime()) {
		t.Error("an up to date icon was written again")
	}
	if err := Ensure(data, "/b/ghwow-gui"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(data, "applications", ID+".desktop"))
	if !strings.Contains(string(b), "Exec=/b/ghwow-gui gui\n") {
		t.Errorf("entry did not follow the program:\n%s", b)
	}
	// a changed icon is put back
	os.WriteFile(icon, []byte("x"), 0o644)
	Ensure(data, "/b/ghwow-gui")
	if st, _ := os.Stat(icon); st.Size() < 100 {
		t.Error("a damaged icon was kept")
	}
}

func TestEnsureLeavesPackagedAndRejectsBadInput(t *testing.T) {
	data := t.TempDir()
	if err := Ensure(data, "/usr/bin/ghwow-gui"); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(data); len(ents) != 0 {
		t.Errorf("a packaged program got files: %v", ents)
	}
	if Ensure("", "/a/b") == nil || Ensure(data, "relative/b") == nil {
		t.Error("bad input was accepted")
	}
}

func TestEnsureReportsWriteFailure(t *testing.T) {
	data := t.TempDir()
	blocker := filepath.Join(data, "f")
	os.WriteFile(blocker, nil, 0o644)
	if err := Ensure(blocker, "/a/b"); err == nil {
		t.Error("a data folder that is a file was accepted")
	}
}

func TestQuoteExec(t *testing.T) {
	if got := quoteExec("/a/b"); got != "/a/b" {
		t.Error(got)
	}
	if got := quoteExec("/my apps/ghwow"); got != `"/my apps/ghwow"` {
		t.Error(got)
	}
	if got := quoteExec(`/a"b$c`); got != `"/a\\"b\\$c"` {
		t.Error(got)
	}
}

// The embedded icon is a copy of the one the Windows resource is made from.
func TestIconIsTheSourceIcon(t *testing.T) {
	src, err := os.ReadFile("../../assets/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	if string(src) != string(mustRead("icons/512.png")) {
		t.Error("internal/desktop/icons/512.png differs from assets/icon.png: copy it again")
	}
}

// The SVG that earlier versions installed would hide the new icons, so it is removed.
func TestOldScalableIconIsRemoved(t *testing.T) {
	data := t.TempDir()
	old := filepath.Join(data, "icons", "hicolor", "scalable", "apps", ID+".svg")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte("<svg/>"), 0o644)
	if err := Ensure(data, "/home/x/ghwow"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("the old svg is still there")
	}
}

func TestOldScalableIconThatCannotBeRemovedIsReported(t *testing.T) {
	data := t.TempDir()
	old := filepath.Join(data, "icons", "hicolor", "scalable", "apps", ID+".svg")
	os.MkdirAll(old, 0o755) // a folder with something in it can not be removed as a file
	os.WriteFile(filepath.Join(old, "x"), []byte("x"), 0o644)
	if err := Ensure(data, "/home/x/ghwow"); err == nil {
		t.Error("the failure was hidden")
	}
}
