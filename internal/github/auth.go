package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"ghwow/internal/atomicfile"
	"ghwow/internal/config"
)

// LoginBase is where the OAuth endpoints live.
const LoginBase = "https://github.com"

// DeviceClientID is the client id of ghwow's own GitHub App (it is not a secret), AppSlug its name
// in the address of its pages. A different client id can come from [sync] client_id or
// GHWOW_CLIENT_ID.
const (
	DeviceClientID = "Iv23liboaAjMKshy3tUy"
	AppSlug        = "ghwow"
)

// AppInstallURL is where the app is installed on a repository.
const AppInstallURL = "https://github.com/apps/" + AppSlug + "/installations/new"

// ClientID finds the GitHub App client id for the device login.
func ClientID(sync config.Sync) (string, error) {
	for _, id := range []string{os.Getenv("GHWOW_CLIENT_ID"), sync.ClientID, DeviceClientID} {
		if id != "" {
			return id, nil
		}
	}
	return "", errors.New("no GitHub App client id: set [sync] client_id (or GHWOW_CLIENT_ID); see `ghwow auth login --help`")
}

// Login is the token that `ghwow auth login` saved (the device flow), kept in one file that only
// its owner can read. It is also a TokenSource, and refreshes the token when it has expired.
type Login struct {
	Path string
	// The rest is for tests; the zero values do the real thing.
	Base  string
	HTTP  *http.Client
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
}

// saved is the file. The keys are the ones the Python tool used.
type saved struct {
	ClientID     string `json:"client_id"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
}

// DeviceCode is what GitHub hands out to start a login: the user opens VerificationURI and types UserCode.
type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// formAnswer is the union of what the OAuth endpoints answer.
type formAnswer struct {
	DeviceCode
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (l *Login) base() string {
	if l.Base != "" {
		return l.Base
	}
	return LoginBase
}

func (l *Login) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l *Login) sleep(ctx context.Context, d time.Duration) error {
	if l.Sleep != nil {
		return l.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// post sends a form to an OAuth endpoint. GitHub answers a failed attempt with JSON as well.
func (l *Login) post(ctx context.Context, endpoint string, fields url.Values) (formAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.base()+endpoint, strings.NewReader(fields.Encode()))
	if err != nil {
		return formAnswer{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "ghwow")
	hc := l.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return formAnswer{}, fmt.Errorf("%s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	var a formAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&a); err != nil {
		return formAnswer{}, fmt.Errorf("%s: HTTP %d", endpoint, resp.StatusCode)
	}
	return a, nil
}

func (l *Login) read() (saved, bool) {
	var s saved
	data, err := os.ReadFile(l.Path)
	if err != nil || json.Unmarshal(data, &s) != nil || s.AccessToken == "" {
		return saved{}, false
	}
	return s, true
}

func (l *Login) store(a formAnswer, expiresIn int, clientID string) error {
	s := saved{ClientID: clientID, AccessToken: a.AccessToken, RefreshToken: a.RefreshToken}
	if expiresIn > 0 {
		s.ExpiresAt = l.now().Unix() + int64(expiresIn) - 60
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return atomicfile.Write(l.Path, data, 0o600)
}

// Token implements TokenSource. A missing or unreadable file means "not logged in", and so does a
// token that has expired and cannot be refreshed.
func (l *Login) Token(ctx context.Context) (string, error) {
	s, ok := l.read()
	if !ok {
		return "", nil
	}
	if s.ExpiresAt == 0 || s.ExpiresAt >= l.now().Unix() || s.RefreshToken == "" {
		return s.AccessToken, nil
	}
	a, err := l.post(ctx, "/login/oauth/access_token", url.Values{
		"client_id": {s.ClientID}, "grant_type": {"refresh_token"}, "refresh_token": {s.RefreshToken}})
	if err != nil {
		return "", err
	}
	if a.AccessToken == "" {
		return "", nil // refused: log in again
	}
	if err := l.store(a, a.ExpiresIn, s.ClientID); err != nil {
		return "", err
	}
	return a.AccessToken, nil
}

// StartDevice asks GitHub for a code the user can approve in a browser.
func (l *Login) StartDevice(ctx context.Context, clientID string) (DeviceCode, error) {
	a, err := l.post(ctx, "/login/device/code", url.Values{"client_id": {clientID}})
	if err != nil {
		return DeviceCode{}, err
	}
	if a.DeviceCode.DeviceCode == "" {
		why := a.ErrorDescription
		if why == "" {
			why = a.Error
		}
		return DeviceCode{}, fmt.Errorf("GitHub did not start the login: %s", why)
	}
	return a.DeviceCode, nil
}

// pollOnce asks whether the code has been approved. done is true when the login is finished
// (the token is saved); a nil error with done false means "ask again", after the returned wait.
func (l *Login) pollOnce(ctx context.Context, clientID string, dc DeviceCode, interval time.Duration) (done bool, next time.Duration, err error) {
	a, err := l.post(ctx, "/login/oauth/access_token", url.Values{
		"client_id": {clientID}, "device_code": {dc.DeviceCode},
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}})
	if err != nil {
		return false, interval, err
	}
	switch {
	case a.AccessToken != "":
		return true, interval, l.store(a, a.ExpiresIn, clientID)
	case a.Error == "authorization_pending":
		return false, interval, nil
	case a.Error == "slow_down":
		return false, interval + 5*time.Second, nil
	case a.Error == "expired_token":
		return false, interval, errors.New("the code expired before it was approved; run the login again")
	}
	why := a.ErrorDescription
	if why == "" {
		why = a.Error
	}
	return false, interval, fmt.Errorf("login failed: %s", why)
}

// Poll waits for the user to approve the code and saves the token. It gives up when the code
// runs out or ctx is cancelled.
func (l *Login) Poll(ctx context.Context, clientID string, dc DeviceCode) error {
	interval := time.Duration(dc.Interval) * time.Second
	if dc.Interval <= 0 {
		interval = 5 * time.Second
	}
	life := dc.ExpiresIn
	if life <= 0 {
		life = 900
	}
	deadline := l.now().Add(time.Duration(life) * time.Second)
	for l.now().Before(deadline) {
		if err := l.sleep(ctx, interval); err != nil {
			return err
		}
		done, next, err := l.pollOnce(ctx, clientID, dc, interval)
		if err != nil || done {
			return err
		}
		interval = next
	}
	return errors.New("the code expired before it was approved; run the login again")
}

// DeviceLogin runs the whole login. show is told the code to type, once, before the waiting starts.
func (l *Login) DeviceLogin(ctx context.Context, clientID string, show func(DeviceCode)) error {
	dc, err := l.StartDevice(ctx, clientID)
	if err != nil {
		return err
	}
	show(dc)
	return l.Poll(ctx, clientID, dc)
}

// Logout removes the saved token and says whether there was one. It does not revoke it on GitHub.
func (l *Login) Logout() (bool, error) {
	err := os.Remove(l.Path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
