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
	// TooBig, if set, is filled with the settings files here that are over MaxSyncFile and so left
	// out: their path, and their size.
	TooBig map[string]int64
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
		if e.IsDir() && validAccountName(e.Name()) {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

// validAccountName says whether a name can be an account folder in a settings path: one name, not a
// path, and not the folder the game keeps its shared settings in.
func validAccountName(n string) bool {
	return n != "" && n != "." && n != ".." && n != "SavedVariables" && !strings.ContainsAny(n, "/\\\x00")
}

// accountsDir is the folder that has the account folders.
func (s Spec) accountsDir() string { return filepath.Join(s.WTF, "Account") }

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

// collect reads the settings files of the spec's addons that exist here, in one account folder.
// Their paths begin with the name of the account (acct/ID/, a hash of the name), so that several accounts can be
// synced side by side.
func (s Spec) collect(name string, out map[string]file) error {
	acct := filepath.Join(s.accountsDir(), name)
	pre := accountPrefix(name)
	if err := s.collectIn(out, filepath.Join(acct, "SavedVariables"), pre+"account/"); err != nil {
		return err
	}
	servers, _ := os.ReadDir(acct)
	for _, srv := range servers {
		if !srv.IsDir() || srv.Name() == "SavedVariables" {
			continue
		}
		chars, _ := os.ReadDir(filepath.Join(acct, srv.Name()))
		for _, ch := range chars {
			dir := filepath.Join(acct, srv.Name(), ch.Name(), "SavedVariables")
			if err := s.collectIn(out, dir, pre+"char/"+srv.Name()+"/"+ch.Name()+"/"); err != nil {
				return err
			}
		}
	}
	return nil
}

// collectIn reads the settings files of the spec's addons from one SavedVariables folder.
func (s Spec) collectIn(out map[string]file, dir, keyPrefix string) error {
	for _, f := range s.Folders {
		if st, err := os.Stat(filepath.Join(dir, f+".lua")); err == nil && st.Size() > MaxSyncFile && s.TooBig != nil {
			s.TooBig[keyPrefix+f+".lua"] = st.Size()
			continue
		}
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

// destination is where a settings path goes. ok is false when the file has no place here: another
// addon than the installed ones, an account or a character that is not on this machine, or a path
// that does not name an account.
func (s Spec) destination(key string) (string, bool) {
	id, p, ok := splitAccount(key)
	if !ok {
		return "", false
	}
	acct := ""
	for _, name := range AccountFolders(s.WTF) {
		if accountID(name) == id {
			acct = filepath.Join(s.accountsDir(), name)
		}
	}
	if acct == "" {
		return "", false
	}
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
