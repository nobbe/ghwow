// Package install puts an addon on disk: it unpacks what GitHub sent (a source tarball or a release
// zip) safely, finds the addon folders in it, keeps those that fit the client, swaps them into the
// AddOns folder and records what was done in the state file.
package install

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Limits cap what an archive may unpack to, so that a hostile one (a zip bomb) cannot fill the disk.
type Limits struct {
	MaxBytes int64 // all files together
	MaxFiles int
}

// DefaultLimits are far above any real addon.
var DefaultLimits = Limits{MaxBytes: 1 << 30, MaxFiles: 100_000}

// budget counts what has been unpacked so far.
type budget struct {
	lim   Limits
	bytes int64
	files int
}

func (b *budget) file() error {
	b.files++
	if b.files > b.lim.MaxFiles {
		return fmt.Errorf("the archive has more than %d files", b.lim.MaxFiles)
	}
	return nil
}

// write copies r to a new file at dst, within the byte budget. The modes in the archive are not
// used: files are 0644, folders 0755.
func (b *budget) write(dst string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, b.lim.MaxBytes-b.bytes+1))
	b.bytes += n
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && b.bytes > b.lim.MaxBytes {
		err = fmt.Errorf("the archive unpacks to more than %d MB", b.lim.MaxBytes>>20)
	}
	return err
}

// target turns a name from an archive into a path below root, or refuses it: absolute names, "..",
// NUL and any backslash left are out. (Names go through slashName first, so none is left.)
func target(root, name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\\\x00") || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("unsafe path in archive: %q", name)
	}
	for _, part := range strings.Split(strings.TrimSuffix(name, "/"), "/") {
		if part == ".." {
			return "", fmt.Errorf("unsafe path in archive: %q", name)
		}
	}
	clean := path.Clean(name)
	if clean == "." {
		return root, nil
	}
	return filepath.Join(root, filepath.FromSlash(clean)), nil
}

// ExtractTar unpacks a source tarball (gzip, bzip2 or plain) into the folder `into`, which must
// exist, and returns the one top folder it holds. Links, devices and the like are not unpacked.
func ExtractTar(data []byte, into string, lim Limits) (string, error) {
	var src io.Reader = bytes.NewReader(data)
	switch {
	case bytes.HasPrefix(data, []byte{0x1f, 0x8b}):
		zr, err := gzip.NewReader(src)
		if err != nil {
			return "", err
		}
		defer zr.Close()
		src = zr
	case bytes.HasPrefix(data, []byte("BZh")):
		src = bzip2.NewReader(src)
	}
	b := &budget{lim: lim}
	tr := tar.NewReader(src)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		if err := extractTarEntry(tr, h, into, b); err != nil {
			return "", err
		}
	}
	return singleTopFolder(into)
}

func extractTarEntry(tr *tar.Reader, h *tar.Header, into string, b *budget) error {
	switch h.Typeflag {
	case tar.TypeDir:
		dst, err := target(into, slashName(h.Name))
		if err != nil {
			return err
		}
		return os.MkdirAll(dst, 0o755)
	case tar.TypeReg:
		dst, err := target(into, slashName(h.Name))
		if err != nil {
			return err
		}
		if err := b.file(); err != nil {
			return err
		}
		return b.write(dst, tr)
	}
	return nil // pax headers, links, devices: nothing to unpack
}

// singleTopFolder is how a GitHub tarball looks: everything below one folder (owner-repo-sha).
func singleTopFolder(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var tops []string
	for _, e := range entries {
		if e.IsDir() {
			tops = append(tops, e.Name())
		}
	}
	if len(tops) != 1 {
		return "", errors.New("unexpected tarball layout")
	}
	return filepath.Join(dir, tops[0]), nil
}

// ExtractZip unpacks a release zip into the folder `into` and returns it. Symlinks are not unpacked.
func ExtractZip(data []byte, into string, lim Limits) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	// every name is checked before anything is written
	for _, f := range zr.File {
		if _, err := target(into, slashName(f.Name)); err != nil {
			return "", err
		}
	}
	b := &budget{lim: lim}
	for _, f := range zr.File {
		if err := extractZipEntry(f, into, b); err != nil {
			return "", err
		}
	}
	return into, nil
}

// slashName is an archive member's name with "/" as the folder separator. The formats say "/", but
// some Windows tools wrote "\\", and every unzip program reads that as a folder boundary too. A
// backslash in an addon's file name would only ever be that. The checks in target are made on the
// result, so "..\\evil" is still refused.
func slashName(name string) string { return strings.ReplaceAll(name, "\\", "/") }

func extractZipEntry(f *zip.File, into string, b *budget) error {
	name := slashName(f.Name)
	dst, _ := target(into, name)
	mode := f.Mode()
	switch {
	case f.FileInfo().IsDir() || strings.HasSuffix(name, "/"):
		return os.MkdirAll(dst, 0o755)
	case mode&os.ModeSymlink != 0 || !mode.IsRegular():
		return nil
	}
	if err := b.file(); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return b.write(dst, rc)
}
