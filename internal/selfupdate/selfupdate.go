// Package selfupdate tells whether a newer ghwow has been released. It only looks and tells: it
// installs nothing.
package selfupdate

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"ghwow/internal/github"
)

// Repo is where ghwow's releases are published.
const Repo = "nobbe/ghwow"

// Source is the part of GitHub the check and the upgrade need.
type Source interface {
	LatestRelease(ctx context.Context, repo string) (github.Release, error)
	ReleaseAsset(ctx context.Context, repo string, id int64) ([]byte, error)
}

// Info is the answer of a check.
type Info struct {
	Current string // this build, "v0.2.0"
	Latest  string // the newest release, "v0.2.1"
	URL     string // the page of that release
	Newer   bool   // Latest is newer than Current
}

// tag is what a release tag must look like to be trusted: it ends up in a link that is opened.
var tag = regexp.MustCompile(`^v\d{1,4}\.\d{1,4}\.\d{1,4}$`)

// ValidTag says whether a release tag can be trusted to go into a link.
func ValidTag(t string) bool { return tag.MatchString(t) }

// Check asks GitHub for the newest release and compares it with this build.
func Check(ctx context.Context, src Source, current string) (Info, error) {
	info, _, err := latest(ctx, src, current)
	return info, err
}

// latest is Check, and the release it looked at.
func latest(ctx context.Context, src Source, current string) (Info, github.Release, error) {
	rel, err := src.LatestRelease(ctx, Repo)
	if err != nil {
		return Info{}, rel, fmt.Errorf("looking for a newer ghwow: %w", err)
	}
	if !ValidTag(rel.TagName) {
		return Info{}, rel, fmt.Errorf("looking for a newer ghwow: odd release tag %q", rel.TagName)
	}
	return Info{Current: current, Latest: rel.TagName, URL: PageOf(rel.TagName), Newer: Newer(current, rel.TagName)}, rel, nil
}

// PageOf is the page of a release on GitHub.
func PageOf(tagName string) string { return "https://github.com/" + Repo + "/releases/tag/" + tagName }

// Newer says whether latest is a newer version than current. A build that is not a release
// ("dev"), or a tag that is not a version, is never older than anything.
func Newer(current, latest string) bool {
	c, ok1 := parse(current)
	l, ok2 := parse(latest)
	if !ok1 || !ok2 {
		return false
	}
	for i := range c {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// parse reads "v1.2.3", also when git describe has put more behind it ("v1.2.3-4-gabc-dirty").
func parse(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
