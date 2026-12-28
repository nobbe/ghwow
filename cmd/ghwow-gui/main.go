//go:build gui

// Command ghwow-gui is the window for ghwow: choose a WoW client, see its addons, check and update.
// All the work is done by internal/app; this file only builds the window. It is behind the `gui`
// build tag because it needs a display to run, so the tests and the quality gate leave it out:
// build it with `make gui`.
package main

import (
	"context"
	"flag"
	"fmt"
	"image/color"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/style"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	"github.com/golang-gui/goui/widgets"
	wui "github.com/golang-gui/goui/widgets/ui"

	"ghwow/internal/app"
	"ghwow/internal/config"
	"ghwow/internal/desktop"
	"ghwow/internal/github"
)

type rowModel struct{ *gui.SliceListModel[app.Row] }

func (m rowModel) RowID(i int) string { return m.ItemAt(i).Repo }

// window is the state of the one window. It is only touched on the UI thread.
type window struct {
	app     ui.App
	svc     *app.Service
	clients []app.Client
	current string
	rows    []app.Row
	filter  string
	message string
	good    bool // the message is good news
	busy    bool
	started bool
	rowsM   rowModel
	choices *gui.SliceListModel[wui.DropDownItem]
}

func newWindow(svc *app.Service) *window {
	return &window{svc: svc, rowsM: rowModel{gui.NewSliceListModel[app.Row](nil)},
		choices: gui.NewSliceListModel[wui.DropDownItem](nil), message: "Loading"}
}

// start reads the config and opens the client that was open last time.
func (w *window) start() {
	if w.started {
		return
	}
	w.started = true
	clients, err := w.svc.Clients()
	if err != nil {
		w.message = err.Error()
		return
	}
	w.clients = clients
	items := make([]wui.DropDownItem, len(clients))
	for i, c := range clients {
		items[i] = wui.DropDownItem{Text: c.Key, Disabled: c.Err != ""}
		if c.Err != "" {
			items[i].Text += "  (" + c.Err + ")"
		}
	}
	w.choices.SetItems(items)
	if w.current = w.svc.Choose(clients); w.current == "" {
		w.message = "No client can be used - see the config"
		return
	}
	w.open(w.current)
}

// open shows a client's addons at once, from disk, and asks GitHub in the background.
func (w *window) open(key string) {
	w.current = key
	rows, err := w.svc.Rows(key)
	if err != nil {
		w.set(nil, err.Error(), false)
		return
	}
	w.set(rows, "", false)
	w.check()
}

func (w *window) set(rows []app.Row, msg string, good bool) {
	w.rows, w.message, w.good = rows, msg, good
	w.rowsM.SetItems(w.shown())
}

func (w *window) shown() []app.Row {
	var out []app.Row
	for _, r := range w.rows {
		if w.filter == "" || strings.Contains(strings.ToLower(r.Repo), strings.ToLower(w.filter)) {
			out = append(out, r)
		}
	}
	return out
}

func (w *window) updates() (n int) {
	for _, r := range w.rows {
		if r.Kind == app.Update {
			n++
		}
	}
	return n
}

// work runs f off the UI thread and shows what it returns, unless the client was changed meanwhile.
func (w *window) work(busy string, f func(ctx context.Context, key string) ([]app.Row, string, bool, error)) {
	if w.busy || w.current == "" {
		return
	}
	key := w.current
	w.busy, w.message, w.good = true, busy, false
	w.app.RequestUpdate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		rows, msg, good, err := f(ctx, key)
		w.app.Post(func() {
			w.busy = false
			if key == w.current {
				if err != nil {
					msg, good = err.Error(), false
				}
				if rows == nil {
					rows = w.rows
				}
				w.set(rows, msg, good)
			}
			w.app.RequestUpdate()
		})
	}()
}

func (w *window) check() {
	w.work("Checking", func(ctx context.Context, key string) ([]app.Row, string, bool, error) {
		rows, err := w.svc.Check(ctx, key)
		n := 0
		for _, r := range rows {
			if r.Kind == app.Update {
				n++
			}
		}
		return rows, fmt.Sprintf("Checked %d addons: %d update(s)", len(rows), n), false, err
	})
}

func (w *window) update() {
	w.work("Updating", func(ctx context.Context, key string) ([]app.Row, string, bool, error) {
		rep, err := w.svc.Update(ctx, key, nil, false)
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

func (w *window) choose(i int) {
	if i < 0 || i >= len(w.clients) || w.clients[i].Err != "" || w.clients[i].Key == w.current || w.busy {
		return
	}
	_ = w.svc.Remember(w.clients[i].Key)
	w.open(w.clients[i].Key)
}

func (w *window) selected() int {
	for i, c := range w.clients {
		if c.Key == w.current {
			return i
		}
	}
	return -1
}

func cell(text, style string) ui.View {
	l := ui.Label(text)
	if style != "" {
		l = l.Style(style)
	}
	return ui.HBox(l).Padding(8)
}

func statusStyle(r app.Row) string {
	switch r.Kind {
	case app.UpToDate:
		return modern.Success
	case app.Update, app.Failed:
		return modern.Warning
	}
	return modern.MutedText
}

func (w *window) table() ui.View {
	return wui.TableView[app.Row](w.rowsM,
		wui.TableColumn("name", "Addon", func(_ widgets.TableRow, r app.Row) ui.View { return cell(r.Repo, "") }).Width(320).Expand(true),
		wui.TableColumn("mode", "Mode", func(_ widgets.TableRow, r app.Row) ui.View { return cell(r.Mode, modern.MutedText) }).Width(90),
		wui.TableColumn("inst", "Installed", func(_ widgets.TableRow, r app.Row) ui.View { return cell(r.Installed, modern.MutedText) }).Width(110),
		wui.TableColumn("status", "Status", func(_ widgets.TableRow, r app.Row) ui.View { return cell(r.Text(), statusStyle(r)) }).Width(190),
	).ID("addons")
}

func (w *window) content() ui.View {
	n := w.updates()
	subtitle := fmt.Sprintf("%d addons", len(w.rows))
	if n > 0 {
		subtitle += fmt.Sprintf("  -  %d update(s) available", n)
	}
	msgStyle := modern.MutedText
	if w.good {
		msgStyle = modern.Success
	}
	return ui.VBox(
		ui.HBox(
			ui.VBox(ui.Label("Addons"), ui.Label(subtitle).Style(modern.MutedText)).Spacing(2).MainWeight(1),
			wui.DropDown(w.choices).Selected(w.selected()).Placeholder("Client").MinWidth(220).OnSelected(w.choose),
		).Spacing(12).CrossAlign(layout.CrossCenter),
		ui.HBox(
			ui.TextInput().Text(w.filter).Placeholder("Filter addons").MainWeight(1).
				OnText(func(s string) { w.filter = s; w.rowsM.SetItems(w.shown()) }),
			ui.Button("Check").Enabled(!w.busy && w.current != "").OnClick(w.check),
			ui.Button().Content(ui.Label("Update all").Style(modern.PrimaryContent)).Style(modern.Primary).
				Enabled(!w.busy && n > 0).OnClick(w.update),
		).Spacing(8).CrossAlign(layout.CrossCenter),
		ui.VBox(w.table()).Padding(2).Style(modern.Card).MainWeight(1).CrossAlign(layout.CrossStretch),
		ui.Label(w.message).Style(msgStyle),
	).Padding(16).Spacing(12).CrossAlign(layout.CrossStretch)
}

// installDesktop gives the window its icon and a menu entry on Linux; it can wait, so a failure is
// only a message. (Windows has the icon in the .exe.)
func installDesktop() {
	if runtime.GOOS != "linux" {
		return
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	data := os.Getenv("XDG_DATA_HOME")
	if home, herr := os.UserHomeDir(); data == "" && herr == nil {
		data = filepath.Join(home, ".local", "share")
	}
	if err == nil {
		err = desktop.Ensure(data, exe)
	}
	if err != nil {
		log.Printf("could not install the icon: %v", err)
	}
}

func main() {
	fontName := flag.String("font", "Noto Sans", "font family")
	fontSize := flag.Float64("size", 13, "font size in pt")
	light := flag.Bool("light", false, "light theme instead of dark")
	accent := flag.String("accent", "#5B8DEF", "accent colour, #rrggbb")
	flag.Parse()
	svc, err := newService()
	if err != nil {
		log.Fatal(err)
	}
	installDesktop()
	w := newWindow(svc)
	err = ui.Run(desktop.ID, func(a ui.App) ui.RootView {
		w.app = a
		w.start()
		win := ui.Window("main").Title("ghwow").Size(900, 600).MinSize(640, 400).Center(true).
			OnDestroy(func() { a.Quit() }).Content(w.content())
		return ui.Root().StyleSheet(sheet(a.Settings(), *fontName, float32(*fontSize), !*light, *accent)).Windows(win)
	})
	if err != nil {
		log.Fatal(err)
	}
}

// newService is ghwow with the real files and the real GitHub.
func newService() (*app.Service, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return nil, err
	}
	login := &github.Login{Path: filepath.Join(filepath.Dir(paths.State), "auth.json")}
	src := github.New(github.Chain(github.EnvToken{}, &github.GhToken{}, login))
	if _, err := os.Stat(paths.Config); err != nil {
		return nil, fmt.Errorf("no config at %s - run `ghwow init --dir PATH` first", paths.Config)
	}
	return &app.Service{Paths: paths, Source: src}, nil
}

// sheet builds the Modern stylesheet, dark by default, with font and accent overrides.
func sheet(st ui.Settings, family string, size float32, dark bool, accent string) style.StyleSheet {
	o := modern.Options{Dark: dark, AccentColor: parseHex(accent, st.AccentColor()), FontFamily: st.FontFamily(), FontSize: st.FontSize()}
	if family != "" {
		o.FontFamily = family
	}
	if size > 0 {
		o.FontSize = size
	}
	return modern.Sheet(o)
}

// parseHex reads "#rrggbb"; on any error it returns fallback.
func parseHex(h string, fallback color.Color) color.Color {
	h = strings.TrimPrefix(h, "#")
	if len(h) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return fallback
	}
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}
