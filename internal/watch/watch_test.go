package watch

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestMatchers(t *testing.T) {
	for _, tc := range []struct {
		prog           string
		launcher, game bool
	}{
		{`C:\Program Files (x86)\Battle.net\Battle.net.exe`, true, false},
		{`Battle.net.exe`, true, false},
		{`C:\Program Files (x86)\Battle.net\Battle.net Helper.exe`, false, false},
		{`C:\Program Files (x86)\World of Warcraft\_forever_\Wow.exe`, false, true},
		{`Z:\home\u\wow\_classic_\WowClassic.exe`, false, true},
		{`/home/u/wow/_anniversary_/WowB.exe`, false, true},
		{`wow-64.exe`, false, true},
		{`C:\Games\Bowwow.exe`, false, false},
		{`/usr/bin/wine-preloader`, false, false},
		{``, false, false},
	} {
		if IsLauncher(tc.prog) != tc.launcher || IsGame(tc.prog) != tc.game {
			t.Errorf("%q: launcher %v game %v", tc.prog, IsLauncher(tc.prog), IsGame(tc.prog))
		}
	}
	if AnyGame([]string{"a", "Wow.exe"}) != true || AnyGame([]string{"a"}) {
		t.Error("AnyGame")
	}
}

func TestParseTasklist(t *testing.T) {
	out := "\"System Idle Process\",\"0\",\"Services\",\"0\",\"8 K\"\r\n\"Battle.net.exe\",\"1234\",\"Console\",\"1\",\"123,456 K\"\r\n\"Wow.exe\",\"99\",\"Console\",\"1\",\"1 K\"\r\n\r\n"
	got := parseTasklist(out)
	if !reflect.DeepEqual(got, []string{"System Idle Process", "Battle.net.exe", "Wow.exe"}) {
		t.Fatalf("%q", got)
	}
	if len(parseTasklist("")) != 0 {
		t.Fatal("empty")
	}
}

// script feeds a watcher a list of program lists, one per look, and records what it did.
type script struct {
	looks  [][]string
	events []string
	w      *Watcher
}

func newScript(looks ...[]string) *script {
	s := &script{looks: looks}
	s.w = &Watcher{
		Procs: func() ([]string, error) {
			l := s.looks[0]
			s.looks = s.looks[1:]
			return l, nil
		},
		Before: func(context.Context) { s.events = append(s.events, "before") },
		After:  func(context.Context) { s.events = append(s.events, "after") },
		Say:    func(m string) { s.events = append(s.events, m) },
	}
	return s
}

func (s *script) run(t *testing.T) string {
	t.Helper()
	for len(s.looks) > 0 {
		if err := s.w.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return join(s.events)
}

func join(e []string) string {
	out := ""
	for i, s := range e {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

var (
	none     = []string{"bash"}
	launcher = []string{"bash", "Battle.net.exe"}
	both     = []string{"Battle.net.exe", `C:\x\Wow.exe`}
	gameOnly = []string{`C:\x\Wow.exe`}
)

func TestBattleNetStartingMeansUpdatesBeforePlay(t *testing.T) {
	s := newScript(none, none, launcher, launcher, both, both, launcher, none)
	got := s.run(t)
	want := "Battle.net is open,before,WoW started,WoW closed,after,Battle.net is open,before"
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
}

func TestEachBattleNetSessionIsUpdatedOnce(t *testing.T) {
	s := newScript(launcher, launcher, launcher, none, launcher)
	if got := s.run(t); got != "Battle.net is open,before,Battle.net is open,before" {
		t.Fatal(got)
	}
}

func TestAGameThatIsAlreadyRunningOnlyHasItsEndNoticed(t *testing.T) {
	s := newScript(both, both, launcher)
	if got := s.run(t); got != "WoW started,WoW closed,after,Battle.net is open,before" {
		// the game was running when watching began, so only its end counts; Battle.net being open
		// afterwards is the time to update
		t.Fatal(got)
	}
}

func TestGameWithoutBattleNetGetsOnlyAfter(t *testing.T) {
	s := newScript(none, gameOnly, none)
	if got := s.run(t); got != "WoW started,WoW closed,after" {
		t.Fatal(got)
	}
}

func TestNoSayIsFine(t *testing.T) {
	s := newScript(launcher)
	s.w.Say = nil
	s.run(t)
	if join(s.events) != "before" {
		t.Fatal(s.events)
	}
}

func TestRunFailsAtOnceWhenProgramsCannotBeListed(t *testing.T) {
	w := &Watcher{Procs: func() ([]string, error) { return nil, errors.New("no") }}
	if err := w.Run(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
}

func TestRunKeepsLookingUntilStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	var events []string
	w := &Watcher{
		Every: time.Millisecond,
		Procs: func() ([]string, error) {
			calls++
			switch {
			case calls == 2:
				return nil, errors.New("a missed look") // later failures are ignored
			case calls == 3:
				return launcher, nil
			case calls > 5:
				cancel()
			}
			return none, nil
		},
		Before: func(context.Context) { events = append(events, "before") },
		After:  func(context.Context) { events = append(events, "after") },
	}
	if err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if join(events) != "before" {
		t.Fatal(events)
	}
	// the default interval is used when none is given
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if err := (&Watcher{Procs: func() ([]string, error) { return none, nil }}).Run(ctx2); err != nil {
		t.Fatal(err)
	}
}
