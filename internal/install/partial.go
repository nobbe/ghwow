package install

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/progress"
)

// PartialSource is what fetching only some folders of a repository takes. *github.Client is one;
// a Source that is not one always gets the whole repository.
type PartialSource interface {
	TreeFull(ctx context.Context, repo, ref string) ([]github.TreeEntry, bool, error)
	RawFile(ctx context.Context, repo, path, ref string) ([]byte, error)
}

// What a partial fetch may be. A repository that holds many addons can be hundreds of megabytes
// while the one asked for is a few kilobytes; but a folder with many or big files is better
// fetched as one tarball than as a request for each file.
const (
	partialMaxFiles = 200
	partialMaxBytes = 16 << 20
	partialMaxFile  = 1 << 20 // what RawFile reads
	partialParallel = 6
)

// fetchFolders downloads only the files below the entry's subdirs into tmp, laid out as a source
// tarball would be, and returns the folder to look for addons in. ok is false when the whole
// repository should be fetched instead: the source cannot do it, the listing was cut short, there
// is nothing there, it is too much, or a file could not be had. Only the end of ctx is an error.
func (i *Installer) fetchFolders(ctx context.Context, entry config.Addon, ref, tmp string) (root string, ok bool, err error) {
	ps, can := i.Source.(PartialSource)
	if !can || len(entry.Subdir) == 0 {
		return "", false, nil
	}
	tree, truncated, err := ps.TreeFull(ctx, entry.Repo, ref)
	if err != nil || truncated {
		return "", false, ctx.Err()
	}
	files, total, fits := pick(tree, entry.Subdir)
	if !fits {
		return "", false, nil
	}
	root = filepath.Join(tmp, "repo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", false, err
	}
	if !download(ctx, ps, entry.Repo, ref, root, files, total) {
		return "", false, ctx.Err()
	}
	return root, true, nil
}

// pick chooses the files below the subdirs. fits is false if there are none, or too many, or too
// much, or one that is too big or has a name that cannot be trusted.
func pick(tree []github.TreeEntry, subdirs []string) (files []github.TreeEntry, total int64, fits bool) {
	for _, e := range tree {
		if e.Type != "blob" || !under(e.Path, subdirs) {
			continue
		}
		if !plainPath(e.Path) || e.Size > partialMaxFile {
			return nil, 0, false
		}
		files = append(files, e)
		total += e.Size
	}
	return files, total, len(files) > 0 && len(files) <= partialMaxFiles && total <= partialMaxBytes
}

// under says whether p is inside one of the folders.
func under(p string, folders []string) bool {
	for _, f := range folders {
		f = strings.Trim(f, "/")
		if f == "" || strings.HasPrefix(p, f+"/") {
			return true
		}
	}
	return false
}

// plainPath says whether a path from the listing is safe to make below a folder: relative, with
// no empty, "." or ".." parts and no backslash or control character.
func plainPath(p string) bool {
	if p == "" || path.IsAbs(p) || strings.ContainsAny(p, "\\\x00") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// download fetches the files, a few at a time, and says how far it has come. It returns false if
// any of them could not be had or written.
func download(ctx context.Context, ps PartialSource, repo, ref, root string, files []github.TreeEntry, total int64) bool {
	var (
		wg     sync.WaitGroup
		failed atomic.Bool
		mu     sync.Mutex // the progress is told one at a time, and only ever grows
		done   int64
		sem    = make(chan struct{}, partialParallel)
	)
	progress.Report(ctx, "Downloading", 0, total)
	for _, f := range files {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if failed.Load() || ctx.Err() != nil {
				return
			}
			if err := fetchOne(ctx, ps, repo, ref, root, f.Path); err != nil {
				failed.Store(true)
				return
			}
			mu.Lock()
			done += f.Size
			progress.Report(ctx, "Downloading", done, total)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return !failed.Load() && ctx.Err() == nil
}

func fetchOne(ctx context.Context, ps PartialSource, repo, ref, root, p string) error {
	data, err := ps.RawFile(ctx, repo, p, ref)
	if err != nil {
		return err
	}
	dest := filepath.Join(root, filepath.FromSlash(p))
	if !strings.HasPrefix(dest, root+string(filepath.Separator)) {
		return os.ErrInvalid
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0o644)
}
