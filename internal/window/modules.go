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

// moduleList is what was found for the modules of an installed addon. Nothing is installed by looking.
type moduleList struct {
	row app.Row
	res app.ModulesResult
}

// modulesButton looks on GitHub for the addons that need this one (the modules of BigWigs).
func (w *window) modulesButton(r app.Row) ui.View {
	return ui.Button("Install modules ...").Enabled(!w.busy && len(r.Folders) > 0).OnClick(func() { w.findModules(r) })
}

func (w *window) findModules(r app.Row) {
	w.task("Looking for modules of "+r.Name()+" on GitHub", func(ctx context.Context, key string) (func(), string, bool, error) {
		res, err := w.svc.Modules(ctx, key, r)
		if err != nil {
			return nil, "", false, err
		}
		return func() { w.modules = &moduleList{row: r, res: res}; w.app.RequestUpdate() }, "", false, nil
	})
}

func (w *window) closeModules() {
	w.modules = nil
	w.app.RequestUpdate()
}

// modulesDialog lists the addons that need the addon (closed, it shows nothing).
func (w *window) modulesDialog() ui.View {
	m := w.modules
	if m == nil {
		return wui.Dialog(ui.Label("")).Opened(false)
	}
	body := []ui.View{ui.Label("Modules for " + m.row.Name())}
	if len(m.res.Found) == 0 {
		body = append(body, ui.Label("No addon was found on GitHub that needs "+m.row.Name()+" for this client.").WrapMode(gui.WrapWordChar))
	} else {
		body = append(body, hint("These addons list "+m.row.Name()+" as a requirement. Look at the owner before you add one: anyone can publish a repository."))
		for _, f := range m.res.Found {
			f := f
			var act ui.View = ui.Button("Add").Enabled(!w.busy).OnClick(func() { w.modules = nil; w.addFound(f) })
			if f.Installed {
				act = cell("installed", modern.Success)
			}
			body = append(body, ui.HBox(
				ui.VBox(
					ui.Label(fmt.Sprintf("%s  (%d stars, owner %s)", f.Repo, f.Stars, ownerOf(f.Repo))).WrapMode(gui.WrapWordChar),
					ui.Label(f.Desc).Style(modern.MutedText).WrapMode(gui.WrapWordChar),
				).Spacing(2).MainWeight(1),
				act,
			).Spacing(8).CrossAlign(layout.CrossCenter))
		}
	}
	if !m.res.Complete && len(m.res.Found) > 0 {
		body = append(body, hint("GitHub's answer was cut off, so some modules may be missing."))
	}
	if m.res.Note != "" {
		body = append(body, ui.Label(m.res.Note).Style(modern.Warning).WrapMode(gui.WrapWordChar))
	}
	// the list scrolls when it is long; Close stays where it is under it
	scroll := ui.ScrollView(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).Padding(2)).Direction(ui.ScrollVertical).MainWeight(1)
	closeRow := ui.HBox(ui.Button("Close").OnClick(w.closeModules)).MainAlign(layout.MainEnd)
	return wui.Dialog(ui.VBox(scroll, closeRow).Spacing(12).CrossAlign(layout.CrossStretch).MinWidth(420).MaxWidth(520).MaxHeight(dialogHeight)).Padding(24).
		CloseOnOutside(true).OnCloseRequest(w.closeModules).Opened(true)
}
