// Package github talks to the GitHub REST API: plain requests with a token when there is one,
// the few calls ghwow needs for addons (default branch, head commit, latest release, downloads),
// the token sources (GITHUB_TOKEN, the gh tool, a saved login) and the device-flow login.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ghwow/internal/progress"
)

// APIBase is where the API lives.
const APIBase = "https://api.github.com"

// Client makes API requests. The zero value is not usable; use New.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Tokens  TokenSource
	// Timeout bounds one API request, DownloadTimeout one download.
	Timeout         time.Duration
	DownloadTimeout time.Duration
	// MaxJSON and MaxDownload cap how much of a response is read.
	MaxJSON     int64
	MaxDownload int64
	// Log, if set, is told about every request: what it was, how it went and how long it took.
	Log func(format string, args ...any)
}

// New returns a client that asks tokens for the Authorization header (nil: anonymous).
func New(tokens TokenSource) *Client {
	return &Client{
		BaseURL: APIBase, HTTP: &http.Client{}, Tokens: tokens,
		Timeout: 60 * time.Second, DownloadTimeout: 10 * time.Minute,
		MaxJSON: 64 << 20, MaxDownload: 512 << 20,
	}
}

// APIError is a response that was not a success.
type APIError struct {
	Path    string
	Status  int
	Message string // GitHub's own explanation, when it gave one
	Reset   time.Time
	Limited bool // the rate limit is used up
}

func (e *APIError) Error() string {
	if e.Limited {
		when := ""
		if !e.Reset.IsZero() {
			when = " (resets " + e.Reset.Local().Format("15:04") + ")"
		}
		return fmt.Sprintf("GitHub %s: rate limit reached%s; try again then (not logged in? `ghwow auth login` gives a much higher limit)", e.Path, when)
	}
	s := fmt.Sprintf("GitHub %s: HTTP %d %s", e.Path, e.Status, http.StatusText(e.Status))
	if e.Message != "" && !strings.EqualFold(e.Message, http.StatusText(e.Status)) {
		s += ": " + e.Message
	}
	return s
}

// IsNotFound reports whether err is GitHub's 404 (no such repo, no release yet ...).
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// escape percent-encodes each segment of a slash-separated path part.
func escape(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

type request struct {
	method, path, accept string
	stage                string // set for a download: progress is reported under this name
	body                 []byte
	limit                int64
	timeout              time.Duration
	header               *http.Header // if set, gets the headers of the answer
}

func (c *Client) newRequest(ctx context.Context, r request) (*http.Request, error) {
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, c.BaseURL+"/"+strings.TrimLeft(r.path, "/"), body)
	if err != nil {
		return nil, fmt.Errorf("GitHub %s: %w", r.path, err)
	}
	req.Header.Set("Accept", r.accept)
	req.Header.Set("User-Agent", "ghwow")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if r.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Tokens != nil {
		tok, err := c.Tokens.Token(ctx)
		if err != nil {
			return nil, err
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	return req, nil
}

// do makes the request and logs how it went.
func (c *Client) do(ctx context.Context, r request) ([]byte, error) {
	start := time.Now()
	data, status, err := c.exchange(ctx, r)
	if c.Log != nil {
		took := time.Since(start).Round(time.Millisecond)
		if err != nil {
			c.Log("%s %s -> %s after %s", r.method, r.path, firstLine(err.Error()), took)
		} else {
			c.Log("%s %s -> %d, %s in %s", r.method, r.path, status, humanBytes(int64(len(data))), took)
		}
	}
	return data, err
}

func firstLine(s string) string {
	first, _, _ := strings.Cut(s, "\n")
	return first
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// exchange is one request; it also says the status of the answer.
func (c *Client) exchange(ctx context.Context, r request) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	req, err := c.newRequest(ctx, r)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, 0, fmt.Errorf("GitHub %s: %w", r.path, err)
	}
	defer resp.Body.Close()
	if r.header != nil {
		*r.header = resp.Header.Clone()
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, resp.StatusCode, apiError(r.path, resp)
	}
	var body io.Reader = resp.Body
	if r.stage != "" {
		body = &reporter{r: resp.Body, ctx: ctx, stage: r.stage, total: max(resp.ContentLength, 0)}
	}
	data, err := io.ReadAll(io.LimitReader(body, r.limit+1))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("GitHub %s: %w", r.path, err)
	}
	if int64(len(data)) > r.limit {
		return nil, resp.StatusCode, fmt.Errorf("GitHub %s: the answer is larger than %d MB", r.path, r.limit>>20)
	}
	return data, resp.StatusCode, nil
}

// reporter tells the progress function in the context how much has been read.
type reporter struct {
	r     io.Reader
	ctx   context.Context
	stage string
	total int64
	done  int64
}

func (p *reporter) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	progress.Report(p.ctx, p.stage, p.done, p.total)
	return n, err
}

func apiError(path string, resp *http.Response) error {
	e := &APIError{Path: path, Status: resp.StatusCode}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var msg struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &msg) == nil {
		e.Message = msg.Message
	}
	if (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) &&
		(resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "") {
		e.Limited = true
		if n, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			e.Reset = time.Unix(n, 0)
		}
	}
	return e
}

const jsonAccept = "application/vnd.github+json"

// Get returns the body of GET path (for example "repos/owner/name").
func (c *Client) Get(ctx context.Context, path string) ([]byte, error) {
	return c.do(ctx, request{method: http.MethodGet, path: path, accept: jsonAccept, limit: c.MaxJSON, timeout: c.Timeout})
}

// GetJSON does Get and decodes the answer into v.
func (c *Client) GetJSON(ctx context.Context, path string, v any) error {
	data, err := c.Get(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("GitHub %s: unexpected answer: %w", path, err)
	}
	return nil
}

// Send does PUT, POST or PATCH with payload as the JSON body and returns the answer.
func (c *Client) Send(ctx context.Context, method, path string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, request{method: method, path: path, accept: jsonAccept, body: body, limit: c.MaxJSON, timeout: c.Timeout})
}

// Download returns the raw bytes of a file the API serves. A source tarball is asked for like any
// other API path (accept ""), a release asset needs "application/octet-stream" or GitHub answers
// with its description instead of the file.
func (c *Client) Download(ctx context.Context, path, accept string) ([]byte, error) {
	if accept == "" {
		accept = jsonAccept
	}
	return c.do(ctx, request{method: http.MethodGet, path: path, accept: accept, limit: c.MaxDownload, timeout: c.DownloadTimeout, stage: "Downloading"})
}
