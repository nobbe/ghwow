package github

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func answering(t *testing.T, h http.HandlerFunc) *Client {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(nil)
	c.BaseURL = srv.URL
	return c
}

func TestWhoamiReadsTheScopes(t *testing.T) {
	c := answering(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-OAuth-Scopes", "gist, read:org, repo")
		io.WriteString(w, `{"login":"nobbe"}`)
	})
	a, err := c.Whoami(context.Background())
	if err != nil || a.Login != "nobbe" || !a.ScopesKnown || !a.Has("repo") || !a.Has("public_repo") || a.Has("workflow") {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestWhoamiWithAFineGrainedTokenKnowsNoScopes(t *testing.T) {
	c := answering(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"login":"x"}`) })
	a, err := c.Whoami(context.Background())
	if err != nil || a.ScopesKnown {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestWhoamiWithAnEmptyScopeListKnowsNothing(t *testing.T) {
	c := answering(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-OAuth-Scopes", "")
		io.WriteString(w, `{"login":"x"}`)
	})
	a, _ := c.Whoami(context.Background())
	if a.ScopesKnown || len(a.Scopes) != 0 {
		t.Fatalf("%+v", a)
	}
}

func TestWhoamiRefused(t *testing.T) {
	c := answering(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"message":"Bad credentials"}`, 401) })
	_, err := c.Whoami(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal(err)
	}
}

func TestWhoamiGarbage(t *testing.T) {
	c := answering(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `nope`) })
	if _, err := c.Whoami(context.Background()); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestCreateRepoAsksForAPrivateOneWithAFirstCommit(t *testing.T) {
	var got string
	c := answering(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + string(b)
		w.WriteHeader(201)
		io.WriteString(w, `{}`)
	})
	if err := c.CreateRepo(context.Background(), "ghwow-config", "d", true); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"POST /user/repos", `"private":true`, `"auto_init":true`, `"name":"ghwow-config"`} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}

func TestRepoSaysWhetherItIsPrivateAndWritable(t *testing.T) {
	c := answering(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"full_name":"a/b","private":true,"permissions":{"push":true}}`)
	})
	r, err := c.GetRepo(context.Background(), "a/b")
	if err != nil || !r.Private || !r.Permissions.Push {
		t.Fatalf("%+v %v", r, err)
	}
}
