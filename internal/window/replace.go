//go:build gui

package window

import (
	"context"
	"fmt"
	"strings"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/app"
)

// replacing is an addon that would replace folders ghwow did not install: nothing happens until the
// user says so.
type replacing struct {
	found   app.Found
	folders []string
}

func (w *window) closeReplace() {
	w.replacing = nil
	w.app.RequestUpdate()
}

func (w *window) replace() {
	r := w.replacing
	w.replacing = nil
	if r != nil {
		w.addFoundAs(r.found, r.folders) // only the folders the dialog showed
	}
}

// replaceDialog asks before folders that are not ghwow's are replaced (closed, it shows nothing).
func (w *window) replaceDialog() ui.View {
	r := w.replacing
	if r == nil {
		return wui.Dialog(ui.Label("")).Opened(false)
	}
	text := r.found.Name() + " brings the folders " + strings.Join(r.folders, ", ") +
		", and they are in your AddOns folder already without ghwow having installed them: you put them there, or another addon did. " +
		"Replacing them deletes what is there now. Their saved settings are kept."
	body := []ui.View{
		ui.Label("Replace existing folders?"),
		ui.Label(text).WrapMode(gui.WrapWordChar),
		ui.HBox(
			ui.Button("Cancel").OnClick(w.closeReplace),
			ui.Button().Content(ui.Label("Replace and install").Style(modern.Warning)).OnClick(w.replace),
		).Spacing(12).MainAlign(layout.MainEnd),
	}
	return wui.Dialog(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).MinWidth(420).MaxWidth(520)).Padding(24).
		CloseOnOutside(true).OnCloseRequest(w.closeReplace).Opened(true)
}

// guessButton is the button in the open line of an addon that is not from GitHub, when its .toc
// points to a repository. It looks the repository up; adding it goes through the same questions as
// any other add (if the folders are there already, the replace dialog asks).
func (w *window) guessButton(r app.Row) ui.View {
	if r.Guess == "" {
		return w.matchButton(r)
	}
	return ui.VBox(
		ui.Label("Its .toc points to github.com/"+r.Guess).Style(modern.MutedText),
		ui.HBox(ui.Button("Add "+r.Guess+" from GitHub ...").Enabled(!w.busy).OnClick(func() { w.addGuess(r) })),
	).Spacing(4).CrossAlign(layout.CrossStart)
}

// addGuess looks the guessed repository up, and then adds it as a search result is added.
func (w *window) addGuess(r app.Row) {
	w.task("Looking up "+r.Guess, func(ctx context.Context, key string) (func(), string, bool, error) {
		f, err := w.svc.Lookup(ctx, key, r.Guess)
		if err != nil {
			return nil, "", false, err
		}
		if f.Installed {
			return nil, "", false, fmt.Errorf("%s is on the list already", f.Repo)
		}
		return func() { w.addFound(f) }, "", false, nil
	})
}
