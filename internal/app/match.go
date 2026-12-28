package app

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"
)

// matchLimit is how many repositories a search for a match looks into, and matchShown how many of
// the matches are handed back.
const (
	matchLimit = 10
	matchShown = 5
)

// Match looks on GitHub for the repository an addon that is not from GitHub comes from. It searches
// for the folder's name (and the title, when that is another word) and keeps only the repositories
// that bring a folder of that very name: a name alone proves nothing. The best come first. It only
// finds; adding one goes through AddFound like any other, and asks before it replaces the folder.
func (s *Service) Match(ctx context.Context, key string, r Row) ([]Found, error) {
	if !r.Local || r.Repo == "" {
		return nil, errors.New("only an addon that is not from GitHub is looked for")
	}
	terms := []string{r.Repo}
	if t := strings.TrimSpace(r.Title); t != "" && !strings.EqualFold(t, r.Repo) {
		terms = append(terms, t)
	}
	var best []scored
	seen := map[string]bool{}
	for _, t := range terms {
		res, err := s.Search(ctx, key, t, 0, matchLimit, false)
		if err != nil {
			return nil, err
		}
		best = append(best, fits(res.Found, r, seen)...)
	}
	return top(best), nil
}

// fits are the results that bring the addon's folder and are not on the list yet, once each.
func fits(found []Found, r Row, seen map[string]bool) []scored {
	var out []scored
	for _, f := range found {
		if sc := matchScore(f, r.Repo, r.Author); sc > 0 && !f.Installed && !seen[f.Repo] {
			seen[f.Repo] = true
			out = append(out, scored{f, sc})
		}
	}
	return out
}

// top is the best fits first, the more starred first among equals, at most matchShown.
func top(best []scored) []Found {
	sort.SliceStable(best, func(i, j int) bool {
		if best[i].score != best[j].score {
			return best[i].score > best[j].score
		}
		return best[i].f.Stars > best[j].f.Stars
	})
	var out []Found
	for _, b := range best {
		if len(out) < matchShown {
			out = append(out, b.f)
		}
	}
	return out
}

type scored struct {
	f     Found
	score int
}

// matchScore says how well a repository fits a folder (0: not at all). The folder must be one the
// repository brings: one of its addon folders, or for an addon in the root of the repository the
// name of the repository itself. A release can have a layout of its own, so a repository that is
// only named like the folder counts for less. Only what the publisher cannot choose adds to it: the
// owner of the repository being an author the addon names (+20), and the stars (up to +20); the
// .toc of the repository is the publisher's own word and counts for nothing. An archived repository
// counts for less. This ranks, it does not prove: any repository can bring a folder of any name.
func matchScore(f Found, folder, author string) int {
	score := 0
	switch name := path.Base(f.Repo); {
	case hasFolder(f.Subdirs, folder):
		score = 100
	case len(f.Subdirs) == 0 && strings.EqualFold(name, folder):
		score = 100
	case strings.EqualFold(name, folder):
		score = 60
	default:
		return 0
	}
	if namesAuthor(author, strings.SplitN(f.Repo, "/", 2)[0]) {
		score += 20
	}
	score += min(f.Stars, maxStarsCounted) / (maxStarsCounted / 20)
	if f.Archived {
		score -= 10
	}
	return score
}

// maxStarsCounted is the stars that give the full bonus of 20: more does not count for more.
const maxStarsCounted = 1000

func hasFolder(subdirs []string, folder string) bool {
	for _, d := range subdirs {
		if strings.EqualFold(path.Base(d), folder) {
			return true
		}
	}
	return false
}

// namesAuthor says whether owner is one of the names in the author line of a .toc ("Foo, Bar &
// Baz"). Whole names are compared: "Pat" is not "Patrick".
func namesAuthor(author, owner string) bool {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return false
	}
	for _, n := range strings.FieldsFunc(author, func(r rune) bool { return r == ',' || r == '&' || r == ';' || r == '/' }) {
		if strings.EqualFold(strings.TrimSpace(n), owner) {
			return true
		}
	}
	return false
}
