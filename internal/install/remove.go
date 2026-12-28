package install

import (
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
		if !safeFolder.MatchString(f) {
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
