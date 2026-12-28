package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Repo is what GitHub tells about a repository, as far as ghwow looks at it.
type Repo struct {
	FullName      string   `json:"full_name"`
	Name          string   `json:"name"`
	DefaultBranch string   `json:"default_branch"`
	Stars         int      `json:"stargazers_count"`
	Description   string   `json:"description"`
	Archived      bool     `json:"archived"`
	PushedAt      string   `json:"pushed_at"`
	Language      string   `json:"language"`
	Topics        []string `json:"topics"`
	Private       bool     `json:"private"`
	Permissions   struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

// SearchRepos searches repositories (q is GitHub's search syntax). With byStars the most starred
// come first; otherwise GitHub ranks by how well they match.
func (c *Client) SearchRepos(ctx context.Context, q string, perPage int, byStars bool) ([]Repo, error) {
	v := url.Values{"q": {q}, "per_page": {strconv.Itoa(perPage)}}
	if byStars {
		v.Set("sort", "stars")
		v.Set("order", "desc")
	}
	var r struct {
		Items []Repo `json:"items"`
	}
	if err := c.GetJSON(ctx, "search/repositories?"+v.Encode(), &r); err != nil {
		return nil, err
	}
	return r.Items, nil
}

// CodePageSize is how many results one code search asks for: a page this full may have more behind it.
const CodePageSize = 100

// CodeHit is a file that a code search found.
type CodeHit struct{ Repo, Path string }

// SearchCode searches the contents of files. GitHub only does it for a logged in user.
func (c *Client) SearchCode(ctx context.Context, q string) ([]CodeHit, error) {
	var r struct {
		Items []struct {
			Path       string `json:"path"`
			Repository struct {
				FullName string `json:"full_name"`
			} `json:"repository"`
		} `json:"items"`
	}
	if err := c.GetJSON(ctx, "search/code?"+url.Values{"q": {q}, "per_page": {strconv.Itoa(CodePageSize)}}.Encode(), &r); err != nil {
		return nil, err
	}
	hits := make([]CodeHit, 0, len(r.Items))
	for _, it := range r.Items {
		hits = append(hits, CodeHit{Repo: it.Repository.FullName, Path: it.Path})
	}
	return hits, nil
}

// GetRepo reads one repository (owner/name).
func (c *Client) GetRepo(ctx context.Context, repo string) (Repo, error) {
	var r Repo
	err := c.GetJSON(ctx, "repos/"+escape(repo), &r)
	return r, err
}

// TreeEntry is one path in a repository's file tree; Type is "blob" for a file.
type TreeEntry struct {
	Path, Type string
	Size       int64 // of a file
}

// Tree lists every path of a branch.
func (c *Client) Tree(ctx context.Context, repo, branch string) ([]TreeEntry, error) {
	out, _, err := c.TreeFull(ctx, repo, branch)
	return out, err
}

// TreeFull is Tree that also says whether GitHub cut the list short because the repository is too
// big to list in one answer.
func (c *Client) TreeFull(ctx context.Context, repo, ref string) (entries []TreeEntry, truncated bool, err error) {
	var r struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Size int64  `json:"size"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if err := c.GetJSON(ctx, "repos/"+escape(repo)+"/git/trees/"+url.PathEscape(ref)+"?recursive=1", &r); err != nil {
		return nil, false, err
	}
	out := make([]TreeEntry, len(r.Tree))
	for i, t := range r.Tree {
		out[i] = TreeEntry{Path: t.Path, Type: t.Type, Size: t.Size}
	}
	return out, r.Truncated, nil
}

// maxRawFile is the most RawFile reads: it is used on files of repositories nobody has vetted (the
// .toc files of a search result), which are a few hundred bytes in an honest addon.
const maxRawFile = 1 << 20

// RawFile reads a small file of a repository as it is; a larger one is an error.
func (c *Client) RawFile(ctx context.Context, repo, path, ref string) ([]byte, error) {
	return c.do(ctx, request{method: http.MethodGet, path: contentsPath(repo, path, ref),
		accept: "application/vnd.github.raw+json", limit: maxRawFile, timeout: c.Timeout})
}

// IsStarred says whether the logged in user has starred a repository.
func (c *Client) IsStarred(ctx context.Context, repo string) (bool, error) {
	_, err := c.Get(ctx, "user/starred/"+escape(repo))
	if IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// Star stars a repository for the logged in user; Unstar takes the star away.
func (c *Client) Star(ctx context.Context, repo string) error {
	_, err := c.Send(ctx, http.MethodPut, "user/starred/"+escape(repo), struct{}{})
	return err
}

// Unstar takes the star away.
func (c *Client) Unstar(ctx context.Context, repo string) error {
	_, err := c.Send(ctx, http.MethodDelete, "user/starred/"+escape(repo), struct{}{})
	return err
}

// Starred returns the repositories the logged in user has starred (lower case owner/name), the
// newest first, reading at most maxPages pages of 100.
func (c *Client) Starred(ctx context.Context, maxPages int) (map[string]bool, error) {
	set := map[string]bool{}
	for page := 1; page <= maxPages; page++ {
		var list []struct {
			FullName string `json:"full_name"`
		}
		if err := c.GetJSON(ctx, fmt.Sprintf("user/starred?per_page=100&page=%d", page), &list); err != nil {
			return set, err
		}
		for _, r := range list {
			set[strings.ToLower(r.FullName)] = true
		}
		if len(list) < 100 {
			break
		}
	}
	return set, nil
}
