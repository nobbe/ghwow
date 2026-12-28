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

// removeButton is the button in the open line of an installed addon. It only asks: nothing is
// deleted before the dialog is answered.
func (w *window) removeButton(r app.Row) ui.View {
	return ui.HBox(ui.Button("Remove ...").Enabled(!w.busy).OnClick(func() {
		w.removing = &r
		w.app.RequestUpdate()
	}))
}

// removeLocalButton is the button of an addon that is not from GitHub. Like removeButton it only
// asks.
func (w *window) removeLocalButton(r app.Row) ui.View {
	return ui.HBox(ui.Button("Delete the folder ...").Enabled(!w.busy).OnClick(func() {
		w.removing = &r
		w.app.RequestUpdate()
	}))
}

// sameClients are the clients that share the addon list with the open client: the ones a removal
// reaches.
func (w *window) sameClients() []string {
	prefix := ""
	for _, c := range w.clients {
		if c.Key == w.current {
			prefix = c.Prefix
		}
	}
	var names []string
	for _, c := range w.clients {
		if c.Prefix == prefix && c.Err == "" {
			names = append(names, c.Name)
		}
	}
	return names
}

// needing are the names of the installed addons that need the addon, and would stop working.
func (w *window) needing(repo string) []string {
	var names []string
	for _, o := range w.rows {
		for _, n := range o.Needs {
			if n == repo {
				names = append(names, o.Name())
			}
		}
	}
	return names
}

func (w *window) closeRemove() {
	w.removing = nil
	w.app.RequestUpdate()
}

// remove uninstalls the addon the dialog asked about.
func (w *window) remove() {
	r := w.removing
	w.removing = nil
	if r == nil {
		return
	}
	delete(w.opened, "my:"+r.Repo)
	w.work("Removing "+r.Name(), func(ctx context.Context, key string) ([]app.Row, string, bool, error) {
		remove := w.svc.Remove
		if r.Local {
			remove = w.svc.RemoveLocal
		}
		if err := remove(ctx, key, r.Repo); err != nil {
			return nil, "", false, err
		}
		rows, err := w.svc.Rows(key)
		return rows, "Removed " + r.Name() + " - type /reload in the game", true, err
	})
}

// removeDialog asks before an addon is removed (closed, it shows nothing).
func (w *window) removeDialog() ui.View {
	r := w.removing
	if r == nil {
		return wui.Dialog(ui.Label("")).Opened(false)
	}
	where := strings.Join(w.sameClients(), ", ")
	text := "This deletes its folders"
	if len(r.Folders) > 0 {
		text += " (" + strings.Join(r.Folders, ", ") + ")"
	}
	text += " from " + where + " and takes it off the addon list that they share. Its saved settings are kept."
	if r.Local {
		text = "This deletes the folder " + joinFolders(r.Folders) + " from this client only. It is not from GitHub, so ghwow cannot fetch it again: if you want it back, you need the files from somewhere else. Its saved settings are kept."
	}
	body := []ui.View{ui.Label("Remove " + r.Name() + "?"), ui.Label(text).WrapMode(gui.WrapWordChar)}
	if need := w.needing(r.Repo); len(need) > 0 {
		body = append(body, ui.Label(fmt.Sprintf("%s needs it and will stop working.", strings.Join(need, ", "))).Style(modern.Warning).WrapMode(gui.WrapWordChar))
	}
	body = append(body, ui.HBox(
		ui.Button("Cancel").OnClick(w.closeRemove),
		ui.Button().Content(ui.Label("Remove").Style(modern.Warning)).OnClick(w.remove),
	).Spacing(12).MainAlign(layout.MainEnd))
	return wui.Dialog(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).MinWidth(420).MaxWidth(520)).Padding(24).
		CloseOnOutside(true).OnCloseRequest(w.closeRemove).Opened(true)
}
