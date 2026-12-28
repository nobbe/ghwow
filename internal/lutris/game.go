package lutris

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"ghwow/internal/atomicfile"
)

// GamesDir is where Lutris keeps its game files.
func GamesDir(home string) string {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "lutris", "games")
}

var prefixLine = regexp.MustCompile(`(?m)^\s+prefix:\s*(.+?)\s*$`)

// Find picks the game file for a client. With want it is the game whose file name or title
// contains want; without, it is the one whose Wine prefix holds addonsDir.
func Find(gamesDir, home, addonsDir, want string) (string, error) {
	files, err := filepath.Glob(filepath.Join(gamesDir, "*.yml"))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(gamesDir); err != nil {
		return "", fmt.Errorf("no Lutris games folder at %s", gamesDir)
	}
	sort.Strings(files)
	var hits []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if matches(f, string(data), home, addonsDir, want) {
			hits = append(hits, f)
		}
	}
	switch len(hits) {
	case 0:
		return "", errors.New("no Lutris game uses this client's Wine prefix; pass --game NAME")
	case 1:
		return hits[0], nil
	}
	names := make([]string, len(hits))
	for i, h := range hits {
		names[i] = stem(h)
	}
	return "", fmt.Errorf("several Lutris games match: %s; pass --game NAME", strings.Join(names, ", "))
}

func stem(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

func matches(file, text, home, addonsDir, want string) bool {
	if want != "" {
		if strings.Contains(strings.ToLower(stem(file)), strings.ToLower(want)) {
			return true
		}
		return regexp.MustCompile(`(?mi)^name:\s*.*` + regexp.QuoteMeta(want)).MatchString(text)
	}
	for _, m := range prefixLine.FindAllStringSubmatch(text, -1) {
		pre := strings.Trim(m[1], `'"`)
		if strings.HasPrefix(pre, "$") {
			continue
		}
		if strings.HasPrefix(addonsDir, expand(pre, home)+"/") {
			return true
		}
	}
	return false
}

func expand(p, home string) string {
	if p == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return p
}

// Name is the short name of a game file, for messages.
func Name(path string) string { return stem(path) }

// Write replaces a game file with new text, after keeping a copy of the old one (once a day,
// as <file>.bak-DATE). It returns the copy's path.
func Write(game, text string, now time.Time) (backup string, err error) {
	old, err := os.ReadFile(game)
	if err != nil {
		return "", err
	}
	backup = game + ".bak-" + now.Format("2006-01-02")
	if _, err := os.Stat(backup); err != nil {
		if err := atomicfile.Write(backup, old, 0o644); err != nil {
			return "", err
		}
	}
	return backup, atomicfile.Write(game, []byte(text), 0o644)
}

func readFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	return string(b), err
}
