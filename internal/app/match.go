package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"unicode"

	"ghwow/internal/cache"
	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/search"
)

// matchLimit is how many repositories a search by name looks into for each word, matchCap how many
// repositories are looked into in all, and matchShown how many of the matches are handed back.
const (
	matchLimit = 30
	matchCap   = 40
	matchShown = 5
)

// MatchResult is what looking for the source of an addon found. Note says what the search could not
// do, so that "nothing found" is not taken for "it is not on GitHub".
type MatchResult struct {
	Found []Found // the best few
	All   []Found // every fit that was found, best first: ghwow is sure of one only if it is alone there
	Note  string
	// Complete says that nothing was left out: every search worked, GitHub gave all of every
	// answer, no limit cut the candidates and every repository could be read. Only then can the one
	// that fits be the only one.
	Complete bool
}

// Match looks on GitHub for the repository an addon that is not from GitHub comes from. It asks two
// ways: the repositories named like the folder (or the title), and, for a logged in user, the .toc
// files named like it, which finds a suite in a repository of another name (DBM-Core is in
// DeadlyBossMods/DeadlyBossMods). It keeps only the repositories that bring a folder of that very
// name: a name alone proves nothing. The best come first. It only finds; adding one goes through
// AddFound like any other, and asks before it replaces the folder.
func (s *Service) Match(ctx context.Context, key string, r Row) (MatchResult, error) {
	if !r.Local || r.Repo == "" {
		return MatchResult{}, errors.New("only an addon that is not from GitHub is looked for")
	}
	if s.Finder == nil {
		return MatchResult{}, errNoFinder
	}
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return MatchResult{}, err
	}
	ref, err := s.clientRef(root, key)
	if err != nil {
		return MatchResult{}, err
	}
	v := client.Resolve(ref)
	if v.Err != nil {
		return MatchResult{}, v.Err
	}
	sr := &search.Searcher{Src: s.Finder}
	if s.Paths.Cache != "" {
		sr.Cache = &cache.Store{Dir: s.Paths.Cache}
	}
	q := search.Query{Flavor: v.Flavor, Interface: v.Interface}
	hits, note, whole, err := candidates(ctx, sr, r, q)
	if err != nil {
		return MatchResult{}, err
	}
	best, unread := s.judge(sr.InspectAll(ctx, hits, q, nil), r, ref.Prefix.Addons, s.starredSet(ctx))
	if unread > 0 {
		note = strings.TrimSpace(note + fmt.Sprintf(" %d repositories could not be read (GitHub's limit, maybe).", unread))
	}
	all := top(best, len(best))
	return MatchResult{Found: all[:min(len(all), matchShown)], All: all, Note: note, Complete: whole && unread == 0}, nil
}

// judge keeps what fits the addon of what was looked into, and counts the repositories that could
// not be read: a second candidate may be among them.
func (s *Service) judge(infos []search.Info, r Row, listed []config.Addon, starred map[string]bool) ([]scored, int) {
	var best []scored
	seen := map[string]bool{}
	unread := 0
	for _, info := range infos {
		if info.Error != "" {
			unread++
		}
		if !info.Compat || info.Error != "" {
			continue
		}
		f := Found{Info: info, Starred: starred[strings.ToLower(info.Repo)]}
		for _, a := range listed {
			f.Installed = f.Installed || strings.EqualFold(a.Repo, info.Repo)
		}
		best = append(best, fits([]Found{f}, r, seen)...)
	}
	return best, unread
}

// candidates are the repositories worth looking into: by name, and by file name. A search that
// could not be done is told in the note; it is an error only when nothing could be searched at all.
func candidates(ctx context.Context, sr *search.Searcher, r Row, q search.Query) ([]search.Hit, string, bool, error) {
	words := []string{r.Repo}
	if t := strings.TrimSpace(r.Title); t != "" && !strings.EqualFold(t, r.Repo) {
		words = append(words, t)
	}
	var hits []search.Hit
	var nameErr error
	more := false // GitHub or the limit left results out of a search by name
	for _, w := range words {
		q.Terms, q.Limit = w, matchLimit
		page, err := sr.FindPage(ctx, q)
		hits, nameErr, more = append(hits, page.Hits...), cmpErr(nameErr, err), more || page.More
	}
	byFile, fileWhole, fileErr := sr.FindByFolder(ctx, r.Repo)
	hits = dedupe(append(byFile, hits...)) // the ones that have the folder come first
	whole := fileWhole && nameErr == nil && !more && len(hits) <= matchCap
	if len(hits) > matchCap {
		hits = hits[:matchCap]
	}
	if len(hits) == 0 && nameErr != nil && fileErr != nil {
		return nil, "", false, nameErr
	}
	return hits, searchNote(fileErr, nameErr), whole, nil
}

// cmpErr keeps the first error.
func cmpErr(have, now error) error {
	if have != nil {
		return have
	}
	return now
}

func dedupe(hits []search.Hit) []search.Hit {
	seen := map[string]bool{}
	var out []search.Hit
	for _, h := range hits {
		if k := strings.ToLower(h.Repo.FullName); !seen[k] {
			seen[k] = true
			out = append(out, h)
		}
	}
	return out
}

// searchNote says what could not be searched, in words for the person.
func searchNote(fileErr, nameErr error) string {
	var parts []string
	if fileErr != nil {
		if isStatus(fileErr, http.StatusUnauthorized) || isStatus(fileErr, http.StatusForbidden) {
			parts = append(parts, "GitHub only lets a logged in user search for file names, so repositories that keep this folder under another name were not searched. Log in to GitHub (Settings, under Sync) and look again.")
		} else {
			parts = append(parts, "The search for file names did not work: "+firstLine(fileErr))
		}
	}
	if nameErr != nil {
		parts = append(parts, "The search by name did not work: "+firstLine(nameErr))
	}
	return strings.Join(parts, " ")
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

// top is the best n fits first, the more starred first among equals.
func top(best []scored, n int) []Found {
	sort.SliceStable(best, func(i, j int) bool {
		if best[i].score != best[j].score {
			return best[i].score > best[j].score
		}
		return best[i].f.Stars > best[j].f.Stars
	})
	var out []Found
	for _, b := range best {
		if len(out) < n {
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
	case len(f.Subdirs) == 0 && (sameName(name, folder) || sameName(f.Folder, folder)):
		score = 100
	case sameName(name, folder):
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

// sameName says whether two names are the same but for case and for the separators people put in a
// repository's name ("Magic-Eraser" is the folder "MagicEraser").
func sameName(a, b string) bool { return squash(a) != "" && squash(a) == squash(b) }

func squash(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == ' ' || r == '.' {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}
