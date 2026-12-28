package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"ghwow/internal/config"
	"ghwow/internal/github"
)

// Access is the part of GitHub that the check of the sync needs.
type Access interface {
	Whoami(ctx context.Context) (github.Account, error)
	GetRepo(ctx context.Context, repo string) (github.Repo, error)
	CreateRepo(ctx context.Context, name, description string, private bool) error
}

// LoginCode is what the user is to do to log in: open the page and type the code.
type LoginCode struct{ Code, URL string }

// SyncState is how far the sync through GitHub is from working.
type SyncState int

// The states, from "nothing to do here" to "ready".
const (
	SyncNotSetUp   SyncState = iota // no sync target at all
	SyncFolder                      // a folder: GitHub is not involved
	SyncReady                       // logged in, the repo is there, private and writable
	SyncNoLogin                     // there is no (working) login
	SyncNeedsScope                  // logged in, but the login may not use private repositories
	SyncNoRepo                      // the repo does not exist (or cannot be seen)
	SyncNoWrite                     // the repo is there but the login may not write to it
	SyncPublic                      // the repo is public, and settings are only sent to a private one
	SyncUnknown                     // the check itself failed (offline ...)
)

// SyncCheck is what the check found.
type SyncCheck struct {
	State   SyncState
	Account string
	Repo    string
	Message string
	// What can be done about it.
	CanLogin  bool // a login in the browser would help, and gh is there to do it
	Refresh   bool // the login is gh's: it is asked for more permission instead of a new login
	CanCreate bool // the repo can be created (it is under the user's own name)
	// InstallURL, when set, is the page where ghwow's GitHub App is installed on the repository: the
	// login is the app's and the app cannot see the repository yet.
	InstallURL string
	// NewRepoURL, when the repository can be created, is GitHub's own page for a new repository
	// with the name filled in and private chosen: the way for someone who would rather not let the
	// app create it.
	NewRepoURL string
}

// Problem says whether something is wrong that the user should hear about.
func (c SyncCheck) Problem() bool {
	return c.State != SyncReady && c.State != SyncFolder && c.State != SyncNotSetUp
}

// CheckSync looks, without changing anything, at whether the sync can work: who is logged in, that
// the login may use private repositories, and that the sync repo is there, private, and writable.
func (s *Service) CheckSync(ctx context.Context) SyncCheck {
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return SyncCheck{State: SyncUnknown, Message: err.Error()}
	}
	switch {
	case root.Sync.Repo == "" && root.Sync.Dir != "":
		return SyncCheck{State: SyncFolder, Message: "The sync goes through the folder " + root.Sync.Dir + "; GitHub is not used."}
	case root.Sync.Repo == "":
		return SyncCheck{State: SyncNotSetUp}
	case s.Access == nil:
		return SyncCheck{State: SyncUnknown, Repo: root.Sync.Repo, Message: "GitHub cannot be checked here."}
	}
	repo := root.Sync.Repo
	acct, err := s.Access.Whoami(ctx)
	if isStatus(err, http.StatusUnauthorized) {
		return SyncCheck{State: SyncNoLogin, Repo: repo, CanLogin: s.canLogin(),
			Message: "GitHub is not set up: ghwow is not logged in, so it cannot reach " + repo + "." + s.loginAdvice()}
	}
	if err != nil {
		return SyncCheck{State: SyncUnknown, Repo: repo, Message: "Could not reach GitHub: " + firstLine(err)}
	}
	out := SyncCheck{Account: acct.Login, Repo: repo}
	if acct.ScopesKnown && !acct.Has("repo") {
		out.State, out.CanLogin, out.Refresh = SyncNeedsScope, s.canLogin(), s.fromGh(ctx)
		out.Message = "Logged in as " + acct.Login + ", but the login may not use private repositories (it needs the \"repo\" permission), so " + repo + " cannot be used."
		return out
	}
	r, err := s.Access.GetRepo(ctx, repo)
	switch {
	case isStatus(err, http.StatusNotFound) && s.fromApp(ctx):
		// the login is ghwow's GitHub App's, which only sees the repositories it is installed on:
		// either the repository is not there, or the app is not installed on it
		out.State, out.InstallURL = SyncNoRepo, github.AppInstallURL
		out.CanCreate = ownedBy(repo, acct.Login)
		out.NewRepoURL = newRepoURL(repo, out.CanCreate)
		out.Message = "ghwow's GitHub App cannot see " + repo + ". If it exists, install the app on it: on GitHub's page choose \"Only select repositories\" and pick just that one (not \"All repositories\"). If it does not exist, create it (private) and then install the app on it."
	case isStatus(err, http.StatusNotFound):
		out.State = SyncNoRepo
		out.CanCreate = ownedBy(repo, acct.Login)
		out.NewRepoURL = newRepoURL(repo, out.CanCreate)
		out.Message = repo + " does not exist (or " + acct.Login + " cannot see it)."
	case err != nil:
		out.State, out.Message = SyncUnknown, "Could not read "+repo+": "+firstLine(err)
	case !r.Permissions.Push:
		out.State, out.Message = SyncNoWrite, acct.Login+" may read "+repo+" but not write to it."
	case !r.Private:
		out.State, out.Message = SyncPublic, repo+" is public. Make it private: the settings hold account and character names, and are only sent to a private repository."
	default:
		out.State, out.Message = SyncReady, "Logged in as "+acct.Login+". "+repo+" is private and can be written to."
	}
	return out
}

// newRepoURL is GitHub's page for making the repository (private); "" for somebody else's.
func newRepoURL(repo string, own bool) string {
	if !own {
		return ""
	}
	_, name, _ := strings.Cut(repo, "/")
	return "https://github.com/new?visibility=private&name=" + url.QueryEscape(name)
}

func ownedBy(repo, login string) bool {
	return strings.EqualFold(strings.SplitN(repo, "/", 2)[0], login)
}

func (s *Service) loginAdvice() string {
	switch {
	case s.Login == nil:
		return ""
	case !s.canLogin():
		return " Install the gh tool (https://cli.github.com) to log in from here, or set GITHUB_TOKEN."
	}
	return ""
}

func (s *Service) canLogin() bool { return s.Login != nil && s.CanLogin != nil && s.CanLogin() }

// fromApp says whether the token in use is the one of ghwow's own login (its GitHub App).
func (s *Service) fromApp(ctx context.Context) bool {
	return s.Whence != nil && s.Whence(ctx) == string(github.FromLogin)
}

// fromGh says whether the token in use is the one of the gh tool.
func (s *Service) fromGh(ctx context.Context) bool {
	return s.Whence != nil && s.Whence(ctx) == string(github.FromGh)
}

func isStatus(err error, status int) bool {
	var ae *github.APIError
	return errors.As(err, &ae) && ae.Status == status
}

func firstLine(err error) string {
	first, _, _ := strings.Cut(err.Error(), "\n")
	return first
}

// LoginGitHub logs in through the browser with the gh tool. show is told the code to type; the
// call returns when the login is approved. refresh asks gh for more permission instead.
func (s *Service) LoginGitHub(ctx context.Context, refresh bool, show func(LoginCode)) error {
	if s.Login == nil {
		return errors.New("logging in is not available here")
	}
	s.Log.Printf("GitHub login started (refresh=%v)", refresh)
	err := s.Login(ctx, refresh, show)
	if err != nil {
		s.Log.Printf("GitHub login failed: %v", err)
	}
	return err
}

// CreateSyncRepo makes the sync repository, private, under the logged in user's own name. It only
// does it for a repository that is not there, and only on the user's own account.
func (s *Service) CreateSyncRepo(ctx context.Context) error {
	c := s.CheckSync(ctx)
	if c.State != SyncNoRepo || !c.CanCreate {
		return errors.New("the sync repository cannot be created from here")
	}
	_, name, _ := strings.Cut(c.Repo, "/")
	if err := s.Access.CreateRepo(ctx, name, "ghwow: addon lists and settings (private)", true); err != nil {
		if c.InstallURL != "" && (isStatus(err, http.StatusForbidden) || isStatus(err, http.StatusNotFound)) {
			return fmt.Errorf("GitHub did not let ghwow's app create %s: the app has no permission to create repositories (an owner of the app allows \"Administration: read and write\" in its settings), or create the repository yourself, private: %w", c.Repo, err)
		}
		return fmt.Errorf("could not create %s: %w", c.Repo, err)
	}
	s.Log.Printf("created the private repository %s", c.Repo)
	return nil
}
