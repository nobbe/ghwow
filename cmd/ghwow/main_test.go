package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ghwow/internal/app"
	"ghwow/internal/github"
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

func TestWoWRunningLooksAtThePrograms(t *testing.T) {
	_ = wowRunning() // no game here, but the listing must work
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

func TestGhLoginHandsTheCodeOnAndForgetsTheOldToken(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho \"code: AB12-CD34\"\n"), 0o755)
	t.Setenv("PATH", dir)
	n := 0
	gh := &github.GhToken{Run: func(context.Context) ([]byte, error) { n++; return []byte("t"), nil }}
	gh.Token(context.Background())
	var got app.LoginCode
	if err := loginMethod(gh, nil, "")(context.Background(), false, func(c app.LoginCode) { got = c }); err != nil || got.Code != "AB12-CD34" {
		t.Fatal(err, got)
	}
	gh.Token(context.Background())
	if n != 2 {
		t.Errorf("gh was asked %d times; the login should have made it ask again", n)
	}
}

func TestWhenceNamesTheSource(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	gh := &github.GhToken{Run: func(context.Context) ([]byte, error) { return []byte("t"), nil }}
	if got := whence(gh, nil)(context.Background()); got != string(github.FromGh) {
		t.Errorf("%q", got)
	}
}

func TestLoginMethodUsesTheAppWhenThereIsAClientID(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.URL.Path == "/login/device/code" {
			io.WriteString(w, `{"device_code":"d","user_code":"AB12-CD34","verification_uri":"https://github.com/login/device","interval":1,"expires_in":60}`)
			return
		}
		io.WriteString(w, `{"access_token":"tok"}`)
	}))
	defer srv.Close()
	login := &github.Login{Path: filepath.Join(t.TempDir(), "auth.json"), Base: srv.URL,
		Sleep: func(context.Context, time.Duration) error { return nil }}
	var got app.LoginCode
	if err := loginMethod(&github.GhToken{}, login, "Iv1.x")(context.Background(), false, func(c app.LoginCode) { got = c }); err != nil {
		t.Fatal(err)
	}
	if got.Code != "AB12-CD34" || got.URL != "https://github.com/login/device" {
		t.Errorf("%+v", got)
	}
	if tok, _ := login.Token(context.Background()); tok != "tok" {
		t.Errorf("the login was not saved: %q", tok)
	}
}

func TestAppClientIDPrefersTheEnvironment(t *testing.T) {
	t.Setenv("GHWOW_CLIENT_ID", "")
	if appClientID() != github.DeviceClientID {
		t.Error("the built in id was not used")
	}
	t.Setenv("GHWOW_CLIENT_ID", "Iv1.mine")
	if appClientID() != "Iv1.mine" {
		t.Error("the environment was ignored")
	}
}

func TestOnlyAReleaseBuildLooksForANewerGhwow(t *testing.T) {
	for in, want := range map[string]string{"v0.2.0": "v0.2.0", "dev": "", "": "", "abc1234": ""} {
		if got := releaseVersion(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestToastTextIsNotPartOfTheScript(t *testing.T) {
	name, args, env := toastCommand("T\x00", `"; Remove-Item x; "`)
	if name != "powershell.exe" || args[len(args)-1] != toastScript || strings.Contains(toastScript, "Remove-Item") {
		t.Fatalf("%s %q", name, args)
	}
	if len(env) != 2 || env[0] != "GHWOW_TITLE=T" || env[1] != `GHWOW_BODY="; Remove-Item x; "` {
		t.Fatalf("%q", env)
	}
}

func TestShowToastRunsTheCommandWithoutFailingWhereThereIsNoPowerShell(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	showToast("T", "body") // no powershell.exe here: nothing happens, and nothing breaks
	dir := t.TempDir()
	out := filepath.Join(dir, "env")
	script := "#!/bin/sh\necho \"$GHWOW_TITLE|$GHWOW_BODY\" > " + out + "\n"
	if err := os.WriteFile(filepath.Join(dir, "powershell.exe"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	old := hostOS
	hostOS = "windows"
	defer func() { hostOS = old }()
	notify("Title", "Body") // on Windows it is a toast, not notify-send
	if got, err := os.ReadFile(out); err != nil || strings.TrimSpace(string(got)) != "Title|Body" {
		t.Fatalf("%q %v", got, err)
	}
}
