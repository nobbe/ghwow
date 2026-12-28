//go:build gui

package window

import (
	"context"
	"fmt"
	"time"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	"github.com/golang-gui/goui/widgets"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/app"
)

type foundModel struct{ *gui.SliceListModel[app.Found] }

func (m foundModel) RowID(i int) string { return m.ItemAt(i).Repo }

func newFoundModel() foundModel { return foundModel{gui.NewSliceListModel[app.Found](nil)} }

// task runs f off the UI thread and, on the UI thread, shows its message and calls done (if it
// returned one). A task that ends after the client was changed shows nothing.
func (w *window) task(busy string, f func(ctx context.Context, key string) (done func(), msg string, good bool, err error)) {
	if w.busy || w.current == "" {
		return
	}
	key := w.current
	w.busy, w.message, w.good = true, busy, false
	w.app.RequestUpdate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		done, msg, good, err := f(ctx, key)
		w.app.Post(func() {
			w.busy = false
			if key == w.current {
				if err != nil {
					msg, good, done = err.Error(), false, nil
				}
				w.message, w.good = msg, good
				if done != nil {
					done()
				}
			}
			w.app.RequestUpdate()
		})
	}()
}

// find searches GitHub for the words in the search box.
func (w *window) find(fresh bool) {
	if w.query == "" {
		return
	}
	query := w.query
	w.task("Searching GitHub (this can take half a minute)", func(ctx context.Context, key string) (func(), string, bool, error) {
		found, hidden, err := w.svc.Search(ctx, key, query, fresh)
		msg := fmt.Sprintf("%d addon(s) for this client", len(found))
		if hidden > 0 {
			msg += fmt.Sprintf(" - %d more had nothing for it", hidden)
		}
		return func() { w.found = found; w.foundM.SetItems(found) }, msg, false, err
	})
}

// addFound installs a result and puts it on the list.
func (w *window) addFound(f app.Found) {
	w.task("Installing "+f.Repo, func(ctx context.Context, key string) (func(), string, bool, error) {
		if err := w.svc.AddFound(ctx, key, f.Info); err != nil {
			return nil, "", false, err
		}
		rows, err := w.svc.Rows(key)
		return func() {
			w.markFound(f.Repo, func(x *app.Found) { x.Installed = true })
			if err == nil {
				w.rows = rows
				w.rowsM.SetItems(w.shown())
			}
		}, "Added " + f.Repo + " - type /reload in the game", true, nil
	})
}

// toggleStar stars or unstars a result on GitHub. It only happens when the button is pressed.
func (w *window) toggleStar(f app.Found) {
	on := !f.Starred
	verb := map[bool]string{true: "Starring ", false: "Removing the star from "}[on]
	w.task(verb+f.Repo, func(ctx context.Context, _ string) (func(), string, bool, error) {
		if err := w.svc.SetStar(ctx, f.Repo, on); err != nil {
			return nil, "", false, fmt.Errorf("%s: %w (the login may not be allowed to star)", f.Repo, err)
		}
		return func() {
			w.markFound(f.Repo, func(x *app.Found) {
				x.Starred = on
				if on {
					x.Stars++
				} else if x.Stars > 0 {
					x.Stars--
				}
			})
		}, map[bool]string{true: "Starred ", false: "Removed the star from "}[on] + f.Repo, true, nil
	})
}

// markFound changes one result and shows the list again.
func (w *window) markFound(repo string, change func(*app.Found)) {
	for i := range w.found {
		if w.found[i].Repo == repo {
			change(&w.found[i])
		}
	}
	w.foundM.SetItems(w.found)
}

func (w *window) foundTable() ui.View {
	return wui.TableView[app.Found](w.foundM,
		wui.TableColumn("name", "Addon", func(_ widgets.TableRow, f app.Found) ui.View {
			return w.nameCell(foundEntry(f))
		}).Width(nameWidth).Expand(true),
		wui.TableColumn("stars", "Stars", func(_ widgets.TableRow, f app.Found) ui.View {
			return w.starButton(f.Stars, f.Starred, func() { w.toggleStar(f) })
		}).Width(90),
		wui.TableColumn("mode", "Install", func(_ widgets.TableRow, f app.Found) ui.View {
			return cell(f.Mode, modern.MutedText)
		}).Width(80),
		wui.TableColumn("act", "", func(_ widgets.TableRow, f app.Found) ui.View { return w.foundActions(f) }).Width(110),
	).ID("found").OnCurrent(func(id string) { w.app.Post(func() { w.openRow("find:", id, w.refreshFound) }) })
}

// foundEntry is what a search result's line says.
func foundEntry(f app.Found) entry {
	e := entry{id: "find:" + f.Repo, repo: f.Repo, title: f.Title, author: f.Author, icon: f.Icon}
	e.brief = f.Notes
	if e.brief == "" {
		e.brief = f.Desc
	}
	e.full = f.Notes
	if f.Desc != "" && f.Desc != f.Notes {
		if e.full != "" {
			e.extra = append(e.extra, "On GitHub: "+f.Desc)
		} else {
			e.full = f.Desc
		}
	}
	e.extra = append(e.extra, versionLine(f.Version)...)
	how := "Installs from the latest " + f.Mode
	if f.Mode == "main" {
		how = "Installs the main branch (no release)"
	}
	e.extra = append(e.extra, how)
	if m := joinFolders(f.Subdirs); m != "" {
		e.extra = append(e.extra, "Folders in the repository: "+m)
	}
	return e
}

func (w *window) foundActions(f app.Found) ui.View {
	if f.Installed {
		return cell("installed", modern.Success)
	}
	return ui.HBox(ui.Button("Add").Enabled(!w.busy).OnClick(func() { w.addFound(f) })).Padding(4)
}

// findBar is the search box and its button.
func (w *window) findBar() ui.View {
	return ui.HBox(
		ui.TextInput().Text(w.query).Placeholder("Search GitHub for addons, e.g. fishing or owner:DeadlyBossMods").MainWeight(1).
			OnText(func(s string) { w.query = s }).OnSubmit(func() { w.find(false) }),
		ui.Button().Content(ui.Label("Search").Style(modern.PrimaryContent)).Style(modern.Primary).
			Enabled(!w.busy && w.current != "").OnClick(func() { w.find(false) }),
		ui.Button("Refresh").Enabled(!w.busy && w.current != "").OnClick(func() { w.find(true) }),
	).Spacing(8).CrossAlign(layout.CrossCenter)
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// modeBar switches between the client's addons and the search.
func (w *window) modeBar() ui.View {
	btn := func(text string, find bool) *ui.ButtonView {
		switchTo := func() { w.finding = find; w.app.RequestUpdate() }
		b := ui.Button(text).OnClick(switchTo)
		if w.finding == find {
			b = ui.Button().Content(ui.Label(text).Style(modern.PrimaryContent)).Style(modern.Primary).OnClick(switchTo)
		}
		return b
	}
	return ui.HBox(btn("My addons", false), btn("Find addons", true)).Spacing(8)
}

func (w *window) refreshFound() { w.foundM.SetItems(w.found) }
