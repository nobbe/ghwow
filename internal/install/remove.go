package install

import (
	"fmt"
	"os"
	"path/filepath"
)

// Remove deletes the folders that an addon installed in the client and forgets the addon. A folder
// that is a symlink is unlinked, not followed. Whatever is not recorded as the addon's is left alone.
func (s *Session) Remove(addonsDir, repo string) error {
	e, ok := s.Get(repo)
	if !ok {
		return nil
	}
	for _, f := range e.Folders {
		if !folderOK(f) {
			continue
		}
		p := filepath.Join(addonsDir, f)
		st, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if st.Mode()&os.ModeSymlink != 0 {
			err = os.Remove(p)
		} else if st.IsDir() {
			err = os.RemoveAll(p)
		}
		if err != nil {
			return err
		}
	}
	return s.drop(repo)
}

// RemoveLocal deletes one addon folder that ghwow did not install (one of LocalFolders; managed
// are the folders that ghwow did). Nothing else can be named: a folder ghwow installed, a name that
// is not a plain folder of the AddOns folder, or one that is not an addon is refused. A folder that
// is a symlink is unlinked, not followed.
func RemoveLocal(addonsDir, folder string, managed []string) error {
	if !folderOK(folder) {
		return fmt.Errorf("%q is not an addon folder name", folder)
	}
	name := ""
	for _, f := range LocalFolders(addonsDir, managed) {
		if f == folder {
			name = f
		}
	}
	if name == "" {
		return fmt.Errorf("%s is not a local addon of this client (anything ghwow installed is removed as an addon of the list)", folder)
	}
	p := filepath.Join(addonsDir, name)
	st, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return os.Remove(p)
	}
	return os.RemoveAll(p)
}
