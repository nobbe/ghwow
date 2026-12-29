// Command ghwow installs and updates WoW addons straight from GitHub: a command line, and a window
// that opens when it is started without a command. This is the Go version; the Python tool in the
// repository root stays the one in use until this replaces it.
package main

import (
	"context"
	"fmt"
	"ghwow/internal/quiet"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"ghwow/internal/app"
	"ghwow/internal/applog"
	"ghwow/internal/cli"
	"ghwow/internal/config"
	"ghwow/internal/github"
	"ghwow/internal/lutris"
	"ghwow/internal/selfupdate"
	"ghwow/internal/watch"
)

// version is set at build time: -ldflags "-X main.version=...".
var version = "dev"

// hookExe is the program the Lutris hook will run: the one in ~/.local/bin if that is this very
// program, otherwise this program by its own path.
func hookExe(home string) string {
	self, err := os.Executable()
	if err != nil {
		return "ghwow"
	}
	if real, err := filepath.EvalSymlinks(self); err == nil {
		self = real
	}
	link := filepath.Join(home, ".local", "bin", "ghwow")
	if real, err := filepath.EvalSymlinks(link); err == nil && real == self {
		return link
	}
	return self
}

// wowRunning says whether the game is running. Under Wine its command line starts with a Windows
// path, like C:\...\Wow.exe.
func wowRunning() bool {
	programs, err := watch.Snapshot()
	return err == nil && watch.AnyGame(programs)
}

// hasDisplay says whether a window can be opened: on Linux when a display server is there (not over
// ssh), elsewhere always.
func hasDisplay() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
}

// hostOS is the system this runs on (a variable so that a test can be Windows).
var hostOS = runtime.GOOS

// notify shows a desktop message: a toast on Windows, notify-send where that is there.
func notify(title, body string) {
	if hostOS == "windows" {
		showToast(title, body)
		return
	}
	if path, err := exec.LookPath("notify-send"); err == nil {
		_ = quiet.Command(path, "-a", "ghwow", "-i", "applications-games", title, body).Run()
	}
}

// newApp wires the command line to the real GitHub, the real files and the environment.
func newApp(out, errOut io.Writer) (*cli.App, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	gh := &github.GhToken{}
	login := &github.Login{Path: filepath.Join(filepath.Dir(paths.State), "auth.json")}
	src := github.New(github.Chain(github.EnvToken{}, gh, login))
	lg := applog.Open(filepath.Join(filepath.Dir(paths.State), "ghwow.log")) // what was slow or went wrong
	src.Log = lg.Printf
	self, _ := selfupdate.Path()
	versions := &app.Service{Paths: paths, Source: src, Log: lg, Version: releaseVersion(version)}
	a := &cli.App{
		SelfPath:   self,
		NewVersion: func(ctx context.Context) string { return versions.NewVersionToTell(ctx).Version },
		Out:        out, Err: errOut, Paths: paths, Sel: config.SelectorFromEnv(), Version: version,
		Notify: notify, WoWRunning: wowRunning,
		Hook: &lutris.Hook{Games: lutris.GamesDir(home), Home: home, Exe: hookExe(home), Running: lutris.Running,
			Now: time.Now},
		Login: login, Who: src.Whoami,
		Source: src, Search: src, Stars: src, HasDisplay: hasDisplay, Procs: watch.Snapshot,
		Access: func(ctx context.Context) string {
			src, _ := github.Where(ctx, gh, login)
			if src == github.FromNone {
				return "no token, public data only"
			}
			return string(src)
		},
	}
	// The window keeps watching for Battle.net and the game while it is open.
	a.GUI = guiFor(&app.Service{Paths: paths, Source: src, Finder: src, Starring: src, Log: lg,
		Access:   src,
		Login:    loginMethod(gh, login, github.DeviceClientID),
		CanLogin: func() bool { return github.DeviceClientID != "" || github.GhInstalled() },
		Whence:   whence(gh, login),
		Version:  releaseVersion(version),
		SyncNow:  a.SyncNow,
		JoinSync: a.JoinSync,
	}, func(ctx context.Context) { _ = a.Watch(ctx) })
	return a, nil
}

// run is main without the process: it takes the arguments and the streams and returns the exit status.
func run(ctx context.Context, args []string, out, errOut io.Writer) int {
	app, err := newApp(out, errOut)
	if err != nil {
		fmt.Fprintf(errOut, "error: %v\n", err)
		return 1
	}
	return app.Run(ctx, args)
}

// exit is os.Exit, replaceable so a test can run main.
var exit = os.Exit

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if self, err := selfupdate.Path(); err == nil {
		selfupdate.CleanOld(self) // the program an upgrade on Windows left behind
	}
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	exit(code)
}

// appClientID is the client id of the GitHub App to log in with: GHWOW_CLIENT_ID, else ghwow's own.
func appClientID() string {
	if id := os.Getenv("GHWOW_CLIENT_ID"); id != "" {
		return id
	}
	return github.DeviceClientID
}

// loginMethod logs in through the browser: with ghwow's own GitHub App (the device flow) when it has
// a client id, and otherwise through the gh tool. Both show the code the user is to type.
func loginMethod(gh *github.GhToken, login *github.Login, clientID string) func(ctx context.Context, refresh bool, show func(app.LoginCode)) error {
	return func(ctx context.Context, refresh bool, show func(app.LoginCode)) error {
		if clientID != "" && !refresh {
			return login.DeviceLogin(ctx, clientID, func(d github.DeviceCode) {
				show(app.LoginCode{Code: d.UserCode, URL: d.VerificationURI})
			})
		}
		err := github.GhLogin(ctx, refresh, "repo", func(d github.DeviceCode) {
			show(app.LoginCode{Code: d.UserCode, URL: d.VerificationURI})
		})
		gh.Forget() // the token it had read (none, or one without the permission) is old now
		return err
	}
}

// whence says where the token in use comes from.
func whence(gh *github.GhToken, login *github.Login) func(ctx context.Context) string {
	return func(ctx context.Context) string {
		s, _ := github.Where(ctx, gh, login)
		return string(s)
	}
}

// releaseVersion is the version when this is a release build ("v0.2.0"), "" for any other build:
// only a release looks for a newer one.
func releaseVersion(v string) string {
	if strings.HasPrefix(v, "v") {
		return v
	}
	return ""
}

// toastScript shows a Windows toast with the text of two environment variables: the text is never
// part of the script, so nothing in it can be taken for a command.
const toastScript = `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
$t = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$n = $t.GetElementsByTagName('text')
$n.Item(0).AppendChild($t.CreateTextNode($env:GHWOW_TITLE)) > $null
$n.Item(1).AppendChild($t.CreateTextNode($env:GHWOW_BODY)) > $null
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe').Show([Windows.UI.Notifications.ToastNotification]::new($t))`

// showToast runs the toast command; it is what notify does on Windows.
func showToast(title, body string) {
	name, args, env := toastCommand(title, body)
	cmd := quiet.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	_ = cmd.Run()
}

// toastCommand is the program, arguments and extra environment that show a toast.
func toastCommand(title, body string) (name string, args, env []string) {
	clean := func(s string) string { return strings.ReplaceAll(s, "\x00", "") }
	return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", toastScript},
		[]string{"GHWOW_TITLE=" + clean(title), "GHWOW_BODY=" + clean(body)}
}
