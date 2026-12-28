package watch

import (
	"os"
	"path/filepath"
	"strings"
)

// Snapshot lists the programs that run, from /proc. Under Wine a Windows program's command line
// starts with its Windows path (C:\...\Wow.exe); the first two words are looked at, as a wrapper
// such as wine-preloader may come first.
func Snapshot() ([]string, error) { return snapshotOf("/proc") }

func snapshotOf(proc string) ([]string, error) {
	dirs, err := filepath.Glob(filepath.Join(proc, "[0-9]*"))
	if err != nil {
		return nil, err
	}
	if len(dirs) == 0 {
		return nil, os.ErrNotExist
	}
	var out []string
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "cmdline"))
		if err != nil {
			continue // it ended meanwhile, or is not ours to read
		}
		for i, w := range strings.Split(string(b), "\x00") {
			if i < 2 && w != "" {
				out = append(out, w)
			}
		}
	}
	return out, nil
}
