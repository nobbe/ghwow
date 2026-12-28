package watch

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSnapshotReadsCommandLines(t *testing.T) {
	proc := t.TempDir()
	put := func(pid, cmd string) {
		os.MkdirAll(filepath.Join(proc, pid), 0o755)
		os.WriteFile(filepath.Join(proc, pid, "cmdline"), []byte(cmd), 0o644)
	}
	put("100", "C:\\Program Files (x86)\\Battle.net\\Battle.net.exe\x00--arg\x00")
	put("101", "wine-preloader\x00C:\\wow\\Wow.exe\x00-x\x00y")
	put("102", "")                                 // a kernel thread: no command line
	os.MkdirAll(filepath.Join(proc, "103"), 0o755) // ended meanwhile: no cmdline file
	os.MkdirAll(filepath.Join(proc, "self"), 0o755)
	got, err := snapshotOf(proc)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`C:\Program Files (x86)\Battle.net\Battle.net.exe`, "--arg", "wine-preloader", `C:\wow\Wow.exe`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	if _, err := snapshotOf(t.TempDir()); err == nil {
		t.Fatal("an empty /proc means it cannot be read")
	}
	if progs, err := Snapshot(); err != nil || len(progs) == 0 {
		t.Fatalf("the real /proc: %v %d", err, len(progs))
	}
}
