package install

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// fsLock serialises the swapping of folders: two addons that bring a folder of the same name must
// not interleave.
var fsLock sync.Mutex

// rename is os.Rename; tests replace it to make a swap fail.
var rename = os.Rename

// skipped are the names that are not copied into the game: version-control leftovers.
var skipped = map[string]bool{".git": true, ".github": true, ".gitignore": true}

// InstallFolders replaces each addon folder in addonsDir with the new one. A folder is built next
// to its place first and then renamed over it, so the game never sees a half-copied addon, and the
// old one is put back if the swap fails.
func InstallFolders(addonsDir string, found []Folder) error {
	fsLock.Lock()
	defer fsLock.Unlock()
	if err := os.MkdirAll(addonsDir, 0o755); err != nil {
		return err
	}
	for _, f := range found {
		if err := swap(addonsDir, f); err != nil {
			return fmt.Errorf("install %s: %w", f.Name, err)
		}
	}
	return nil
}

func removeAny(p string) error {
	if _, err := os.Lstat(p); err != nil {
		return nil
	}
	return os.RemoveAll(p)
}

// swap puts one folder in place: build it next to its destination, move the old one aside, rename
// the new one over, and delete the old. Whatever goes wrong, the old folder is put back.
func swap(addonsDir string, f Folder) error {
	dest := filepath.Join(addonsDir, f.Name)
	tmp := filepath.Join(addonsDir, "."+f.Name+".new")
	old := filepath.Join(addonsDir, "."+f.Name+".old")
	if err := build(f.Path, tmp, old); err != nil {
		return err
	}
	moved, err := clearDest(dest, old)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := rename(tmp, dest); err != nil {
		if moved {
			_ = rename(old, dest)
		}
		_ = os.RemoveAll(tmp)
		return err
	}
	return os.RemoveAll(old)
}

// build copies src to tmp, after clearing what an interrupted run may have left at tmp and old.
func build(src, tmp, old string) error {
	for _, p := range []string{tmp, old} {
		if err := removeAny(p); err != nil {
			return err
		}
	}
	if err := copyTree(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	return nil
}

// clearDest makes room at dest: a symlink is removed (its target is not touched), a folder is
// moved to old. moved says whether there is something at old to put back.
func clearDest(dest, old string) (moved bool, err error) {
	st, err := os.Lstat(dest)
	if err != nil {
		return false, nil // nothing there
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return false, os.Remove(dest)
	}
	if err := rename(dest, old); err != nil {
		return false, err
	}
	return true, nil
}

// copyTree copies the files and folders below src into dst, leaving out skipped names and
// anything that is not a plain file or folder. Files are 0644, folders 0755.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel != "." && skipped[d.Name()] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		out := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(out, 0o755)
		case d.Type().IsRegular():
			return copyFile(p, out)
		}
		return nil
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
