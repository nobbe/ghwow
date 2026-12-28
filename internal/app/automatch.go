package app

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	// sureStars is the least stars a repository has to have for ghwow to add it without asking: an
	// author's name on a .toc is only a claim, and a new repository of that name is cheap to make.
	sureStars = 20
	// matchRetry is how long ghwow waits before it looks again for the source of an addon.
	matchRetry = 7 * 24 * time.Hour
	// matchRows is how many addons are looked into each time the window opens.
	matchRows = 6
)

// AutoMatched is what AutoMatch did.
type AutoMatched struct {
	Added []string // the repositories that were added, for addons that were not from GitHub
	Maybe int      // addons for which GitHub has a repository that ghwow is not sure about
}

// Sure picks the one repository that ghwow may add without asking, if there is one. That is when
// all of these hold: it brings a folder of the addon's very name, its owner is one of the authors
// the addon's .toc names, it has at least sureStars stars, it is not archived, and no other
// repository meets all of that.
func Sure(found []Found, r Row) (Found, bool) {
	var got []Found
	for _, f := range found {
		if f.Stars >= sureStars && !f.Archived && !f.Installed && hasFolder(f.Subdirs, r.Repo) &&
			namesAuthor(r.Author, owner(f.Repo)) {
			got = append(got, f)
		}
	}
	if len(got) != 1 {
		return Found{}, false
	}
	return got[0], true
}

func owner(repo string) string {
	o, _, _ := strings.Cut(repo, "/")
	return o
}

// AutoMatch looks for the source of the addons that are not from GitHub and adds the ones it is
// sure of (see Sure). It does so only for a user who is logged in (without that GitHub's limits are
// too small for it), only for addons whose .toc names an author, at most matchRows a time and each
// one only every matchRetry. The rest is left to the person: the button on the row.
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
		if !s.worthMatching(r, k) {
			continue
		}
		res, err := s.Match(ctx, key, r)
		if err != nil {
			s.Log.Printf("match %s: %v", r.Repo, err) // a limit or a network error: try again next time
			break
		}
		tried[k] = s.now().Unix()
		s.settle(ctx, key, r, res, &out)
	}
	return out, s.rememberMatched(tried)
}

// worthMatching says whether an addon is looked into now: not from GitHub, its .toc names an
// author (without one nothing could make ghwow sure) and not looked into lately.
func (s *Service) worthMatching(r Row, k string) bool {
	return r.Local && r.Repo != "" && strings.TrimSpace(r.Author) != "" && s.dueForMatch(k)
}

// settle adds the repository ghwow is sure of, or counts the addon as one that may be on GitHub.
func (s *Service) settle(ctx context.Context, key string, r Row, res MatchResult, out *AutoMatched) {
	// a search that failed or was cut short, or a repository that could not be read, may have hidden
	// a second candidate: then nothing is certain
	f, ok := Sure(res.All, r)
	if !res.Complete {
		ok = false
	}
	if !ok {
		if len(res.All) > 0 {
			out.Maybe++
		}
		return
	}
	if err := s.AddFound(ctx, key, f.Info, r.Folders); err != nil {
		s.Log.Printf("match %s: could not add %s: %v", r.Repo, f.Repo, err)
		return
	}
	s.Log.Printf("match %s: added %s (owner %s is named in its .toc, %d stars)", r.Repo, f.Repo, owner(f.Repo), f.Stars)
	out.Added = append(out.Added, f.Repo)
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
		return fmt.Sprintf("Found the source of %d addon(s) on GitHub and added %s. %d more may be on GitHub: open them to see.", len(a.Added), strings.Join(a.Added, ", "), a.Maybe)
	case len(a.Added) > 0:
		return fmt.Sprintf("Found the source of %d addon(s) on GitHub and added %s.", len(a.Added), strings.Join(a.Added, ", "))
	case a.Maybe > 0:
		return fmt.Sprintf("%d addon(s) may be on GitHub: open them and press Find it on GitHub.", a.Maybe)
	}
	return ""
}
