//go:build gui

package window

import (
	"context"
	"fmt"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/app"
)

// reinstallAsk is what the reinstall dialog asks about: one addon, or (no repos) all of them.
type reinstallAsk struct {
	repos []string
	name  string
	count int
}

// githubCount is how many of the addons of the client are from GitHub.
func githubCount(rows []app.Row) (n int) {
	for _, r := range rows {
		if !r.Local {
			n++
		}
	}
	return n
}

// reinstallAllButton asks to reinstall every addon from GitHub. It only asks.
func (w *window) reinstallAllButton() ui.View {
	n := githubCount(w.rows)
	return ui.Button("Reinstall all ...").Enabled(!w.busy && n > 0).Tooltip("Fetch every addon from GitHub again, even those that are up to date").
		OnClick(func() {
			w.reinstalling = &reinstallAsk{name: fmt.Sprintf("%d addons", n), count: n}
			w.app.RequestUpdate()
		})
}

// reinstallButton asks to reinstall one addon, in the open line of the addon.
func (w *window) reinstallButton(r app.Row) ui.View {
	return ui.Button("Reinstall ...").Enabled(!w.busy).OnClick(func() {
		w.reinstalling = &reinstallAsk{repos: []string{r.Repo}, name: r.Name(), count: 1}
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
		"Saved settings are kept. Addons that are not from GitHub are not touched. Folders you changed by hand inside these addons are overwritten."
	if a.count > 1 {
		text += " This can take a while."
	}
	body := []ui.View{ui.Label("Reinstall " + a.name + "?"), ui.Label(text).WrapMode(gui.WrapWordChar)}
	body = append(body, ui.HBox(
		ui.Button("Cancel").OnClick(w.closeReinstall),
		ui.Button().Content(ui.Label("Reinstall").Style(modern.PrimaryContent)).Style(modern.Primary).OnClick(w.reinstall),
	).Spacing(12).MainAlign(layout.MainEnd))
	return wui.Dialog(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).MinWidth(420).MaxWidth(520)).Padding(24).
		CloseOnOutside(true).OnCloseRequest(w.closeReinstall).Opened(true)
}
