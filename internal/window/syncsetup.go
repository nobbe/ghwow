//go:build gui

package window

import (
	"context"
	"strings"
	"time"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
)

// suggestSync looks at GitHub for the settings of a person who has no sync yet: logged in or not,
// and the repository to suggest.
func (w *window) suggestSync() {
	w.gh.suggesting = true
	w.app.RequestUpdate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s := w.svc.SuggestSync(ctx)
		w.app.Post(func() {
			w.gh.suggest, w.gh.suggesting = s, false
			if w.gh.repoInput == "" {
				w.gh.repoInput = s.Repo
			}
			w.app.RequestUpdate()
		})
	}()
}

// setupSync turns the sync on with the repository in the field (the person pressed the button): it
// is saved, and made if it is not there and the login may make it.
func (w *window) setupSync() {
	repo := strings.TrimSpace(w.gh.repoInput)
	w.gh.settingUp, w.gh.err, w.gh.note = true, "", ""
	w.app.RequestUpdate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		c, err := w.svc.SetupSync(ctx, repo)
		st, serr := w.svc.Settings() // the choice may have been saved even when making the repository failed
		w.app.Post(func() {
			w.gh.settingUp = false
			if err != nil {
				w.gh.err = err.Error()
			}
			if serr == nil {
				w.settings = st
			}
			w.gh.check = c
			w.app.RequestUpdate()
			if w.settings.Sync != "" {
				w.checkGitHub()
			}
		})
	}()
}

// syncNow runs the sync at once (the person pressed the button) and shows what it said.
func (w *window) syncNow() {
	w.gh.syncing, w.gh.syncNote, w.gh.err = true, "", ""
	w.app.RequestUpdate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		out, err := w.svc.SyncNow(ctx)
		w.app.Post(func() {
			w.gh.syncing = false
			if err != nil {
				w.gh.err = firstLines(err.Error()+"\n"+out, 3)
			} else {
				w.gh.syncNote = "Synced. " + firstLines(out, 3)
			}
			w.app.RequestUpdate()
		})
	}()
}

// firstLines keeps the first n lines of a text: enough to say what happened in a dialog.
func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = append(lines[:n], "...")
	}
	return strings.Join(lines, "\n")
}

// syncSetupView is what the settings show when no sync is set up: the way there, one step at a
// time. First a login to GitHub, then the name of a private repository (suggested, and made when
// it is not there), then the sync runs.
func (w *window) syncSetupView() []ui.View {
	g := &w.gh
	intro := hint("Sync keeps your addon list, and the settings of your addons, the same on all your computers. It goes through a private repository on your GitHub account.")
	switch {
	case g.loggingIn:
		return append([]ui.View{intro}, w.loginWaiting()...)
	case g.settingUp:
		return []ui.View{intro, ui.Label("Setting up the sync ...").Style(modern.MutedText)}
	case g.suggesting && g.suggest.Account == "" && g.suggest.Message == "":
		return []ui.View{intro, ui.Label("Looking at GitHub ...").Style(modern.MutedText)}
	}
	out := []ui.View{intro}
	if g.err != "" {
		out = append(out, ui.Label(g.err).Style(modern.Warning).WrapMode(gui.WrapWordChar))
	}
	s := g.suggest
	if s.Account == "" {
		out = append(out, ui.Label(s.Message).Style(modern.MutedText).WrapMode(gui.WrapWordChar))
		if s.CanLogin {
			out = append(out, ui.HBox(ui.Button().Content(ui.Label("Log in to GitHub").Style(modern.PrimaryContent)).Style(modern.Primary).OnClick(w.startLogin)))
		}
		return append(out, ui.HBox(ui.Button("Check again").OnClick(w.suggestSync)))
	}
	return append(out,
		ui.Label("Logged in to GitHub as "+s.Account+".").Style(modern.Success),
		ui.Label("Repository to keep it in:"),
		ui.TextInput().Text(g.repoInput).Placeholder(s.Repo).OnText(func(t string) { g.repoInput = t; w.app.RequestUpdate() }),
		hint("It is made for you, private, if it is not there. You can name one you have already."),
		ui.HBox(ui.Button().Content(ui.Label("Set up sync").Style(modern.PrimaryContent)).Style(modern.Primary).
			Enabled(strings.TrimSpace(g.repoInput) != "").OnClick(w.setupSync)),
	)
}

// joinSync lets this computer's prefixes share the list another computer left in the sync target,
// when the prefixes are called differently, once a session. It only joins: the addons themselves
// come with the next start of the game (the hook, which leaves branch-following addons alone) or
// when the person presses Sync now.
func (w *window) joinSync(key string) {
	if w.joined || w.svc.JoinSync == nil {
		return
	}
	w.joined = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		told, err := w.svc.JoinSync(ctx)
		if err != nil || len(told) == 0 {
			return
		}
		msg := strings.Join(told, "; ") + ". Press Sync now in the settings to fetch the addons."
		w.app.Post(func() {
			if key == w.current && !w.busy {
				if rows, rerr := w.svc.Rows(key); rerr == nil {
					w.set(rows, msg, true)
				}
			}
			w.app.RequestUpdate()
		})
	}()
}
