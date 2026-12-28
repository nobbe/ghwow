//go:build gui

package window

import (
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
