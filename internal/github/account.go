package github

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// Account is who the token belongs to, and what it may do.
type Account struct {
	Login string
	// Scopes are the scopes of the token. Only the classic tokens (and the gh tool's) list them; a
	// fine-grained token or a GitHub App's does not, and then ScopesKnown is false and nothing can be said.
	Scopes      []string
	ScopesKnown bool
}

// Has reports whether the token has the scope (or one that includes it: "repo" holds
// "public_repo").
func (a Account) Has(scope string) bool {
	for _, s := range a.Scopes {
		if s == scope || (s == "repo" && scope == "public_repo") {
			return true
		}
	}
	return false
}

// Whoami asks GitHub who the token is. Without a token (or with one that is refused) it is an
// APIError with status 401.
func (c *Client) Whoami(ctx context.Context) (Account, error) {
	var h http.Header
	data, err := c.do(ctx, request{method: http.MethodGet, path: "user", accept: jsonAccept, limit: c.MaxJSON, timeout: c.Timeout, header: &h})
	if err != nil {
		return Account{}, err
	}
	var u struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(data, &u); err != nil {
		return Account{}, err
	}
	a := Account{Login: u.Login}
	// An empty list is no list: a GitHub App's token (and a fine-grained one) comes with the header
	// empty, and it does not mean the token can do nothing.
	for _, s := range strings.Split(h.Get("X-OAuth-Scopes"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			a.Scopes = append(a.Scopes, s)
		}
	}
	a.ScopesKnown = len(a.Scopes) > 0
	return a, nil
}

// CreateRepo makes a repository of the signed in user's own, with a first commit so that files
// can be written to it at once.
func (c *Client) CreateRepo(ctx context.Context, name, description string, private bool) error {
	_, err := c.Send(ctx, http.MethodPost, "user/repos", map[string]any{
		"name": name, "description": description, "private": private, "auto_init": true})
	return err
}
