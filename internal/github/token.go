package github

import (
	"context"
	"ghwow/internal/quiet"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// TokenSource gives the token to send with a request. "" means "go without one": public data
// can be read anonymously, at a much lower rate limit.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// EnvToken reads GITHUB_TOKEN, then GH_TOKEN (the two the gh tool honours as well).
type EnvToken struct{}

// Token implements TokenSource.
func (EnvToken) Token(context.Context) (string, error) {
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v, nil
		}
	}
	return "", nil
}

// GhToken borrows the login of the gh tool by asking `gh auth token` once. `gh auth status`
// would check the token against GitHub's servers on every start; this only reads it locally.
// A missing gh, or nobody logged in, is not an error: there is just no token.
type GhToken struct {
	// Run returns the output of `gh auth token`; nil runs the real thing.
	Run func(ctx context.Context) ([]byte, error)

	mu   sync.Mutex
	done bool
	tok  string
}

// Forget makes the next Token ask gh again: after a login the token that was read before (none) is
// stale.
func (g *GhToken) Forget() {
	g.mu.Lock()
	g.done, g.tok = false, ""
	g.mu.Unlock()
}

// Token implements TokenSource.
func (g *GhToken) Token(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.done {
		run := g.Run
		if run == nil {
			run = runGh
		}
		if out, err := run(ctx); err == nil {
			g.tok = strings.TrimSpace(string(out))
		}
		g.done = true
	}
	return g.tok, nil
}

func runGh(ctx context.Context) ([]byte, error) {
	path, err := exec.LookPath("gh")
	if err != nil {
		return nil, err
	}
	return quiet.CommandContext(ctx, path, "auth", "token").Output()
}

type chain []TokenSource

// Chain tries the sources in order and uses the first token it gets.
func Chain(sources ...TokenSource) TokenSource { return chain(sources) }

func (c chain) Token(ctx context.Context) (string, error) {
	for _, s := range c {
		tok, err := s.Token(ctx)
		if err != nil {
			return "", err
		}
		if tok != "" {
			return tok, nil
		}
	}
	return "", nil
}

// Source says where a token comes from, for `ghwow auth status`.
type Source string

// The places a token can come from.
const (
	FromNone  Source = ""
	FromEnv   Source = "GITHUB_TOKEN"
	FromGh    Source = "gh"
	FromLogin Source = "ghwow auth login"
)

// Where reports the first source that has a token. login may be nil.
func Where(ctx context.Context, gh *GhToken, login *Login) (Source, error) {
	for _, s := range []struct {
		src Source
		ts  TokenSource
	}{{FromEnv, EnvToken{}}, {FromGh, gh}, {FromLogin, login}} {
		if s.ts == nil || isNil(s.ts) {
			continue
		}
		tok, err := s.ts.Token(ctx)
		if err != nil {
			return FromNone, err
		}
		if tok != "" {
			return s.src, nil
		}
	}
	return FromNone, nil
}

func isNil(ts TokenSource) bool {
	switch v := ts.(type) {
	case *GhToken:
		return v == nil
	case *Login:
		return v == nil
	}
	return false
}
