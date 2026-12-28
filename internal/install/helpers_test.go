package install

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// bz2TarHex is a bzip2-compressed tar with o-r-abc/A.toc ("## Interface: 11508").
const bz2TarHex = "425a6839314159265359e5e756950000985f80ca944803f7d0202008407b019e00080820009484a9a4f54f53d35193434d1ea7a236937aa0948268d00000003ed659aa50d4401ee44410637a2b5bc246288070820a02e597a60348d89e077917a0e2d101c533b00f4829c120b4cbb7ba412318c6d7d8f4d67150a15dca98ec3f15cabacd6048bd861b763a8e707e2ee48a70a121cbcead2a"

func bz2Tar(t *testing.T) []byte {
	t.Helper()
	b, err := hex.DecodeString(bz2TarHex)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// entry is one member of a test archive. A Name ending in / is a folder.
type entry struct {
	Name string
	Body string
	Type byte   // tar type; 0 means file (or folder for a trailing /)
	Link string // target of a link
}

func tarGz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for _, e := range entries {
		h := &tar.Header{Name: e.Name, Mode: 0o644, Typeflag: e.Type, Linkname: e.Link}
		switch {
		case e.Type == tar.TypeXGlobalHeader:
			h = &tar.Header{Name: e.Name, Typeflag: e.Type, PAXRecords: map[string]string{"comment": "0123abc"}}
		case e.Type != 0:
		case e.Name != "" && e.Name[len(e.Name)-1] == '/':
			h.Typeflag, h.Mode = tar.TypeDir, 0o755
		default:
			h.Typeflag, h.Size = tar.TypeReg, int64(len(e.Body))
		}
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(e.Body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.Body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	zw.Write(raw.Bytes())
	zw.Close()
	return out.Bytes()
}

func zipOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.Name, Method: zip.Deflate}
		if e.Link != "" {
			h.SetMode(os.ModeSymlink | 0o777)
			e.Body = e.Link
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(e.Body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// tree writes files (path -> content) below dir.
func tree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}
