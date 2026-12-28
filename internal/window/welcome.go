//go:build gui

package window

import (
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"
	"runtime"

	"ghwow/internal/app"
)

// welcomeState is the first start: there is no config, so the window asks where the game is.
type welcomeState struct {
	on       bool
	scanning bool
	found    []app.FoundClient
	picked   map[string]bool
	path     string
	err      string
	saving   bool
}

// beginSetup shows the welcome page and looks for installed clients in the background.
func (w *window) beginSetup() {
	w.welcome = welcomeState{on: true, scanning: true, picked: map[string]bool{}}
	go func() {
		found := w.svc.FindClients()
		w.app.Post(func() {
			w.welcome.found, w.welcome.scanning = found, false
			for _, f := range found {
				w.welcome.picked[f.Key()] = true
			}
			w.app.RequestUpdate()
		})
	}()
}

// chosenDirs are the AddOns folders to set up: the ticked ones, and the path that was typed.
func (w *window) chosenDirs() []string {
	var dirs []string
	for _, f := range w.welcome.found {
		if w.welcome.picked[f.Key()] {
			dirs = append(dirs, f.AddonsDir)
		}
	}
	if p := w.welcome.path; p != "" {
		dirs = append(dirs, p)
	}
	return dirs
}

// finishSetup writes the config, and then goes on as if it had been there.
func (w *window) finishSetup() {
	dirs := w.chosenDirs()
	w.welcome.saving, w.welcome.err = true, ""
	w.app.RequestUpdate()
	go func() {
		err := w.svc.AddClients(dirs)
		w.app.Post(func() {
			w.welcome.saving = false
			if err != nil {
				w.welcome.err = err.Error()
			} else {
				w.welcome = welcomeState{}
				w.started = false
				w.start()
			}
			w.app.RequestUpdate()
		})
	}()
}

// welcomeView is the page.
func (w *window) welcomeView() ui.View {
	ws := &w.welcome
	body := append(w.versionLine(),
		ui.HBox(
			ui.Image(w.logo()).ContentSize(64, 64),
			ui.VBox(ui.HBox(ui.Label("Welcome to ghwow").Style("app-title"), ui.Label(w.ownVersion()).Style(modern.MutedText)).Spacing(8).CrossAlign(layout.CrossEnd),
				ui.Label("Install and update World of Warcraft addons from GitHub.").Style(modern.MutedText)).Spacing(0).MainWeight(1),
		).Spacing(12).CrossAlign(layout.CrossCenter),
		ui.Label("Where is your game?"),
	)
	switch {
	case ws.scanning:
		body = append(body, hint("Looking for installed clients ..."))
	case len(ws.found) == 0:
		body = append(body, hint("No installed client was found. Type the folder of the client below."))
	default:
		body = append(body, hint("Tick the clients ghwow should look after:"))
		for _, f := range ws.found {
			key := f.Key()
			body = append(body,
				wui.Switch(f.Prefix+" / "+f.Name).Checked(ws.picked[key]).OnChange(func(on bool) { ws.picked[key] = on; w.app.RequestUpdate() }),
				hint(f.AddonsDir),
			)
		}
	}
	body = append(body,
		ui.Label("Or point to a client yourself:"),
		ui.TextInput().Text(ws.path).Placeholder(pathExample()).
			OnText(func(s string) { ws.path = s; w.app.RequestUpdate() }),
	)
	if ws.err != "" {
		body = append(body, ui.Label(ws.err).Style(modern.Warning).WrapMode(gui.WrapWordChar))
	}
	ready := len(w.chosenDirs()) > 0 && !ws.saving && !ws.scanning
	body = append(body, ui.HBox(
		ui.Button().Content(ui.Label("Set up").Style(modern.PrimaryContent)).Style(modern.Primary).Enabled(ready).OnClick(w.finishSetup),
	).MainAlign(layout.MainEnd))
	return ui.ScrollView(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).Padding(16)).Direction(ui.ScrollVertical)
}

// pathExample is what the field for the folder of a client shows as an example.
func pathExample() string {
	if runtime.GOOS == "windows" {
		return `D:\Games\World of Warcraft\_retail_  (or its Interface\AddOns folder)`
	}
	return "/path/to/World of Warcraft/_retail_  (or its Interface/AddOns folder)"
}
