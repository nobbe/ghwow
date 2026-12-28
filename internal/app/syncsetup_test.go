package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/github"
)

func TestSuggestSyncNamesARepositoryUnderTheLoggedInAccount(t *testing.T) {
	f := &fakeAccess{acct: github.Account{Login: "me"}}
	got := syncService(t, "", f).SuggestSync(context.Background())
	if got.Account != "me" || got.Repo != "me/ghwow-config" {
		t.Fatalf("%+v", got)
	}
}

func TestSuggestSyncWithoutALoginOffersToLogIn(t *testing.T) {
	s := syncService(t, "", &fakeAccess{whoErr: apiErr(http.StatusUnauthorized)})
	s.Login, s.CanLogin = func(context.Context, bool, func(LoginCode)) error { return nil }, func() bool { return true }
	if got := s.SuggestSync(context.Background()); got.Account != "" || !got.CanLogin || !strings.Contains(got.Message, "Log in to GitHub") {
		t.Fatalf("%+v", got)
	}
	s.CanLogin = func() bool { return false }
	if got := s.SuggestSync(context.Background()); got.CanLogin || !strings.Contains(got.Message, "Install the gh tool") {
		t.Fatalf("no way to log in: %+v", got)
	}
}

func TestSuggestSyncWithNoTokenAtAllDoesNotAskGitHub(t *testing.T) {
	f := &fakeAccess{whoErr: errors.New("must not be asked")}
	s := syncService(t, "", f)
	s.Whence = func(context.Context) string { return "" }
	s.Login, s.CanLogin = func(context.Context, bool, func(LoginCode)) error { return nil }, func() bool { return true }
	if got := s.SuggestSync(context.Background()); got.Account != "" || !got.CanLogin || !strings.Contains(got.Message, "Log in to GitHub") {
		t.Fatalf("%+v", got)
	}
	s.Whence = func(context.Context) string { return "gh" }
	if got := s.SuggestSync(context.Background()); !strings.Contains(got.Message, "must not be asked") {
		t.Errorf("a token that is there is used: %+v", got)
	}
}

func TestSuggestSyncWhenGitHubCannotBeReached(t *testing.T) {
	if got := syncService(t, "", &fakeAccess{whoErr: errors.New("offline")}).SuggestSync(context.Background()); got.Account != "" || !strings.Contains(got.Message, "offline") {
		t.Fatalf("%+v", got)
	}
	if got := syncService(t, "", nil).SuggestSync(context.Background()); got.Message == "" {
		t.Fatalf("%+v", got)
	}
}

func TestSetupSyncSavesTheChoiceAndMakesTheRepository(t *testing.T) {
	f := &fakeAccess{acct: github.Account{Login: "me", ScopesKnown: true, Scopes: []string{"repo"}}, repoErr: apiErr(http.StatusNotFound)}
	s := syncService(t, "", f)
	// the first look finds no repository; once it is made, it is there, private and writable
	asked := 0
	g := &madeLater{fakeAccess: f, made: func() bool { asked++; return len(f.created) > 0 }}
	s.Access = g
	c, err := s.SetupSync(context.Background(), "me/ghwow-config")
	if err != nil || c.State != SyncReady || len(f.created) != 1 || f.created[0] != "ghwow-config" {
		t.Fatalf("%+v %v %v", c, err, f.created)
	}
	root, _ := config.Load(s.Paths.Config)
	if root.Sync.Repo != "me/ghwow-config" {
		t.Errorf("%+v", root.Sync)
	}
}

// madeLater is GitHub where the repository is there once it has been created.
type madeLater struct {
	*fakeAccess
	made func() bool
}

func (m *madeLater) GetRepo(context.Context, string) (github.Repo, error) {
	if !m.made() {
		return github.Repo{}, apiErr(http.StatusNotFound)
	}
	r := github.Repo{Private: true}
	r.Permissions.Push = true
	return r, nil
}

func TestSetupSyncLeavesWhatItCannotDoToTheCheck(t *testing.T) {
	// the login is the app's: it cannot create the repository, and has to be installed on it
	f := &fakeAccess{acct: github.Account{Login: "me"}, repoErr: apiErr(http.StatusNotFound)}
	s := syncService(t, "", f)
	s.Whence = func(context.Context) string { return string(github.FromLogin) }
	c, err := s.SetupSync(context.Background(), "me/ghwow-config")
	if err != nil || c.State != SyncNoRepo || c.InstallURL == "" || len(f.created) != 0 {
		t.Fatalf("%+v %v %v", c, err, f.created)
	}
	// somebody else's repository is not made
	s2 := syncService(t, "", &fakeAccess{acct: github.Account{Login: "me"}, repoErr: apiErr(http.StatusNotFound)})
	if c, err := s2.SetupSync(context.Background(), "other/cfg"); err != nil || c.State != SyncNoRepo || c.CanCreate {
		t.Fatalf("%+v %v", c, err)
	}
	// a repository that cannot be made says why
	bad := &fakeAccess{acct: github.Account{Login: "me"}, repoErr: apiErr(http.StatusNotFound), makeErr: errors.New("no")}
	if _, err := syncService(t, "", bad).SetupSync(context.Background(), "me/ghwow-config"); err == nil {
		t.Error("a failed creation was reported as done")
	}
}

func TestSetSyncRepoChecksAndDoesNotReplace(t *testing.T) {
	s := syncService(t, "", &fakeAccess{})
	for _, bad := range []string{"", "nope", "a/b/c", "../x"} {
		if err := s.SetSyncRepo(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if err := s.SetSyncRepo("me/cfg"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSyncRepo("me/other"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("a sync that is set up was replaced: %v", err)
	}
	s.Paths.Config = s.Paths.Config + ".missing"
	if _, err := s.SetupSync(context.Background(), "me/cfg"); err == nil {
		t.Error("a missing config was accepted")
	}
}
