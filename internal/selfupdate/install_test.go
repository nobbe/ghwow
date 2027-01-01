package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/github"
)

func tarGz(t *testing.T, files map[string][]byte) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write(data)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, _ := zw.Create(name)
		w.Write(data)
	}
	zw.Close()
	return buf.Bytes()
}

func sumLine(data []byte, name string) string {
	return fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name)
}

const (
	elf = "\x7fELF-new-program"
	mz  = "MZ-new-program"
)

// release makes a release with the archives for both systems and a SHA256SUMS that fits them.
func release(t *testing.T, tag string) (github.Release, map[int64][]byte) {
	base := "ghwow-" + tag + "-"
	lin := tarGz(t, map[string][]byte{base + "linux-amd64/ghwow": []byte(elf), base + "linux-amd64/README": []byte("x")})
	win := zipOf(t, map[string][]byte{base + "windows-amd64/ghwow.exe": []byte(mz)})
	sums := sumLine(lin, base+"linux-amd64.tar.gz") + sumLine(win, base+"windows-amd64.zip")
	rel := github.Release{TagName: tag, Assets: []github.Asset{
		{ID: 1, Name: base + "linux-amd64.tar.gz"}, {ID: 2, Name: base + "windows-amd64.zip"}, {ID: 3, Name: "SHA256SUMS"}}}
	return rel, map[int64][]byte{1: lin, 2: win, 3: []byte(sums)}
}

func program(t *testing.T) string {
	exe := filepath.Join(t.TempDir(), "ghwow")
	if err := os.WriteFile(exe, []byte("old program"), 0o750); err != nil {
		t.Fatal(err)
	}
	return exe
}

func read(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUpgradeReplacesTheProgramOnLinux(t *testing.T) {
	rel, assets := release(t, "v0.2.1")
	exe := program(t)
	info, err := Upgrade(context.Background(), fake{rel: rel, assets: assets}, "v0.2.0", "linux", "amd64", exe)
	if err != nil || info.Latest != "v0.2.1" {
		t.Fatalf("%+v %v", info, err)
	}
	if read(t, exe) != elf {
		t.Error("the program was not replaced")
	}
	if st, _ := os.Stat(exe); st.Mode().Perm() != 0o750 {
		t.Errorf("the mode of the old program is kept: %v", st.Mode())
	}
	entries, _ := os.ReadDir(filepath.Dir(exe))
	if len(entries) != 1 {
		t.Errorf("leftovers: %v", entries)
	}
}

func TestUpgradeOnWindowsKeepsTheOldOneAsOld(t *testing.T) {
	rel, assets := release(t, "v0.2.1")
	exe := program(t)
	if _, err := Upgrade(context.Background(), fake{rel: rel, assets: assets}, "v0.2.0", "windows", "amd64", exe); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != mz || read(t, exe+".old") != "old program" {
		t.Errorf("%q / %q", read(t, exe), read(t, exe+".old"))
	}
	// a second upgrade replaces the .old of the first
	if _, err := Upgrade(context.Background(), fake{rel: rel, assets: assets}, "v0.2.0", "windows", "amd64", exe); err != nil {
		t.Fatal(err)
	}
	if read(t, exe+".old") != mz {
		t.Error("the old .old was in the way")
	}
	CleanOld(exe)
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Error("the old program was not cleaned away")
	}
	CleanOld(filepath.Join(t.TempDir(), "nothing")) // nothing to clean: no fuss
}

// A directory with something in it stands in for an old program that still runs: it can be
// neither removed nor renamed over.
func TestUpgradeOnWindowsPassesAnOldProgramThatIsInUse(t *testing.T) {
	rel, assets := release(t, "v0.2.1")
	exe := program(t)
	if err := os.MkdirAll(filepath.Join(exe+".old", "busy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(context.Background(), fake{rel: rel, assets: assets}, "v0.2.0", "windows", "amd64", exe); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != mz || read(t, exe+".old1") != "old program" {
		t.Errorf("%q / %q", read(t, exe), read(t, exe+".old1"))
	}
	CleanOld(exe)
	if _, err := os.Stat(exe + ".old1"); !os.IsNotExist(err) {
		t.Error("the numbered old program was not cleaned away")
	}
}

func TestUpgradeWhenThereIsNothingNewerChangesNothing(t *testing.T) {
	rel, assets := release(t, "v0.2.1")
	exe := program(t)
	_, err := Upgrade(context.Background(), fake{rel: rel, assets: assets}, "v0.2.1", "linux", "amd64", exe)
	if !errors.Is(err, ErrUpToDate) || read(t, exe) != "old program" {
		t.Fatalf("%v %q", err, read(t, exe))
	}
	if _, err := Upgrade(context.Background(), fake{err: errors.New("offline")}, "v0.2.0", "linux", "amd64", exe); err == nil {
		t.Error("a failed look was taken for an upgrade")
	}
}

func TestAWrongChecksumInstallsNothing(t *testing.T) {
	rel, assets := release(t, "v0.2.1")
	exe := program(t)
	assets[1] = tarGz(t, map[string][]byte{"ghwow-v0.2.1-linux-amd64/ghwow": []byte("\x7fELF-evil")}) // not what SHA256SUMS says
	_, err := Upgrade(context.Background(), fake{rel: rel, assets: assets}, "v0.2.0", "linux", "amd64", exe)
	if err == nil || !strings.Contains(err.Error(), "does not match its checksum") || read(t, exe) != "old program" {
		t.Fatalf("%v %q", err, read(t, exe))
	}
}

func TestWhatIsMissingStopsTheUpgrade(t *testing.T) {
	ctx := context.Background()
	exe := program(t)
	for name, c := range map[string]struct {
		edit func(*github.Release, map[int64][]byte)
		want string
		sys  string
	}{
		"no build for the system": {func(r *github.Release, a map[int64][]byte) {}, "has no build for darwin/arm64", "darwin/arm64"},
		"no sums":                 {func(r *github.Release, a map[int64][]byte) { r.Assets = r.Assets[:2] }, "no SHA256SUMS", "linux/amd64"},
		"no line for the file":    {func(r *github.Release, a map[int64][]byte) { a[3] = []byte("abc  other.tar.gz\n") }, "no sum for", "linux/amd64"},
		"a sum that is not a sum": {func(r *github.Release, a map[int64][]byte) {
			a[3] = []byte("zzzz  ghwow-v0.2.1-linux-amd64.tar.gz\n")
		}, "no sum for", "linux/amd64"},
		"not a gzip": {func(r *github.Release, a map[int64][]byte) {
			a[1] = []byte("plain")
			a[3] = []byte(sumLine(a[1], "ghwow-v0.2.1-linux-amd64.tar.gz"))
		}, "unpacking", "linux/amd64"},
		"not a zip": {func(r *github.Release, a map[int64][]byte) {
			a[2] = []byte("plain")
			a[3] = []byte(sumLine(a[2], "ghwow-v0.2.1-windows-amd64.zip"))
		}, "unpacking", "windows/amd64"},
		"the program is not in it": {func(r *github.Release, a map[int64][]byte) {
			a[1] = tarGz(t, map[string][]byte{"ghwow-v0.2.1-linux-amd64/other": []byte(elf)})
			a[3] = []byte(sumLine(a[1], "ghwow-v0.2.1-linux-amd64.tar.gz"))
		}, "is not in the archive", "linux/amd64"},
		"not in the zip": {func(r *github.Release, a map[int64][]byte) {
			a[2] = zipOf(t, map[string][]byte{"elsewhere/ghwow.exe": []byte(mz)})
			a[3] = []byte(sumLine(a[2], "ghwow-v0.2.1-windows-amd64.zip"))
		}, "is not in the archive", "windows/amd64"},
		"not a program": {func(r *github.Release, a map[int64][]byte) {
			a[1] = tarGz(t, map[string][]byte{"ghwow-v0.2.1-linux-amd64/ghwow": []byte("#!/bin/sh\nrm -rf ~")})
			a[3] = []byte(sumLine(a[1], "ghwow-v0.2.1-linux-amd64.tar.gz"))
		}, "not a program for this system", "linux/amd64"},
	} {
		rel, assets := release(t, "v0.2.1")
		c.edit(&rel, assets)
		goos, goarch, _ := strings.Cut(c.sys, "/")
		_, err := Upgrade(ctx, fake{rel: rel, assets: assets}, "v0.2.0", goos, goarch, exe)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if read(t, exe) != "old program" {
			t.Errorf("%s: the program was touched", name)
		}
	}
}

func TestADownloadThatFailsIsReported(t *testing.T) {
	rel, assets := release(t, "v0.2.1")
	exe := program(t)
	for _, id := range []int64{1, 3} {
		_, err := Upgrade(context.Background(), fake{rel: rel, assets: assets, failID: id}, "v0.2.0", "linux", "amd64", exe)
		if err == nil || !strings.Contains(err.Error(), "connection reset") {
			t.Errorf("asset %d: %v", id, err)
		}
	}
}

func TestAProgramThatCannotBeReplacedIsReported(t *testing.T) {
	rel, assets := release(t, "v0.2.1")
	missing := filepath.Join(t.TempDir(), "nothing", "ghwow") // no folder to write in on Windows: cannot be renamed
	if _, err := Upgrade(context.Background(), fake{rel: rel, assets: assets}, "v0.2.0", "windows", "amd64", missing); err == nil || !strings.Contains(err.Error(), "release page") {
		t.Errorf("%v", err)
	}
	// the new file cannot be written: the old one is back where it was
	exe := program(t)
	if err := os.MkdirAll(filepath.Join(filepath.Dir(exe), ".ghwow.tmp"), 0o755); err != nil { // the temporary file's name is taken by a folder
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(filepath.Dir(exe), ".ghwow.tmp", "x"), nil, 0o644)
	for _, goos := range []string{"windows", "linux"} {
		rel, assets := release(t, "v0.2.1")
		if _, err := Upgrade(context.Background(), fake{rel: rel, assets: assets}, "v0.2.0", goos, "amd64", exe); err == nil {
			t.Errorf("%s: a write that cannot work was reported as done", goos)
		}
		if read(t, exe) != "old program" {
			t.Errorf("%s: the old program was lost", goos)
		}
	}
}

func TestAnArchiveThatUnpacksTooBigIsRefused(t *testing.T) {
	old := maxBinary
	maxBinary = 1 << 20
	t.Cleanup(func() { maxBinary = old })
	big := bytes.Repeat([]byte{0}, int(maxBinary)+1)
	if _, err := readLimited(bytes.NewReader(big)); err == nil || !strings.Contains(err.Error(), "bigger than") {
		t.Errorf("%v", err)
	}
	if b, err := readLimited(strings.NewReader("small")); err != nil || string(b) != "small" {
		t.Errorf("%q %v", b, err)
	}
}

func TestMacHasItsOwnMagic(t *testing.T) {
	if looksLikeAProgram([]byte("\xcf\xfa\xed\xfe..."), "darwin") != nil || looksLikeAProgram([]byte("\x7fELF"), "darwin") == nil {
		t.Error("a Mac program starts with its own bytes")
	}
}
