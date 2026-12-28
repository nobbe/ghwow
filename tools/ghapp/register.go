// Command ghapp registers ghwow's GitHub App from a manifest: it opens your browser at a page that
// sends the manifest to GitHub, you confirm the app there, GitHub sends you back to this program on
// 127.0.0.1, and it trades the code for the app's client id. The client id is all ghwow needs for
// the login in the browser (the device flow); it is printed, and the secrets that GitHub hands out
// with it (the client secret, the private key, the webhook secret) are never read or kept.
//
// It is for the maintainer, once. Nobody who only uses ghwow runs it.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Options say what to register.
type Options struct {
	Name     string // the name of the app, which must be unique on GitHub
	Homepage string
	Org      string // register it for an organization instead of the logged in user
	Starring bool   // also ask for the permission to star repositories for the user (see the README)
	// CreateRepos also asks for Administration (write), which is what lets the app create the sync
	// repository for the user; it is a strong permission, on the repositories the app is installed on.
	CreateRepos bool
	// GitHub and API are where the pages and the API are; "" is the real GitHub.
	GitHub, API string
	// Addr is where to listen for GitHub's answer; "" is a free port on 127.0.0.1.
	Addr string
}

func (o Options) github() string {
	if o.GitHub != "" {
		return o.GitHub
	}
	return "https://github.com"
}

func (o Options) api() string {
	if o.API != "" {
		return o.API
	}
	return "https://api.github.com"
}

// manifest is the app as GitHub's manifest flow wants it described. It asks for the least that the
// sync needs (and, if told to, the permission to create the repository): read and write of the contents of the repositories the app is installed on, and the
// metadata that every app can read.
func manifest(o Options, redirect string) ([]byte, error) {
	perms := map[string]string{"contents": "write", "metadata": "read"}
	if o.Starring {
		perms["starring"] = "write"
	}
	if o.CreateRepos {
		perms["administration"] = "write"
	}
	return json.Marshal(map[string]any{
		"name":                o.Name,
		"url":                 o.Homepage,
		"description":         "Installs and updates World of Warcraft addons from GitHub and keeps them in sync between computers.",
		"redirect_url":        redirect,
		"public":              true,
		"default_permissions": perms,
	})
}

var formTemplate = template.Must(template.New("form").Parse(`<!doctype html>
<meta charset="utf-8"><title>Register the ghwow GitHub App</title>
<body onload="document.forms[0].submit()" style="font-family:sans-serif">
<p>Sending the app to GitHub ... If nothing happens, press the button.</p>
<form method="post" action="{{.Action}}">
<input type="hidden" name="manifest" value="{{.Manifest}}">
<button>Continue to GitHub</button>
</form>`))

// formPage is the page that posts the manifest to GitHub (the manifest flow needs a POST).
func formPage(action string, manifestJSON []byte) ([]byte, error) {
	var b strings.Builder
	err := formTemplate.Execute(&b, map[string]string{"Action": action, "Manifest": string(manifestJSON)})
	return []byte(b.String()), err
}

// Created is what is kept of the new app. The secrets in GitHub's answer are not decoded at all.
type Created struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	HTMLURL  string `json:"html_url"`
	ClientID string `json:"client_id"`
	Owner    struct {
		Login string `json:"login"`
	} `json:"owner"`
}

// convert trades the code that GitHub sent back for the app.
func convert(ctx context.Context, hc *http.Client, api, code string) (Created, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api+"/app-manifests/"+url.PathEscape(code)+"/conversions", nil)
	if err != nil {
		return Created{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ghwow-ghapp")
	resp, err := hc.Do(req)
	if err != nil {
		return Created{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusCreated {
		return Created{}, fmt.Errorf("GitHub did not create the app: HTTP %d %s", resp.StatusCode, firstLine(string(body)))
	}
	var c Created
	if err := json.Unmarshal(body, &c); err != nil || c.ClientID == "" {
		return Created{}, errors.New("GitHub's answer had no client id")
	}
	return c, nil
}

func firstLine(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return first
}

func newState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// register runs the flow on ln (127.0.0.1) and returns the app. open is told the address of the
// page to open in the browser; it may be nil (the address is printed anyway).
func register(ctx context.Context, o Options, ln net.Listener, open func(url string), out io.Writer) (Created, error) {
	state, err := newState()
	if err != nil {
		return Created{}, err
	}
	// The page that holds the state is only at an address nobody can guess, and only the browser
	// that opened it (it gets a cookie there) can answer: another web page, even one that reaches
	// 127.0.0.1 through DNS tricks, can neither read the state nor use the callback.
	token, err := newState()
	if err != nil {
		return Created{}, err
	}
	secret, err := newState()
	if err != nil {
		return Created{}, err
	}
	host := ln.Addr().String()
	base := "http://" + host
	startPath := "/start/" + token
	m, err := manifest(o, base+"/callback")
	if err != nil {
		return Created{}, err
	}
	newApp := o.github() + "/settings/apps/new"
	if o.Org != "" {
		newApp = o.github() + "/organizations/" + url.PathEscape(o.Org) + "/settings/apps/new"
	}
	page, err := formPage(newApp+"?state="+state, m)
	if err != nil {
		return Created{}, err
	}
	got := make(chan Created, 1)
	failed := make(chan error, 1)
	mux := http.NewServeMux()
	mux.HandleFunc(startPath, func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "ghwow-ghapp", Value: secret, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(page)
	})
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("ghwow-ghapp")
		if err != nil || cookie.Value != secret || r.URL.Query().Get("state") != state || r.URL.Query().Get("code") == "" {
			http.Error(w, "this is not the answer to the registration that was started", http.StatusBadRequest)
			return
		}
		c, err := convert(r.Context(), http.DefaultClient, o.api(), r.URL.Query().Get("code"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			failed <- err
			return
		}
		fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><p>The app %s is registered. You can close this page and go back to the terminal.", template.HTMLEscapeString(c.Name))
		got <- c
	})
	// only requests that were really sent to this address (not to a name that points here)
	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "wrong host", http.StatusMisdirectedRequest)
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: guarded, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	start := base + startPath
	fmt.Fprintf(out, "Open %s in your browser (it should open by itself), and confirm the app on GitHub.\n", start)
	if open != nil {
		open(start)
	}
	select {
	case c := <-got:
		return c, nil
	case err := <-failed:
		return Created{}, err
	case <-ctx.Done():
		return Created{}, fmt.Errorf("gave up waiting for the confirmation on GitHub: %w", ctx.Err())
	}
}

// next says what is left to do by hand.
func next(c Created, o Options) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nThe GitHub App %q is registered.\n  owner:     %s (check that this is you)\n  client id: %s\n  settings:  %s\n\n", c.Name, c.Owner.Login, c.ClientID, o.github()+"/settings/apps/"+c.Slug)
	b.WriteString("What is left:\n")
	b.WriteString("  1. Open the settings page above and tick \"Enable Device Flow\" (the manifest cannot do it).\n")
	b.WriteString("  2. On the same page, under \"Private keys\" and \"Client secrets\": ghwow uses neither, and\n     they were not kept; delete any that you do not want to exist.\n")
	fmt.Fprintf(&b, "  3. Put the client id in DeviceClientID (internal/github/auth.go).\n")
	fmt.Fprintf(&b, "  4. Install the app on the sync repository (only on that one):\n     %s/apps/%s/installations/new\n", o.github(), c.Slug)
	return b.String()
}
