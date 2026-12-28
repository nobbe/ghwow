//go:build gui

package window

import (
	"context"
	"ghwow/internal/quiet"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"

	"ghwow/internal/app"
)

// ghState is what the settings dialog knows about GitHub for the sync.
type ghState struct {
	check     app.SyncCheck
	checking  bool
	login     *app.LoginCode // the code to type, once gh has given one
	loggingIn bool
	cancel    context.CancelFunc // ends a login that is waiting
	err       string             // why the last login or creation failed
	creating  bool
	note      string // what to do next, after something worked
	// the sync that is not set up yet
	suggest    app.SyncSuggestion
	suggesting bool
	repoInput  string // the repository in the field
	settingUp  bool
	copied     bool   // the login code was put on the clipboard (the button was pressed)
	syncing    bool   // the sync is running (the button for it was pressed)
	syncNote   string // what it said
}

// checkGitHub looks at GitHub off the UI thread and shows what it found.
func (w *window) checkGitHub() {
	w.gh.checking = true
	w.app.RequestUpdate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c := w.svc.CheckSync(ctx)
		w.app.Post(func() {
			w.gh.check, w.gh.checking = c, false
			w.app.RequestUpdate()
		})
	}()
}

// startLogin logs in through the browser, and checks again when it is done.
func (w *window) startLogin() {
	ctx, cancel := context.WithCancel(context.Background())
	w.gh.loggingIn, w.gh.login, w.gh.err, w.gh.cancel, w.gh.copied = true, nil, "", cancel, false
	refresh := w.gh.check.Refresh
	w.app.RequestUpdate()
	go func() {
		err := w.svc.LoginGitHub(ctx, refresh, func(c app.LoginCode) {
			w.app.Post(func() { w.gh.login = &c; w.app.RequestUpdate() })
		})
		cancel()
		w.app.Post(func() {
			w.gh.loggingIn, w.gh.login, w.gh.cancel = false, nil, nil
			if err != nil && ctx.Err() == nil {
				w.gh.err = err.Error()
			}
			w.app.RequestUpdate()
			if w.settings.Sync == "" {
				w.suggestSync()
			} else {
				w.checkGitHub()
			}
		})
	}()
}

// stopLogin gives up waiting for the browser.
func (w *window) stopLogin() {
	if w.gh.cancel != nil {
		w.gh.cancel()
	}
}

// createRepo makes the sync repository (the user pressed the button that says so).
func (w *window) createRepo() {
	w.gh.creating, w.gh.err, w.gh.note = true, "", ""
	install := w.gh.check.InstallURL
	w.app.RequestUpdate()
	go func() {
		err := w.svc.CreateSyncRepo(context.Background())
		w.app.Post(func() {
			w.gh.creating = false
			switch {
			case err != nil:
				w.gh.err = err.Error()
			case install != "":
				// ghwow's app cannot write to the new repository until it is installed on it
				w.gh.note = "The repository is created. Now install the GitHub App on it (the page is open), and come back."
				openPage(install)
			}
			w.app.RequestUpdate()
			w.checkGitHub()
		})
	}()
}

// openPage opens a web page in the user's browser.
func openPage(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = quiet.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

// githubStatus is what the dialog says about GitHub under the switch for the settings sync.
func (w *window) githubStatus() []ui.View {
	g := &w.gh
	say := func(text, style string) ui.View {
		return ui.Label(text).Style(style).WrapMode(gui.WrapWordChar)
	}
	switch {
	case g.loggingIn:
		return w.loginWaiting()
	case g.creating:
		return []ui.View{say("Creating "+g.check.Repo+" ...", modern.MutedText)}
	case g.checking && g.check.Message == "":
		return []ui.View{say("Checking GitHub ...", modern.MutedText)}
	}
	c := g.check
	var out []ui.View
	switch {
	case c.State == app.SyncReady:
		out = append(out, say(c.Message, modern.Success))
	case c.Problem():
		out = append(out, say(c.Message, modern.Warning))
	}
	if g.err != "" {
		out = append(out, say(g.err, modern.Warning))
	}
	if g.note != "" {
		out = append(out, say(g.note, modern.Success))
	}
	if g.syncNote != "" {
		out = append(out, say(g.syncNote, modern.Success))
	}
	buttons := w.statusButtons(c)
	// one under the other: there can be four, and the dialog is not wide
	for _, b := range buttons {
		out = append(out, ui.HBox(b))
	}
	return out
}

// statusButtons are the buttons that go with what the check found, one under the other in the
// dialog: sync now when it works, log in, install the app, create the repository, check again.
func (w *window) statusButtons(c app.SyncCheck) []ui.View {
	g := &w.gh
	var buttons []ui.View
	if (c.State == app.SyncReady || c.State == app.SyncFolder) && w.svc.SyncNow != nil {
		label := "Sync now"
		if g.syncing {
			label = "Syncing ..."
		}
		buttons = append(buttons, ui.Button().Content(ui.Label(label)).Enabled(!g.syncing).OnClick(w.syncNow))
	}
	if c.CanLogin {
		label := "Log in to GitHub"
		if c.Refresh {
			label = "Give ghwow access to private repositories"
		}
		buttons = append(buttons, ui.Button().Content(ui.Label(label)).OnClick(w.startLogin))
	}
	if c.InstallURL != "" {
		url := c.InstallURL
		buttons = append(buttons, ui.Button("Install the GitHub App").OnClick(func() { openPage(url) }))
	}
	if c.CanCreate {
		buttons = append(buttons, ui.Button("Create private repo "+c.Repo).OnClick(w.createRepo))
	}
	if c.NewRepoURL != "" {
		url := c.NewRepoURL
		buttons = append(buttons, ui.Button("Create it on github.com").OnClick(func() { openPage(url) }))
	}
	if c.Problem() || g.err != "" {
		buttons = append(buttons, ui.Button("Check again").OnClick(w.checkGitHub))
	}
	return buttons
}

// loginWaiting is what the dialog shows while gh waits for the browser.
func (w *window) loginWaiting() []ui.View {
	out := []ui.View{}
	if c := w.gh.login; c != nil {
		copyLabel := "Copy code"
		if w.gh.copied {
			copyLabel = "Copied"
		}
		out = append(out,
			ui.Label("Open this page and type the code:").WrapMode(gui.WrapWordChar),
			// a button with the address as its text: pressing it opens the page
			ui.HBox(ui.Button().Content(ui.Label(c.URL).Style(modern.PrimaryContent)).Style(modern.Primary).OnClick(func() { openGitHubPage(c.URL) })),
			ui.HBox(ui.Label(c.Code).Selectable(true), ui.Button().Content(ui.Label(copyLabel)).OnClick(func() { w.copyCode(c.Code) })).Spacing(12).CrossAlign(layout.CrossCenter),
		)
	} else {
		out = append(out, ui.Label("Starting the login ...").Style(modern.MutedText))
	}
	out = append(out,
		ui.Label("Waiting for you to approve it in the browser.").Style(modern.MutedText),
		ui.HBox(ui.Button("Cancel").OnClick(w.stopLogin)).MainAlign(layout.MainStart),
	)
	return out
}

// copyCode puts the login code on the clipboard (the person pressed the button for it).
func (w *window) copyCode(code string) {
	go func() {
		err := w.app.Clipboard().SetText(code)
		w.app.Post(func() {
			w.gh.copied = err == nil
			if err != nil {
				w.gh.err = "Could not copy the code: " + err.Error()
			}
			w.app.RequestUpdate()
		})
	}()
}

// openGitHubPage opens a page that GitHub's answer named, but only if it is on github.com: the
// address came over the network, and it ends up in a program that is started.
func openGitHubPage(url string) {
	if strings.HasPrefix(url, "https://github.com/") {
		openPage(url)
	}
}
