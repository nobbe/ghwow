package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"ghwow/internal/atomicfile"
	"ghwow/internal/github"
)

// ErrUpToDate is what Upgrade says when there is nothing newer.
var ErrUpToDate = errors.New("ghwow is the newest release already")

// maxBinary is the most a program may be once unpacked (ghwow is about 20 MB), so that a packed
// file that grows without end is not unpacked into the disk or the memory.
var maxBinary int64 = 200 << 20

// Upgrade installs the newest release over the program at exe, if it is newer than current. The
// archive of the release is checked against the SHA256SUMS of the same release first. (That tells
// a broken download from a whole one; it is not a signature.) The program that is running goes on
// running; the new one is used from the next start.
func Upgrade(ctx context.Context, src Source, current, goos, goarch, exe string) (Info, error) {
	info, rel, err := latest(ctx, src, current)
	if err != nil {
		return info, err
	}
	if !info.Newer {
		return info, ErrUpToDate
	}
	return info, install(ctx, src, rel, goos, goarch, exe)
}

// names are the archive of a release for a system, the program inside it, and whether it is a zip.
func names(tag, goos, goarch string) (archive, inner string, isZip bool) {
	base := "ghwow-" + tag + "-" + goos + "-" + goarch
	if goos == "windows" {
		return base + ".zip", base + "/ghwow.exe", true
	}
	return base + ".tar.gz", base + "/ghwow", false
}

func assetNamed(rel github.Release, name string) (github.Asset, bool) {
	for _, a := range rel.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return github.Asset{}, false
}

func install(ctx context.Context, src Source, rel github.Release, goos, goarch, exe string) error {
	archive, inner, isZip := names(rel.TagName, goos, goarch)
	file, ok := assetNamed(rel, archive)
	if !ok {
		return fmt.Errorf("release %s has no build for %s/%s (%s): get it from %s", rel.TagName, goos, goarch, archive, PageOf(rel.TagName))
	}
	sums, ok := assetNamed(rel, "SHA256SUMS")
	if !ok {
		return fmt.Errorf("release %s has no SHA256SUMS: nothing to check the download against", rel.TagName)
	}
	data, err := src.ReleaseAsset(ctx, Repo, file.ID)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", archive, err)
	}
	list, err := src.ReleaseAsset(ctx, Repo, sums.ID)
	if err != nil {
		return fmt.Errorf("downloading SHA256SUMS: %w", err)
	}
	if err := verify(data, list, archive); err != nil {
		return err
	}
	bin, err := extract(data, inner, isZip)
	if err != nil {
		return err
	}
	if err := looksLikeAProgram(bin, goos); err != nil {
		return err
	}
	return replace(exe, bin, goos)
}

var hexSum = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// verify checks data against the line for name in a SHA256SUMS file ("<hex>  <name>").
func verify(data, list []byte, name string) error {
	want := ""
	for _, line := range strings.Split(string(list), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && hexSum.MatchString(f[0]) {
			want = strings.ToLower(f[0])
		}
	}
	if want == "" {
		return fmt.Errorf("SHA256SUMS has no sum for %s", name)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("the download of %s does not match its checksum (got %s, wanted %s): nothing was installed", name, got[:12], want[:12])
	}
	return nil
}

// extract takes one file, by its exact name, out of the archive.
func extract(data []byte, inner string, isZip bool) ([]byte, error) {
	if isZip {
		return fromZip(data, inner)
	}
	return fromTar(data, inner)
}

func fromTar(data []byte, inner string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("unpacking: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("%s is not in the archive", inner)
		}
		if err != nil {
			return nil, fmt.Errorf("unpacking: %w", err)
		}
		if h.Name == inner && h.Typeflag == tar.TypeReg {
			return readLimited(tr)
		}
	}
}

func fromZip(data []byte, inner string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("unpacking: %w", err)
	}
	for _, f := range zr.File {
		if f.Name == inner && f.Mode().IsRegular() {
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("unpacking: %w", err)
			}
			defer rc.Close()
			return readLimited(rc)
		}
	}
	return nil, fmt.Errorf("%s is not in the archive", inner)
}

func readLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxBinary+1))
	if err != nil {
		return nil, fmt.Errorf("unpacking: %w", err)
	}
	if int64(len(b)) > maxBinary {
		return nil, fmt.Errorf("unpacking: the program is bigger than %d MB", maxBinary>>20)
	}
	return b, nil
}

// looksLikeAProgram is a last look at what is about to replace the program: it must start the way
// a program of this system does.
func looksLikeAProgram(bin []byte, goos string) error {
	magic := "\x7fELF"
	if goos == "windows" {
		magic = "MZ"
	}
	if goos == "darwin" {
		magic = "\xcf\xfa\xed\xfe"
	}
	if !bytes.HasPrefix(bin, []byte(magic)) {
		return errors.New("the file in the archive is not a program for this system: nothing was installed")
	}
	return nil
}

// replace puts bin where the running program is. On Linux and macOS a new file is renamed over it;
// Windows will not replace a program that runs, but lets it be renamed, so the old one is kept as
// exe.old until the next start (CleanOld).
func replace(exe string, bin []byte, goos string) error {
	mode := os.FileMode(0o755)
	if st, err := os.Stat(exe); err == nil {
		mode = st.Mode().Perm()
	}
	hint := func(err error) error {
		return fmt.Errorf("replacing %s: %w (get the new version from the release page instead)", exe, err)
	}
	if goos != "windows" {
		if err := atomicfile.Write(exe, bin, mode); err != nil {
			return hint(err)
		}
		return nil
	}
	old := freeOldName(exe)
	if err := os.Rename(exe, old); err != nil {
		return hint(err)
	}
	if err := atomicfile.Write(exe, bin, mode); err != nil {
		_ = os.Rename(old, exe)
		return hint(err)
	}
	return nil
}

// oldNames is how many old programs can be in use at once before an upgrade gives up.
const oldNames = 10

func oldName(exe string, i int) string {
	if i == 0 {
		return exe + ".old"
	}
	return exe + ".old" + strconv.Itoa(i)
}

// freeOldName is a name the running program can be moved to. An old program that still runs (a
// window left open since the last upgrade) cannot be removed or renamed over, so the next name is
// taken.
func freeOldName(exe string) string {
	for i := range oldNames {
		name := oldName(exe, i)
		if err := os.Remove(name); err == nil || errors.Is(err, os.ErrNotExist) {
			return name
		}
	}
	return oldName(exe, 0) // none is free: the rename fails and says why
}

// CleanOld removes the old programs that upgrades on Windows left beside the new one.
func CleanOld(exe string) {
	for i := range oldNames {
		_ = os.Remove(oldName(exe, i))
	}
}

// Path is the program that is running, with the links to it followed: it is what an upgrade
// replaces (a link in ~/.local/bin keeps pointing at it).
func Path() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return exe, nil
}

// IsRelease says whether a version string is a release ("v0.2.0", or a build made after it): a
// build with no version ("dev") is not one, and is never upgraded.
func IsRelease(v string) bool {
	_, ok := parse(v)
	return ok
}
