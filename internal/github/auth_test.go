package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ghwow/internal/config"
)

// fakeGitHub answers the OAuth endpoints from a script: tokenAnswers are used one by one, the last repeats.
type fakeGitHub struct {
	mu           sync.Mutex
	deviceAnswer string
	tokenAnswers []string
	tokenForms   []url.Values
	deviceForms  []url.Values
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r.ParseForm()
	switch r.URL.Path {
	case "/login/device/code":
		f.deviceForms = append(f.deviceForms, r.PostForm)
		w.Write([]byte(f.deviceAnswer))
	case "/login/oauth/access_token":
		f.tokenForms = append(f.tokenForms, r.PostForm)
		a := f.tokenAnswers[0]
		if len(f.tokenAnswers) > 1 {
			f.tokenAnswers = f.tokenAnswers[1:]
		}
		if strings.HasPrefix(a, "!") { // a failure that is not JSON
			w.WriteHeader(500)
			w.Write([]byte("oops"))
			return
		}
		w.Write([]byte(a))
	default:
		w.WriteHeader(404)
	}
}

// clock is a fake time: sleeping moves it.
type clock struct {
	t     time.Time
	slept []time.Duration
}

func (c *clock) now() time.Time { return c.t }
func (c *clock) sleep(_ context.Context, d time.Duration) error {
	c.slept = append(c.slept, d)
	c.t = c.t.Add(d)
	return nil
}

func newLogin(t *testing.T, f *fakeGitHub) (*Login, *clock) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	return &Login{Path: filepath.Join(t.TempDir(), "d", "auth.json"), Base: srv.URL, Now: clk.now, Sleep: clk.sleep}, clk
}

const deviceOK = `{"device_code":"DC","user_code":"ABCD-1234","verification_uri":"https://github.com/login/device","expires_in":900,"interval":5}`

func TestDeviceLoginSavesTheToken(t *testing.T) {
	f := &fakeGitHub{deviceAnswer: deviceOK, tokenAnswers: []string{
		`{"error":"authorization_pending"}`, `{"error":"slow_down"}`, `{"error":"authorization_pending"}`,
		`{"access_token":"ghu_new","refresh_token":"ghr_new","expires_in":28800}`}}
	l, clk := newLogin(t, f)
	var shown DeviceCode
	if err := l.DeviceLogin(context.Background(), "Iv1.cid", func(d DeviceCode) { shown = d }); err != nil {
		t.Fatal(err)
	}
	if shown.UserCode != "ABCD-1234" || shown.VerificationURI != "https://github.com/login/device" {
		t.Fatalf("%+v", shown)
	}
	want := []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second, 10 * time.Second}
	if len(clk.slept) != 4 || clk.slept[0] != want[0] || clk.slept[2] != want[2] || clk.slept[3] != want[3] {
		t.Fatalf("slow_down must lengthen the wait by 5 s: %v", clk.slept)
	}
	if f.deviceForms[0].Get("client_id") != "Iv1.cid" || f.tokenForms[0].Get("device_code") != "DC" ||
		f.tokenForms[0].Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" {
		t.Fatalf("forms: %v %v", f.deviceForms, f.tokenForms)
	}
	var s saved
	data, _ := os.ReadFile(l.Path)
	if err := json.Unmarshal(data, &s); err != nil || s.AccessToken != "ghu_new" || s.RefreshToken != "ghr_new" || s.ClientID != "Iv1.cid" ||
		s.ExpiresAt != clk.t.Unix()+28800-60 {
		t.Fatalf("saved: %s %v", data, err)
	}
	if st, _ := os.Stat(l.Path); st.Mode().Perm() != 0o600 {
		t.Fatalf("the token file must be private: %v", st.Mode())
	}
	if tok, err := l.Token(context.Background()); err != nil || tok != "ghu_new" {
		t.Fatalf("%q %v", tok, err)
	}
}

func TestDeviceLoginFailures(t *testing.T) {
	cases := map[string]struct {
		device string
		tokens []string
		want   string
	}{
		"start refused": {`{"error":"incorrect_client_credentials","error_description":"The client_id is bad"}`, nil, "did not start the login: The client_id is bad"},
		"start no text": {`{"error":"device_flow_disabled"}`, nil, "device_flow_disabled"},
		"denied":        {deviceOK, []string{`{"error":"access_denied","error_description":"You said no"}`}, "login failed: You said no"},
		"denied no txt": {deviceOK, []string{`{"error":"access_denied"}`}, "login failed: access_denied"},
		"expired":       {deviceOK, []string{`{"error":"expired_token"}`}, "expired before it was approved"},
		"server broke":  {deviceOK, []string{"!"}, "HTTP 500"},
		"never approved": {`{"device_code":"DC","user_code":"U","verification_uri":"v","expires_in":12,"interval":5}`,
			[]string{`{"error":"authorization_pending"}`}, "expired before it was approved"},
	}
	for name, tc := range cases {
		f := &fakeGitHub{deviceAnswer: tc.device, tokenAnswers: tc.tokens}
		l, _ := newLogin(t, f)
		err := l.DeviceLogin(context.Background(), "cid", func(DeviceCode) {})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
		if _, statErr := os.Stat(l.Path); statErr == nil {
			t.Errorf("%s: nothing should be saved", name)
		}
	}
}

func TestPollDefaultsAndCancel(t *testing.T) {
	f := &fakeGitHub{tokenAnswers: []string{`{"access_token":"t"}`}}
	l, clk := newLogin(t, f)
	if err := l.Poll(context.Background(), "cid", DeviceCode{DeviceCode: "DC"}); err != nil {
		t.Fatal(err)
	}
	if clk.slept[0] != 5*time.Second {
		t.Fatalf("the default wait is 5 s: %v", clk.slept)
	}
	if s, ok := l.read(); !ok || s.ExpiresAt != 0 {
		t.Fatalf("a token without an expiry has no expires_at: %+v", s)
	}
	l.Sleep = func(ctx context.Context, d time.Duration) error { return context.Canceled }
	if err := l.Poll(context.Background(), "cid", DeviceCode{DeviceCode: "DC"}); err != context.Canceled {
		t.Fatalf("%v", err)
	}
}

func TestRealSleepStopsOnCancel(t *testing.T) {
	l := &Login{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.sleep(ctx, time.Hour); err == nil {
		t.Fatal("a cancelled wait should return")
	}
	if err := l.sleep(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if l.base() != LoginBase || l.now().IsZero() {
		t.Fatal("defaults")
	}
}

func TestTokenRefreshes(t *testing.T) {
	f := &fakeGitHub{tokenAnswers: []string{`{"access_token":"fresh","refresh_token":"r2","expires_in":3600}`}}
	l, clk := newLogin(t, f)
	old := saved{ClientID: "cid", AccessToken: "stale", RefreshToken: "r1", ExpiresAt: clk.t.Unix() - 10}
	data, _ := json.Marshal(old)
	os.MkdirAll(filepath.Dir(l.Path), 0o755)
	os.WriteFile(l.Path, data, 0o600)
	if tok, err := l.Token(context.Background()); err != nil || tok != "fresh" {
		t.Fatalf("%q %v", tok, err)
	}
	if f.tokenForms[0].Get("grant_type") != "refresh_token" || f.tokenForms[0].Get("refresh_token") != "r1" || f.tokenForms[0].Get("client_id") != "cid" {
		t.Fatalf("%v", f.tokenForms)
	}
	if s, _ := l.read(); s.AccessToken != "fresh" || s.RefreshToken != "r2" || s.ClientID != "cid" {
		t.Fatalf("the refreshed token must be saved: %+v", s)
	}
	f.tokenForms = nil
	if tok, _ := l.Token(context.Background()); tok != "fresh" || len(f.tokenForms) != 0 {
		t.Fatalf("a token that has not expired is not refreshed: %q %v", tok, f.tokenForms)
	}
}

func TestTokenWhenRefreshFails(t *testing.T) {
	f := &fakeGitHub{tokenAnswers: []string{`{"error":"bad_refresh_token"}`}}
	l, clk := newLogin(t, f)
	data, _ := json.Marshal(saved{ClientID: "cid", AccessToken: "stale", RefreshToken: "r1", ExpiresAt: clk.t.Unix() - 10})
	os.MkdirAll(filepath.Dir(l.Path), 0o755)
	os.WriteFile(l.Path, data, 0o600)
	if tok, err := l.Token(context.Background()); err != nil || tok != "" {
		t.Fatalf("a refused refresh means: log in again: %q %v", tok, err)
	}
	f.tokenAnswers = []string{"!"}
	if _, err := l.Token(context.Background()); err == nil {
		t.Fatal("a broken answer should fail")
	}
	l.Base = "http://127.0.0.1:1"
	if _, err := l.Token(context.Background()); err == nil {
		t.Fatal("no connection should fail")
	}
	if _, err := Where(context.Background(), nil, l); err == nil {
		t.Fatal("Where passes the error on")
	}
	noRefresh, _ := json.Marshal(saved{ClientID: "cid", AccessToken: "old", ExpiresAt: clk.t.Unix() - 10})
	os.WriteFile(l.Path, noRefresh, 0o600)
	if tok, _ := l.Token(context.Background()); tok != "old" {
		t.Fatalf("without a refresh token the old one is all there is: %q", tok)
	}
}

func TestTokenFromPythonFileAndJunk(t *testing.T) {
	l := &Login{Path: filepath.Join(t.TempDir(), "auth.json")}
	if tok, err := l.Token(context.Background()); err != nil || tok != "" {
		t.Fatalf("no file: %q %v", tok, err)
	}
	os.WriteFile(l.Path, []byte(`{"client_id": "c", "access_token": "from-python"}`), 0o600)
	if tok, _ := l.Token(context.Background()); tok != "from-python" {
		t.Fatalf("%q", tok)
	}
	for _, junk := range []string{"", "not json", `{"client_id":"c"}`, `[]`} {
		os.WriteFile(l.Path, []byte(junk), 0o600)
		if tok, err := l.Token(context.Background()); err != nil || tok != "" {
			t.Errorf("%q: %q %v", junk, tok, err)
		}
	}
}

func TestStartDeviceNetworkAndStoreErrors(t *testing.T) {
	l := &Login{Path: filepath.Join(t.TempDir(), "auth.json"), Base: "http://127.0.0.1:1"}
	if _, err := l.StartDevice(context.Background(), "cid"); err == nil {
		t.Fatal("no connection should fail")
	}
	f := &fakeGitHub{deviceAnswer: deviceOK, tokenAnswers: []string{`{"access_token":"t"}`}}
	l2, _ := newLogin(t, f)
	l2.Path = filepath.Join(l2.Path, "no", "folder") // below a path that cannot be made
	os.MkdirAll(filepath.Dir(filepath.Dir(filepath.Dir(l2.Path))), 0o755)
	os.WriteFile(filepath.Dir(filepath.Dir(l2.Path)), []byte("x"), 0o600)
	if err := l2.DeviceLogin(context.Background(), "cid", func(DeviceCode) {}); err == nil {
		t.Fatal("a token that cannot be saved is a failed login")
	}
	if _, err := (&Login{HTTP: &http.Client{}, Base: "http://[::1"}).StartDevice(context.Background(), "c"); err == nil {
		t.Fatal("a bad URL should fail")
	}
}

func TestLogout(t *testing.T) {
	l := &Login{Path: filepath.Join(t.TempDir(), "auth.json")}
	if ok, err := l.Logout(); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	os.WriteFile(l.Path, []byte(`{}`), 0o600)
	if ok, err := l.Logout(); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if _, err := os.Stat(l.Path); err == nil {
		t.Fatal("the file should be gone")
	}
	dir := filepath.Join(t.TempDir(), "d")
	os.MkdirAll(filepath.Join(dir, "inner"), 0o755)
	if ok, err := (&Login{Path: dir}).Logout(); ok || err == nil {
		t.Fatalf("a non-empty folder cannot be removed: %v %v", ok, err)
	}
}

func TestClientID(t *testing.T) {
	t.Setenv("GHWOW_CLIENT_ID", "")
	if id, err := ClientID(config.Sync{}); err != nil || id != DeviceClientID {
		t.Fatalf("the built in id was not used: %q %v", id, err)
	}
	if id, _ := ClientID(config.Sync{ClientID: "from-config"}); id != "from-config" {
		t.Fatalf("%q", id)
	}
	t.Setenv("GHWOW_CLIENT_ID", "from-env")
	if id, _ := ClientID(config.Sync{ClientID: "from-config"}); id != "from-env" {
		t.Fatalf("%q", id)
	}
}
