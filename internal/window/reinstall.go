//go:build gui

package window

import (
	"context"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/app"
)

// reinstallAsk is what the reinstall dialog asks about: one addon.
type reinstallAsk struct {
	repos []string
	name  string
}

// reinstallButton asks to reinstall one addon, in the open line of the addon.
func (w *window) reinstallButton(r app.Row) ui.View {
	return ui.Button("Reinstall ...").Enabled(!w.busy).OnClick(func() {
		w.reinstalling = &reinstallAsk{repos: []string{r.Repo}, name: r.Name()}
		w.app.RequestUpdate()
	})
}

func (w *window) closeReinstall() {
	w.reinstalling = nil
	w.app.RequestUpdate()
}

// reinstall fetches what the dialog asked about again, even if it is up to date.
func (w *window) reinstall() {
	a := w.reinstalling
	w.reinstalling = nil
	if a == nil {
		return
	}
	w.work("Reinstalling "+a.name, func(ctx context.Context, key string) ([]app.Row, string, bool, error) {
		rep, err := w.svc.Update(ctx, key, a.repos, true)
		if err != nil {
			return nil, "", false, err
		}
		rows, err := w.svc.Check(ctx, key)
		msg := rep.Summary()
		if len(rep.Updated) > 0 {
			msg += " - type /reload in the game"
		}
		return rows, msg, len(rep.Failed) == 0, err
	})
}

// reinstallDialog asks before addons are fetched again (closed, it shows nothing).
func (w *window) reinstallDialog() ui.View {
	a := w.reinstalling
	if a == nil {
		return wui.Dialog(ui.Label("")).Opened(false)
	}
	text := "Fetches " + a.name + " from GitHub again, even if it is up to date, and replaces its folders in this client. " +
		"Saved settings are kept. Folders you changed by hand inside the addon are overwritten."
	body := []ui.View{ui.Label("Reinstall " + a.name + "?"), ui.Label(text).WrapMode(gui.WrapWordChar)}
	body = append(body, ui.HBox(
		ui.Button("Cancel").OnClick(w.closeReinstall),
		ui.Button().Content(ui.Label("Reinstall").Style(modern.PrimaryContent)).Style(modern.Primary).OnClick(w.reinstall),
	).Spacing(12).MainAlign(layout.MainEnd))
	return wui.Dialog(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).MinWidth(420).MaxWidth(520)).Padding(24).
		CloseOnOutside(true).OnCloseRequest(w.closeReinstall).Opened(true)
}
