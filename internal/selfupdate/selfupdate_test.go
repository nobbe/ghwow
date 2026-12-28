package selfupdate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ghwow/internal/github"
)

type fake struct {
	rel    github.Release
	err    error
	assets map[int64][]byte
	failID int64
}

func (f fake) LatestRelease(context.Context, string) (github.Release, error) { return f.rel, f.err }

func (f fake) ReleaseAsset(_ context.Context, _ string, id int64) ([]byte, error) {
	if id == f.failID {
		return nil, errors.New("connection reset")
	}
	return f.assets[id], nil
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		cur, latest string
		want        bool
	}{
		{"v0.2.0", "v0.2.1", true},
		{"v0.2.0", "v0.3.0", true},
		{"v0.2.0", "v1.0.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.2.1", "v0.2.0", false},
		{"v0.10.0", "v0.9.0", false}, // numbers, not text
		{"v0.2.0-5-gabc1234-dirty", "v0.2.0", false},
		{"v0.2.0-5-gabc1234", "v0.2.1", true},
		{"dev", "v0.2.1", false},
		{"", "v0.2.1", false},
		{"abc1234", "v0.2.1", false},
		{"v0.2.0", "latest", false},
		{"v0.2", "v0.2.1", false},
		{"v0.x.0", "v0.2.1", false},
		{"v0.-2.0", "v0.2.1", false},
	} {
		if got := Newer(c.cur, c.latest); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.cur, c.latest, got)
		}
	}
}

func TestCheck(t *testing.T) {
	info, err := Check(context.Background(), fake{rel: github.Release{TagName: "v0.2.1", Assets: nil}}, "v0.2.0")
	if err != nil || !info.Newer || info.Latest != "v0.2.1" || info.Current != "v0.2.0" {
		t.Fatalf("%+v %v", info, err)
	}
	if info.URL != "https://github.com/nobbe/ghwow/releases/tag/v0.2.1" {
		t.Errorf("link %q", info.URL)
	}
	if info, _ := Check(context.Background(), fake{rel: github.Release{TagName: "v0.2.0"}}, "v0.2.0"); info.Newer {
		t.Error("the same version is not newer")
	}
	boom := errors.New("offline")
	if _, err := Check(context.Background(), fake{err: boom}, "v0.2.0"); !errors.Is(err, boom) {
		t.Errorf("%v", err)
	}
	// a tag that could carry something into the link is refused
	for _, bad := range []string{"", "v0.2.1/../../evil", "v0.2.1?x=1", "main", "v1.2.3 4"} {
		if _, err := Check(context.Background(), fake{rel: github.Release{TagName: bad}}, "v0.2.0"); err == nil || !strings.Contains(err.Error(), "odd release tag") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestIsReleaseAndPath(t *testing.T) {
	for v, want := range map[string]bool{"v0.2.0": true, "v0.2.0-3-gabc": true, "dev": false, "": false, "test": false} {
		if IsRelease(v) != want {
			t.Errorf("%q", v)
		}
	}
	if p, err := Path(); err != nil || p == "" {
		t.Errorf("%q %v", p, err)
	}
}
