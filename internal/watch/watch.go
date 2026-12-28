// Package watch notices that Battle.net or the game starts or stops, so that the addons can be brought
// up to date before the player presses Play, and the settings sent up when the game has closed. It
// only looks at the list of running programs: it needs no hook in Lutris, Steam or Windows, and it
// changes nothing outside the WoW folders and ghwow's own.
package watch

import (
	"context"
	"encoding/csv"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// gameName matches the game's program: Wow.exe, WowClassic.exe, WowB.exe and the like.
var gameName = regexp.MustCompile(`^wow[a-z0-9_-]*\.exe$`)

const launcherName = "battle.net.exe"

// base is the file name of a program path that may be a Windows one (as under Wine) or a Unix one.
func base(path string) string {
	if i := strings.LastIndexAny(path, `\/`); i >= 0 {
		path = path[i+1:]
	}
	return strings.ToLower(path)
}

// IsLauncher says whether a program is the Battle.net app (not one of its helpers).
func IsLauncher(program string) bool { return base(program) == launcherName }

// IsGame says whether a program is the game.
func IsGame(program string) bool { return gameName.MatchString(base(program)) }

// Any says whether one of the programs is the game.
func AnyGame(programs []string) bool {
	for _, p := range programs {
		if IsGame(p) {
			return true
		}
	}
	return false
}

func classify(programs []string) (launcher, game bool) {
	for _, p := range programs {
		launcher = launcher || IsLauncher(p)
		game = game || IsGame(p)
	}
	return launcher, game
}

// parseTasklist reads the image names from `tasklist /FO CSV /NH`, whose lines look like
// "Wow.exe","1234","Console","1","123,456 K".
func parseTasklist(out string) []string {
	var names []string
	r := csv.NewReader(strings.NewReader(out))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	for {
		rec, err := r.Read()
		if err != nil && rec == nil {
			break
		}
		if len(rec) > 0 && rec[0] != "" {
			names = append(names, rec[0])
		}
	}
	return names
}

// Watcher follows the launcher and the game by looking at the running programs every so often.
type Watcher struct {
	// Procs lists the programs that run: for each, the path or name of what it runs.
	Procs func() ([]string, error)
	Every time.Duration
	// Before is called when Battle.net has started, or when the game has closed with Battle.net
	// still open: the time to bring the addons up to date, before the game is started again.
	Before func(ctx context.Context)
	// After is called when the game has closed.
	After func(ctx context.Context)
	// Say, if set, is told what the watcher noticed.
	Say func(string)

	launcher, game bool
}

func (w *Watcher) say(s string) {
	if w.Say != nil {
		w.Say(s)
	}
}

// Step looks once and acts on what changed since the last look. The game that is already running
// when the watching starts is not a start: only its end is noticed.
func (w *Watcher) Step(ctx context.Context) error {
	programs, err := w.Procs()
	if err != nil {
		return err
	}
	launcher, game := classify(programs)
	before := launcher && !w.launcher && !game
	if game && !w.game {
		w.say("WoW started")
	}
	if !game && w.game {
		w.say("WoW closed")
		w.After(ctx)
		before = before || launcher
	}
	if before {
		w.say("Battle.net is open")
		w.Before(ctx)
	}
	w.launcher, w.game = launcher, game
	return nil
}

// Run watches until ctx ends. It fails at once if the programs cannot be listed at all (not
// supported here); a failure later is just a missed look.
func (w *Watcher) Run(ctx context.Context) error {
	every := w.Every
	if every <= 0 {
		every = 5 * time.Second
	}
	if err := w.Step(ctx); err != nil {
		return fmt.Errorf("cannot list the running programs: %w", err)
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			_ = w.Step(ctx)
		}
	}
}
