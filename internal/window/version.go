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

// versionEvery is how often an open window asks again (GitHub is asked at most once an hour, so
// most of these answer from what was seen).
const versionEvery = 15 * time.Minute

// askVersion looks for a newer ghwow in the background, now and then for as long as the window is
// open, and shows a line about it when there is one. A failure is not worth a message: it is
// tried again at the next look.
func (w *window) askVersion() {
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			got, _ := w.svc.NewVersion(ctx, false)
			cancel()
			w.app.Post(func() {
				w.newVersion = got
				w.app.RequestUpdate()
			})
			time.Sleep(versionEvery)
		}
	}()
}

// upgrade installs the newer ghwow over the running one, in the background. The window goes on
// as it is; the new program is used when ghwow is started again.
func (w *window) upgrade() {
	if w.upgrading {
		return
	}
	w.upgrading, w.upgradeErr = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		got, err := w.svc.Upgrade(ctx)
		w.app.Post(func() {
			w.upgrading = false
			if err != nil {
				w.upgradeErr = err.Error()
			} else {
				w.upgraded = got.Version
			}
			w.app.RequestUpdate()
		})
	}()
}

// ownVersion is the version of this ghwow for the window to show: "dev" for a build from source.
func (w *window) ownVersion() string {
	if w.svc.Version == "" {
		return "dev"
	}
	return w.svc.Version
}

// versionLine is what stands above the window's content when a newer ghwow is out: the news with a
// button to upgrade, or, once that is done, that it is installed. Nothing when there is no news, or
// when the person put it away.
func (w *window) versionLine() []ui.View {
	nv := w.newVersion
	if nv.Version == "" || w.versionHidden {
		return nil
	}
	hide := ui.Button("Hide").OnClick(func() { w.versionHidden = true; w.app.RequestUpdate() })
	if w.upgraded != "" {
		return []ui.View{ui.HBox(
			ui.Label("ghwow "+w.upgraded+" is installed. Close ghwow and start it again to use it.").Style(modern.Success).MainWeight(1).WrapMode(gui.WrapWordChar),
			hide,
		).Spacing(8).CrossAlign(layout.CrossCenter)}
	}
	upgrade := ui.Button().Content(ui.Label("Upgrade").Style(modern.PrimaryContent)).Style(modern.Primary).Enabled(!w.upgrading).OnClick(w.upgrade)
	text := "ghwow " + nv.Version + " is out (this is " + w.ownVersion() + ")"
	switch {
	case w.upgrading:
		text += " - upgrading ..."
		upgrade = ui.Button().Content(ui.Label("Upgrading ...")).Enabled(false)
	case w.upgradeErr != "":
		text = "Could not upgrade: " + w.upgradeErr
	}
	style := modern.Success
	if w.upgradeErr != "" {
		style = modern.Warning
	}
	return []ui.View{ui.HBox(
		ui.Label(text).Style(style).MainWeight(1).WrapMode(gui.WrapWordChar),
		upgrade,
		ui.Button("Release page").OnClick(func() { openPage(nv.URL) }),
		hide,
	).Spacing(8).CrossAlign(layout.CrossCenter)}
}
