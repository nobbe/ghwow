package github

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Asset is one file attached to a release.
type Asset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Release is a GitHub release.
type Release struct {
	TagName    string  `json:"tag_name"`
	Name       string  `json:"name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []Asset `json:"assets"`
}

// DefaultBranch is the branch a repo (owner/name) opens on.
func (c *Client) DefaultBranch(ctx context.Context, repo string) (string, error) {
	var r struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := c.GetJSON(ctx, "repos/"+escape(repo), &r); err != nil {
		return "", err
	}
	if r.DefaultBranch == "" {
		return "", fmt.Errorf("GitHub repos/%s: no default branch in the answer", repo)
	}
	return r.DefaultBranch, nil
}

// IsPrivate says whether a repo (owner/name) is private. A reply that does not say counts as not.
func (c *Client) IsPrivate(ctx context.Context, repo string) (bool, error) {
	var r struct {
		Private bool `json:"private"`
	}
	if err := c.GetJSON(ctx, "repos/"+escape(repo), &r); err != nil {
		return false, err
	}
	return r.Private, nil
}

// HeadSHA is the newest commit of a branch.
func (c *Client) HeadSHA(ctx context.Context, repo, branch string) (string, error) {
	var r struct {
		SHA string `json:"sha"`
	}
	if err := c.GetJSON(ctx, "repos/"+escape(repo)+"/commits/"+escape(branch), &r); err != nil {
		return "", err
	}
	if r.SHA == "" {
		return "", fmt.Errorf("GitHub repos/%s/commits/%s: no commit in the answer", repo, branch)
	}
	return r.SHA, nil
}

// LatestRelease is the newest published release (never a draft or a prerelease). IsNotFound(err)
// means the repo has none.
func (c *Client) LatestRelease(ctx context.Context, repo string) (Release, error) {
	var r Release
	if err := c.GetJSON(ctx, "repos/"+escape(repo)+"/releases/latest", &r); err != nil {
		return Release{}, err
	}
	if r.TagName == "" {
		return Release{}, fmt.Errorf("GitHub repos/%s/releases/latest: no tag in the answer", repo)
	}
	return r, nil
}

// Tarball is the source of a branch, tag or commit as a .tar.gz.
func (c *Client) Tarball(ctx context.Context, repo, ref string) ([]byte, error) {
	return c.Download(ctx, "repos/"+escape(repo)+"/tarball/"+escape(ref), "")
}

// ReleaseAsset is one file of a release.
func (c *Client) ReleaseAsset(ctx context.Context, repo string, id int64) ([]byte, error) {
	return c.Download(ctx, "repos/"+escape(repo)+"/releases/assets/"+strconv.FormatInt(id, 10), "application/octet-stream")
}

// Commit is one commit of a comparison.
type Commit struct {
	SHA     string
	Message string // the first line
}

// Compare lists the commits that head has and base lacks (oldest first).
func (c *Client) Compare(ctx context.Context, repo, base, head string) ([]Commit, error) {
	var r struct {
		Commits []struct {
			SHA    string `json:"sha"`
			Commit struct {
				Message string `json:"message"`
			} `json:"commit"`
		} `json:"commits"`
	}
	if err := c.GetJSON(ctx, "repos/"+escape(repo)+"/compare/"+escape(base)+"..."+escape(head), &r); err != nil {
		return nil, err
	}
	out := make([]Commit, len(r.Commits))
	for i, x := range r.Commits {
		first, _, _ := strings.Cut(x.Commit.Message, "\n")
		out[i] = Commit{SHA: x.SHA, Message: strings.TrimSpace(first)}
	}
	return out, nil
}

// File is a file of a repository, with the id GitHub wants back when it is replaced.
type File struct {
	Data []byte
	SHA  string
}

// GetFile reads a file from a repository (branch "" is the default branch). A file that is not
// there is an error for which IsNotFound is true.
func (c *Client) GetFile(ctx context.Context, repo, path, branch string) (File, error) {
	api := contentsPath(repo, path, branch)
	var meta struct {
		SHA      string `json:"sha"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
		Type     string `json:"type"`
	}
	if err := c.GetJSON(ctx, api, &meta); err != nil {
		return File{}, err
	}
	if meta.Type != "" && meta.Type != "file" {
		return File{}, fmt.Errorf("%s/%s is a %s, not a file", repo, path, meta.Type)
	}
	if meta.Encoding == "base64" {
		data, err := base64.StdEncoding.DecodeString(strings.NewReplacer("\n", "", "\r", "").Replace(meta.Content))
		if err != nil {
			return File{}, fmt.Errorf("%s/%s: bad content from GitHub: %w", repo, path, err)
		}
		return File{Data: data, SHA: meta.SHA}, nil
	}
	// a file over 1 MB comes without its content: ask for the raw bytes
	data, err := c.Download(ctx, api, "application/vnd.github.raw+json")
	return File{Data: data, SHA: meta.SHA}, err
}

// ListFiles names the files in the top folder of a repository (branch "" is the default branch). A
// repository with nothing in it has none.
func (c *Client) ListFiles(ctx context.Context, repo, branch string) ([]string, error) {
	var items []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := c.GetJSON(ctx, contentsPath(repo, "", branch), &items); err != nil {
		if IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, it := range items {
		if it.Type == "file" {
			out = append(out, it.Name)
		}
	}
	return out, nil
}

// PutFile writes a file to a repository. sha is the id of the file it replaces ("" for a new
// file); if someone changed the file meanwhile GitHub refuses, and that is an error.
func (c *Client) PutFile(ctx context.Context, repo, path, branch string, data []byte, sha, message string) error {
	body := map[string]string{"message": message, "content": base64.StdEncoding.EncodeToString(data)}
	if sha != "" {
		body["sha"] = sha
	}
	if branch != "" {
		body["branch"] = branch
	}
	_, err := c.Send(ctx, http.MethodPut, contentsPath(repo, path, ""), body)
	return err
}

func contentsPath(repo, path, branch string) string {
	api := "repos/" + escape(repo) + "/contents/" + escape(path)
	if branch != "" {
		api += "?ref=" + url.QueryEscape(branch)
	}
	return api
}
