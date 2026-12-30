//go:build gui

package window

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	"github.com/golang-gui/goui/widgets"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/app"
	"ghwow/internal/search"
)

// foundModel is the list of results. It is also asked for more when the table is scrolled to its
// end (gui.ListItemsRequester): ready and fetch are the window's answers.
type foundModel struct {
	*gui.SliceListModel[app.Found]
	ready func() bool
	fetch func()
}

func (m *foundModel) RowID(i int) string { return m.ItemAt(i).Repo }

// CanRequestItems says whether there is a next page that is not being fetched already.
func (m *foundModel) CanRequestItems() bool { return m.ready != nil && m.ready() }

// RequestItems fetches the next page.
func (m *foundModel) RequestItems() {
	if m.fetch != nil {
		m.fetch()
	}
}

func newFoundModel() *foundModel {
	return &foundModel{SliceListModel: gui.NewSliceListModel[app.Found](nil)}
}

// moreRepo is the id of the last line of a search, the one that asks for the next page. It cannot
// be a repository: those are owner/name.
const moreRepo = "more"

func isMore(f app.Found) bool { return f.Repo == moreRepo }

// foundItems are the results and, when GitHub has more, the line that asks for them.
func (w *window) foundItems() []app.Found {
	if !w.more {
		return w.found
	}
	return append(append([]app.Found(nil), w.found...), app.Found{Info: search.Info{Repo: moreRepo}})
}

func (w *window) showFound() {
	syncItems(w.foundM.SliceListModel, w.foundItems(), func(f app.Found) string { return f.Repo })
}

// task runs f off the UI thread and, on the UI thread, shows its message and calls done (if it
// returned one). A task that ends after the client was changed shows nothing.
func (w *window) task(busy string, f func(ctx context.Context, key string) (done func(), msg string, good bool, err error)) {
	if w.busy || w.current == "" {
		return
	}
	key := w.current
	w.busy, w.message, w.good = true, busy, false
	w.app.RequestUpdate()
	w.prog = progressState{}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		ctx, end := w.begin(ctx, busy)
		done, msg, good, err := f(ctx, key)
		end(err)
		w.app.Post(func() {
			w.busy, w.prog = false, progressState{}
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

// find searches GitHub for the words in the search box: the first page of the most starred.
func (w *window) find(fresh bool) {
	if w.query == "" {
		return
	}
	w.searchPage(w.query, 0, fresh)
}

// loadMore asks for the next page of the search that is shown.
func (w *window) loadMore() {
	if w.more && !w.busy {
		w.searchPage(w.searched, w.offset, false)
	}
}

// searchPage shows the page of a search that starts after offset results; the first page replaces
// what was shown, the others are added to it.
func (w *window) searchPage(query string, offset int, fresh bool) {
	w.task("Searching GitHub (this can take half a minute)", func(ctx context.Context, key string) (func(), string, bool, error) {
		res, err := w.svc.Search(ctx, key, query, offset, app.PageSize, fresh)
		return func() { // on the UI thread: this is where the window's own state is touched
			if offset == 0 {
				w.found, w.hidden = nil, 0
			}
			w.searched, w.more, w.offset = query, res.More, offset+app.PageSize
			w.found = append(w.found, res.Found...)
			w.hidden += res.Hidden
			w.message = w.foundMessage()
			w.showFound()
		}, "", false, err
	})
}

// foundMessage says how the search went.
func (w *window) foundMessage() string {
	msg := fmt.Sprintf("%d addon(s) for this client", len(w.found))
	if w.hidden > 0 {
		msg += fmt.Sprintf(" - %d more had nothing for it", w.hidden)
	}
	if w.more {
		msg += " - scroll down for more"
	}
	return msg
}

// addFound installs a result and puts it on the list. If it would replace folders that ghwow did
// not put there, nothing is done until the replace dialog has been answered.
func (w *window) addFound(f app.Found) { w.addFoundAs(f, nil) }

func (w *window) addFoundAs(f app.Found, approved []string) {
	w.task("Installing "+f.Name(), func(ctx context.Context, key string) (func(), string, bool, error) {
		if err := w.svc.AddFound(ctx, key, f.Info, approved); err != nil {
			var ce *app.ConflictError
			if errors.As(err, &ce) {
				return func() { w.replacing = &replacing{found: f, folders: ce.Folders}; w.app.RequestUpdate() }, "", false, nil
			}
			return nil, "", false, err
		}
		rows, err := w.svc.Rows(key)
		return func() {
			w.markFound(f.Repo, func(x *app.Found) { x.Installed = true })
			if err == nil {
				w.rows = rows
				w.showRows()
			}
		}, "Added " + f.Name() + " - type /reload in the game. It may have modules: open it under My addons and press Install modules", true, nil
	})
}

// toggleStar stars or unstars a result on GitHub. It only happens when the button is pressed.
func (w *window) toggleStar(f app.Found) {
	on := !f.Starred
	verb := map[bool]string{true: "Starring ", false: "Removing the star from "}[on]
	w.task(verb+f.Name(), func(ctx context.Context, _ string) (func(), string, bool, error) {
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
		}, map[bool]string{true: "Starred ", false: "Removed the star from "}[on] + f.Name(), true, nil
	})
}

// markFound changes one result and shows the list again.
func (w *window) markFound(repo string, change func(*app.Found)) {
	for i := range w.found {
		if w.found[i].Repo == repo {
			change(&w.found[i])
		}
	}
	w.showFound()
}

func (w *window) foundTable() ui.View {
	return wui.TableView[app.Found](w.foundM,
		wui.TableColumn("name", "Addon", func(_ widgets.TableRow, f app.Found) ui.View {
			if isMore(f) {
				return w.moreCell()
			}
			return w.nameCell(foundEntry(f))
		}).Width(nameWidth).Expand(true),
		wui.TableColumn("stars", "Stars", func(_ widgets.TableRow, f app.Found) ui.View {
			if isMore(f) {
				return ui.HBox()
			}
			return w.starButton(f.Stars, f.Starred, func() { w.toggleStar(f) })
		}).Width(90),
		wui.TableColumn("mode", "Install", func(_ widgets.TableRow, f app.Found) ui.View {
			if isMore(f) {
				return ui.HBox()
			}
			return cell(f.Mode, modern.MutedText)
		}).Width(80),
		wui.TableColumn("act", "", func(_ widgets.TableRow, f app.Found) ui.View {
			if isMore(f) {
				return ui.HBox()
			}
			return w.foundActions(f)
		}).Width(110),
	).ID("found").OnCurrent(w.foundCurrent)
}

// foundCurrent is a press on a line: the last line asks for more, any other opens or shuts.
func (w *window) foundCurrent(id string) {
	w.app.Post(func() {
		if id == moreRepo {
			w.loadMore()
			return
		}
		w.openRow("find:", id, func(ids ...string) {
			touchItems(w.foundM.SliceListModel, func(f app.Found) string { return f.Repo }, ids...)
		})
	})
}

// moreCell is the last line of a search, which says how to get more.
func (w *window) moreCell() ui.View {
	text := "More addons - keep scrolling, or press this line"
	if w.busy {
		text = "Fetching more ..."
	}
	return ui.HBox(ui.Label(text).Style(modern.MutedText)).Padding(12)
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
		how = "Installs the main branch (no release)" + libsNote(f.Info)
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

// libsNote says what ghwow does about the libraries a repository without a release needs: it is
// not packaged, so they are not in it.
func libsNote(i search.Info) string {
	switch {
	case i.Libs > 0 && i.LibsLost > 0:
		return fmt.Sprintf("; fetches %d of its %d libraries from GitHub, %d it cannot get may be missing", i.Libs, i.Libs+i.LibsLost, i.LibsLost)
	case i.Libs > 0:
		return fmt.Sprintf("; fetches its %d libraries from GitHub", i.Libs)
	case i.LibsLost > 0:
		return fmt.Sprintf("; %d of its libraries cannot be fetched, so it may not work", i.LibsLost)
	}
	return ""
}
