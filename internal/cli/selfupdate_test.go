package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"ghwow/internal/github"
)

func TestSelfUpdateCheckSaysWhatIsOut(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.src.release["nobbe/ghwow"] = github.Release{TagName: "v0.2.1"}

	w.app.Version = "v0.2.0"
	w.must("self-update", "--check")
	contains(t, w.out.String(), "ghwow v0.2.1 is out (this is v0.2.0): https://github.com/nobbe/ghwow/releases/tag/v0.2.1", "upgrade with: ghwow self-update")

	w.app.Version = "v0.2.1"
	w.must("self-update", "--check")
	contains(t, w.out.String(), "ghwow v0.2.1 is the newest release")

	w.app.Version = "dev"
	w.must("self-update", "--check")
	contains(t, w.out.String(), "development build (dev)", "v0.2.1")

	w.app.Version = ""
	w.must("self-update", "--check")
	contains(t, w.out.String(), "development build (dev)")
}

func TestSelfUpdateNeedsCheckAndFailsOpenly(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	for _, args := range [][]string{{"self-update", "extra"}, {"self-update", "--check", "extra"}} {
		if code := w.run(args...); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
		contains(t, w.errW.String(), "self-update takes no names")
	}
	if code := w.run("self-update", "--nope"); code != 2 {
		t.Errorf("a bad flag: %d", code)
	}
	// no release published: said, not hidden
	if code := w.run("self-update", "--check"); code != 1 {
		t.Errorf("exit %d", code)
	}
	contains(t, w.errW.String(), "looking for a newer ghwow")
}

// releaseTar is a .tar.gz of one file, named as it is in a ghwow release (no folder above it).
func releaseTar(name, body string) []byte {
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))})
	tw.Write([]byte(body))
	tw.Close()
	gz.Close()
	return out.Bytes()
}

// publish makes the release of a new ghwow in the fake GitHub, for the system the tests run on.
func publish(t *testing.T, w *world, tag string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake release is a tar.gz")
	}
	base := "ghwow-" + tag + "-" + runtime.GOOS + "-" + runtime.GOARCH
	archive := releaseTar(base+"/ghwow", "\x7fELF the new ghwow")
	w.src.release["nobbe/ghwow"] = github.Release{TagName: tag, Assets: []github.Asset{{ID: 90, Name: base + ".tar.gz"}, {ID: 91, Name: "SHA256SUMS"}}}
	w.src.assets[90] = archive
	w.src.assets[91] = []byte(fmt.Sprintf("%x  %s.tar.gz\n", sha256.Sum256(archive), base))
}

func TestSelfUpdateInstallsTheNewerProgram(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	publish(t, w, "v0.2.1")
	exe := filepath.Join(t.TempDir(), "ghwow")
	os.WriteFile(exe, []byte("old"), 0o755)
	w.app.SelfPath, w.app.Version = exe, "v0.2.0"
	w.must("self-update")
	contains(t, w.out.String(), "upgraded from v0.2.0 to v0.2.1", "start ghwow again")
	if b, _ := os.ReadFile(exe); string(b) != "\x7fELF the new ghwow" {
		t.Errorf("%q", b)
	}
	// the same again: there is nothing newer
	w.app.Version = "v0.2.1"
	w.must("self-update")
	contains(t, w.out.String(), "ghwow v0.2.1 is the newest release")
}

func TestSelfUpdateLeavesAProgramAloneThatIsNotARelease(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	publish(t, w, "v0.2.1")
	exe := filepath.Join(t.TempDir(), "ghwow")
	os.WriteFile(exe, []byte("mine"), 0o755)
	for _, v := range []string{"dev", "", "test"} {
		w.app.SelfPath, w.app.Version = exe, v
		if code := w.run("self-update"); code != 1 {
			t.Errorf("%q: exit %d", v, code)
		}
		contains(t, w.errW.String(), "not a release build")
	}
	w.app.SelfPath, w.app.Version = "", "v0.2.0"
	if code := w.run("self-update"); code != 1 {
		t.Errorf("without a path: exit %d", code)
	}
	if b, _ := os.ReadFile(exe); string(b) != "mine" {
		t.Errorf("%q", b)
	}
	// a release that cannot be installed is an error, not a silent success
	w.app.SelfPath = exe
	w.src.assets[91] = []byte("0000  nothing\n")
	if code := w.run("self-update"); code != 1 {
		t.Errorf("exit %d", code)
	}
	contains(t, w.errW.String(), "no sum for")
}
