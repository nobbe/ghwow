package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/progress"
	"ghwow/internal/state"
)

// Source is the part of GitHub that installing needs. *github.Client is one.
type Source interface {
	DefaultBranch(ctx context.Context, repo string) (string, error)
	HeadSHA(ctx context.Context, repo, branch string) (string, error)
	LatestRelease(ctx context.Context, repo string) (github.Release, error)
	Tarball(ctx context.Context, repo, ref string) ([]byte, error)
	ReleaseAsset(ctx context.Context, repo string, id int64) ([]byte, error)
}

// Installer installs addons from a Source.
type Installer struct {
	Source Source
	Limits Limits
}

// New returns an installer with the default limits.
func New(src Source) *Installer { return &Installer{Source: src, Limits: DefaultLimits} }

// Target is the client to install for.
type Target struct {
	AddonsDir string
	Interface int    // the client's TOC number
	Flavor    string // "forever", "classic_era" ...
	// Overwrite lets the install replace folders that are in the AddOns folder already without
	// being this addon's own: put there by hand, or by another addon. Without it that is an error.
	Overwrite bool
	// Approved are the folders a person has been shown and said may be replaced; a clash with any
	// other folder is an error still (what is there may have changed since they were asked).
	Approved []string
}

// Options are what a person can ask of an install.
type Options struct{ Force, Overwrite bool }

// Status is where one addon stands.
type Status struct {
	Installed string // "" when not installed
	Latest    string // the newest commit (mode main) or release tag
	Branch    string // mode main: the branch that was looked at
	Release   *github.Release
}

// UpToDate says there is nothing to do: the newest version is installed, or it was found to hold
// nothing for this client.
func (s Status) UpToDate() bool { return s.Installed == s.Latest }

// Check asks GitHub for the newest version of the addon and compares it with what is installed.
func (i *Installer) Check(ctx context.Context, s *Session, entry config.Addon) (Status, error) {
	cur, _ := s.Get(entry.Repo)
	st := Status{Installed: cur.Version}
	var err error
	if entry.Mode == "main" {
		st.Branch = entry.Branch
		if st.Branch == "" {
			if st.Branch, err = i.Source.DefaultBranch(ctx, entry.Repo); err != nil {
				return Status{}, err
			}
		}
		st.Latest, err = i.Source.HeadSHA(ctx, entry.Repo, st.Branch)
	} else {
		var rel github.Release
		if rel, err = i.Source.LatestRelease(ctx, entry.Repo); err == nil {
			st.Release, st.Latest = &rel, rel.TagName
		}
	}
	if err != nil {
		return Status{}, err
	}
	if cur.Incompatible == st.Latest {
		st.Installed = st.Latest // nothing in this version fits this client; wait for a new one
	}
	return st, nil
}

// Outcome is what an install did.
type Outcome int

// The outcomes of Install.
const (
	Updated Outcome = iota
	UpToDate
	NotForClient // this version was found to hold nothing for the client, and nothing newer exists
)

// Result describes one install.
type Result struct {
	Repo     string
	Outcome  Outcome
	From, To string   // installed version before and after (Latest when nothing was done)
	Folders  []string // what is installed now
	Skipped  []string // folders left out because they are for other clients
	Libs     Extra    // the libraries a repository's .pkgmeta lists, when it was installed from the repository
}

// IncompatibleError means none of the addon's folders lists the client's Interface number.
// Install has already recorded that, so it is not tried again until a new version appears.
type IncompatibleError struct {
	Repo      string
	Interface int
	Folders   int
}

func (e *IncompatibleError) Error() string {
	return fmt.Sprintf("%s: none of its %d folders list Interface %d (use --all-modules to install them anyway)", e.Repo, e.Folders, e.Interface)
}

// Install brings the addon up to date for the client. force installs even if the newest version
// is the installed one, or was found not to fit.
func (i *Installer) Install(ctx context.Context, s *Session, entry config.Addon, t Target, force bool) (Result, error) {
	st, err := i.Check(ctx, s, entry)
	if err != nil {
		return Result{}, err
	}
	res := Result{Repo: entry.Repo, From: st.Installed, To: st.Latest}
	if cur, _ := s.Get(entry.Repo); cur.Incompatible == st.Latest && !force {
		res.Outcome = NotForClient
		return res, nil
	}
	if st.UpToDate() && !force {
		res.Outcome = UpToDate
		return res, nil
	}
	tmp, err := os.MkdirTemp("", "ghwow-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)
	found, skippedNames, libs, err := i.stage(ctx, s, entry, t, st, tmp)
	if err != nil {
		return Result{}, err
	}
	clash, err := s.conflicts(t.AddonsDir, entry.Repo, found)
	if err != nil {
		return Result{}, err
	}
	if len(clash) > 0 && !t.allowed(clash) {
		return Result{}, &ConflictError{Repo: entry.Repo, Folders: clash}
	}
	progress.Report(ctx, "Installing", 0, 0)
	if err := InstallFolders(t.AddonsDir, found); err != nil {
		return Result{}, err
	}
	res.Folders, res.Skipped, res.Libs = Names(found), skippedNames, libs
	if err := s.removeLeftovers(t.AddonsDir, entry.Repo, res.Folders); err != nil {
		return Result{}, err
	}
	files, _ := Manifest(t.AddonsDir, res.Folders) // not being able to read a file back is not a reason to fail
	err = s.put(entry.Repo, state.Entry{Version: st.Latest, Folders: res.Folders, Mode: entry.Mode, Files: files})
	return res, err
}

// ConflictError means the addon brings folders that are in the AddOns folder already, and that
// ghwow did not put there for this addon. Nothing has been changed.
type ConflictError struct {
	Repo    string
	Folders []string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s would replace %s, which ghwow did not install for it (put there by hand or by another addon); use --overwrite to replace them, or remove them first",
		e.Repo, strings.Join(e.Folders, ", "))
}

// conflicts are the folders of found that exist in addonsDir without being the repo's own from an
// earlier install (or that another addon claims as well), in name order. Names are compared without
// regard to case: a disk that does not care about case would replace the folder all the same.
func (s *Session) conflicts(addonsDir, repo string, found []Folder) ([]string, error) {
	cur, _ := s.Get(repo)
	others := s.othersFolders(repo)
	there := map[string]bool{}
	entries, err := os.ReadDir(addonsDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err // not knowing what is there is not the same as nothing being there
	}
	for _, e := range entries {
		there[strings.ToLower(e.Name())] = true
	}
	var out []string
	for _, f := range found {
		if there[strings.ToLower(f.Name)] && (others[strings.ToLower(f.Name)] || !ownsFolder(addonsDir, cur.Folders, f.Name)) {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ownsFolder says whether name is one of the recorded folders: the same name, or one that differs
// only in case and is the very same folder on this disk (a disk that does not care about case).
// On a disk that does, lib and Lib are two folders, and a recorded lib does not make a Lib its own.
func ownsFolder(addonsDir string, recorded []string, name string) bool {
	for _, r := range recorded {
		if r == name {
			return true
		}
		if strings.EqualFold(r, name) && sameFolder(filepath.Join(addonsDir, r), filepath.Join(addonsDir, name)) {
			return true
		}
	}
	return false
}

func sameFolder(a, b string) bool {
	sa, err := os.Stat(a)
	if err != nil {
		return false
	}
	sb, err := os.Stat(b)
	return err == nil && os.SameFile(sa, sb)
}

// allowed says whether every one of the clashing folders may be replaced: all of them if Overwrite,
// else only those that a person was shown and said yes to.
func (t Target) allowed(clash []string) bool {
	if t.Overwrite {
		return true
	}
	ok := map[string]bool{}
	for _, f := range t.Approved {
		ok[f] = true
	}
	for _, c := range clash {
		if !ok[c] {
			return false
		}
	}
	return true
}

// stage downloads the newest version into tmp and picks the addon folders to install. If none of
// them fits the client, that is recorded and an *IncompatibleError returned.
func (i *Installer) stage(ctx context.Context, s *Session, entry config.Addon, t Target, st Status, tmp string) ([]Folder, []string, Extra, error) {
	root, err := i.unpack(ctx, entry, t, st, tmp)
	if err != nil {
		return nil, nil, Extra{}, err
	}
	found, err := AddonDirs(root, entry)
	if err != nil {
		return nil, nil, Extra{}, err
	}
	kept, skipped := found, []string(nil)
	if !entry.AllModules {
		if kept = FilterCompatible(found, t.Interface); len(kept) == 0 {
			// Remember that this version has nothing for the client, but keep what is installed from
			// before on record, so that it can still be found and removed.
			cur, _ := s.Get(entry.Repo)
			cur.Incompatible, cur.Mode = st.Latest, entry.Mode
			if err := s.put(entry.Repo, cur); err != nil {
				return nil, nil, Extra{}, err
			}
			return nil, nil, Extra{}, &IncompatibleError{Repo: entry.Repo, Interface: t.Interface, Folders: len(found)}
		}
		skipped = leftOut(found, kept)
	}
	var libs Extra
	if entry.Mode == "main" { // a release has been through the packager, a repository has not
		if libs, err = i.addExternals(ctx, root, tmp); err != nil {
			return nil, nil, Extra{}, err
		}
	}
	return kept, skipped, libs, nil
}

// leftOut are the names in all that are not in kept, sorted.
func leftOut(all, kept []Folder) []string {
	in := map[string]bool{}
	for _, k := range kept {
		in[k.Name] = true
	}
	var out []Folder
	for _, f := range all {
		if !in[f.Name] {
			out = append(out, f)
		}
	}
	return Names(out)
}

// unpack downloads the version to install and unpacks it into tmp; it returns the folder to look
// for addons in.
func (i *Installer) unpack(ctx context.Context, entry config.Addon, t Target, st Status, tmp string) (string, error) {
	if entry.Mode == "main" {
		// A repository with many addons is fetched in part when only some folders are wanted.
		if root, ok, err := i.fetchFolders(ctx, entry, st.Latest, tmp); err != nil || ok {
			return root, err
		}
		data, err := i.Source.Tarball(ctx, entry.Repo, st.Latest)
		if err != nil {
			return "", err
		}
		progress.Report(ctx, "Unpacking", 0, 0)
		return ExtractTar(data, tmp, i.Limits)
	}
	asset, err := PickAsset(*st.Release, entry.Asset, t.Flavor)
	if err != nil {
		return "", fmt.Errorf("%s: %w", entry.Repo, err)
	}
	if asset == nil {
		matching := ""
		if entry.Asset != "" {
			matching = fmt.Sprintf(" matching %q", entry.Asset)
		}
		return "", fmt.Errorf("%s: release %s has no .zip asset%s; use mode = \"main\" instead", entry.Repo, st.Latest, matching)
	}
	data, err := i.Source.ReleaseAsset(ctx, entry.Repo, asset.ID)
	if err != nil {
		return "", err
	}
	progress.Report(ctx, "Unpacking", 0, 0)
	return ExtractZip(data, tmp, i.Limits)
}

// removeLeftovers deletes folders that an earlier install of this addon made and the new one does
// not, unless another addon has them or they are not plain folders.
func (s *Session) removeLeftovers(addonsDir, repo string, keep []string) error {
	cur, ok := s.Get(repo)
	if !ok {
		return nil
	}
	others := s.othersFolders(repo)
	for _, old := range cur.Folders {
		p := filepath.Join(addonsDir, old)
		// kept: the same name, or the same folder under another case (it must not be deleted
		// right after it was installed)
		if ownsFolder(addonsDir, keep, old) || others[strings.ToLower(old)] || !folderOK(old) {
			continue
		}
		if st, err := os.Lstat(p); err == nil && st.IsDir() {
			if err := os.RemoveAll(p); err != nil {
				return err
			}
		}
	}
	return nil
}
