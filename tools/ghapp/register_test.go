package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestManifestAsksForTheLeastTheSyncNeeds(t *testing.T) {
	b, err := manifest(Options{Name: "x", Homepage: "https://h"}, "http://127.0.0.1:1/callback")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Name        string
		RedirectURL string `json:"redirect_url"`
		Public      bool
		Perms       map[string]string `json:"default_permissions"`
	}
	json.Unmarshal(b, &m)
	if m.Name != "x" || !strings.HasPrefix(m.RedirectURL, "http://127.0.0.1:") || len(m.Perms) != 2 || m.Perms["contents"] != "write" || m.Perms["metadata"] != "read" {
		t.Fatalf("%s", b)
	}
	if strings.Contains(string(b), "hook_attributes") || strings.Contains(string(b), "starring") {
		t.Errorf("more than asked for: %s", b)
	}
	b, _ = manifest(Options{CreateRepos: true}, "r")
	if !strings.Contains(string(b), `"administration":"write"`) {
		t.Errorf("repository creation was asked for and not added: %s", b)
	}
	b, _ = manifest(Options{Starring: true}, "r")
	if !strings.Contains(string(b), `"starring":"write"`) {
		t.Errorf("starring was asked for and not added: %s", b)
	}
}

func TestFormPageEscapesTheManifest(t *testing.T) {
	p, err := formPage("https://github.com/settings/apps/new?state=s", []byte(`{"name":"a\"><script>"}`))
	if err != nil || strings.Contains(string(p), "<script>") || !strings.Contains(string(p), `name="manifest"`) {
		t.Fatalf("%v %s", err, p)
	}
}

// fakeGitHub answers the conversion like GitHub does, secrets included.
func fakeGitHub(t *testing.T, status int) (*httptest.Server, *string) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.Method + " " + r.URL.Path
		w.WriteHeader(status)
		io.WriteString(w, `{"id":7,"slug":"ghwow","name":"ghwow","html_url":"https://github.com/apps/ghwow","client_id":"Iv1.abc","owner":{"login":"nobbe"},"client_secret":"SECRET","pem":"PRIVATE KEY","webhook_secret":"W"}`)
	}))
	t.Cleanup(srv.Close)
	return srv, &path
}

func TestConvertKeepsOnlyTheClientIDAndNames(t *testing.T) {
	srv, path := fakeGitHub(t, 201)
	c, err := convert(context.Background(), http.DefaultClient, srv.URL, "a/b c")
	if err != nil || c.ClientID != "Iv1.abc" || c.Slug != "ghwow" || *path != "POST /app-manifests/a/b c/conversions" {
		t.Fatalf("%+v %v %s", c, err, *path)
	}
	if s := strings.Join([]string{c.Name, c.Slug, c.HTMLURL, c.ClientID}, " "); strings.Contains(s, "SECRET") || strings.Contains(s, "PRIVATE") {
		t.Errorf("a secret was kept: %s", s)
	}
}

func TestConvertFailures(t *testing.T) {
	srv, _ := fakeGitHub(t, 422)
	if _, err := convert(context.Background(), http.DefaultClient, srv.URL, "c"); err == nil || !strings.Contains(err.Error(), "422") {
		t.Fatal(err)
	}
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201); io.WriteString(w, `{}`) }))
	defer empty.Close()
	if _, err := convert(context.Background(), http.DefaultClient, empty.URL, "c"); err == nil {
		t.Fatal("an answer without a client id was accepted")
	}
	if _, err := convert(context.Background(), http.DefaultClient, "http://127.0.0.1:1", "c"); err == nil {
		t.Fatal("an unreachable GitHub was accepted")
	}
	if _, err := convert(context.Background(), http.DefaultClient, "://bad", "c"); err == nil {
		t.Fatal("a bad address was accepted")
	}
}

func listener(t *testing.T) net.Listener {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

// browser is a client that keeps cookies, like a browser.
func browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func stateOf(page string) string {
	state := page[strings.Index(page, "state=")+6:]
	return state[:strings.Index(state, `"`)]
}

func get(t *testing.T, c *http.Client, u string) (int, string) {
	r, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func TestRegisterFlow(t *testing.T) {
	srv, _ := fakeGitHub(t, 201)
	ln := listener(t)
	var out bytes.Buffer
	opened := make(chan string, 1)
	type result struct {
		c   Created
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := register(context.Background(), Options{Name: "ghwow", Homepage: "https://h", API: srv.URL, Org: "an org"}, ln, func(u string) { opened <- u }, &out)
		done <- result{c, err}
	}()
	start := <-opened
	base := "http://" + ln.Addr().String()
	if !strings.HasPrefix(start, base+"/start/") || len(start) < len(base)+len("/start/")+32 {
		t.Fatalf("the address to open is guessable: %s", start)
	}
	// nothing else serves the page, and nothing is served to a name that only points here
	if code, _ := get(t, browser(), base+"/"); code != 404 {
		t.Errorf("/ answered %d", code)
	}
	req, _ := http.NewRequest("GET", start, nil)
	req.Host = "evil.example"
	if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("a request for another host was served: %v %v", err, r)
	}
	// the page the browser opens posts the manifest to GitHub, with the state
	b := browser()
	code, s := get(t, b, start)
	if code != 200 || !strings.Contains(s, "https://github.com/organizations/an%20org/settings/apps/new?state=") {
		t.Fatalf("form: %d %s", code, s)
	}
	state := stateOf(s)
	// a callback that is not ours is refused, and does not end the flow: wrong state, no code, no
	// state, and the right state from somebody who never opened the page (no cookie)
	for _, q := range []string{"callback?code=c&state=wrong", "callback?state=" + state, "callback"} {
		if code, _ := get(t, b, base+"/"+q); code != 400 {
			t.Errorf("%s answered %d", q, code)
		}
	}
	if code, _ := get(t, browser(), base+"/callback?code=c&state="+state); code != 400 {
		t.Errorf("a callback without the cookie answered %d", code)
	}
	select {
	case r := <-done:
		t.Fatalf("ended early: %+v", r)
	default:
	}
	if code, _ := get(t, b, base+"/callback?code=c&state="+state); code != 200 {
		t.Fatalf("the real callback answered %d", code)
	}
	r := <-done
	if r.err != nil || r.c.ClientID != "Iv1.abc" || r.c.Owner.Login != "nobbe" {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(out.String(), start) {
		t.Errorf("the address was not printed: %s", out.String())
	}
}

func TestRegisterFailsWhenGitHubRefusesAndWhenNobodyComes(t *testing.T) {
	srv, _ := fakeGitHub(t, 404)
	ln := listener(t)
	opened := make(chan string, 1)
	errc := make(chan error, 1)
	go func() {
		_, err := register(context.Background(), Options{API: srv.URL}, ln, func(u string) { opened <- u }, io.Discard)
		errc <- err
	}()
	start := <-opened
	b := browser()
	_, s := get(t, b, start)
	get(t, b, "http://"+ln.Addr().String()+"/callback?code=c&state="+stateOf(s))
	if err := <-errc; err == nil {
		t.Fatal("a refusal from GitHub was not reported")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := register(ctx, Options{}, listener(t), nil, io.Discard); err == nil {
		t.Fatal("waiting without end")
	}
}

func TestNextSaysWhatIsLeft(t *testing.T) {
	c := Created{Name: "ghwow", Slug: "ghwow-app", ClientID: "Iv1.abc"}
	c.Owner.Login = "nobbe"
	s := next(c, Options{})
	for _, want := range []string{"nobbe", "Iv1.abc", "Enable Device Flow", "DeviceClientID", "https://github.com/apps/ghwow-app/installations/new", "settings/apps/ghwow-app"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
}
