package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEnvToken(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	if tok, _ := (EnvToken{}).Token(context.Background()); tok != "" {
		t.Fatalf("%q", tok)
	}
	t.Setenv("GH_TOKEN", " from-gh \n")
	if tok, _ := (EnvToken{}).Token(context.Background()); tok != "from-gh" {
		t.Fatalf("%q", tok)
	}
	t.Setenv("GITHUB_TOKEN", "first")
	if tok, _ := (EnvToken{}).Token(context.Background()); tok != "first" {
		t.Fatalf("GITHUB_TOKEN goes before GH_TOKEN: %q", tok)
	}
}

func TestGhTokenAsksOnce(t *testing.T) {
	calls := 0
	g := &GhToken{Run: func(context.Context) ([]byte, error) { calls++; return []byte("gho_abc\n"), nil }}
	for i := 0; i < 3; i++ {
		if tok, err := g.Token(context.Background()); err != nil || tok != "gho_abc" {
			t.Fatalf("%q %v", tok, err)
		}
	}
	if calls != 1 {
		t.Fatalf("asked %d times", calls)
	}
	bad := &GhToken{Run: func(context.Context) ([]byte, error) { return nil, errors.New("not logged in") }}
	if tok, err := bad.Token(context.Background()); err != nil || tok != "" {
		t.Fatalf("a gh that is not logged in is no token and no error: %q %v", tok, err)
	}
}

func TestRealGhIsRunWithAuthToken(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$1 $2\" = \"auth token\" ] && echo gho_fake && exit 0\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if tok, _ := (&GhToken{}).Token(context.Background()); tok != "gho_fake" {
		t.Fatalf("%q", tok)
	}
	t.Setenv("PATH", t.TempDir()) // no gh at all
	if tok, err := (&GhToken{}).Token(context.Background()); err != nil || tok != "" {
		t.Fatalf("%q %v", tok, err)
	}
}

func TestChainAndWhere(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	ctx := context.Background()
	gh := &GhToken{Run: func(context.Context) ([]byte, error) { return []byte("gho_x"), nil }}
	login := &Login{Path: filepath.Join(t.TempDir(), "auth.json")}
	if tok, _ := Chain(EnvToken{}, gh, login).Token(ctx); tok != "gho_x" {
		t.Fatalf("%q", tok)
	}
	if src, err := Where(ctx, gh, login); err != nil || src != FromGh {
		t.Fatalf("%q %v", src, err)
	}
	t.Setenv("GITHUB_TOKEN", "env")
	if src, _ := Where(ctx, gh, login); src != FromEnv {
		t.Fatalf("%q", src)
	}
	t.Setenv("GITHUB_TOKEN", "")
	none := &GhToken{Run: func(context.Context) ([]byte, error) { return nil, errors.New("x") }}
	if src, _ := Where(ctx, none, login); src != FromNone {
		t.Fatalf("%q", src)
	}
	if err := os.WriteFile(login.Path, []byte(`{"client_id":"c","access_token":"saved"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if src, _ := Where(ctx, none, login); src != FromLogin {
		t.Fatalf("%q", src)
	}
	if src, err := Where(ctx, nil, nil); err != nil || src != FromNone {
		t.Fatalf("nil sources are skipped: %q %v", src, err)
	}
	if _, err := Chain(failing{}, EnvToken{}).Token(ctx); err == nil {
		t.Fatal("a failing source stops the chain")
	}
}

func TestGhTokenForgetAsksAgain(t *testing.T) {
	n := 0
	g := &GhToken{Run: func(context.Context) ([]byte, error) {
		n++
		if n == 1 {
			return nil, errors.New("not logged in")
		}
		return []byte("tok\n"), nil
	}}
	if tok, _ := g.Token(context.Background()); tok != "" {
		t.Fatal(tok)
	}
	if tok, _ := g.Token(context.Background()); tok != "" || n != 1 {
		t.Fatal("asked again without being told to")
	}
	g.Forget()
	if tok, _ := g.Token(context.Background()); tok != "tok" {
		t.Fatal(tok)
	}
}
