//go:build gui

package window

import (
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/app"
)

// cogPath is a cog with eight teeth, drawn on the same 24 by 24 grid as the stars.
const cogPath = "M19.18 10.22 L22.09 10.48 L22.09 13.52 L19.18 13.78 L18.34 15.82 L20.20 18.06 L18.06 20.20 L15.82 18.34 L13.78 19.18 L13.52 22.09 L10.48 22.09 L10.22 19.18 L8.18 18.34 L5.94 20.20 L3.80 18.06 L5.66 15.82 L4.82 13.78 L1.91 13.52 L1.91 10.48 L4.82 10.22 L5.66 8.18 L3.80 5.94 L5.94 3.80 L8.18 5.66 L10.22 4.82 L10.48 1.91 L13.52 1.91 L13.78 4.82 L15.82 5.66 L18.06 3.80 L20.20 5.94 L18.34 8.18 Z"

var cog = drawn(`<path d="` + cogPath + `" fill="none" stroke="#9AA0AC" stroke-width="1.6" stroke-linejoin="round"/>` +
	`<circle cx="12" cy="12" r="3.2" fill="none" stroke="#9AA0AC" stroke-width="1.6"/>`)

// cogButton opens the settings.
func (w *window) cogButton() ui.View {
	return ui.Button().Content(ui.Icon(cog).Size(20)).Style(modern.Flat).OnClick(w.openSettings)
}

// openSettings reads the settings and shows them.
func (w *window) openSettings() {
	st, err := w.svc.Settings()
	w.settings, w.settingsErr = st, ""
	if err != nil {
		w.settingsErr = err.Error()
	}
	w.settingsOpen = true
	w.accountDD = map[string]*gui.SliceListModel[wui.DropDownItem]{} // the folders may have changed
	w.gh = ghState{}
	switch {
	case err == nil && st.Sync != "":
		w.checkGitHub()
	case err == nil:
		w.suggestSync()
	}
	w.app.RequestUpdate()
}

func (w *window) closeSettings() {
	w.stopLogin()
	w.settingsOpen = false
	w.app.RequestUpdate()
}

// change saves a setting off the UI thread, and on the UI thread either takes it into the dialog or
// says why it could not be saved.
func (w *window) change(save func() error, apply func()) {
	go func() {
		err := save()
		w.app.Post(func() {
			if err != nil {
				w.settingsErr = err.Error()
			} else {
				w.settingsErr = ""
				apply()
			}
			w.app.RequestUpdate()
		})
	}()
}

// hint is the quiet line under a setting.
func hint(text string) ui.View {
	return ui.Label(text).Style(modern.MutedText).WrapMode(gui.WrapWordChar)
}

// dialogHeight is the most the settings dialog takes; the window is never lower than 420.
const dialogHeight = 500

// settingsDialog is the dialog the cog opens (closed, it shows nothing).
func (w *window) settingsDialog() ui.View {
	st := w.settings
	// The sync comes first: it is the one thing that needs doing, the rest are switches.
	body := []ui.View{ui.Label("Settings")}
	body = append(body, w.syncSection(st)...)
	body = append(body, w.accountViews(st)...)
	body = append(body,
		wui.Switch("Update addons automatically").Checked(st.AutoUpdate).OnChange(func(on bool) {
			w.change(func() error { return w.svc.SetAutoUpdate(on) }, func() { w.settings.AutoUpdate = on; w.autoUpdate = on })
		}),
		hint("The window always looks for updates when it opens. On: it also installs them then. Off: you press Update all."),
		wui.Switch("Update addons when Battle.net starts").Checked(st.UpdateOnLaunch).OnChange(func(on bool) {
			w.change(func() error { return w.svc.SetUpdateOnLaunch(on) }, func() { w.settings.UpdateOnLaunch = on })
		}),
		hint("Applies when ghwow is running (this window or `ghwow watch`) and to the Lutris hook. Off: the addons are left as they are; only the settings are synced."),
		wui.Switch("Look for a newer ghwow").Checked(st.VersionCheck).OnChange(func(on bool) {
			w.change(func() error { return w.svc.SetVersionCheck(on) }, func() {
				w.settings.VersionCheck = on
				if !on {
					w.newVersion = app.NewVersion{}
				}
			})
		}),
		hint("Once a day ghwow asks GitHub for the newest release of ghwow and tells you at the top, with an Upgrade button. Nothing is installed until you press it, and nothing about you is sent."),
	)
	if st.Sync != "" {
		body = append(body, hint("The two switches about updating addons are kept the same on all your computers by the sync."))
	}
	body = append(body, hint("ghwow "+w.ownVersion()))
	if w.settingsErr != "" {
		body = append(body, ui.Label(w.settingsErr).Style(modern.Warning).WrapMode(gui.WrapWordChar))
	}
	// The settings scroll when they are more than fit; Close stays where it is under them.
	scroll := ui.ScrollView(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).Padding(2)).Direction(ui.ScrollVertical).MainWeight(1)
	closeRow := ui.HBox(ui.Button("Close").OnClick(w.closeSettings)).MainAlign(layout.MainEnd)
	return wui.Dialog(ui.VBox(scroll, closeRow).Spacing(12).CrossAlign(layout.CrossStretch).MinWidth(420).MaxWidth(520).MaxHeight(dialogHeight)).Padding(24).
		CloseOnOutside(true).OnCloseRequest(w.closeSettings).Opened(w.settingsOpen)
}

// syncSection is the part of the settings about the sync: the way to set it up when there is none,
// and how it stands when there is.
func (w *window) syncSection(st app.Settings) []ui.View {
	if st.Sync == "" {
		return append([]ui.View{ui.Label("Sync between your computers")}, w.syncSetupView()...)
	}
	out := []ui.View{
		ui.Label("Sync between your computers"),
		wui.Switch("Sync the addons' own settings").Checked(st.SyncSettings).OnChange(func(on bool) {
			w.change(func() error { return w.svc.SetSyncSettings(on) }, func() { w.settings.SyncSettings = on })
		}),
		hint("The saved settings of your addons (SavedVariables) go to " + st.Sync + " with the addon list. Off: only the list is synced."),
	}
	return append(out, w.githubStatus()...)
}

// accountViews is the choice of account folder, for each client that has several: the sync of the
// addons' settings cannot tell which one is meant. It is a drop-down, which shows its own choice.
func (w *window) accountViews(st app.Settings) []ui.View {
	var out []ui.View
	for _, a := range st.Accounts {
		a := a
		m := w.accountModel(a)
		sel := -1
		for i, f := range a.Folders {
			if f == a.Chosen {
				sel = i
			}
		}
		out = append(out,
			ui.Label("Account for the settings of "+a.Client),
			hint("This client has several account folders. The settings of your addons are synced for the one you choose here."),
			wui.DropDown(m).Selected(sel).Placeholder("Choose an account folder").MinWidth(260).OnSelected(func(i int) {
				if i < 0 || i >= len(a.Folders) || a.Folders[i] == a.Chosen {
					return
				}
				f := a.Folders[i]
				w.change(func() error { return w.svc.SetAccount(a.Client, f) }, func() { w.useAccount(a.Client, f) })
			}),
			ui.Label(inUse(a)).Style(modern.MutedText),
		)
	}
	return out
}

// accountModel is the list of account folders of a client for its drop-down, kept between the
// times the dialog is drawn.
func (w *window) accountModel(a app.AccountChoice) *gui.SliceListModel[wui.DropDownItem] {
	if m, ok := w.accountDD[a.Client]; ok {
		return m
	}
	items := make([]wui.DropDownItem, len(a.Folders))
	for i, f := range a.Folders {
		items[i] = wui.DropDownItem{Text: f}
	}
	m := gui.NewSliceListModel[wui.DropDownItem](items)
	w.accountDD[a.Client] = m
	return m
}

// inUse says which account folder the sync takes the settings from.
func inUse(a app.AccountChoice) string {
	if a.Chosen == "" {
		return "None chosen yet: the settings of this client are not synced."
	}
	return "In use: " + a.Chosen
}

// useAccount takes the saved choice into the dialog: a new slice, so that the view sees a change.
func (w *window) useAccount(client, folder string) {
	next := make([]app.AccountChoice, len(w.settings.Accounts))
	copy(next, w.settings.Accounts)
	for i := range next {
		if next[i].Client == client {
			next[i].Chosen = folder
		}
	}
	w.settings.Accounts = next
}
