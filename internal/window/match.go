//go:build gui

package window

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/app"
)

// matching is the answer to "where does this addon come from?": the repositories that bring the
// folder. Nothing is installed by looking.
type matching struct {
	row   app.Row
	found []app.Found
	note  string // what the search could not do
}

// matchButton is the button in the open line of an addon that is not from GitHub and whose .toc
// does not say where it is from: it looks on GitHub for a repository that brings the same folder.
func (w *window) matchButton(r app.Row) ui.View {
	return ui.VBox(
		ui.Label("Its .toc does not say where it comes from.").Style(modern.MutedText),
		ui.HBox(ui.Button("Find it on GitHub ...").Enabled(!w.busy).OnClick(func() { w.findMatch(r) })),
	).Spacing(4).CrossAlign(layout.CrossStart)
}

func (w *window) findMatch(r app.Row) {
	w.task("Looking for "+r.Name()+" on GitHub", func(ctx context.Context, key string) (func(), string, bool, error) {
		res, err := w.svc.Match(ctx, key, r)
		if err != nil {
			return nil, "", false, err
		}
		return func() { w.matching = &matching{row: r, found: res.Found, note: res.Note}; w.app.RequestUpdate() }, "", false, nil
	})
}

func (w *window) closeMatch() {
	w.matching = nil
	w.app.RequestUpdate()
}

// matchDialog lists what was found (closed, it shows nothing). Add goes the way of any add: if the
// folders are there already, the next dialog asks before they are replaced.
func (w *window) matchDialog() ui.View {
	m := w.matching
	if m == nil {
		return wui.Dialog(ui.Label("")).Opened(false)
	}
	body := []ui.View{ui.Label("On GitHub: " + m.row.Name())}
	if len(m.found) == 0 {
		body = append(body, ui.Label("ghwow found no repository that brings a folder called "+m.row.Repo+
			". That does not mean it is not on GitHub: the search can miss a repository.").WrapMode(gui.WrapWordChar))
	} else {
		body = append(body, hint("Matched by the name of the folder only: ghwow cannot tell that a repository is the real source of your addon, so look at the owner first. Anyone can publish a repository with a folder of any name. Adding one replaces your folder with its version (you are asked first); the saved settings are kept."))
		for _, f := range m.found {
			f := f
			body = append(body, ui.HBox(
				ui.VBox(
					ui.Label(fmt.Sprintf("%s  (%d stars, owner %s)", f.Repo, f.Stars, ownerOf(f.Repo))),
					ui.Label(f.Desc).Style(modern.MutedText).WrapMode(gui.WrapWordChar),
				).Spacing(2).MainWeight(1),
				ui.Button("Add").Enabled(!w.busy).OnClick(func() { w.matching = nil; w.addFound(f) }),
			).Spacing(8).CrossAlign(layout.CrossCenter))
		}
	}
	if m.note != "" {
		body = append(body, ui.Label(m.note).Style(modern.Warning).WrapMode(gui.WrapWordChar))
	}
	body = append(body, ui.HBox(ui.Button("Close").OnClick(w.closeMatch)).MainAlign(layout.MainEnd))
	return wui.Dialog(ui.VBox(body...).Spacing(12).CrossAlign(layout.CrossStretch).MinWidth(420).MaxWidth(520)).Padding(24).
		CloseOnOutside(true).OnCloseRequest(w.closeMatch).Opened(true)
}

// owner is the user or organisation a repository (owner/name) belongs to.
func ownerOf(repo string) string {
	o, _, _ := strings.Cut(repo, "/")
	return o
}

// autoMatch looks in the background for the source of the addons that are not from GitHub, once a
// session for each client. What ghwow is sure of it adds; for the rest it says that there may be a
// match. The list is read again when something was added.
func (w *window) autoMatch(key string) {
	if w.matched[key] {
		return
	}
	w.matched[key] = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		got, _ := w.svc.AutoMatch(ctx, key)
		w.app.Post(func() {
			if key != w.current || w.busy || got.Summary() == "" {
				return
			}
			if len(got.Added) > 0 {
				if rows, err := w.svc.Rows(key); err == nil {
					w.set(rows, got.Summary(), true)
					w.app.RequestUpdate()
					return
				}
			}
			w.message, w.good = got.Summary(), len(got.Added) > 0
			w.app.RequestUpdate()
		})
	}()
}
