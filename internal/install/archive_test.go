package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"archive/tar"
)

var big = Limits{MaxBytes: 1 << 20, MaxFiles: 100}

func TestExtractTar(t *testing.T) {
	data := tarGz(t,
		entry{Name: "pax_global_header", Type: tar.TypeXGlobalHeader},
		entry{Name: "o-r-abc/", Body: ""},
		entry{Name: "o-r-abc/A/A.toc", Body: "## Interface: 11508\n"},
		entry{Name: "o-r-abc/A/code.lua", Body: "print(1)"},
		entry{Name: "o-r-abc/link", Type: tar.TypeSymlink, Link: "/etc/passwd"},
		entry{Name: "o-r-abc/hard", Type: tar.TypeLink, Link: "o-r-abc/A/code.lua"},
		entry{Name: "README", Body: "top-level files do not count as a folder"},
	)
	into := t.TempDir()
	root, err := ExtractTar(data, into, big)
	if err != nil || root != filepath.Join(into, "o-r-abc") {
		t.Fatalf("%s %v", root, err)
	}
	if readFile(t, filepath.Join(root, "A", "code.lua")) != "print(1)" {
		t.Fatal("file content")
	}
	if exists(filepath.Join(root, "link")) || exists(filepath.Join(root, "hard")) {
		t.Fatal("links must not be unpacked")
	}
	if st, _ := os.Stat(filepath.Join(root, "A", "code.lua")); st.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestExtractTarBzip2(t *testing.T) {
	into := t.TempDir()
	root, err := ExtractTar(bz2Tar(t), into, big)
	if err != nil || readFile(t, filepath.Join(root, "A.toc")) != "## Interface: 11508\n" {
		t.Fatalf("%s %v", root, err)
	}
}

func TestExtractTarRejects(t *testing.T) {
	cases := map[string][]byte{
		"parent":        tarGz(t, entry{Name: "x/", Body: ""}, entry{Name: "x/../../evil", Body: "x"}),
		"absolute":      tarGz(t, entry{Name: "/etc/evil", Body: "x"}),
		"backslash up":  tarGz(t, entry{Name: "x/", Body: ""}, entry{Name: "x\\..\\..\\evil", Body: "x"}),
		"backslash abs": tarGz(t, entry{Name: "\\evil", Body: "x"}),
		"dir parent":    tarGz(t, entry{Name: "../d/"}),
		"two tops":      tarGz(t, entry{Name: "a/f", Body: "1"}, entry{Name: "b/f", Body: "2"}),
		"no folder":     tarGz(t, entry{Name: "f", Body: "1"}),
		"not a tar":     []byte("this is not an archive at all, nothing like one"),
		"bad gzip":      {0x1f, 0x8b, 1, 2, 3},
		"too many":      tarGz(t, entry{Name: "r/a", Body: "1"}, entry{Name: "r/b", Body: "1"}, entry{Name: "r/c", Body: "1"}),
		"too big":       tarGz(t, entry{Name: "r/a", Body: strings.Repeat("x", 100)}),
		"file in place": tarGz(t, entry{Name: "r/a", Body: "1"}, entry{Name: "r/a/b", Body: "2"}),
	}
	lim := map[string]Limits{"too many": {MaxBytes: 1 << 20, MaxFiles: 2}, "too big": {MaxBytes: 50, MaxFiles: 10}}
	for name, data := range cases {
		l, ok := lim[name]
		if !ok {
			l = big
		}
		into := t.TempDir()
		if _, err := ExtractTar(data, into, l); err == nil {
			t.Errorf("%s: want an error", name)
		}
		if exists(filepath.Join(filepath.Dir(into), "evil")) {
			t.Errorf("%s: something was written outside", name)
		}
	}
}

func TestExtractZip(t *testing.T) {
	data := zipOf(t,
		entry{Name: "Addon/"},
		entry{Name: "Addon/Addon.toc", Body: "## Interface: 11508\n"},
		entry{Name: "Addon/Libs/lib.lua", Body: "x"},
		entry{Name: "Addon/link", Link: "/etc/passwd"},
	)
	into := t.TempDir()
	root, err := ExtractZip(data, into, big)
	if err != nil || root != into {
		t.Fatalf("%s %v", root, err)
	}
	if readFile(t, filepath.Join(into, "Addon", "Libs", "lib.lua")) != "x" || exists(filepath.Join(into, "Addon", "link")) {
		t.Fatal("content or link handling")
	}
}

func TestExtractZipRejects(t *testing.T) {
	cases := map[string][]byte{
		"parent":           zipOf(t, entry{Name: "ok/f", Body: "1"}, entry{Name: "../evil", Body: "x"}),
		"absolute":         zipOf(t, entry{Name: "/abs", Body: "x"}),
		"backslash parent": zipOf(t, entry{Name: "ok/f", Body: "1"}, entry{Name: "..\\evil", Body: "x"}),
		"backslash up":     zipOf(t, entry{Name: "a\\..\\..\\evil", Body: "x"}),
		"backslash root":   zipOf(t, entry{Name: "\\evil", Body: "x"}),
		"not a zip":        []byte("PK nope"),
		"too many":         zipOf(t, entry{Name: "a", Body: "1"}, entry{Name: "b", Body: "1"}, entry{Name: "c", Body: "1"}),
		"too big":          zipOf(t, entry{Name: "a", Body: strings.Repeat("x", 100)}),
	}
	lim := map[string]Limits{"too many": {MaxBytes: 1 << 20, MaxFiles: 2}, "too big": {MaxBytes: 50, MaxFiles: 10}}
	for name, data := range cases {
		l, ok := lim[name]
		if !ok {
			l = big
		}
		into := t.TempDir()
		_, err := ExtractZip(data, into, l)
		if err == nil {
			t.Errorf("%s: want an error", name)
		}
		if name == "parent" && exists(filepath.Join(into, "ok", "f")) {
			t.Error("a bad name must stop the unpacking before anything is written")
		}
	}
}

// A zip made on Windows may use \\ between folders; that is read as /.
func TestExtractZipReadsBackslashesAsFolders(t *testing.T) {
	data := zipOf(t,
		entry{Name: "Addon\\"},
		entry{Name: "Addon\\Addon.toc", Body: "## Interface: 11508\n"},
		entry{Name: "Addon\\Libs\\lib.lua", Body: "x"},
		entry{Name: "Other/mixed\\file.lua", Body: "y"},
	)
	into := t.TempDir()
	if _, err := ExtractZip(data, into, big); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(into, "Addon", "Libs", "lib.lua")) != "x" || readFile(t, filepath.Join(into, "Other", "mixed", "file.lua")) != "y" {
		t.Fatal("content")
	}
	entries, _ := os.ReadDir(into)
	for _, e := range entries {
		if strings.Contains(e.Name(), "\\") {
			t.Fatalf("a file with a backslash in its name was made: %q", e.Name())
		}
	}
}

// The same goes for a tarball: on Linux a \\ in a name is a folder boundary, never a letter of the name.
func TestExtractTarReadsBackslashesAsFolders(t *testing.T) {
	into := t.TempDir()
	root, err := ExtractTar(tarGz(t, entry{Name: "r\\", Type: tar.TypeDir}, entry{Name: "r\\A\\A.toc", Body: "x"}, entry{Name: "r/B\\b.lua", Body: "y"}), into, big)
	if err != nil || readFile(t, filepath.Join(root, "A", "A.toc")) != "x" || readFile(t, filepath.Join(root, "B", "b.lua")) != "y" {
		t.Fatalf("%s %v", root, err)
	}
}

func TestSlashName(t *testing.T) {
	for in, want := range map[string]string{"a/b": "a/b", "a\\b": "a/b", "a\\b/c\\": "a/b/c/", "": ""} {
		if got := slashName(in); got != want {
			t.Errorf("slashName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTarget(t *testing.T) {
	for _, bad := range []string{"", "/x", "a/../b", "..", "a\\b", "a\x00b"} {
		if _, err := target("/r", bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	for in, want := range map[string]string{"a/b": "/r/a/b", "a/": "/r/a", "./a": "/r/a", ".": "/r", "a/./b": "/r/a/b"} {
		if got, err := target("/r", in); err != nil || got != want {
			t.Errorf("target(%q) = %q %v, want %q", in, got, err, want)
		}
	}
}
