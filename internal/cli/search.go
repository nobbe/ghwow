package cli

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"ghwow/internal/cache"
	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/search"
)

// starPages is how many pages of 100 starred repositories are read to mark the ones in a search.
const starPages = 5

type searchOptions struct {
	limit          int
	broad, showAll bool
	refresh        bool
	iface          int
	install        string
	words          []string
}

func (a *App) cmdSearch(ctx context.Context, args []string) error {
	var c common
	var o searchOptions
	fs := a.newFlags("search")
	c.register(fs)
	fs.IntVar(&o.limit, "limit", 30, "how many repositories to look at")
	fs.BoolVar(&o.broad, "broad", false, "also search descriptions and READMEs")
	fs.BoolVar(&o.showAll, "show-all", false, "also list repositories with no addon for this client")
	fs.BoolVar(&o.refresh, "refresh", false, "search again instead of using what was found lately")
	fs.IntVar(&o.iface, "interface", 0, "look for this Interface number instead of the client's")
	fs.StringVar(&o.install, "install", "", "add these results: numbers from the list, or owner/name (e.g. 1,3)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if a.Search == nil {
		return errors.New("searching is not available in this program")
	}
	if len(words) == 0 && !strings.Contains(strings.Join(args, " "), "owner:") {
		return usagef("search needs something to look for, e.g. `ghwow search fishing`")
	}
	o.words = words
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	views, err := chooseViews(root, a.selector(c), c.all)
	if err != nil {
		return err
	}
	if len(views) == 0 {
		return usagef("no client matches")
	}
	return a.runSearch(ctx, root, views, o)
}

func (a *App) runSearch(ctx context.Context, root *config.Root, views []client.View, o searchOptions) error {
	v := views[0]
	iface := o.iface
	if iface == 0 {
		if v.Err != nil {
			return v.Err
		}
		iface = v.Interface
	}
	s := &search.Searcher{Src: a.Search, Say: func(m string) { fmt.Fprintln(a.Err, m) }}
	if a.Paths.Cache != "" {
		s.Cache = &cache.Store{Dir: a.Paths.Cache}
	}
	q := search.Query{Terms: strings.Join(o.words, " "), Limit: o.limit, Broad: o.broad, Flavor: v.Flavor, Interface: iface, Fresh: o.refresh}
	infos, err := s.Run(ctx, q, nil)
	if err != nil {
		return err
	}
	return a.showResults(ctx, root, views, infos, o, iface)
}

// showResults prints what a search found and installs the picks, if there are any.
func (a *App) showResults(ctx context.Context, root *config.Root, views []client.View, infos []search.Info, o searchOptions, iface int) error {
	v := views[0]
	search.SortByStars(infos)
	if len(infos) == 0 {
		fmt.Fprintln(a.Out, "no repositories found")
		return nil
	}
	shown := infos[:0:0]
	for _, i := range infos {
		if i.Compat || o.showAll {
			shown = append(shown, i)
		}
	}
	if len(shown) == 0 {
		fmt.Fprintf(a.Out, "%d repositories found, none with a .toc for Interface %d (try --show-all or --broad)\n", len(infos), iface)
		return nil
	}
	a.printSearch(shown, v.Ref.Prefix.Addons, a.starredSet(ctx), iface)
	if o.install == "" {
		return nil
	}
	return a.installPicks(ctx, root, views, shown, o.install, iface)
}

// starredSet is what the user has starred, or nothing when that cannot be read (no login, or no
// starring in this program): the stars are only a mark in the list.
func (a *App) starredSet(ctx context.Context) map[string]bool {
	if a.Stars == nil {
		return nil
	}
	set, err := a.Stars.Starred(ctx, starPages)
	if err != nil {
		return nil
	}
	if set == nil {
		set = map[string]bool{}
	}
	return set
}

func ifaceLabel(i search.Info, want int) string {
	nums := make([]string, len(i.Interfaces))
	for n, v := range i.Interfaces {
		nums[n] = strconv.Itoa(v)
	}
	has := false
	for _, v := range i.Interfaces {
		has = has || v == want
	}
	switch {
	case i.Error != "":
		return "error"
	case i.Compat && len(i.Interfaces) > 0 && !has:
		return "flavor zip"
	case i.Compat:
		return fmt.Sprintf("ok %d", want)
	case len(nums) > 0:
		return truncate(strings.Join(nums, "/"), 10)
	}
	return "no .toc"
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// clean is a text from GitHub made safe to print: anything that is not a printable character (a
// terminal control sequence, a line break, a direction mark) is dropped, so that a repository's
// description cannot write on the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || unicode.IsPrint(r) && !unicode.Is(unicode.Bidi_Control, r) {
			return r
		}
		return -1
	}, s)
}

func (a *App) printSearch(shown []search.Info, have []config.Addon, starred map[string]bool, iface int) {
	fmt.Fprintf(a.Out, "%2s  %-38s %6s  %-10s %-8s %s\n", "#", "repo", "stars", "interface", "install", "description")
	for n, i := range shown {
		mark := " " // nothing is shown when it is not known what the user has starred
		if starred != nil {
			mark = "☆"
			if starred[strings.ToLower(i.Repo)] {
				mark = "★"
			}
		}
		flag := ""
		switch {
		case hasRepo(have, i.Repo):
			flag = "  [installed]"
		case i.Archived:
			flag = "  [archived]"
		}
		fmt.Fprintf(a.Out, "%2d  %-38s %5d%s  %-10s %-8s %s%s\n", n+1, truncate(clean(i.Repo), 38), i.Stars, mark, ifaceLabel(i, iface), clean(i.Mode), truncate(clean(i.Desc), 60), flag)
		if len(i.Subdirs) > 1 {
			fmt.Fprintf(a.Out, "      modules for this client: %s\n", strings.Join(folderNames(i.Subdirs), ", "))
		}
	}
}

// folderNames are the last parts of the folders' paths, as they are printed.
func folderNames(dirs []string) []string {
	names := make([]string, len(dirs))
	for k, d := range dirs {
		names[k] = clean(d[strings.LastIndex(d, "/")+1:])
		if names[k] == "" {
			names[k] = "(top folder)"
		}
	}
	return names
}

func hasRepo(list []config.Addon, repo string) bool {
	for _, a := range list {
		if strings.EqualFold(a.Repo, repo) {
			return true
		}
	}
	return false
}

// pick resolves one choice to a place in the list: a number, or owner/name, which keeps meaning the
// same repository when a new search ranks the results differently.
func pick(shown []search.Info, w string) (int, error) {
	if n, err := strconv.Atoi(w); err == nil && n >= 1 && n <= len(shown) {
		return n, nil
	}
	for i, s := range shown {
		if strings.EqualFold(s.Repo, w) {
			return i + 1, nil
		}
	}
	return 0, usagef("bad choice %q: give numbers from the list, like 1,3, or owner/name of a result", w)
}

var pickSplit = regexp.MustCompile(`[,\s]+`)

// installPicks adds the chosen results to the prefix's list and installs them in the chosen clients.
func (a *App) installPicks(ctx context.Context, root *config.Root, views []client.View, shown []search.Info, answer string, iface int) error {
	var picks []int
	for _, w := range pickSplit.Split(strings.TrimSpace(answer), -1) {
		n, err := pick(shown, w)
		if err != nil {
			return err
		}
		picks = append(picks, n)
	}
	p := views[0].Ref.Prefix
	refs := make([]config.ClientRef, len(views))
	for i, v := range views {
		refs[i] = v.Ref
	}
	changed := false
	for _, n := range picks {
		i := shown[n-1]
		switch {
		case !i.Compat:
			fmt.Fprintf(a.Err, "  %s: no .toc for Interface %d, skipping\n", clean(i.Repo), iface)
			continue
		case hasRepo(p.Addons, i.Repo):
			fmt.Fprintf(a.Err, "  %s: already added\n", i.Repo)
			continue
		}
		fmt.Fprintf(a.Out, "installing #%d %s\n", n, clean(i.Repo))
		entry, err := i.Entry()
		if err == nil {
			err = a.installNew(ctx, entry, refs, false)
		}
		if err != nil {
			fmt.Fprintf(a.Err, "  %s: %v\n", i.Repo, err)
			continue
		}
		p.Addons = append(p.Addons, entry)
		changed = true
	}
	if !changed {
		return nil
	}
	err := config.Save(a.Paths.Config, root)
	if err == nil {
		a.modulesTip()
	}
	return err
}

// cmdStar stars (or, with on false, unstars) the repositories named. Starring shows on the user's
// GitHub profile, so it is done only when asked for, never as a side effect.
func (a *App) cmdStar(ctx context.Context, args []string, on bool) error {
	name, done := "star", "starred"
	if !on {
		name, done = "unstar", "unstarred"
	}
	fs := a.newFlags(name)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		return usagef("%s takes one or more repos: owner/name or a GitHub URL", name)
	}
	if a.Stars == nil {
		return errors.New("starring is not available in this program")
	}
	failed := 0
	for _, w := range words {
		repo, err := parseRepo(w)
		if err != nil {
			return err
		}
		if on {
			err = a.Stars.Star(ctx, repo)
		} else {
			err = a.Stars.Unstar(ctx, repo)
		}
		if err != nil {
			failed++
			fmt.Fprintf(a.Err, "  %s: %v\n", repo, starHint(err))
			continue
		}
		fmt.Fprintf(a.Out, "%s %s\n", done, repo)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d could not be done", failed, len(words))
	}
	return nil
}

// starHint explains a refusal: a login that may not star is the usual reason.
func starHint(err error) error {
	var ae *github.APIError
	if errors.As(err, &ae) && (ae.Status == 401 || ae.Status == 403) {
		return fmt.Errorf("%w (the login may not be allowed to star: a token needs the public_repo scope, or log in with `gh auth login`)", err)
	}
	return err
}

// cmdModules finds the addons that need an installed addon, such as the modules of BigWigs.
func (a *App) cmdModules(ctx context.Context, args []string) error {
	var c common
	var o searchOptions
	fs := a.newFlags("modules")
	c.register(fs)
	fs.BoolVar(&o.showAll, "show-all", false, "also list repositories with no addon for this client")
	fs.BoolVar(&o.refresh, "refresh", false, "search again instead of using what was found lately")
	fs.IntVar(&o.iface, "interface", 0, "look for this Interface number instead of the client's")
	fs.StringVar(&o.install, "install", "", "add these results: numbers from the list, or owner/name (e.g. 1,3)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 1 {
		return usagef("modules takes the folder name of one addon, e.g. `ghwow modules BigWigs`")
	}
	if a.Search == nil {
		return errors.New("searching is not available in this program")
	}
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	views, err := chooseViews(root, a.selector(c), c.all)
	if err != nil {
		return err
	}
	if len(views) == 0 {
		return usagef("no client matches")
	}
	v := views[0]
	iface := o.iface
	if iface == 0 {
		if v.Err != nil {
			return v.Err
		}
		iface = v.Interface
	}
	s := &search.Searcher{Src: a.Search, Say: func(m string) { fmt.Fprintln(a.Err, m) }}
	if a.Paths.Cache != "" {
		s.Cache = &cache.Store{Dir: a.Paths.Cache}
	}
	q := search.Query{Flavor: v.Flavor, Interface: iface, Fresh: o.refresh}
	hits, complete, err := s.FindModules(ctx, words[0], q)
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		fmt.Fprintf(a.Out, "no addons found that need %s\n", clean(words[0]))
		return nil
	}
	if !complete {
		fmt.Fprintln(a.Err, "note: GitHub's answer was cut off, so some modules may be missing")
	}
	return a.showResults(ctx, root, views, s.InspectAll(ctx, hits, q, nil), o, iface)
}
