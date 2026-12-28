// Package syncer keeps ghwow's data in step between machines through a private GitHub repository
// or a plain folder (one that Syncthing or Nextcloud keeps in sync): each prefix's addon list, and
// the settings (SavedVariables) of its addons.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"ghwow/internal/atomicfile"
	"ghwow/internal/config"
	"ghwow/internal/github"
)

// Transport is a place to keep files that several machines share.
type Transport interface {
	// Get reads a file. token is what Put wants back when the file is replaced, so that a change
	// made by someone else in between is noticed.
	Get(ctx context.Context, name string) (data []byte, token string, found bool, err error)
	Put(ctx context.Context, name string, data []byte, token, message string) error
	// Where says where the files are, for messages.
	Where() string
}

// Lister is a transport that can name the files it holds.
type Lister interface {
	Names(ctx context.Context) ([]string, error)
}

// FileLister is the part of GitHub that lists the files of a repository; Repo uses it if it is there.
type FileLister interface {
	ListFiles(ctx context.Context, repo, branch string) ([]string, error)
}

// Files is the part of GitHub that Repo needs.
type Files interface {
	GetFile(ctx context.Context, repo, path, branch string) (github.File, error)
	PutFile(ctx context.Context, repo, path, branch string, data []byte, sha, message string) error
	IsPrivate(ctx context.Context, repo string) (bool, error)
}

// Confidential is a transport that can tell whether what is put there stays private.
type Confidential interface {
	Private(ctx context.Context) (bool, error)
}

// ErrNotSetUp says no sync target is configured.
var ErrNotSetUp = errors.New("sync is not set up: run `ghwow sync setup --repo owner/name` (or --dir FOLDER)")

// New makes the transport the [sync] section asks for.
func New(s config.Sync, files Files) (Transport, error) {
	switch {
	case s.Repo != "":
		return &Repo{Files: files, Name: s.Repo, Branch: s.Branch}, nil
	case s.Dir != "":
		return &Dir{Path: config.ExpandUser(s.Dir)}, nil
	}
	return nil, ErrNotSetUp
}

// Repo keeps the files in a GitHub repository.
type Repo struct {
	Files  Files
	Name   string // owner/name
	Branch string // "" is the repository's default
}

func (r *Repo) Get(ctx context.Context, name string) ([]byte, string, bool, error) {
	f, err := r.Files.GetFile(ctx, r.Name, name, r.Branch)
	if github.IsNotFound(err) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, err
	}
	return f.Data, f.SHA, true, nil
}

func (r *Repo) Put(ctx context.Context, name string, data []byte, token, message string) error {
	err := r.Files.PutFile(ctx, r.Name, name, r.Branch, data, token, message)
	if err != nil {
		return fmt.Errorf("%w\n(someone else may have changed it meanwhile: run the sync again)", err)
	}
	return nil
}

// Names lists the files in the repository (none, if the source cannot list).
func (r *Repo) Names(ctx context.Context) ([]string, error) {
	l, ok := r.Files.(FileLister)
	if !ok {
		return nil, nil
	}
	return l.ListFiles(ctx, r.Name, r.Branch)
}

func (r *Repo) Where() string { return "github.com/" + r.Name }

// Private asks GitHub whether the repository is private.
func (r *Repo) Private(ctx context.Context) (bool, error) { return r.Files.IsPrivate(ctx, r.Name) }

// Names lists the files in the folder.
func (d *Dir) Names(context.Context) ([]string, error) {
	entries, err := os.ReadDir(d.Path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// Dir keeps the files in a folder.
type Dir struct{ Path string }

// Private: a folder is the user's own; where it is shared on is their choice.
func (d *Dir) Private(context.Context) (bool, error) { return true, nil }

func (d *Dir) Get(_ context.Context, name string) ([]byte, string, bool, error) {
	p := filepath.Join(d.Path, name)
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, "", false, err
	}
	return data, strconv.FormatInt(st.ModTime().UnixNano(), 10), true, nil
}

func (d *Dir) Put(_ context.Context, name string, data []byte, _, _ string) error {
	return atomicfile.Write(filepath.Join(d.Path, name), data, 0o644)
}

func (d *Dir) Where() string { return d.Path }
