package applog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLinesAreAppendedWithTheTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "ghwow.log")
	l := Open(path)
	l.now = func() time.Time { return time.Date(2026, 12, 28, 10, 48, 6, 455e6, time.UTC) }
	l.Printf("GET %s -> %d", "repos/o/n", 200)
	l.Printf("second")
	b, _ := os.ReadFile(path)
	if string(b) != "2026-12-28 10:48:06.455 GET repos/o/n -> 200\n2026-12-28 10:48:06.455 second\n" {
		t.Fatalf("%q", b)
	}
	if l.Path() != path {
		t.Fatal(l.Path())
	}
}

func TestTheFileIsRotatedWhenItIsBig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ghwow.log")
	os.WriteFile(path, []byte(strings.Repeat("x", maxSize+1)), 0o644)
	l := Open(path)
	l.Printf("fresh")
	old, _ := os.ReadFile(path + ".1")
	cur, _ := os.ReadFile(path)
	if len(old) != maxSize+1 || !strings.HasSuffix(string(cur), " fresh\n") || len(cur) > 100 {
		t.Fatalf("%d %q", len(old), cur)
	}
}

func TestNoLogAndAnUnwritableLogAreSilent(t *testing.T) {
	var none *Log
	none.Printf("nothing")
	if none.Path() != "" {
		t.Fatal("no path")
	}
	Open("").Printf("nothing")
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, nil, 0o644)
	Open(filepath.Join(file, "inside", "ghwow.log")).Printf("cannot") // a folder cannot be made inside a file
	dir := t.TempDir()
	Open(dir).Printf("a folder is not a file") // opening it for writing fails
}
