package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"ghwow/internal/progress"
)

type fixed string

func (f fixed) Token(context.Context) (string, error) { return string(f), nil }

type failing struct{}

func (failing) Token(context.Context) (string, error) { return "", errors.New("no token for you") }

func serve(t *testing.T, h http.HandlerFunc, tok string) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(fixed(tok))
	c.BaseURL = srv.URL
	return c, srv
}

func TestGetSendsTheRightHeaders(t *testing.T) {
	var got *http.Request
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		io.WriteString(w, `{"ok":true}`)
	}, "tok123")
	data, err := c.Get(context.Background(), "/repos/o/n")
	if err != nil || string(data) != `{"ok":true}` {
		t.Fatalf("%s %v", data, err)
	}
	if got.URL.Path != "/repos/o/n" || got.Header.Get("Authorization") != "Bearer tok123" ||
		got.Header.Get("User-Agent") != "ghwow" || got.Header.Get("Accept") != "application/vnd.github+json" {
		t.Fatalf("request: %v %v", got.URL, got.Header)
	}
}

func TestAnonymousHasNoAuthorization(t *testing.T) {
	var auth []string
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) { auth = r.Header.Values("Authorization") }, "")
	if _, err := c.Get(context.Background(), "x"); err != nil || len(auth) != 0 {
		t.Fatalf("%v %v", auth, err)
	}
	c.Tokens = nil
	if _, err := c.Get(context.Background(), "x"); err != nil || len(auth) != 0 {
		t.Fatalf("a nil source is anonymous: %v %v", auth, err)
	}
	c.Tokens = failing{}
	if _, err := c.Get(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "no token for you") {
		t.Fatalf("a failing token source fails the request: %v", err)
	}
}

func TestSendPutsAJSONBody(t *testing.T) {
	var method, ctype string
	var body map[string]any
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		method, ctype = r.Method, r.Header.Get("Content-Type")
		json.NewDecoder(r.Body).Decode(&body)
		io.WriteString(w, `{"sha":"abc"}`)
	}, "t")
	out, err := c.Send(context.Background(), http.MethodPut, "repos/o/n/contents/f.json", map[string]any{"message": "m", "content": "Zg=="})
	if err != nil || string(out) != `{"sha":"abc"}` || method != "PUT" || ctype != "application/json" || body["message"] != "m" {
		t.Fatalf("%s %v %s %s %v", out, err, method, ctype, body)
	}
	if _, err := c.Send(context.Background(), "PUT", "x", make(chan int)); err == nil {
		t.Fatal("a payload that is not JSON should fail")
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name   string
		h      http.HandlerFunc
		want   string
		limit  bool
		status int
	}{
		{"not found", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"Not Found"}`)
		}, "GitHub repos/o/n: HTTP 404 Not Found", false, 404},
		{"with message", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(422)
			io.WriteString(w, `{"message":"sha wasn't supplied"}`)
		}, "HTTP 422 Unprocessable Entity: sha wasn't supplied", false, 422},
		{"html body", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(502)
			io.WriteString(w, `<html>bad gateway</html>`)
		}, "GitHub repos/o/n: HTTP 502 Bad Gateway", false, 502},
		{"rate limit", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", "1900000000")
			w.WriteHeader(403)
			io.WriteString(w, `{"message":"API rate limit exceeded"}`)
		}, "rate limit reached (resets", true, 403},
		{"retry after", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(429)
		}, "rate limit reached; try again then", true, 429},
		{"plain 403", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(403)
			io.WriteString(w, `{"message":"Resource not accessible"}`)
		}, "HTTP 403 Forbidden: Resource not accessible", false, 403},
	}
	for _, tc := range cases {
		c, _ := serve(t, tc.h, "")
		_, err := c.Get(context.Background(), "repos/o/n")
		var ae *APIError
		if !errors.As(err, &ae) || !strings.Contains(err.Error(), tc.want) || ae.Limited != tc.limit || ae.Status != tc.status {
			t.Errorf("%s: %v (%+v)", tc.name, err, ae)
		}
	}
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, "")
	if err := c.GetJSON(context.Background(), "x", &struct{}{}); !IsNotFound(err) || IsNotFound(errors.New("x")) {
		t.Fatalf("IsNotFound: %v", err)
	}
}

func TestOtherFailures(t *testing.T) {
	c, srv := serve(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "not json") }, "")
	if err := c.GetJSON(context.Background(), "x", &struct{}{}); err == nil || !strings.Contains(err.Error(), "unexpected answer") {
		t.Fatalf("%v", err)
	}
	c.MaxJSON = 4
	if _, err := c.Get(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("%v", err)
	}
	c.BaseURL = "http://bad host/"
	if _, err := c.Get(context.Background(), "x"); err == nil {
		t.Fatal("an invalid URL should fail")
	}
	srv.Close()
	c.BaseURL = srv.URL
	if _, err := c.Get(context.Background(), "x"); err == nil || !strings.HasPrefix(err.Error(), "GitHub x: ") || strings.Contains(err.Error(), "Get \"") {
		t.Fatalf("a refused connection: %v", err)
	}
}

func TestTimeoutAndCancel(t *testing.T) {
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, "")
	c.Timeout = 30 * time.Millisecond
	if _, err := c.Get(context.Background(), "slow"); err == nil || !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Get(ctx, "x"); err == nil {
		t.Fatal("a cancelled context should fail")
	}
}

func TestDownloadFollowsRedirectsWithoutTheToken(t *testing.T) {
	var gotAuth string
	var gotAccept string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotAccept = r.Header.Get("Authorization"), r.Header.Get("Accept")
		io.WriteString(w, "ARCHIVE")
	}))
	defer target.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/signed", http.StatusFound)
	}))
	defer api.Close()
	c := New(fixed("secret"))
	// "localhost" and "127.0.0.1" are two different hosts to the HTTP client
	c.BaseURL = strings.Replace(api.URL, "127.0.0.1", "localhost", 1)
	data, err := c.Download(context.Background(), "repos/o/n/tarball/main", "")
	if err != nil || string(data) != "ARCHIVE" {
		t.Fatalf("%s %v", data, err)
	}
	if gotAuth != "" || gotAccept != "application/vnd.github+json" {
		t.Fatalf("the token must not follow a redirect to another host: auth=%q accept=%q", gotAuth, gotAccept)
	}
	c.MaxDownload = 3
	if _, err := c.Download(context.Background(), "x", "text/plain"); err == nil {
		t.Fatal("a download over the cap should fail")
	}
}

func TestEscape(t *testing.T) {
	for in, want := range map[string]string{"main": "main", "feat/x": "feat/x", "a b/c#d": "a%20b/c%23d", "x?y": "x%3Fy"} {
		if got := escape(in); got != want {
			t.Errorf("escape(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRequestsAreLoggedAndDownloadsReportTheirProgress(t *testing.T) {
	body := strings.Repeat("x", 200000)
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		io.WriteString(w, body)
	}, "")
	var logged []string
	c.Log = func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }
	var stages []string
	var last, total int64
	ctx := progress.With(context.Background(), func(stage string, done, tot int64) {
		if len(stages) == 0 || stages[len(stages)-1] != stage {
			stages = append(stages, stage)
		}
		last, total = done, tot
	})
	if _, err := c.Download(ctx, "big", ""); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(stages) != "[Downloading]" || last != int64(len(body)) || total != int64(len(body)) {
		t.Fatalf("%v %d of %d", stages, last, total)
	}
	if _, err := c.Get(ctx, "small"); err != nil {
		t.Fatal(err)
	}
	if len(stages) != 1 {
		t.Fatalf("an ordinary request reports no progress: %v", stages)
	}
	if _, err := c.Get(ctx, "missing"); err == nil {
		t.Fatal("404")
	}
	text := strings.Join(logged, "\n")
	for _, want := range []string{"GET big -> 200, 195.3 KB in ", "GET small -> 200, 195.3 KB in ", "GET missing -> GitHub missing: HTTP 404 Not Found after "} {
		if !strings.Contains(text, want) {
			t.Fatalf("%q is not in the log:\n%s", want, text)
		}
	}
	for n, want := range map[int64]string{12: "12 B", 2048: "2.0 KB", 5 << 20: "5.0 MB"} {
		if got := humanBytes(n); got != want {
			t.Fatalf("%d: %s", n, got)
		}
	}
}
