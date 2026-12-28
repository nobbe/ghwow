package app

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"ghwow/internal/config"
	"ghwow/internal/github"
)

type fakeAccess struct {
	acct    github.Account
	whoErr  error
	repo    github.Repo
	repoErr error
	created []string
	makeErr error
}

func (f *fakeAccess) Whoami(context.Context) (github.Account, error) { return f.acct, f.whoErr }
func (f *fakeAccess) GetRepo(context.Context, string) (github.Repo, error) {
	return f.repo, f.repoErr
}
func (f *fakeAccess) CreateRepo(_ context.Context, name, _ string, private bool) error {
	if !private {
		return errors.New("asked for a public one")
	}
	f.created = append(f.created, name)
	return f.makeErr
}

func apiErr(status int) error { return &github.APIError{Path: "x", Status: status} }

func syncService(t *testing.T, sync string, a Access) *Service {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "addons.toml")
	root := &config.Root{Prefixes: []*config.Prefix{{Name: "p", Clients: []*config.Client{{Name: "c", AddonsDir: "/x"}}}}}
	switch {
	case strings.HasPrefix(sync, "/"):
		root.Sync = config.Sync{Dir: sync}
	case sync != "":
		root.Sync = config.Sync{Repo: sync}
	}
	if err := config.Save(cfg, root); err != nil {
		t.Fatal(err)
	}
	return &Service{Paths: config.Paths{Config: cfg, State: filepath.Join(dir, "state.json")}, Access: a}
}

func TestCheckSyncReady(t *testing.T) {
	f := &fakeAccess{acct: github.Account{Login: "me", ScopesKnown: true, Scopes: []string{"repo"}}}
	f.repo.Private, f.repo.Permissions.Push = true, true
	c := syncService(t, "me/cfg", f).CheckSync(context.Background())
	if c.State != SyncReady || c.Problem() || !strings.Contains(c.Message, "me") {
		t.Fatalf("%+v", c)
	}
}

func TestCheckSyncWithoutLoginOffersTheLogin(t *testing.T) {
	s := syncService(t, "me/cfg", &fakeAccess{whoErr: apiErr(http.StatusUnauthorized)})
	s.Login = func(context.Context, bool, func(LoginCode)) error { return nil }
	can := false
	s.CanLogin = func() bool { return can }
	c := s.CheckSync(context.Background())
	if c.State != SyncNoLogin || !c.Problem() || c.CanLogin || !strings.Contains(c.Message, "Install the gh tool") {
		t.Fatalf("no way to log in: %+v", c)
	}
	can = true
	if c = s.CheckSync(context.Background()); !c.CanLogin || strings.Contains(c.Message, "Install") {
		t.Fatalf("with a way: %+v", c)
	}
	s.Login = nil
	if c = s.CheckSync(context.Background()); c.CanLogin {
		t.Fatalf("no way to log in: %+v", c)
	}
}

func TestCheckSyncNeedsTheRepoScope(t *testing.T) {
	f := &fakeAccess{acct: github.Account{Login: "me", ScopesKnown: true, Scopes: []string{"gist"}}}
	s := syncService(t, "me/cfg", f)
	s.Login, s.CanLogin = func(context.Context, bool, func(LoginCode)) error { return nil }, func() bool { return true }
	s.Whence = func(context.Context) string { return "gh" }
	if c := s.CheckSync(context.Background()); c.State != SyncNeedsScope || !c.Refresh || !strings.Contains(c.Message, "repo") {
		t.Fatalf("%+v", c)
	}
	s.Whence = nil
	if c := s.CheckSync(context.Background()); c.Refresh {
		t.Fatalf("a login that is not gh's cannot be refreshed: %+v", c)
	}
}

func TestCheckSyncMissingRepo(t *testing.T) {
	f := &fakeAccess{acct: github.Account{Login: "Me"}, repoErr: apiErr(http.StatusNotFound)}
	if c := syncService(t, "me/cfg", f).CheckSync(context.Background()); c.State != SyncNoRepo || !c.CanCreate || !strings.Contains(c.NewRepoURL, "name=cfg") {
		t.Fatalf("own account: %+v", c)
	}
	if c := syncService(t, "other/cfg", f).CheckSync(context.Background()); c.State != SyncNoRepo || c.CanCreate {
		t.Fatalf("somebody else's: %+v", c)
	}
}

func TestCheckSyncCannotWriteOrIsPublic(t *testing.T) {
	f := &fakeAccess{acct: github.Account{Login: "me"}}
	f.repo.Private = true
	if c := syncService(t, "x/cfg", f).CheckSync(context.Background()); c.State != SyncNoWrite {
		t.Fatalf("%+v", c)
	}
	f.repo.Permissions.Push, f.repo.Private = true, false
	if c := syncService(t, "x/cfg", f).CheckSync(context.Background()); c.State != SyncPublic || !strings.Contains(c.Message, "private") {
		t.Fatalf("%+v", c)
	}
}

func TestCheckSyncOtherFailures(t *testing.T) {
	if c := syncService(t, "me/cfg", &fakeAccess{whoErr: errors.New("dial tcp: no route\nmore")}).CheckSync(context.Background()); c.State != SyncUnknown || strings.Contains(c.Message, "more") {
		t.Fatalf("offline: %+v", c)
	}
	if c := syncService(t, "me/cfg", &fakeAccess{repoErr: errors.New("boom")}).CheckSync(context.Background()); c.State != SyncUnknown || !strings.Contains(c.Message, "boom") {
		t.Fatalf("repo: %+v", c)
	}
	if c := syncService(t, "me/cfg", nil).CheckSync(context.Background()); c.State != SyncUnknown {
		t.Fatalf("no access: %+v", c)
	}
}

func TestCheckSyncWithoutGitHub(t *testing.T) {
	dir := t.TempDir()
	if c := syncService(t, dir, &fakeAccess{whoErr: errors.New("must not be asked")}).CheckSync(context.Background()); c.State != SyncFolder || c.Problem() {
		t.Fatalf("folder: %+v", c)
	}
	if c := syncService(t, "", nil).CheckSync(context.Background()); c.State != SyncNotSetUp || c.Problem() {
		t.Fatalf("none: %+v", c)
	}
	if c := (&Service{Paths: config.Paths{Config: filepath.Join(dir, "missing", "x.toml")}}).CheckSync(context.Background()); c.State != SyncUnknown && c.State != SyncNotSetUp {
		t.Fatalf("no config: %+v", c)
	}
}

func TestCreateSyncRepoOnlyWhereItIsMissingAndOwn(t *testing.T) {
	f := &fakeAccess{acct: github.Account{Login: "me"}, repoErr: apiErr(http.StatusNotFound)}
	if err := syncService(t, "me/cfg", f).CreateSyncRepo(context.Background()); err != nil || len(f.created) != 1 || f.created[0] != "cfg" {
		t.Fatalf("%v %v", err, f.created)
	}
	f.created = nil
	if err := syncService(t, "other/cfg", f).CreateSyncRepo(context.Background()); err == nil || len(f.created) != 0 {
		t.Fatalf("created somebody else's: %v %v", err, f.created)
	}
	f.makeErr = errors.New("denied")
	if err := syncService(t, "me/cfg", f).CreateSyncRepo(context.Background()); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatal(err)
	}
	f.repoErr = nil
	f.repo.Private, f.repo.Permissions.Push = true, true
	if err := syncService(t, "me/cfg", f).CreateSyncRepo(context.Background()); err == nil {
		t.Fatal("an existing repository was made again")
	}
}

func TestLoginGitHub(t *testing.T) {
	s := &Service{}
	if err := s.LoginGitHub(context.Background(), false, nil); err == nil {
		t.Fatal("no login available was accepted")
	}
	var refreshed bool
	s.Login = func(_ context.Context, refresh bool, show func(LoginCode)) error {
		refreshed = refresh
		show(LoginCode{Code: "AB12-CD34"})
		return errors.New("failed")
	}
	var got LoginCode
	if err := s.LoginGitHub(context.Background(), true, func(c LoginCode) { got = c }); err == nil || !refreshed || got.Code != "AB12-CD34" {
		t.Fatal(err, refreshed, got)
	}
}

func TestAppLoginThatCannotSeeTheRepoMayInstallTheAppOrCreateTheRepo(t *testing.T) {
	f := &fakeAccess{acct: github.Account{Login: "me"}, repoErr: apiErr(http.StatusNotFound)}
	s := syncService(t, "me/cfg", f)
	s.Whence = func(context.Context) string { return string(github.FromLogin) }
	c := s.CheckSync(context.Background())
	if c.State != SyncNoRepo || c.InstallURL != github.AppInstallURL || !c.CanCreate || !strings.Contains(c.Message, "Only select repositories") {
		t.Fatalf("%+v", c)
	}
	if c.NewRepoURL != "https://github.com/new?visibility=private&name=cfg" {
		t.Errorf("the page for a new repository: %q", c.NewRepoURL)
	}
	if c = syncService(t, "other/cfg", f).CheckSync(context.Background()); c.CanCreate || c.NewRepoURL != "" {
		t.Fatalf("somebody else's: %+v", c)
	}
	if err := s.CreateSyncRepo(context.Background()); err != nil || len(f.created) != 1 {
		t.Fatalf("%v %v", err, f.created)
	}
}

func TestAppThatMayNotCreateReposSaysWhatToDo(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		f := &fakeAccess{acct: github.Account{Login: "me"}, repoErr: apiErr(http.StatusNotFound), makeErr: apiErr(status)}
		s := syncService(t, "me/cfg", f)
		s.Whence = func(context.Context) string { return string(github.FromLogin) }
		if err := s.CreateSyncRepo(context.Background()); err == nil || !strings.Contains(err.Error(), "Administration") {
			t.Fatalf("%d: %v", status, err)
		}
	}
	// another failure, or another login, is not explained that way
	f := &fakeAccess{acct: github.Account{Login: "me"}, repoErr: apiErr(http.StatusNotFound), makeErr: apiErr(http.StatusUnprocessableEntity)}
	s := syncService(t, "me/cfg", f)
	s.Whence = func(context.Context) string { return string(github.FromLogin) }
	if err := s.CreateSyncRepo(context.Background()); err == nil || strings.Contains(err.Error(), "Administration") {
		t.Fatal(err)
	}
}
