package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWatchUpdatesWhenBattleNetStartsAndSendsUpWhenTheGameCloses(t *testing.T) {
	a, _, remote := syncedPair(t)
	os.WriteFile(a.svFile("Main.lua"), []byte("Main = {5}\n"), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	looks := [][]string{{"Battle.net.exe"}, {"Battle.net.exe", `C:\x\Wow.exe`}, {"Battle.net.exe"}}
	a.app.Procs = func() ([]string, error) {
		if len(looks) == 0 {
			cancel()
			return nil, nil
		}
		l := looks[0]
		looks = looks[1:]
		return l, nil
	}
	o := defaultWatch()
	o.every = time.Millisecond
	var said []string
	if err := a.app.watching(ctx, o, func(s string) { said = append(said, s) }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(said, "|") != "Battle.net is open|WoW started|WoW closed|Battle.net is open" {
		t.Fatalf("%q", said)
	}
	contains(t, read(t, filepath.Join(a.dir, "prelaunch.log")), "errors=[]")
	contains(t, read(t, filepath.Join(a.dir, "postexit.log")), "forever settings: 0 pulled, 1 pushed")
	if _, err := os.Stat(filepath.Join(remote, "p1.forever.settings.json")); err != nil {
		t.Fatal("the settings went up when the game closed")
	}
}

func TestWatchCommandPassesItsFlagsOn(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	w.app.Procs = func() ([]string, error) {
		calls++
		if calls > 1 {
			cancel()
		}
		return []string{"Battle.net.exe"}, nil
	}
	if code := w.runCtx(ctx, "watch", "--prefix", "p1", "--client", "forever", "--all", "--timeout", "30", "--releases-only", "--interval", "1s"); code != 0 {
		t.Fatalf("exit %d: %s", code, w.errW)
	}
	contains(t, w.out.String(), "Watching for Battle.net and WoW (every 1s)", "Battle.net is open")
	contains(t, read(t, filepath.Join(w.dir, "prelaunch.log")), "errors=[]")
	if _, err := os.Stat(filepath.Join(w.forever, "Main")); err == nil {
		t.Fatal("--releases-only skips the branch addon")
	}
}

func TestWatchErrors(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	if code := w.run("watch"); code != 1 {
		t.Fatalf("a system that cannot be watched: %d", code)
	}
	contains(t, w.errW.String(), "not supported")
	w.app.Procs = func() ([]string, error) { return nil, errors.New("nope") }
	if code := w.run("watch"); code != 1 {
		t.Fatalf("exit %d", code)
	}
	contains(t, w.errW.String(), "cannot list the running programs")
	if code := w.run("watch", "--interval", "10ms"); code != 2 {
		t.Fatalf("too short an interval is a usage error: %d", code)
	}
	if code := w.run("watch", "--bogus"); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestWatchRunsBehindTheWindow(t *testing.T) {
	w := newWorld(t, onePrefixOneClient)
	ctx, cancel := context.WithCancel(context.Background())
	w.app.Procs = func() ([]string, error) { cancel(); return nil, nil }
	if err := w.app.Watch(ctx); err != nil {
		t.Fatal(err)
	}
}
