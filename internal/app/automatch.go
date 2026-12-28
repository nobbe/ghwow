package app

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"ghwow/internal/config"
)

const (
	// matchRetry is how long ghwow waits before it looks again for the source of an addon.
	matchRetry = 7 * 24 * time.Hour
	// matchRows is how many addons are looked into each time the window opens.
	matchRows = 6
)

// AutoMatched is what AutoMatch did.
type AutoMatched struct {
	Added []string // the repositories that were added, for addons that were not from GitHub
	Maybe int      // addons for which GitHub has repositories that may be the source: the person decides
}

// Proven is the repository the addon's own .toc points to (X-Website, X-GitHub and the like), or, if
// the .toc says nothing, one that is on the list of another of the person's clients (Guess is set
// to it), if that repository brings the addon's folder. That is the one thing ghwow adds without
// asking: the installed addon or the person's own choice says where it comes from, and the
// repository has what it says. A name or
// an author found by a search proves nothing, because anyone can publish a repository under any
// name; those are only offered to the person.
func Proven(f Found, r Row) bool {
	if r.Guess == "" || !strings.EqualFold(f.Repo, r.Guess) || f.Installed {
		return false
	}
	// an addon in the root of the repository is listed as one folder with no name
	root := len(f.Subdirs) == 1 && f.Subdirs[0] == ""
	return hasFolder(f.Subdirs, r.Repo) || (root && strings.EqualFold(path.Base(f.Repo), r.Repo))
}

// AutoMatch looks for the source of the addons that are not from GitHub. An addon whose .toc points
// to a repository that has the folder is added at once (see Proven). For the others it looks on
// GitHub and counts the ones that may have a source, for the person to look at. It does so only for
// a user who is logged in (without that GitHub's limits are too small), at most matchRows addons a
// time and each one only every matchRetry.
func (s *Service) AutoMatch(ctx context.Context, key string) (AutoMatched, error) {
	var out AutoMatched
	if s.Whence == nil || s.Whence(ctx) == "" || s.Finder == nil {
		return out, nil
	}
	rows, err := s.Rows(key)
	if err != nil {
		return out, err
	}
	tried := map[string]int64{}
	taken := map[string]bool{} // folders that a repository added in this round brought along
	for _, r := range rows {
		if len(tried) >= matchRows {
			break
		}
		k := key + "|" + r.Repo
		if !r.Local || r.Repo == "" || taken[strings.ToLower(r.Repo)] || !s.dueForMatch(k) {
			continue
		}
		if err := s.settle(ctx, key, r, rows, taken, &out); err != nil {
			s.Log.Printf("match %s: %v", r.Repo, err) // a limit or a network error: try again next time
			break
		}
		tried[k] = s.now().Unix()
	}
	return out, s.rememberMatched(tried)
}

// settle adds the addon's source if its .toc proves it, else counts it as one that may be on GitHub.
// Only an error that makes more asking pointless is returned.
func (s *Service) settle(ctx context.Context, key string, r Row, rows []Row, taken map[string]bool, out *AutoMatched) error {
	// what the .toc points to, and what the person has put on the list of another client: their own
	// choice says where an addon with this folder comes from, as the .toc does
	for _, c := range s.pointers(key, r) {
		guess := c.repo
		r.Guess = guess
		f, err := s.Lookup(ctx, key, guess)
		if err == nil && Proven(f, r) {
			// the repository brings more folders than this one (the modules of a suite): the ones the
			// person has by hand are the same addon, so they are replaced together
			with := withFolders(f, rows, taken)
			if err := s.AddFound(ctx, key, f.Info, with); err != nil {
				s.Log.Printf("match %s: could not add %s: %v", r.Repo, f.Repo, err)
				return nil
			}
			s.Log.Printf("match %s: added %s (%s)", r.Repo, f.Repo, c.why)
			for _, d := range with {
				taken[strings.ToLower(d)] = true
			}
			out.Added = append(out.Added, f.Repo)
			return nil
		}
		if err != nil && !isStatus(err, http.StatusNotFound) {
			s.Log.Printf("match %s: %v", r.Repo, err)
		}
	}
	r.Guess = ""
	res, err := s.Match(ctx, key, r)
	if err != nil {
		return err
	}
	if len(res.All) > 0 {
		out.Maybe++
	}
	return nil
}

// withFolders are the folders of the local addons that the repository brings: those are replaced by
// its version, and are the one addon (the modules of DBM-Core, DBM-PvP, ... come from one repository).
// A module whose own .toc points to another repository is left out: the overwrite guard of AddFound
// then stops the whole add, and the person is asked.
func withFolders(f Found, rows []Row, taken map[string]bool) []string {
	var out []string
	for _, r := range rows {
		// the list was read before this round: a folder that an earlier add in it took is another
		// repository's now, and is not approved for replacing again
		if r.Local && !taken[strings.ToLower(r.Repo)] && hasFolder(f.Subdirs, r.Repo) && (r.Guess == "" || strings.EqualFold(r.Guess, f.Repo)) {
			out = append(out, r.Folders...)
		}
	}
	return out
}

// ownList is how many repositories of the other clients' lists are looked into for one addon.
const ownList = 12

// pointer is a repository that may be the source of a local addon, and what says so.
type pointer struct{ repo, why string }

// pointers are the repositories that may be the source of a local addon: the one its .toc points
// to or, if the .toc says nothing, the ones on the lists of the other clients (the list is synced
// between computers, so an addon that was added on another computer is there) that this client
// does not have yet. A .toc that points to one repository is not outweighed by another's list.
func (s *Service) pointers(key string, r Row) []pointer {
	if r.Guess != "" {
		return []pointer{{r.Guess, "its .toc points there"}}
	}
	var out []pointer
	seen := map[string]bool{}
	add := func(repo string) {
		if k := strings.ToLower(repo); repo != "" && !seen[k] {
			seen[k] = true
			out = append(out, pointer{repo, "it is on the list of another of your clients"})
		}
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return out
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return out
	}
	own := map[string]bool{}
	for _, a := range ref.Prefix.Addons {
		own[strings.ToLower(a.Repo)] = true
	}
	for _, p := range root.Prefixes {
		for _, a := range p.Addons {
			if len(out) < ownList && !own[strings.ToLower(a.Repo)] {
				add(a.Repo)
			}
		}
	}
	return out
}

func (s *Service) dueForMatch(k string) bool {
	last, ok := s.loadPrefs().Matched[k]
	age := s.now().Sub(time.Unix(last, 0))
	return !ok || age >= matchRetry || age < 0
}

func (s *Service) rememberMatched(tried map[string]int64) error {
	if len(tried) == 0 {
		return nil
	}
	p := s.loadPrefs() // read again: it may have changed while GitHub was asked
	if p.Matched == nil {
		p.Matched = map[string]int64{}
	}
	for k, v := range tried {
		p.Matched[k] = v
	}
	return s.savePrefs(p)
}

// Summary is the message for the window about what AutoMatch did, "" if it did nothing.
func (a AutoMatched) Summary() string {
	switch {
	case len(a.Added) > 0 && a.Maybe > 0:
		return fmt.Sprintf("Added %s from GitHub (the addon's .toc or your other clients' lists say it comes from there). %d more may be on GitHub: open them to see.", strings.Join(a.Added, ", "), a.Maybe)
	case len(a.Added) > 0:
		return fmt.Sprintf("Added %s from GitHub (the addon's .toc or your other clients' lists say it comes from there).", strings.Join(a.Added, ", "))
	case a.Maybe > 0:
		return fmt.Sprintf("%d addon(s) may be on GitHub: open them and press Find it on GitHub.", a.Maybe)
	}
	return ""
}
