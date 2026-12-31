//go:build gui

package window

import (
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"
)

// goneClients is a line for each client whose game is not there any more, with the button that
// takes it off.
func (w *window) goneClients() []ui.View {
	var out []ui.View
	for _, c := range w.clients {
		if !c.Gone {
			continue
		}
		out = append(out, ui.HBox(
			ui.Label(c.Key+": the game is no longer installed, so ghwow leaves its folder alone.").
				Style(modern.Warning).WrapMode(gui.WrapWordChar).MainWeight(1),
			ui.Button("Remove client ...").Enabled(!w.busy).OnClick(func() {
				w.dropping = c.Key
				w.app.RequestUpdate()
			}),
		).Spacing(8).CrossAlign(layout.CrossCenter))
	}
	return out
}

func (w *window) closeClient() {
	w.dropping = ""
	w.app.RequestUpdate()
}

// removeClient takes the client the dialog asked about out of the config and reads it again.
func (w *window) removeClient() {
	key := w.dropping
	w.dropping = ""
	if key == "" || w.busy {
		return
	}
	w.busy, w.message, w.good = true, "Removing "+key, false
	w.app.RequestUpdate()
	go func() {
		err := w.svc.RemoveClient(key)
		w.app.Post(func() {
			w.busy = false
			if err != nil {
				w.message = err.Error()
			} else {
				w.started, w.current, w.clients = false, "", nil
				w.set(nil, "Removed "+key, true)
				w.start()
			}
			w.app.RequestUpdate()
		})
	}()
}

// clientDialog asks before a client is removed (closed, it shows nothing).
func (w *window) clientDialog() ui.View {
	if w.dropping == "" {
		return wui.Dialog(ui.Label("")).Opened(false)
	}
	text := "This only takes the client off ghwow's list. No files are deleted, and the addon list is kept for when you add the game again."
	body := []ui.View{ui.Label("Remove " + w.dropping + "?"), ui.Label(text).WrapMode(gui.WrapWordChar),
		ui.HBox(
			ui.Button("Cancel").OnClick(w.closeClient),
			ui.Button().Content(ui.Label("Remove").Style(modern.Warning)).OnClick(w.removeClient),
		).Spacing(12).MainAlign(layout.MainEnd)}
	return wui.Dialog(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).MinWidth(420).MaxWidth(520)).Padding(24).
		CloseOnOutside(true).OnCloseRequest(w.closeClient).Opened(true)
}
