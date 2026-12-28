package syncer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ghwow/internal/atomicfile"
)

// Spec says which settings to sync: those of some addon folders in one client's WTF folder.
type Spec struct {
	Prefix, Flavor string
	WTF            string   // the client's WTF folder
	Folders        []string // the installed addon folders; each may have a <folder>.lua of settings
	Account        string   // the account folder, "" for the only one
}

// ErrNoAccount says the client has not been logged in to yet, so there is nowhere to put settings.
var ErrNoAccount = errors.New("no account folder yet; log in once with this client first")

// AccountFolders are the account folders of a client: the folders under its WTF/Account.
func AccountFolders(wtf string) []string {
	entries, err := os.ReadDir(filepath.Join(wtf, "Account"))
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != "SavedVariables" {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

// account finds the account folder under WTF/Account.
func (s Spec) account() (string, error) {
	base := filepath.Join(s.WTF, "Account")
	if _, err := os.ReadDir(base); err != nil {
		return "", ErrNoAccount
	}
	dirs := AccountFolders(s.WTF)
	switch {
	case s.Account != "":
		for _, d := range dirs {
			if d == s.Account {
				return filepath.Join(base, d), nil
			}
		}
		return "", fmt.Errorf("no account folder %q under %s", s.Account, base)
	case len(dirs) == 0:
		return "", ErrNoAccount
	case len(dirs) > 1:
		return "", fmt.Errorf("several account folders (%s); choose one in the settings of the window, or with account = \"NAME\" for the client in the config", strings.Join(dirs, ", "))
	}
	return filepath.Join(base, dirs[0]), nil
}

func (s Spec) wanted(name string) bool {
	for _, f := range s.Folders {
		if f+".lua" == name {
			return true
		}
	}
	return false
}

// readSV reads one settings file if it is there and fit to sync.
func readSV(path, key string) (file, bool, error) {
	if !ValidPath(key) {
		return file{}, false, nil // not a name we would accept back: it never reaches the disk
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return file{}, false, nil
	}
	if err != nil {
		return file{}, false, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return file{}, false, err
	}
	if len(data) > MaxFile || !ValidPath(key) {
		return file{}, false, nil // too large, or not a name we would accept back: left alone
	}
	return file{st.ModTime().Unix(), data}, true, nil
}

// collect reads the settings files of the spec's addons that exist here.
func (s Spec) collect(acct string) (map[string]file, error) {
	out := map[string]file{}
	if err := s.collectIn(out, filepath.Join(acct, "SavedVariables"), "account/"); err != nil {
		return nil, err
	}
	servers, _ := os.ReadDir(acct)
	for _, srv := range servers {
		if !srv.IsDir() || srv.Name() == "SavedVariables" {
			continue
		}
		chars, _ := os.ReadDir(filepath.Join(acct, srv.Name()))
		for _, ch := range chars {
			dir := filepath.Join(acct, srv.Name(), ch.Name(), "SavedVariables")
			if err := s.collectIn(out, dir, "char/"+srv.Name()+"/"+ch.Name()+"/"); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// collectIn reads the settings files of the spec's addons from one SavedVariables folder.
func (s Spec) collectIn(out map[string]file, dir, keyPrefix string) error {
	for _, f := range s.Folders {
		fl, ok, err := readSV(filepath.Join(dir, f+".lua"), keyPrefix+f+".lua")
		if err != nil {
			return err
		}
		if ok {
			out[keyPrefix+f+".lua"] = fl
		}
	}
	return nil
}

// destination is where a settings path goes under the account folder. ok is false when the file
// has no place here: another addon than the installed ones, or a character that is not on this
// machine.
func (s Spec) destination(acct, p string) (string, bool) {
	if m := accountRe.FindStringSubmatch(p); m != nil {
		return filepath.Join(acct, "SavedVariables", m[1]), s.wanted(m[1])
	}
	m := characterR.FindStringSubmatch(p)
	if m == nil || !s.wanted(m[3]) {
		return "", false
	}
	chDir := filepath.Join(acct, m[1], m[2])
	if st, err := os.Stat(chDir); err != nil || !st.IsDir() {
		return "", false
	}
	return filepath.Join(chDir, "SavedVariables", m[3]), true
}

// install writes a pulled file, keeping the file it replaces in backupDir.
func install(dest string, f file, backupDir, key string) error {
	if old, err := os.ReadFile(dest); err == nil && hashOf(old) != f.hash() && backupDir != "" {
		name := strings.ReplaceAll(key, "/", "_")
		if err := atomicfile.Write(filepath.Join(backupDir, name), old, 0o644); err != nil {
			return fmt.Errorf("backup of %s: %w", dest, err)
		}
	}
	if err := atomicfile.Write(dest, f.Data, 0o644); err != nil {
		return err
	}
	if f.MTime > 0 { // keep the time the file was made, so that "newer" keeps meaning something
		return os.Chtimes(dest, time.Now(), time.Unix(f.MTime, 0))
	}
	return nil
}
