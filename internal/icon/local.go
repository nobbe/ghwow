package icon

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Thumb is a picture file made into a small PNG that fits in a square of side pixels; nil if the
// picture cannot be read.
func Thumb(name string, data []byte, side int) []byte {
	img, err := Decode(name, data)
	if err != nil {
		return nil
	}
	return PNG(Small(img, side))
}

// FindLocal finds the picture an IconTexture names inside the AddOns folder of a client. The game
// writes the path in any case and without the extension; the file system may care about both, so
// every part is looked up among what is really in the folder. Only plain folders and files are
// followed (no links), so the answer is always inside addonsDir. "" if there is none.
func FindLocal(addonsDir, texture string) string {
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(texture), "\\", "/"), "/")
	if len(parts) < 4 || !strings.EqualFold(parts[0], "interface") || !strings.EqualFold(parts[1], "addons") {
		return ""
	}
	dir := addonsDir
	for _, p := range parts[2 : len(parts)-1] {
		if dir = entry(dir, func(name string) bool { return strings.EqualFold(name, p) }, true); dir == "" {
			return ""
		}
	}
	last := parts[len(parts)-1]
	return entry(dir, func(name string) bool {
		if !known(name) {
			return false
		}
		if strings.EqualFold(name, last) {
			return true
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		return strings.EqualFold(stem, last)
	}, false)
}

// entry is the path of the first plain folder (or file) in dir whose name suits.
func entry(dir string, suits func(string) bool, folder bool) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		t := e.Type()
		if (folder && t.IsDir() || !folder && t.IsRegular()) && suits(e.Name()) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// ReadLocal reads a picture file, at most 1 MB of it.
func ReadLocal(name string) ([]byte, error) {
	st, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if st.Size() > 1<<20 {
		return nil, errors.New("file too large")
	}
	return os.ReadFile(name)
}
