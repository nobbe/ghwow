package app

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"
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

// Proven is the repository the addon's own .toc points to (X-Website, X-GitHub and the like), if
// that repository brings the addon's folder. That is the one thing ghwow adds without asking: the
// installed addon itself says where it comes from, and the repository has what it says. A name or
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
	for _, r := range rows {
		if len(tried) >= matchRows {
			break
		}
		k := key + "|" + r.Repo
		if !r.Local || r.Repo == "" || !s.dueForMatch(k) {
			continue
		}
		if err := s.settle(ctx, key, r, &out); err != nil {
			s.Log.Printf("match %s: %v", r.Repo, err) // a limit or a network error: try again next time
			break
		}
		tried[k] = s.now().Unix()
	}
	return out, s.rememberMatched(tried)
}

// settle adds the addon's source if its .toc proves it, else counts it as one that may be on GitHub.
// Only an error that makes more asking pointless is returned.
func (s *Service) settle(ctx context.Context, key string, r Row, out *AutoMatched) error {
	if r.Guess != "" {
		f, err := s.Lookup(ctx, key, r.Guess)
		if err == nil && Proven(f, r) {
			if err := s.AddFound(ctx, key, f.Info, r.Folders); err != nil {
				s.Log.Printf("match %s: could not add %s: %v", r.Repo, f.Repo, err)
				return nil
			}
			s.Log.Printf("match %s: added %s (its .toc points there)", r.Repo, f.Repo)
			out.Added = append(out.Added, f.Repo)
			return nil
		}
		if err != nil && !isStatus(err, http.StatusNotFound) {
			s.Log.Printf("match %s: %v", r.Repo, err)
		}
	}
	res, err := s.Match(ctx, key, r)
	if err != nil {
		return err
	}
	if len(res.All) > 0 {
		out.Maybe++
	}
	return nil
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
		return fmt.Sprintf("Added %s from GitHub: the addon's own .toc says it comes from there. %d more may be on GitHub: open them to see.", strings.Join(a.Added, ", "), a.Maybe)
	case len(a.Added) > 0:
		return fmt.Sprintf("Added %s from GitHub: the addon's own .toc says it comes from there.", strings.Join(a.Added, ", "))
	case a.Maybe > 0:
		return fmt.Sprintf("%d addon(s) may be on GitHub: open them and press Find it on GitHub.", a.Maybe)
	}
	return ""
}
