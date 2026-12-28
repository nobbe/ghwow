package app

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"

	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/lock"
)

// SyncRepoName is what the sync repository is called when ghwow suggests one.
const SyncRepoName = "ghwow-config"

// SyncSuggestion is what the settings offer a person who has no sync yet: who is logged in to
// GitHub, and the private repository to use if they say yes.
type SyncSuggestion struct {
	Account  string // who is logged in; "" when nobody is
	Repo     string // the suggested repository (Account/ghwow-config)
	CanLogin bool   // a login from here can work
	Message  string // what to tell when there is no Account
}

// SuggestSync looks at GitHub (changing nothing) to see how far a person is from a sync: logged in
// or not, and the name of the repository to suggest.
func (s *Service) SuggestSync(ctx context.Context) SyncSuggestion {
	if s.Access == nil {
		return SyncSuggestion{Message: "GitHub cannot be reached from here."}
	}
	noLogin := SyncSuggestion{CanLogin: s.canLogin(),
		Message: "You are not logged in to GitHub. Log in to GitHub to get started." + s.loginAdvice()}
	if s.Whence != nil && s.Whence(ctx) == string(github.FromNone) {
		return noLogin // no token at all: there is no need to ask GitHub who it is
	}
	acct, err := s.Access.Whoami(ctx)
	switch {
	case isStatus(err, http.StatusUnauthorized):
		return noLogin
	case err != nil:
		return SyncSuggestion{Message: "Could not reach GitHub: " + firstLine(err)}
	}
	return SyncSuggestion{Account: acct.Login, Repo: acct.Login + "/" + SyncRepoName}
}

// SetupSync turns the sync on through a GitHub repository. It saves the choice, and when the
// repository is not there yet and the login may create it, makes it (private: the settings hold
// account and character names). What is left to do, such as installing the GitHub App on the new
// repository, is in the check that comes back.
func (s *Service) SetupSync(ctx context.Context, repo string) (SyncCheck, error) {
	if err := s.SetSyncRepo(repo); err != nil {
		return SyncCheck{}, err
	}
	c := s.CheckSync(ctx)
	if c.State == SyncNoRepo && c.CanCreate && c.InstallURL == "" {
		if err := s.CreateSyncRepo(ctx); err != nil {
			return c, err
		}
		c = s.CheckSync(ctx)
	}
	return c, nil
}

// SetSyncRepo saves a GitHub repository as the sync target. It does nothing else, and refuses to
// replace a sync that is set up already.
func (s *Service) SetSyncRepo(repo string) error {
	if !config.ValidRepo(repo) {
		return errors.New("the repository must look like owner/name")
	}
	unlock, err := lock.Take(context.Background(), filepath.Dir(s.Paths.State), updateWait)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := config.Load(s.Paths.Config)
	if err != nil {
		return err
	}
	if !root.Sync.IsZero() {
		return errors.New("a sync is set up already")
	}
	root.Sync = config.Sync{Repo: repo}
	return config.Save(s.Paths.Config, root)
}
