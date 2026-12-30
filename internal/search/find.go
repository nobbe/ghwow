// Package search finds WoW addons on GitHub and checks which of them fit a client. GitHub's own
// search ranks thousands of repositories that have nothing to do with WoW above a small addon, so
// it asks in several ways (the names, the topics, Lua repositories that mention WoW, and the .toc
// files that list the client's Interface number) and takes turns between the answers.
package search

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ghwow/internal/cache"
	"ghwow/internal/github"
)

// Source is the part of GitHub the search uses.
type Source interface {
	SearchRepos(ctx context.Context, q string, perPage int, byStars bool) ([]github.Repo, error)
	SearchCode(ctx context.Context, q string) ([]github.CodeHit, error)
	GetRepo(ctx context.Context, repo string) (github.Repo, error)
	Tree(ctx context.Context, repo, branch string) ([]github.TreeEntry, error)
	RawFile(ctx context.Context, repo, path, ref string) ([]byte, error)
	LatestRelease(ctx context.Context, repo string) (github.Release, error)
}

// Stars is the starring of repositories on GitHub, for the logged in user.
type Stars interface {
	Starred(ctx context.Context, maxPages int) (map[string]bool, error)
	Star(ctx context.Context, repo string) error
	Unstar(ctx context.Context, repo string) error
}

// Query is what to look for.
type Query struct {
	Terms     string // words; `owner:NAME` lists every repository of that user or organisation
	Limit     int    // how many repositories to look at, a page
	Offset    int    // how many of the best ones to skip: the pages before
	Broad     bool   // also search the descriptions and READMEs
	Flavor    string // the client's flavor, e.g. forever
	Interface int    // the client's Interface number
	Fresh     bool   // ignore what is cached
}

// Hit is a repository a search found. KnownTocs are .toc files the code search already saw listing
// the client's Interface.
type Hit struct {
	Repo      github.Repo `json:"repo"`
	KnownTocs []string    `json:"known,omitempty"`
}

// Searcher searches with the help of a cache (nil is none).
type Searcher struct {
	Src   Source
	Cache *cache.Store
	// Say, if set, is told what is going on.
	Say func(string)
}

const (
	searchTTL  = 10 * time.Minute
	inspectTTL = 24 * time.Hour
	lookups    = 8 // at a time

	maxCodeRepos = 60 // repositories the code search found that are looked up, at most
)

var (
	ownerRe = regexp.MustCompile(`\bowner:([\w.\-]+)`)
	wowHint = regexp.MustCompile(`(?i)wow|warcraft|azeroth|addon|classic|forever|\btbc\b|lua`)
)

func (s *Searcher) say(m string) {
	if s.Say != nil {
		s.Say(m)
	}
}

// flavorWords are the ways a flavor is written in the name of a zip or a topic.
func flavorWords(flavor string) []string {
	if flavor == "" {
		return nil
	}
	words := make([]string, 0, 4)
	for _, sep := range []string{"_", "-", " ", ""} {
		words = append(words, strings.ReplaceAll(flavor, "_", sep))
	}
	return words
}

// looksLikeWow is a cheap filter on a search hit, so that no API calls are spent on a fishing game
// or a Minecraft mod. Lua repositories and anything that mentions WoW pass.
func looksLikeWow(r github.Repo) bool {
	if strings.EqualFold(r.Language, "lua") {
		return true
	}
	return wowHint.MatchString(r.Name + " " + r.Description + " " + strings.Join(r.Topics, " "))
}

// Find searches and returns the page the query asks for. See FindPage.
func (s *Searcher) Find(ctx context.Context, q Query) ([]Hit, error) {
	p, err := s.FindPage(ctx, q)
	return p.Hits, err
}

// HitPage is a page of search hits; More says that there are more after it.
type HitPage struct {
	Hits []Hit
	More bool
}

// FindPage searches and returns the Limit repositories after the first Offset ones, the most
// starred first. Everything the search found is cached for a few minutes, so that asking for the
// next page costs nothing at GitHub.
func (s *Searcher) FindPage(ctx context.Context, q Query) (HitPage, error) {
	key := fmt.Sprintf("%q|%t|%s|%d", q.Terms, q.Broad, q.Flavor, q.Interface)
	var all []Hit
	if !q.Fresh && s.Cache.Get("search", key, searchTTL, &all) {
		s.say("using the saved search (ask for a refresh to search again)")
	} else {
		var err error
		if all, err = s.findUncached(ctx, q); err != nil {
			return HitPage{}, err
		}
		_ = s.Cache.Put("search", key, all)
	}
	return pageOf(all, q.Offset, q.Limit), nil
}

// pageOf takes limit hits after the first offset ones.
func pageOf(all []Hit, offset, limit int) HitPage {
	offset = min(max(offset, 0), len(all))
	end := len(all)
	if limit > 0 {
		end = min(end, offset+limit)
	}
	return HitPage{Hits: all[offset:end], More: end < len(all)}
}

// queries are the repository searches to make, the ones that matter most first.
func queries(terms string, owners []string, q Query) []string {
	if len(owners) > 0 {
		out := make([]string, len(owners))
		for i, o := range owners {
			out[i] = strings.TrimSpace(terms + " user:" + o)
		}
		return out
	}
	topic := "world-of-warcraft"
	if q.Flavor != "" {
		topic = "wow-" + strings.ReplaceAll(q.Flavor, "_", "-")
	}
	out := []string{strings.TrimSpace(terms + " topic:" + topic)}
	if terms != "" {
		out = append([]string{terms + " in:name"}, out...) // name matches always count, and come first
	}
	if q.Broad {
		out = append(out, strings.TrimSpace(terms+" wow "+strings.ReplaceAll(q.Flavor, "_", " ")+" addon in:name,description,readme"))
	}
	return append(out, wordQueries(terms, q)...)
}

// wordQueries are the searches that find what the name search misses: each word of a longer search on its
// own, and Lua repositories that mention WoW.
func wordQueries(terms string, q Query) []string {
	var out []string
	// "bigwigs forever" asks for both words in a name, which misses BigWigs itself: each word of a
	// longer search is also tried on its own, and the hits that match more of the words rank higher.
	if words := searchWords(terms); len(words) > 1 {
		for _, w := range words {
			out = append(out, w+" in:name")
		}
	}
	if terms != "" {
		// A small addon without topics or stars never surfaces in a name search, but a Lua repository
		// that also mentions wow, classic or the flavor does.
		words := []string{"wow", "classic"}
		if fw := flavorWords(q.Flavor); len(fw) > 0 {
			words = append(words, fw[0])
		}
		seen := map[string]bool{}
		for _, w := range words {
			if !seen[w] {
				seen[w] = true
				out = append(out, terms+" "+w+" language:Lua")
			}
		}
	}
	return out
}

func (s *Searcher) findUncached(ctx context.Context, q Query) ([]Hit, error) {
	var owners []string
	for _, m := range ownerRe.FindAllStringSubmatch(q.Terms, -1) {
		owners = append(owners, m[1])
	}
	terms := strings.TrimSpace(ownerRe.ReplaceAllString(q.Terms, ""))
	q.Broad = q.Broad && len(owners) == 0
	seen := map[string]bool{}
	var lists [][]Hit
	if terms != "" && q.Interface != 0 && len(owners) == 0 {
		if found := s.codeSearch(ctx, terms, q, seen); found != nil {
			lists = append(lists, found)
		}
	}
	more, err := s.repoSearches(ctx, queries(terms, owners, q), terms == "", len(owners) > 0, len(lists) > 0, seen)
	if err != nil {
		return nil, err
	}
	lists = append(lists, more...)
	hits := interleave(lists, math.MaxInt)
	// The best known come first: the order of the search only decides between equals. When the search
	// has several words, the repositories that match more of them come before the better known ones.
	words := searchWords(terms)
	score := func(h Hit) int { return wordScore(h.Repo, words) }
	sort.SliceStable(hits, func(i, j int) bool {
		if len(words) > 1 {
			if a, b := score(hits[i]), score(hits[j]); a != b {
				return a > b
			}
		}
		return hits[i].Repo.Stars > hits[j].Repo.Stars
	})
	return hits, nil
}

const maxSearchWords = 3 // words of a search that are also asked on their own

// searchWords are the words of a search worth asking for on their own: three letters or more, no
// qualifiers such as topic:x, each once, the first few.
func searchWords(terms string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(terms)) {
		if len(w) < 3 || strings.Contains(w, ":") || seen[w] {
			continue
		}
		seen[w] = true
		if out = append(out, w); len(out) == maxSearchWords {
			break
		}
	}
	return out
}

// wordScore is how many of the words are in the name, description or topics of a repository.
func wordScore(r github.Repo, words []string) int {
	text := strings.ToLower(r.Name + " " + r.Description + " " + strings.Join(r.Topics, " "))
	n := 0
	for _, w := range words {
		if strings.Contains(text, w) {
			n++
		}
	}
	return n
}

// repoSearches asks GitHub the queries one by one and keeps the repositories not seen before. A query
// that fails (the rate limit) loses nothing as long as something was found: it is an error only
// when it is the first thing asked (haveSome false) and the answers so far are none.
func (s *Searcher) repoSearches(ctx context.Context, qs []string, byStars, owned, haveSome bool, seen map[string]bool) ([][]Hit, error) {
	s.say("searching GitHub repositories ...")
	var lists [][]Hit
	for _, query := range qs {
		repos, err := s.Src.SearchRepos(ctx, query, 100, byStars)
		if err != nil {
			if haveSome || len(lists) > 0 {
				continue
			}
			return nil, err
		}
		lists = append(lists, newHits(repos, owned, seen))
	}
	return lists, nil
}

// newHits are the repositories not seen before that can be addons: all of them when they are a
// user's own, otherwise those that look like WoW.
func newHits(repos []github.Repo, owned bool, seen map[string]bool) []Hit {
	var found []Hit
	for _, r := range repos {
		k := strings.ToLower(r.FullName)
		if seen[k] {
			continue
		}
		seen[k] = true
		if owned || looksLikeWow(r) {
			found = append(found, Hit{Repo: r})
		}
	}
	return found
}

// codeSearch finds the repositories that have a .toc listing the client's Interface. GitHub does
// it only for a logged in user and has a rate limit of its own, so a failure is no error: the
// repository search goes on without it.
func (s *Searcher) codeSearch(ctx context.Context, terms string, q Query, seen map[string]bool) []Hit {
	s.say("searching GitHub for TOC files ...")
	code, err := s.Src.SearchCode(ctx, fmt.Sprintf("%s %d extension:toc", terms, q.Interface))
	if err != nil {
		return nil
	}
	known := map[string][]string{}
	var names []string
	for _, h := range code {
		k := strings.ToLower(h.Repo)
		known[k] = append(known[k], h.Path)
		if !seen[k] {
			seen[k] = true
			names = append(names, h.Repo)
		}
	}
	if len(names) > maxCodeRepos {
		names = names[:maxCodeRepos]
	}
	s.say(fmt.Sprintf("looking up %d repositories ...", len(names)))
	var found []Hit
	repos, _ := s.lookupRepos(ctx, names)
	for _, r := range repos {
		found = append(found, Hit{Repo: r, KnownTocs: known[strings.ToLower(r.FullName)]})
	}
	return found
}

// lookupRepos reads the repositories (owner/name), a few at a time; the ones that cannot be read
// are left out, and counted.
func (s *Searcher) lookupRepos(ctx context.Context, names []string) ([]github.Repo, int) {
	repos := make([]*github.Repo, len(names))
	var wg sync.WaitGroup
	sem := make(chan struct{}, lookups)
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if r, err := s.Src.GetRepo(ctx, n); err == nil {
				repos[i] = &r
			}
		}()
	}
	wg.Wait()
	var out []github.Repo
	for _, r := range repos {
		if r != nil {
			out = append(out, *r)
		}
	}
	return out, len(names) - len(out)
}

// folderName is what a folder of an addon may be called for FindByFolder to search for it.
var folderName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,100}$`)

// FindByFolder finds the repositories that have an addon in a folder of this name: a .toc file
// called <folder>.toc inside a folder called <folder>, wherever in the repository. That is what an
// addon is, so it finds a suite whose repository is named after something else (DBM-Core is in
// DeadlyBossMods/DeadlyBossMods). GitHub does the code search only for a logged in user: the error
// says so. The bool says that nothing was left out: not by GitHub, nor by the limits here. Of the repositories it found, the most starred few are handed back.
func (s *Searcher) FindByFolder(ctx context.Context, folder string) ([]Hit, bool, error) {
	if !folderName.MatchString(folder) {
		return nil, false, nil
	}
	// "filename:X extension:toc" finds X.toc and also X_Vanilla.toc, X-Mainline.toc and the like: an
	// addon with a .toc for each version of the game has none that is just X.toc
	code, err := s.Src.SearchCode(ctx, "filename:"+folder+" extension:toc")
	if err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	var names []string
	for _, h := range code {
		k := strings.ToLower(h.Repo)
		if seen[k] || !tocOfFolder(h.Path, folder) {
			continue
		}
		seen[k] = true
		names = append(names, h.Repo)
	}
	// the answer is whole only if GitHub gave all of it (a full page may have more behind it), and
	// nothing below left a repository out
	complete := len(code) < github.CodePageSize && len(names) <= maxFolderRepos
	if len(names) > maxFolderRepos {
		names = names[:maxFolderRepos]
	}
	// a popular addon has many copies, most of them with no stars: the best known are looked into
	var hits []Hit
	repos, dropped := s.lookupRepos(ctx, names)
	for _, r := range repos {
		hits = append(hits, Hit{Repo: r})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Repo.Stars > hits[j].Repo.Stars })
	if len(hits) > maxFolderHits {
		hits, complete = hits[:maxFolderHits], false
	}
	return hits, complete && dropped == 0, nil
}

// tocOfFolder says whether a .toc at this path in a repository belongs to the addon folder: it is
// named for the folder (X.toc, or X_Vanilla.toc / X-Mainline.toc for one version of the game), and
// it is either in a folder of that name or at the top of the repository (which is then the folder,
// packaged under that name).
func tocOfFolder(p, folder string) bool {
	if !tocNamed(path.Base(p), folder) {
		return false
	}
	dir := path.Dir(p)
	return dir == "." || strings.EqualFold(path.Base(dir), folder)
}

// tocNamed says whether a file name is folder.toc or folder_Suffix.toc / folder-Suffix.toc, where
// the suffix is a short word (the game version the file is for).
func tocNamed(name, folder string) bool {
	stem, ok := cutSuffixFold(name, ".toc")
	if !ok || len(stem) < len(folder) || !strings.EqualFold(stem[:len(folder)], folder) {
		return false
	}
	rest := stem[len(folder):]
	if rest == "" {
		return true
	}
	if (rest[0] != '_' && rest[0] != '-') || len(rest) < 2 || len(rest) > 12 {
		return false
	}
	for _, r := range rest[1:] {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

const codePageSize = github.CodePageSize

func itoa(n int) string { return strconv.Itoa(n) }

func cutSuffixFold(s, suffix string) (string, bool) {
	if len(s) < len(suffix) || !strings.EqualFold(s[len(s)-len(suffix):], suffix) {
		return s, false
	}
	return s[:len(s)-len(suffix)], true
}

const (
	maxFolderRepos = 30 // repositories of a code search that are read for their stars, at most
	maxFolderHits  = 12 // of those, the most starred that are handed on to be looked into
)

// interleave takes turns between the lists, so that every kind of query has a say within limit.
func interleave(lists [][]Hit, limit int) []Hit {
	var out []Hit
	for rank := 0; ; rank++ {
		more := false
		for _, l := range lists {
			if rank < len(l) {
				more = true
				if len(out) < limit {
					out = append(out, l[rank])
				}
			}
		}
		if !more || len(out) >= limit {
			return out
		}
	}
}

// marshalKey is the cache key of an inspected repository: it changes when the repository does.
func marshalKey(r github.Repo, q Query) string {
	b, _ := json.Marshal([]any{r.FullName, r.PushedAt, q.Interface, q.Flavor})
	return string(b)
}
