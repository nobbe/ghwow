package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"syscall"

	"ghwow/internal/github"
	"ghwow/internal/lock"
	"ghwow/internal/lutris"
)

const gameYml = "name: Battle.net\nscript:\n  game:\n    prefix: @ROOT@/p1\nsystem:\n  gamemode: true\n"

// withLutris gives the world a Lutris with one game whose prefix holds the p1 clients.
func withLutris(w *world) (game string, running *bool) {
	games := filepath.Join(w.dir, "lutris")
	os.MkdirAll(games, 0o755)
	game = filepath.Join(games, "bnet.yml")
	os.WriteFile(game, []byte(strings.ReplaceAll(gameYml, "@ROOT@", w.dir)), 0o644)
	running = new(bool)
	w.app.Hook = &lutris.Hook{Games: games, Home: w.dir, Exe: "/bin/ghwow", Running: func() bool { return *running }}
	w.app.Now = func() time.Time { return time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC) }
	return game, running
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHookStatusInstallRemove(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	game, running := withLutris(w)
	w.must("hook", "status", "--prefix", "p1")
	contains(t, w.out.String(), "prefix: p1  clients: forever, classic", "pre-launch command: (none)", "wait for it:        (not set)", "hook = (not set)")
	w.must("hook", "install", "--prefix", "p1", "--timeout", "30", "--releases-only", "--game", "bnet")
	contains(t, w.out.String(), "installed hook in "+game, "[lutris] hook = true", "backup: "+game+".bak-2026-12-26",
		"command: /bin/ghwow prelaunch --timeout 30 --prefix p1 --releases-only")
	lacks(t, w.out.String(), "NOTE")
	c, wait := lutris.Get(read(t, game))
	if !strings.HasSuffix(c, "--releases-only") || wait != "true" {
		t.Fatalf("%q %q", c, wait)
	}
	l := w.config().Prefixes[0].Lutris
	if l.Hook == nil || !*l.Hook || *l.Timeout != 30 || !*l.ReleasesOnly || l.Game != "bnet" {
		t.Fatalf("the decision is remembered: %+v", l)
	}
	w.must("hook", "status", "--prefix", "p1")
	contains(t, w.out.String(), "<- ghwow", "hook = true")
	*running = true
	w.must("hook", "remove", "--prefix", "p1")
	contains(t, w.out.String(), "removed hook in", "hook = false", "NOTE: Lutris is running")
	if strings.Contains(read(t, game), "prelaunch") || *w.config().Prefixes[0].Lutris.Hook {
		t.Fatal("removed")
	}
	w.must("hook", "remove", "--prefix", "p1")
	contains(t, w.out.String(), "nothing to do")
}

func TestHookWithAnotherCommand(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	game, _ := withLutris(w)
	os.WriteFile(game, []byte(lutris.Set(read(t, game), "/usr/bin/mine")), 0o644)
	if code := w.run("hook", "install", "--prefix", "p1"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "another pre-launch command (/usr/bin/mine); use --force")
	if code := w.run("hook", "remove", "--prefix", "p1"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "not ours")
	w.must("hook", "install", "--prefix", "p1", "--force")
	w.must("hook", "status", "--prefix", "p1")
	contains(t, w.out.String(), "<- ghwow")
	os.WriteFile(game, []byte(lutris.Set(read(t, game), "/usr/bin/mine")), 0o644)
	w.must("hook", "remove", "--prefix", "p1", "--force")
	if strings.Contains(read(t, game), "mine") {
		t.Fatal("--force removes it")
	}
}

func TestHookErrors(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	withLutris(w)
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"hook"}, 2, "install, remove or status"},
		{[]string{"hook", "dance"}, 2, "install, remove or status"},
		{[]string{"hook", "status"}, 2, "several prefixes"},
		{[]string{"hook", "status", "--prefix", "p2"}, 1, "no Lutris game uses"},
		{[]string{"hook", "status", "--prefix", "p1", "--game", "nope"}, 1, "no Lutris game uses"},
	} {
		if code := w.run(c.args...); code != c.code {
			t.Errorf("%v: exit %d (%s)", c.args, code, w.errW)
		}
		contains(t, w.errW.String(), c.msg)
	}
	w.app.Hook = nil
	if code := w.run("hook", "status", "--prefix", "p1"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	w2 := newWorld(t, "[[prefix]]\nname = \"empty\"\n")
	withLutris(w2)
	if code := w2.run("hook", "status"); code != 1 {
		t.Fatalf("a prefix without clients: %d", code)
	}
	contains(t, w2.errW.String(), "no [[prefix.client]]")
}

func TestHookWriteFailuresAreReported(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	game, _ := withLutris(w)
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	os.Chmod(filepath.Dir(game), 0o500)
	defer os.Chmod(filepath.Dir(game), 0o755)
	if code := w.run("hook", "install", "--prefix", "p1"); code != 1 {
		t.Fatalf("install: %d", code)
	}
	os.Chmod(filepath.Dir(game), 0o755)
	w.must("hook", "install", "--prefix", "p1")
	os.Chmod(filepath.Dir(game), 0o500)
	if code := w.run("hook", "remove", "--prefix", "p1"); code != 1 {
		t.Fatalf("remove: %d", code)
	}
	os.Chmod(filepath.Dir(game), 0o755)
	os.Chmod(w.dir, 0o500)
	defer os.Chmod(w.dir, 0o755)
	if code := w.run("hook", "remove", "--prefix", "p1"); code != 1 {
		t.Fatalf("a config that cannot be saved: %d", code)
	}
}

func TestEveryRunKeepsTheHookInStepAndLogsQuietly(t *testing.T) {
	w := newWorld(t, strings.Replace(twoPrefixes, `name = "p1"`, "name = \"p1\"\n[prefix.lutris]\nhook = true", 1))
	game, _ := withLutris(w)
	w.must("list", "--client", "solo")
	c, _ := lutris.Get(read(t, game))
	if c != "/bin/ghwow prelaunch --timeout 60 --prefix p1" {
		t.Fatalf("the hook is put in place: %q", c)
	}
	lacks(t, w.out.String(), "lutris hook")
	logPath := filepath.Join(w.dir, "hook.log")
	log := read(t, logPath)
	contains(t, log, "[2026-12-26 10:00:00] lutris hook: installed in bnet")
	w.must("list", "--client", "solo")
	if read(t, logPath) != log {
		t.Fatal("nothing done, nothing logged")
	}
	for _, cmd := range []string{"version", "help", "hook"} {
		os.WriteFile(game, []byte(lutris.Unset(read(t, game))), 0o644)
		w.run(cmd, "status", "--prefix", "p1")
		if strings.Contains(read(t, game), "prelaunch") {
			t.Fatalf("%s must not keep the hook", cmd)
		}
	}
	// the same message twice in a row is logged once; a different one is added
	w.app.logHook("lutris hook: x")
	w.app.logHook("lutris hook: x")
	w.app.logHook("lutris hook: y")
	if got := strings.Count(read(t, logPath), "lutris hook: x"); got != 1 {
		t.Fatalf("%d\n%s", got, read(t, logPath))
	}
}

func TestKeepHookSurvivesTroubles(t *testing.T) {
	w := newWorld(t, strings.Replace(twoPrefixes, `name = "p1"`, "name = \"p1\"\n[prefix.lutris]\nhook = true", 1))
	game, _ := withLutris(w)
	w.app.Paths.Config += ".missing"
	w.run("list")
	if strings.Contains(read(t, game), "prelaunch") {
		t.Fatal("no config, no hook")
	}
	w.app.Paths.Config = strings.TrimSuffix(w.app.Paths.Config, ".missing")
	if os.Geteuid() != 0 {
		os.Chmod(filepath.Dir(game), 0o500)
		defer os.Chmod(filepath.Dir(game), 0o755)
		w.must("list", "--client", "solo")
		contains(t, read(t, filepath.Join(w.dir, "hook.log")), "lutris hook: ")
	}
}

func TestPrelaunchUpdatesEveryClientOfThePrefix(t *testing.T) {
	w := newWorld(t, twoPrefixes)
	var shown []string
	w.app.Notify = func(title, body string) { shown = append(shown, title+": "+body) }
	w.app.Now = func() time.Time { return time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC) }
	if code := w.run("prelaunch", "--prefix", "p1"); code != 0 {
		t.Fatalf("exit %d: %s", code, w.errW)
	}
	if w.out.Len() != 0 || w.errW.Len() != 0 {
		t.Fatalf("a hook is silent: %q %q", w.out, w.errW)
	}
	if !w.exists(w.forever+"/Main") || !w.exists(w.classic+"/Rel") || w.exists(w.solo) {
		t.Fatal("both clients of the prefix, and no other prefix")
	}
	log := read(t, filepath.Join(w.dir, "prelaunch.log"))
	contains(t, log, `[2026-12-26 10:00:00] updated=["main-addon (forever)" "rel-addon (forever)" "main-addon (classic)" "rel-addon (classic)"] errors=[]`)
	if len(shown) != 1 || !strings.Contains(shown[0], "Updated: main-addon (forever), rel-addon (forever), main-addon (classic)") {
		t.Fatalf("%v", shown)
	}
	shown = nil
	w.must("prelaunch", "--prefix", "p1")
	if shown != nil {
		t.Fatal("nothing new, no message")
	}
}

func TestPrelaunchReleasesOnlyAndErrors(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	var shown []string
	w.app.Notify = func(title, body string) { shown = append(shown, body) }
	w.src.failFor["o/rel-addon"] = errBoom
	w.must("prelaunch", "--releases-only")
	if w.exists(w.forever + "/Main") {
		t.Fatal("main-branch addons are skipped")
	}
	if len(shown) != 1 || shown[0] != "Problem: o/rel-addon: boom" {
		t.Fatalf("%q", shown)
	}
	w.src.failFor = map[string]error{}
	w.src.tarballs["o/main-addon"] = tarOf(t, map[string]string{"R/R.toc": "## Interface: 110105\n"})
	shown = nil
	w.must("prelaunch")
	if len(shown) != 1 || !strings.HasPrefix(shown[0], "Updated: rel-addon") || strings.Contains(shown[0], "Problem") {
		t.Fatalf("an addon that is not for this client is not a problem: %q", shown)
	}
	w.app.Notify = nil
	w.src.failFor["o/rel-addon"] = errBoom
	w.must("prelaunch") // problems with no way to show them are still no failure
	if code := w.run("prelaunch", "--bogus"); code != 2 {
		t.Fatalf("a bad flag is a usage error: %d", code)
	}
}

func TestPrelaunchBadFlagAndMissingConfigAndBrokenClient(t *testing.T) {
	w := newWorld(t, `
[[prefix]]
name = "p1"
[[prefix.client]]
name = "forever"
addons_dir = "@FOREVER@"
`)
	w.must("prelaunch") // the client has no interface: skipped, not a failure
	contains(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "errors=[]")
	w.app.Paths.Config += ".missing"
	w.must("prelaunch")
	contains(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "no config")
	w.app.Paths.Config = strings.TrimSuffix(w.app.Paths.Config, ".missing")
	w.must("prelaunch", "--client", "nope")
	contains(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "no client matches")
	os.WriteFile(w.app.Paths.State, []byte("{"), 0o644)
	w.must("prelaunch")
}

func TestPrelaunchStateErrorIsLogged(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	os.WriteFile(w.app.Paths.State, []byte("{"), 0o644)
	w.must("prelaunch")
	contains(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "state.json")
}

func TestPrelaunchTimesOutWithoutBreakingAnInstall(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.app.Source = &slowSource{fakeSource: w.src}
	w.must("prelaunch", "--timeout", "0.05")
	contains(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "stopped after 0.05s (will try again next start)")
	lacks(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "deadline exceeded")
}

// slowSource waits for the context before it answers anything.
type slowSource struct{ *fakeSource }

func (s *slowSource) HeadSHA(ctx context.Context, repo, b string) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func (s *slowSource) LatestRelease(ctx context.Context, repo string) (github.Release, error) {
	<-ctx.Done()
	return github.Release{}, ctx.Err()
}

func TestPrelaunchLockAndLogLimit(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	lockPath := filepath.Join(w.dir, lock.Name)
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	w.must("prelaunch")
	if w.exists(w.forever) || w.exists(filepath.Join(w.dir, "prelaunch.log")) {
		t.Fatal("a run that finds another one going does nothing")
	}
	f.Close()
	for i := 0; i < 305; i++ {
		w.must("prelaunch")
	}
	if n := strings.Count(read(t, filepath.Join(w.dir, "prelaunch.log")), "\n"); n != 300 {
		t.Fatalf("the log keeps 300 lines, has %d", n)
	}
}

func TestPrelaunchCannotLock(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	w.app.Paths.State = filepath.Join(w.dir, "file", "sub", "state.json")
	os.WriteFile(filepath.Join(w.dir, "file"), nil, 0o644)
	w.must("prelaunch") // cannot make the folder: quietly does nothing
	w.app.Paths.State = filepath.Join(w.dir, "ro", "state.json")
	os.MkdirAll(filepath.Join(w.dir, "ro"), 0o500)
	defer os.Chmod(filepath.Join(w.dir, "ro"), 0o755)
	if os.Geteuid() != 0 {
		w.must("prelaunch")
	}
}

func TestShortName(t *testing.T) {
	if shortName("o/n") != "n" || shortName("n") != "n" {
		t.Fatal("shortName")
	}
}
