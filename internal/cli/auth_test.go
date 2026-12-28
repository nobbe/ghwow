package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ghwow/internal/github"
)

// fakeLoginServer answers the device flow: a code, and approval at once.
func fakeLoginServer(t *testing.T, refuse bool) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/device/code":
			io.WriteString(w, `{"device_code":"d","user_code":"AB12-CD34","verification_uri":"https://github.com/login/device","interval":1,"expires_in":60}`)
		default:
			if refuse {
				io.WriteString(w, `{"error":"access_denied"}`)
				return
			}
			io.WriteString(w, `{"access_token":"tok"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (w *world) withLogin(srv *httptest.Server) *github.Login {
	l := &github.Login{Path: filepath.Join(w.dir, "auth.json"), Base: srv.URL, Sleep: func(context.Context, time.Duration) error { return nil }}
	w.app.Login = l
	return l
}

func TestAuthLoginShowsTheCodeAndSavesTheLogin(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	l := w.withLogin(fakeLoginServer(t, false))
	w.app.Access = func(context.Context) string { return "gh" }
	w.must("auth", "login")
	contains(t, w.out.String(), "https://github.com/login/device", "AB12-CD34", "Logged in", "uses gh first")
	if tok, _ := l.Token(context.Background()); tok != "tok" {
		t.Errorf("the token was not saved: %q", tok)
	}
	lacks(t, w.out.String(), "tok\n")

	// when ghwow's login is the one in use there is nothing to note
	w.app.Access = func(context.Context) string { return string(github.FromLogin) }
	w.must("auth", "login", "--client-id", "Iv1.other")
	lacks(t, w.out.String(), "uses")
}

func TestAuthLoginFailures(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	w.withLogin(fakeLoginServer(t, true))
	if code := w.run("auth", "login"); code != 1 || !strings.Contains(w.errW.String(), "login failed") {
		t.Errorf("refused: exit %d %s", code, w.errW)
	}
	if code := w.run("auth", "login", "--nonsense"); code != 2 {
		t.Errorf("bad flag: exit %d", code)
	}
}

func TestAuthStatusAndLogout(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	l := w.withLogin(fakeLoginServer(t, false))
	w.app.Access = func(context.Context) string { return "gh" }
	w.app.Who = func(context.Context) (github.Account, error) {
		return github.Account{Login: "me", ScopesKnown: true, Scopes: []string{"repo", "gist"}}, nil
	}
	w.must("auth", "status")
	contains(t, w.out.String(), "token in use: gh", "GitHub account: me (permissions: repo, gist)", "ghwow's own login: none")

	w.must("auth", "login")
	w.must("auth", "status")
	contains(t, w.out.String(), "ghwow's own login: saved in "+l.Path)

	w.app.Who = func(context.Context) (github.Account, error) { return github.Account{Login: "app"}, nil }
	w.must("auth", "status")
	contains(t, w.out.String(), "GitHub account: app\n")
	w.app.Who = func(context.Context) (github.Account, error) { return github.Account{}, errors.New("401\nmore") }
	w.must("auth", "status")
	contains(t, w.out.String(), "not known (401)")
	lacks(t, w.out.String(), "more")
	w.app.Who, w.app.Access = nil, nil
	w.must("auth", "status")
	contains(t, w.out.String(), "no token, public data only")

	w.must("auth", "logout")
	contains(t, w.out.String(), "Removed the saved login", revokeURL)
	w.must("auth", "logout")
	contains(t, w.out.String(), "no saved login")
}

func TestAuthUsage(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	if code := w.run("auth", "status"); code == 0 || !strings.Contains(w.errW.String(), "not available") {
		t.Errorf("no login in this build: %d %s", code, w.errW)
	}
	w.withLogin(fakeLoginServer(t, false))
	for _, args := range [][]string{{"auth"}, {"auth", "nonsense"}} {
		if code := w.run(args...); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code := w.run("auth", "logout"); code != 0 {
		t.Errorf("logout: %d", code)
	}
	// a login file that cannot be removed is reported
	folder := filepath.Join(w.dir, "notafile")
	os.MkdirAll(filepath.Join(folder, "inner"), 0o755) // a folder with something in it cannot be removed as a file
	w.app.Login = &github.Login{Path: folder}
	if code := w.run("auth", "logout"); code != 1 {
		t.Errorf("logout of a folder: exit %d", code)
	}
}

func TestJoinOr(t *testing.T) {
	if joinOr(nil, "none") != "none" || joinOr([]string{"a"}, "x") != "a" || joinOr([]string{"a", "b"}, "x") != "a, b" {
		t.Error("joinOr")
	}
}
