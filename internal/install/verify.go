package install

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"ghwow/internal/config"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// hashLen is how many hex characters of a file's SHA-256 are kept: enough to tell a changed file
// from an unchanged one, and small enough that the state file does not grow much.
const hashLen = 16

// Manifest lists the files below the folders of an addon, with a short hash of each: the paths are
// relative to the AddOns folder and written with slashes. Only regular files count (a link is not
// followed). SavedVariables are not in it: they are kept in WTF, not in the addon's folder.
func Manifest(addonsDir string, folders []string) (map[string]string, error) {
	out := map[string]string{}
	for _, f := range folders {
		if !folderOK(f) {
			continue
		}
		if err := addFiles(out, addonsDir, filepath.Join(addonsDir, f)); err != nil {
			return out, err
		}
	}
	return out, nil
}

// addFiles puts the hash of every regular file below root in out.
func addFiles(out map[string]string, addonsDir, root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // a folder that is not there has no files
		}
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		h, err := hashOf(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(addonsDir, p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = h
		return nil
	})
}

func hashOf(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:hashLen], nil
}

// Damage is what differs from what an install put in place. Files that came to the folders later
// (an addon writes some of its own) are not damage and are not listed.
type Damage struct {
	Modified, Missing []string
}

// None says that nothing differs.
func (d Damage) None() bool { return len(d.Modified) == 0 && len(d.Missing) == 0 }

// Verify compares the files of an addon with the ones that its install recorded. known is false when
// nothing was recorded (it was installed before ghwow recorded files): then there is nothing to
// compare with.
func (s *Session) Verify(addonsDir, repo string) (d Damage, known bool) {
	e, ok := s.Get(repo)
	if !ok || len(e.Files) == 0 {
		return d, false
	}
	for rel, want := range e.Files {
		if !plainRel(rel) {
			// a recorded path that cannot be looked at safely is not passed over: it is reported
			d.Modified = append(d.Modified, rel)
			continue
		}
		p := filepath.Join(addonsDir, filepath.FromSlash(rel))
		st, err := os.Lstat(p)
		switch {
		case err != nil:
			d.Missing = append(d.Missing, rel)
		case !st.Mode().IsRegular():
			d.Modified = append(d.Modified, rel)
		default:
			if h, err := hashOf(p); err != nil || h != want {
				d.Modified = append(d.Modified, rel)
			}
		}
	}
	sort.Strings(d.Modified)
	sort.Strings(d.Missing)
	return d, true
}

// plainRel says whether a recorded path stays below one addon folder of AddOns.
func plainRel(rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 || !folderOK(parts[0]) {
		return false
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsRune(p, 0) {
			return false
		}
		// where a backslash or a colon is part of a path (Windows), it could lead out of the folder
		if filepath.Separator == '\\' && strings.ContainsAny(p, "\\:") {
			return false
		}
	}
	return true
}

// Verified is what the check of one addon's files showed.
type Verified struct {
	Repo              string
	Modified, Missing []string
	// Unknown: the addon was installed before ghwow recorded its files, so there is nothing to
	// compare with. A reinstall records them.
	Unknown bool
}

// Fine says that the files are as the install left them.
func (v Verified) Fine() bool { return !v.Unknown && len(v.Modified) == 0 && len(v.Missing) == 0 }

// VerifyAddons checks the addons in the list that ghwow has installed, in the order of the list.
func (s *Session) VerifyAddons(addonsDir string, addons []config.Addon) []Verified {
	var out []Verified
	for _, a := range addons {
		if e, ok := s.Get(a.Repo); !ok || len(e.Folders) == 0 {
			continue // nothing of it is installed (it is not for this client, say)
		}
		d, known := s.Verify(addonsDir, a.Repo)
		out = append(out, Verified{Repo: a.Repo, Modified: d.Modified, Missing: d.Missing, Unknown: !known})
	}
	return out
}
