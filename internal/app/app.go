// Package app is what a window needs from ghwow, with no window in it: the clients to choose
// between, the addon rows of one client, and checking and updating them. It is the same work the
// command line does, handed back as values to show.
package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ghwow/internal/applog"
	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/install"
	"ghwow/internal/lock"
	"ghwow/internal/prefs"
	"ghwow/internal/search"
	"ghwow/internal/state"
)

// Service is one user's ghwow: the files it reads and writes, and GitHub.
type Service struct {
	Paths  config.Paths
	Source install.Source
	// Finder and Starring are GitHub's search and starring, for the window's search; nil leaves
	// them out.
	Finder   search.Source
	Starring search.Stars
	// Log, if set, is told what the window does and how long it took.
	Log *applog.Log
	// Access is GitHub as the sync needs it (who is logged in, the sync repo); Login logs in through
	// the browser, and Whence says where the token comes from. nil leaves the check out.
	Access Access
	Login  func(ctx context.Context, refresh bool, show func(LoginCode)) error
	Whence func(ctx context.Context) string
	// CanLogin says whether a login from here can work (ghwow's own app, or the gh tool); nil: no.
	CanLogin func() bool
	// Version is this build ("v0.2.0"); "" for a build that is not a release, which never looks for
	// a newer one. Now is the clock; time.Now if nil.
	Version string
	Now     func() time.Time
	// Exe is the program that runs, for an upgrade; selfupdate.Path if nil.
	Exe func() (string, error)
	// SyncNow runs the sync (what `ghwow sync` does) and says in a few words what happened; nil
	// leaves the button for it out.
	SyncNow func(ctx context.Context) (string, error)
	// JoinSync lets this computer's prefixes share the addon list that another computer left in the
	// sync target when the names differ, and says what it did (one line each); nil leaves it out.
	JoinSync func(ctx context.Context) ([]string, error)
}

// Client is one WoW client that can be chosen.
type Client struct {
	Key       string // "prefix/client"
	Prefix    string
	Name      string
	AddonsDir string
	Flavor    string
	Interface int
	Err       string // why it cannot be worked on, "" if it can
	Gone      bool   // the game is no longer installed there
}

// Clients lists every client of the config, usable or not.
func (s *Service) Clients() ([]Client, error) {
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return nil, err
	}
	views, err := client.ResolveAll(root, config.Selector{})
	if err != nil {
		return nil, err
	}
	out := make([]Client, len(views))
	for i, v := range views {
		out[i] = Client{Key: v.Ref.Key(), Prefix: v.Ref.Prefix.Name, Name: v.Ref.Client.Name,
			AddonsDir: v.AddonsDir, Flavor: v.Flavor, Interface: v.Interface}
		if v.Err != nil {
			out[i].Err = v.Err.Error()
			out[i].Gone = errors.Is(v.Err, client.ErrUninstalled)
		}
	}
	return out, nil
}

// Kind is where an addon stands.
type Kind int

const (
	NotChecked   Kind = iota // GitHub has not been asked yet
	UpToDate                 // the newest version is installed
	Update                   // there is a newer version
	NotForClient             // the newest version holds nothing for this client
	Failed                   // the last look or install failed
	LocalOnly                // a folder ghwow did not install: not on GitHub, or not known to be
)

// Row is one addon of the list.
type Row struct {
	Repo, Mode        string
	Installed, Latest string // as shown: short commit ids, tags; "-" for not installed
	Kind              Kind
	Folders           []string
	Guess             string // a local addon: the GitHub repository its .toc points to, if any (a guess)
	Local             bool   // not from GitHub: Repo is the folder's name, which no repository has (they have an owner/)
	OtherVersion      bool   // a local addon whose .toc does not list this client's Interface number
	Err               string
	Details                    // what the installed addon's own .toc says
	Needs             []string // repos of the list that this addon cannot work without (see fillNeeds)
}

// Name is what to call the addon: its title, else its repository.
func (r Row) Name() string {
	if r.Title != "" {
		return r.Title
	}
	return r.Repo
}

// Text is the status as words.
func (r Row) Text() string {
	switch r.Kind {
	case UpToDate:
		return "up to date"
	case Update:
		return "update -> " + r.Latest
	case NotForClient:
		return "not for this client"
	case Failed:
		return "error: " + r.Err
	case LocalOnly:
		if r.OtherVersion {
			return "not for this client"
		}
		return "no GitHub source known"
	}
	return "not checked"
}

// target finds a client and what the install of it needs.
type target struct {
	view client.View
	sess *install.Session
}

func (s *Service) target(key string) (*target, error) {
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return nil, err
	}
	refs, err := root.Clients(config.Selector{})
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if r.Key() != key {
			continue
		}
		v := client.Resolve(r)
		if v.Err != nil {
			return nil, v.Err
		}
		sess, err := install.OpenSession(state.New(s.Paths.State), key)
		if err != nil {
			return nil, err
		}
		return &target{v, sess}, nil
	}
	return nil, fmt.Errorf("no client %q in the config", key)
}

func rowFromState(a config.Addon, sess *install.Session, addonsDir string) Row {
	e, _ := sess.Get(a.Repo)
	r := Row{Repo: a.Repo, Mode: a.Mode, Installed: install.Short(e.Version), Latest: "", Folders: e.Folders,
		Details: localDetails(addonsDir, e.Folders)}
	if e.Incompatible != "" {
		r.Kind = NotForClient
	}
	return r
}

// localRows are the addons in the AddOns folder that ghwow did not install, one per folder.
func localRows(addonsDir string, iface int, sess *install.Session) []Row {
	var rows []Row
	for _, f := range install.LocalFolders(addonsDir, installedFolders(sess)) {
		d := localDetails(addonsDir, []string{f})
		// a folder that is there but made for another version of the game (an addon for Midnight in
		// a Classic client): it is not touched, but it is said
		other := iface != 0 && !install.FitsClient(filepath.Join(addonsDir, f), iface)
		rows = append(rows, Row{Repo: f, Mode: "local", Installed: d.Version, Kind: LocalOnly, Local: true, Folders: []string{f}, Details: d, Guess: guessOf(addonsDir, f), OtherVersion: other})
	}
	return rows
}

// Rows is the addon list of a client as it stands on disk; nothing is asked of GitHub.
func (s *Service) Rows(key string) ([]Row, error) {
	t, err := s.target(key)
	if err != nil {
		return nil, err
	}
	addons := t.view.Ref.Prefix.Addons
	rows := make([]Row, len(addons))
	for i, a := range addons {
		rows[i] = rowFromState(a, t.sess, t.view.AddonsDir)
	}
	rows = append(rows, localRows(t.view.AddonsDir, t.view.Interface, t.sess)...)
	fillNeeds(rows, t.view.AddonsDir)
	return rows, nil
}

// checkWidth is how many addons are looked up at once.
const checkWidth = 8

// Check asks GitHub about every addon of a client. An addon that could not be looked up is a Failed
// row, not a failure of the whole call.
func (s *Service) Check(ctx context.Context, key string) ([]Row, error) {
	t, err := s.target(key)
	if err != nil {
		return nil, err
	}
	addons := t.view.Ref.Prefix.Addons
	rows := make([]Row, len(addons))
	inst := install.New(s.Source)
	var wg sync.WaitGroup
	sem := make(chan struct{}, checkWidth)
	for i, a := range addons {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rows[i] = checkOne(ctx, inst, t.sess, a, t.view.AddonsDir)
		}()
	}
	wg.Wait()
	rows = append(rows, localRows(t.view.AddonsDir, t.view.Interface, t.sess)...)
	fillNeeds(rows, t.view.AddonsDir)
	return rows, ctx.Err()
}

func checkOne(ctx context.Context, inst *install.Installer, sess *install.Session, a config.Addon, addonsDir string) Row {
	r := rowFromState(a, sess, addonsDir)
	st, err := inst.Check(ctx, sess, a)
	if err != nil {
		first, _, _ := strings.Cut(err.Error(), "\n")
		r.Kind, r.Err = Failed, first
		return r
	}
	r.Latest = install.Short(st.Latest)
	switch {
	case r.Kind == NotForClient && st.UpToDate():
	case st.UpToDate():
		r.Kind = UpToDate
	default:
		r.Kind = Update
	}
	return r
}

// Report is what an update did.
type Report struct {
	Updated      []string // the addons that were changed
	NotForClient []string
	Failed       []string // "repo: why"
	LibsMissing  []string // "repo: libraries its .pkgmeta lists that could not be fetched"
}

// Summary is the report as one line.
func (r Report) Summary() string {
	parts := []string{fmt.Sprintf("%d updated", len(r.Updated))}
	if n := len(r.NotForClient); n > 0 {
		parts = append(parts, fmt.Sprintf("%d not for this client", n))
	}
	if n := len(r.Failed); n > 0 {
		parts = append(parts, fmt.Sprintf("%d failed: %s", n, r.Failed[0]))
	}
	if n := len(r.LibsMissing); n > 0 {
		parts = append(parts, fmt.Sprintf("libraries missing: %s", r.LibsMissing[0]))
	}
	return strings.Join(parts, ", ")
}

// updateWait is how long an update waits for another run (the hook, the watcher, a command) to end.
var updateWait = 30 * time.Second

// Update installs what is new in a client: the addons named in repos, or all of them if repos is
// empty. A failure of one addon does not stop the others. Only one run changes addons at a time.
func (s *Service) Update(ctx context.Context, key string, repos []string, force bool) (Report, error) {
	var rep Report
	t, err := s.target(key)
	if err != nil {
		return rep, err
	}
	unlock, err := lock.Take(ctx, filepath.Dir(s.Paths.State), updateWait)
	if err != nil {
		return rep, err
	}
	defer unlock()
	want := map[string]bool{}
	for _, r := range repos {
		want[strings.ToLower(r)] = true
	}
	inst := install.New(s.Source)
	tg := install.Target{AddonsDir: t.view.AddonsDir, Interface: t.view.Interface, Flavor: t.view.Flavor}
	for _, a := range t.view.Ref.Prefix.Addons {
		if len(want) > 0 && !want[strings.ToLower(a.Repo)] {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		res, err := inst.Install(ctx, t.sess, a, tg, force)
		var ie *install.IncompatibleError
		var ce *install.ConflictError
		switch {
		case errors.As(err, &ie):
			rep.NotForClient = append(rep.NotForClient, a.Repo)
		case errors.As(err, &ce):
			rep.Failed = append(rep.Failed, fmt.Sprintf("%s: would replace %s, which ghwow did not install (remove those folders, or use `ghwow update --overwrite`)", a.Repo, strings.Join(ce.Folders, ", ")))
		case err != nil:
			first, _, _ := strings.Cut(err.Error(), "\n")
			rep.Failed = append(rep.Failed, a.Repo+": "+first)
		case res.Outcome == install.Updated:
			rep.Updated = append(rep.Updated, a.Repo)
			if len(res.Libs.Missing) > 0 {
				rep.LibsMissing = append(rep.LibsMissing, a.Repo+": "+strings.Join(res.Libs.Missing, ", "))
			}
		case res.Outcome == install.NotForClient:
			rep.NotForClient = append(rep.NotForClient, a.Repo)
		}
	}
	return rep, ctx.Err()
}

// ------------------------------------------------------------------ choice ---

// choiceFile remembers which client the window had open.
func (s *Service) choiceFile() string { return prefs.Path(s.Paths.State) }

// loadPrefs and savePrefs read and write ui.json, next to the state.
func (s *Service) loadPrefs() prefs.Prefs { return prefs.Load(s.choiceFile()) }

func (s *Service) savePrefs(p prefs.Prefs) error { return prefs.Save(s.choiceFile(), p) }

// Choose gives the client to open: the one chosen last time if it is still there and can be used,
// otherwise the first usable one. "" means there is none.
func (s *Service) Choose(clients []Client) string {
	saved := s.loadPrefs()
	first := ""
	for _, c := range clients {
		if c.Err != "" {
			continue
		}
		if c.Key == saved.Client {
			return c.Key
		}
		if first == "" {
			first = c.Key
		}
	}
	return first
}

// Remember saves the chosen client for next time.
func (s *Service) Remember(key string) error {
	p := s.loadPrefs()
	p.Client = key
	return s.savePrefs(p)
}
