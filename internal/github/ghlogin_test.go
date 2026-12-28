package github

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGh puts a gh on the PATH that runs script and records its arguments.
func fakeGh(t *testing.T, script string) string {
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	body := "#!/bin/sh\necho \"$@\" > '" + args + "'\n" + script
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return args
}

func TestGhLoginShowsTheCodeAndWaitsForGh(t *testing.T) {
	args := fakeGh(t, `echo "! First copy your one-time code: AB12-CD34" >&2
echo "Open this URL to continue in your web browser: https://github.com/login/device" >&2
read x
echo "Logged in" >&2
`)
	var got DeviceCode
	err := GhLogin(context.Background(), false, "repo", func(d DeviceCode) { got = d })
	if err != nil {
		t.Fatal(err)
	}
	if got.UserCode != "AB12-CD34" || got.VerificationURI != "https://github.com/login/device" {
		t.Errorf("%+v", got)
	}
	a, _ := os.ReadFile(args)
	if !strings.Contains(string(a), "auth login") || !strings.Contains(string(a), "--web") || !strings.Contains(string(a), "--scopes repo") {
		t.Errorf("gh was run as %q", a)
	}
}

func TestGhLoginRefreshesWhenToldTo(t *testing.T) {
	args := fakeGh(t, `echo "one-time code: ZZ99-YY88"`)
	if err := GhLogin(context.Background(), true, "repo", func(DeviceCode) {}); err != nil {
		t.Fatal(err)
	}
	if a, _ := os.ReadFile(args); !strings.Contains(string(a), "auth refresh") {
		t.Errorf("gh was run as %q", a)
	}
}

func TestGhLoginSaysWhyGhFailed(t *testing.T) {
	fakeGh(t, `echo "error connecting to github.com" >&2; exit 1`)
	err := GhLogin(context.Background(), false, "repo", func(DeviceCode) {})
	if err == nil || !strings.Contains(err.Error(), "error connecting") {
		t.Fatal(err)
	}
}

func TestGhLoginFailureWithoutWords(t *testing.T) {
	fakeGh(t, `exit 3`)
	if err := GhLogin(context.Background(), false, "repo", func(DeviceCode) {}); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatal(err)
	}
}

func TestGhLoginWithoutGh(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if GhInstalled() {
		t.Fatal("found gh in an empty PATH")
	}
	if err := GhLogin(context.Background(), false, "repo", func(DeviceCode) {}); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatal(err)
	}
}

func TestGhLoginStopsWhenTheContextEnds(t *testing.T) {
	fakeGh(t, `echo "code AB12-CD34"; sleep 30`)
	ctx, cancel := context.WithCancel(context.Background())
	err := GhLogin(ctx, false, "repo", func(DeviceCode) { cancel() })
	if err == nil {
		t.Fatal("a cancelled login went on")
	}
}

func TestGhLoginCannotStartGh(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "gh"), []byte("not a program"), 0o755)
	t.Setenv("PATH", dir)
	if err := GhLogin(context.Background(), false, "repo", func(DeviceCode) {}); err == nil {
		t.Fatal("a broken gh was accepted")
	}
}
