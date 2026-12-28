//go:build gui

package window

import (
	"context"
	"time"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
)

// askVersion looks for a newer ghwow in the background (GitHub is asked at most once a day) and
// shows a line about it when there is one. A failure is not worth a message: it is tried again at
// the next start.
func (w *window) askVersion() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		got, _ := w.svc.NewVersion(ctx, false)
		w.app.Post(func() {
			w.newVersion = got
			w.app.RequestUpdate()
		})
	}()
}

// versionLine is the line above the window's content that tells a newer ghwow is out; nothing when
// there is none, or when it was put away.
func (w *window) versionLine() []ui.View {
	nv := w.newVersion
	if nv.Version == "" || w.versionHidden {
		return nil
	}
	return []ui.View{ui.HBox(
		ui.Label("ghwow "+nv.Version+" is out").Style(modern.Success).MainWeight(1).WrapMode(gui.WrapWordChar),
		ui.Button("Open release page").OnClick(func() { openPage(nv.URL) }),
		ui.Button("Hide").OnClick(func() { w.versionHidden = true; w.app.RequestUpdate() }),
	).Spacing(8).CrossAlign(layout.CrossCenter)}
}
