package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunVersion(t *testing.T) {
	for _, arg := range []string{"version", "--version"} {
		var out, errOut bytes.Buffer
		if code := run(context.Background(), []string{arg}, &out, &errOut); code != 0 {
			t.Fatalf("%s: exit %d, %s", arg, code, errOut.String())
		}
		if !strings.HasPrefix(out.String(), "ghwow ") {
			t.Fatalf("%s: output %q", arg, out.String())
		}
	}
}

func TestRunReportsAMissingConfig(t *testing.T) {
	t.Setenv("GHWOW_CONFIG", filepath.Join(t.TempDir(), "none.toml"))
	t.Setenv("GHWOW_STATE", filepath.Join(t.TempDir(), "state.json"))
	var out, errOut bytes.Buffer
	if code := run(context.Background(), nil, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "no config") {
		t.Fatalf("exit %d, %q", code, errOut.String())
	}
}

func TestRunWithoutAHomeFolder(t *testing.T) {
	t.Setenv("GHWOW_CONFIG", "")
	t.Setenv("WOW_ADDONS_CONFIG", "")
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"list"}, &out, &errOut); code != 1 || errOut.Len() == 0 {
		t.Fatalf("exit %d, %q", code, errOut.String())
	}
}

func TestAccessNamesTheTokenSource(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "tok")
	t.Setenv("GHWOW_STATE", filepath.Join(t.TempDir(), "state.json"))
	app, err := newApp(&bytes.Buffer{}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if got := app.Access(context.Background()); got != "GITHUB_TOKEN" {
		t.Fatalf("%q", got)
	}
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("PATH", t.TempDir()) // no gh
	app, _ = newApp(&bytes.Buffer{}, &bytes.Buffer{})
	if got := app.Access(context.Background()); !strings.Contains(got, "no token") {
		t.Fatalf("%q", got)
	}
}

func TestMainExitsWithRunsCode(t *testing.T) {
	oldExit, oldArgs := exit, os.Args
	defer func() { exit, os.Args = oldExit, oldArgs }()
	got := -1
	exit = func(code int) { got = code }
	os.Args = []string{"ghwow", "version"}
	main()
	if got != 0 {
		t.Fatalf("main exited with %d, want 0", got)
	}
}

func TestHookExe(t *testing.T) {
	home := t.TempDir()
	self, _ := os.Executable()
	if got := hookExe(home); got != self {
		t.Fatalf("%q", got)
	}
	bin := filepath.Join(home, ".local", "bin")
	os.MkdirAll(bin, 0o755)
	if err := os.Symlink(self, filepath.Join(bin, "ghwow")); err != nil {
		t.Fatal(err)
	}
	if got := hookExe(home); got != filepath.Join(bin, "ghwow") {
		t.Fatalf("a link to this program is preferred: %q", got)
	}
}

func TestNotifyWithAndWithoutNotifySend(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	script := "#!/bin/sh\necho \"$@\" > " + out + "\n"
	if err := os.WriteFile(filepath.Join(dir, "notify-send"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	notify("T", "body")
	got, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(got), "-a ghwow") || !strings.Contains(string(got), "T body") {
		t.Fatalf("%q %v", got, err)
	}
	t.Setenv("PATH", t.TempDir())
	notify("T", "body") // no notify-send: nothing happens
}

func TestWoWRunningWithoutPgrep(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if wowRunning() {
		t.Fatal("no pgrep means not running")
	}
}

func TestHasDisplay(t *testing.T) {
	if runtime.GOOS != "linux" {
		if !hasDisplay() {
			t.Fatal("other systems always have one")
		}
		return
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	if hasDisplay() {
		t.Fatal("no display server: ssh")
	}
	t.Setenv("DISPLAY", ":0")
	if !hasDisplay() {
		t.Fatal("X11")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	if !hasDisplay() {
		t.Fatal("Wayland")
	}
}
