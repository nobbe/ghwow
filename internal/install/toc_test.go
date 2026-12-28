package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFitsClientLooksAtTheInterfaceNumbersOfTheFolder(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		d := filepath.Join(dir, name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, name+".toc"), []byte(text), 0o644)
		return d
	}
	for name, c := range map[string]struct {
		toc  string
		want bool
	}{
		"Lists":    {"## Interface: 11508, 16001\n", true},
		"Other":    {"## Interface: 120100\n", false},
		"NoNumber": {"## Title: x\n", true},
	} {
		if got := FitsClient(write(name, c.toc), 16001); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if !FitsClient(filepath.Join(dir, "Missing"), 16001) {
		t.Error("a folder that cannot be read says nothing against it")
	}
}
