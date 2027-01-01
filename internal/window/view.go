//go:build gui

// Package window is the window of ghwow: choose a WoW client, see its addons, check and update.
// All the work is done by internal/app; this package only builds the window. It is behind the `gui`
// build tag because it needs a display to run, so the tests and the quality gate leave it out:
// `make build` includes it in the program.
package window

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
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
	"ghwow/internal/desktop"
)

// rowModel is the list of installed addons. The models are used through pointers: the table keeps
// its place only for a model it recognises as the same one, and GOUI does that by pointer.
type rowModel struct{ *gui.SliceListModel[app.Row] }

func (m *rowModel) RowID(i int) string { return m.ItemAt(i).Repo }

// window is the state of the one window. It is only touched on the UI thread.
type window struct {
	app      ui.App
	svc      *app.Service
	clients  []app.Client
	dropping string // the client the remove dialog asks about, "" when it is closed
	current  string
	rows     []app.Row
	filter   string
	message  string
	good     bool // the message is good news
	busy     bool
	started  bool
	rowsM    *rowModel
	finding  bool // the search is shown instead of the client's addons
	query    string
	found    []app.Found
	searched string // the words of the search that is shown
	more     bool   // GitHub has more of it
	offset   int    // where the next page starts
	hidden   int    // results so far that had nothing for the client

	prog          progressState // how far the work in hand has come
	removing      *app.Row      // the addon the remove dialog asks about
	reinstalling  *reinstallAsk // what the reinstall dialog asks about
	replacing     *replacing    // the addon the replace dialog asks about
	matching      *matching     // what was found for an addon that is not from GitHub
	modules       *moduleList   // the modules found for an installed addon
	settings      app.Settings  // what the settings dialog shows
	settingsOpen  bool
	settingsErr   string
	gh            ghState // what the settings dialog knows about GitHub
	welcome       welcomeState
	autoUpdate    bool // install the updates a check finds when a client is opened
	foundM        *foundModel
	logoImg       image.Image
	choices       *gui.SliceListModel[wui.DropDownItem]
	opened        map[string]bool   // lines that are open: the whole text is shown
	moduleCounts  map[string]int    // by moduleKey: the modules not installed yet, once looked up
	moduleAsking  map[string]bool   // by moduleKey: being looked up
	moduleNotes   map[string]string // by moduleKey: why it could not be looked up
	pics          map[string]image.Image
	stars         map[string]app.RepoStars // of the installed addons, when they are known
	joined        bool                     // the sync was asked this session to join the list of another computer
	matched       map[string]bool          // the clients for which the source of local addons was looked for this session
	asking        bool                     // the stars are being looked up
	newVersion    app.NewVersion           // a newer ghwow that is out, if there is one
	versionHidden bool                     // the person put the line about it away
	upgrading     bool                     // the new ghwow is being installed
	upgraded      string                   // the version that was installed, until ghwow is started again
	upgradeErr    string                   // why that did not work
}

func newWindow(svc *app.Service) *window {
	w := &window{svc: svc, rowsM: &rowModel{gui.NewSliceListModel[app.Row](nil)}, foundM: newFoundModel(), opened: map[string]bool{}, moduleCounts: map[string]int{}, moduleAsking: map[string]bool{}, moduleNotes: map[string]string{}, pics: map[string]image.Image{},
		stars:   map[string]app.RepoStars{},
		matched: map[string]bool{},
		choices: gui.NewSliceListModel[wui.DropDownItem](nil), message: "Loading"}
	w.foundM.ready = func() bool { return w.more && !w.busy && w.current != "" }
	w.foundM.fetch = w.loadMore
	return w
}

// start reads the config and opens the client that was open last time.
func (w *window) start() {
	if w.started {
		return
	}
	w.started = true
	w.askVersion() // also on the welcome page: that is where a computer that finds no game stays
	if w.svc.NeedsSetup() {
		w.beginSetup()
		return
	}
	clients, err := w.svc.Clients()
	if err != nil {
		w.message = err.Error()
		return
	}
	w.clients = clients
	items := make([]wui.DropDownItem, len(clients))
	for i, c := range clients {
		items[i] = wui.DropDownItem{Text: c.Key, Disabled: c.Err != ""}
		if c.Gone {
			items[i].Text += "  (uninstalled)"
		} else if c.Err != "" {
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
	st, err := w.svc.Settings() // read again: the sync may have brought a new value
	w.autoUpdate = err == nil && st.AutoUpdate
	w.checkRun(w.autoUpdate)
	w.autoMatch(key)
	w.joinSync(key)
}

func (w *window) set(rows []app.Row, msg string, good bool) {
	w.rows, w.message, w.good = rows, msg, good
	w.showRows()
	w.askStars()
	w.askOpenModules()
}

// askStars looks up the stars of the addons that are shown without them, in the background. It
// does not stop the buttons: the stars come in when they come.
func (w *window) askStars() {
	var missing []string
	for _, r := range w.rows {
		if _, ok := w.stars[r.Repo]; !ok && !r.Local {
			missing = append(missing, r.Repo)
		}
	}
	if w.asking || len(missing) == 0 {
		return
	}
	w.asking = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		got := w.svc.Stars(ctx, missing)
		w.app.Post(func() {
			w.asking = false
			for r, s := range got {
				w.stars[r] = s
			}
			w.showRows()
			w.app.RequestUpdate()
		})
	}()
}

func (w *window) shown() []app.Row {
	var out []app.Row
	for _, r := range w.rows {
		if w.filter == "" || strings.Contains(strings.ToLower(r.Repo+" "+r.Title+" "+r.Author), strings.ToLower(w.filter)) {
			out = append(out, r)
		}
	}
	return app.Group(out)
}

func (w *window) updates() int { return countUpdates(w.rows) }

// work runs f off the UI thread and shows what it returns, unless the client was changed meanwhile.
func (w *window) work(busy string, f func(ctx context.Context, key string) ([]app.Row, string, bool, error)) {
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
		rows, msg, good, err := f(ctx, key)
		end(err)
		w.app.Post(func() {
			w.busy, w.prog = false, progressState{}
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

func (w *window) check() { w.checkRun(false) }

// checkRun looks for updates and, when install is set, installs what it finds.
func (w *window) checkRun(install bool) {
	w.work("Checking", func(ctx context.Context, key string) ([]app.Row, string, bool, error) {
		rows, err := w.svc.Check(ctx, key)
		n := countUpdates(rows)
		msg := fmt.Sprintf("Checked %d addons: %d update(s)", len(rows), n)
		if err != nil || !install || n == 0 {
			return rows, msg, false, err
		}
		return w.install(ctx, key, nil)
	})
}

func countUpdates(rows []app.Row) (n int) {
	for _, r := range rows {
		if r.Kind == app.Update {
			n++
		}
	}
	return n
}

func countLocal(rows []app.Row) (n int) {
	for _, r := range rows {
		if r.Local {
			n++
		}
	}
	return n
}

func (w *window) update() {
	w.work("Updating", func(ctx context.Context, key string) ([]app.Row, string, bool, error) {
		return w.install(ctx, key, nil)
	})
}

// updateOne updates one addon, as asked by the button on its line.
func (w *window) updateOne(r app.Row) {
	w.work("Updating "+r.Name(), func(ctx context.Context, key string) ([]app.Row, string, bool, error) {
		return w.install(ctx, key, []string{r.Repo})
	})
}

// starHeight is how high the star button is (an icon beside a number); the update button is as high.
const starHeight = 36

// updateIcon is an arrow down into a tray, in the gold of the stars.
var updateIcon = drawn(`<path d="M12 3.5 V14.5 M7.2 10 L12 14.8 L16.8 10 M5 19.5 H19" fill="none" stroke="#F2B632" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>`)

// statusCell is the status of an addon; when there is an update it has a button with an icon after the text that
// updates just that addon.
func (w *window) statusCell(r app.Row) ui.View {
	if r.Kind != app.Update {
		return cell(r.Text(), statusStyle(r))
	}
	return ui.HBox(
		ui.Label(r.Text()).Style(statusStyle(r)),
		// a button like the star's
		ui.HBox(ui.Button().Content(ui.Icon(updateIcon).Size(18)).MinSize(starHeight, starHeight).Tooltip("Update "+r.Name()).
			Enabled(!w.busy).OnClick(func() { w.updateOne(r) })).Padding(4),
	).Spacing(2).Padding(4).CrossAlign(layout.CrossCenter)
}

// install updates what has an update (only the addons in repos, if there are any) and looks again.
func (w *window) install(ctx context.Context, key string, repos []string) ([]app.Row, string, bool, error) {
	rep, err := w.svc.Update(ctx, key, repos, false)
	if err != nil {
		return nil, "", false, err
	}
	rows, err := w.svc.Check(ctx, key)
	msg := rep.Summary()
	if len(rep.Updated) > 0 {
		msg += " - type /reload in the game"
	}
	return rows, msg, len(rep.Failed) == 0, err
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
		wui.TableColumn("name", "Addon", func(_ widgets.TableRow, r app.Row) ui.View { return w.nameCell(w.rowEntry(r)) }).Width(nameWidth).Expand(true),
		wui.TableColumn("stars", "Stars", func(_ widgets.TableRow, r app.Row) ui.View { return w.rowStars(r) }).Width(90),
		wui.TableColumn("inst", "Installed", func(_ widgets.TableRow, r app.Row) ui.View {
			return ui.HBox(ui.VBox(ui.Label(r.Installed), ui.Label(r.Mode).Style(modern.MutedText)).Spacing(2)).Padding(8)
		}).Width(110),
		wui.TableColumn("status", "Status", func(_ widgets.TableRow, r app.Row) ui.View { return w.statusCell(r) }).Width(210),
	).ID("addons").OnCurrent(func(id string) { w.app.Post(func() { w.openRow("my:", id, w.redrawRows) }) })
}

func (w *window) content() ui.View {
	if w.welcome.on {
		return w.welcomeView()
	}
	n := w.updates()
	subtitle := fmt.Sprintf("%d addons", len(w.rows))
	if l := countLocal(w.rows); l > 0 {
		subtitle = fmt.Sprintf("%d addons (%d not from GitHub)", len(w.rows), l)
	}
	if n > 0 {
		subtitle += fmt.Sprintf("  -  %d update(s) available", n)
	}
	msgStyle := modern.MutedText
	if w.good {
		msgStyle = modern.Success
	}
	return ui.VBox(append(append(w.versionLine(), w.goneClients()...),
		ui.HBox(
			ui.Image(w.logo()).ContentSize(64, 64),
			ui.VBox(ui.HBox(ui.Label("ghwow").Style("app-title"), ui.Label(w.ownVersion()).Style(modern.MutedText)).Spacing(8).CrossAlign(layout.CrossEnd), ui.Label(subtitle).Style(modern.MutedText)).Spacing(0).MainWeight(1),
			wui.DropDown(w.choices).Selected(w.selected()).Placeholder("Client").MinWidth(220).OnSelected(w.choose),
			w.cogButton(),
		).Spacing(12).CrossAlign(layout.CrossCenter),
		w.modeBar(),
		w.body(n),
		w.busyBar(),
		ui.Label(w.message).Style(msgStyle),
	)...).Padding(16).Spacing(12).CrossAlign(layout.CrossStretch)
}

// body is what is under the mode bar: the client's addons or the search.
func (w *window) body(updates int) ui.View {
	if w.finding {
		return ui.VBox(w.findBar(),
			ui.VBox(w.foundTable()).Padding(2).Style(modern.Card).MainWeight(1).CrossAlign(layout.CrossStretch),
		).Spacing(12).MainWeight(1).CrossAlign(layout.CrossStretch)
	}
	return ui.VBox(
		ui.HBox(
			ui.TextInput().Text(w.filter).Placeholder("Filter addons").MainWeight(1).
				OnText(func(s string) { w.filter = s; w.showRows() }),
			ui.Button("Check").Enabled(!w.busy && w.current != "").OnClick(w.check),
			ui.Button("Verify").Enabled(!w.busy && w.current != "").Tooltip("Look for files of installed addons that were changed or lost").OnClick(w.verify),
			ui.Button().Content(ui.Label("Update all").Style(modern.PrimaryContent)).Style(modern.Primary).
				Enabled(!w.busy && updates > 0).OnClick(w.update),
		).Spacing(8).CrossAlign(layout.CrossCenter),
		ui.VBox(w.table()).Padding(2).Style(modern.Card).MainWeight(1).CrossAlign(layout.CrossStretch),
	).Spacing(12).MainWeight(1).CrossAlign(layout.CrossStretch)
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

// Run opens the window and returns when it is closed, or when ctx ends. args are the window's own options.
func Run(ctx context.Context, svc *app.Service, args []string) error {
	fs := flag.NewFlagSet("gui", flag.ContinueOnError)
	fontName := fs.String("font", "Noto Sans", "font family")
	fontSize := fs.Float64("size", 13, "font size in pt")
	light := fs.Bool("light", false, "light theme instead of dark")
	accent := fs.String("accent", "#5B8DEF", "accent colour, #rrggbb")
	if err := fs.Parse(args); err != nil {
		return err
	}
	installDesktop()
	w := newWindow(svc)
	return ui.Run(desktop.ID, func(a ui.App) ui.RootView {
		w.app = a
		go func() { // Ctrl+C or a request to end the program closes the window too
			<-ctx.Done()
			a.Post(a.Quit)
		}()
		w.start()
		win := ui.Window("main").Title("ghwow").Size(900, 600).MinSize(760, 420).Center(true).
			OnDestroy(func() { a.Quit() }).
			Content(ui.Overlay(w.content(), ui.OverlayItem(w.settingsDialog()).Fill(true).Modal(true),
				ui.OverlayItem(w.removeDialog()).Fill(true).Modal(true),
				ui.OverlayItem(w.reinstallDialog()).Fill(true).Modal(true),
				ui.OverlayItem(w.replaceDialog()).Fill(true).Modal(true),
				ui.OverlayItem(w.matchDialog()).Fill(true).Modal(true),
				ui.OverlayItem(w.modulesDialog()).Fill(true).Modal(true),
				ui.OverlayItem(w.clientDialog()).Fill(true).Modal(true)))
		return ui.Root().StyleSheet(sheet(a.Settings(), *fontName, float32(*fontSize), !*light, *accent)).Windows(win)
	})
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
	rules := modern.Rules(o)
	// the program's name in the header: larger and bold, the rest of the label style it keeps
	rules = append(rules, style.Name("app-title").FontSize(o.FontSize*1.7).FontWeight(style.FontWeightBold))
	return style.Sheet(rules...)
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

// showRows shows the rows that are to be shown without moving the table.
func (w *window) showRows() {
	syncItems(w.rowsM.SliceListModel, w.shown(), func(r app.Row) string { return r.Repo })
}

// redrawRows draws the lines with these repositories again.
func (w *window) redrawRows(repos ...string) {
	touchItems(w.rowsM.SliceListModel, func(r app.Row) string { return r.Repo }, repos...)
}

// rowEntry is what an installed addon's line says.
func (w *window) rowEntry(r app.Row) entry {
	e := entry{id: "my:" + r.Repo, repo: r.Repo, title: r.Title, author: r.Author, icon: r.Icon, brief: r.Notes, full: r.Notes}
	var needs []string
	for _, n := range r.Needs {
		if p, ok := w.row(n); ok {
			e.child = true
			needs = append(needs, p.Name())
		}
	}
	e.needs = strings.Join(needs, ", ")
	if r.Local {
		e.extra = append(e.extra, "Not from GitHub, so ghwow cannot update it. Its settings are still kept in step between your clients that have it.")
		e.action = ui.VBox(w.guessButton(r), w.removeLocalButton(r)).Spacing(8).CrossAlign(layout.CrossStart)
	} else {
		e.action = ui.HBox(w.removeButton(r), w.reinstallButton(r), w.modulesButton(r)).Spacing(8)
		if note := w.moduleNotes[w.moduleKey(r.Repo)]; note != "" {
			e.extra = append(e.extra, "Modules: "+note)
		}
	}
	e.extra = append(e.extra, versionLine(r.Version)...)
	if f := joinFolders(r.Folders); f != "" {
		e.extra = append(e.extra, "Installed as "+f)
	}
	if s, ok := w.stars[r.Repo]; ok && s.Starred {
		e.extra = append(e.extra, "You have starred this on GitHub")
	}
	return e
}

// rowStars is the star column of an installed addon: a dash until GitHub has said.
func (w *window) rowStars(r app.Row) ui.View {
	s, ok := w.stars[r.Repo]
	if !ok || r.Local {
		return cell("-", modern.MutedText)
	}
	return w.starButton(s.Count, s.Starred, func() { w.starRow(r, s) })
}

// starRow stars or unstars an installed addon, as asked by pressing its star.
func (w *window) starRow(r app.Row, was app.RepoStars) {
	repo := r.Repo
	on := !was.Starred
	w.task(map[bool]string{true: "Starring ", false: "Removing the star from "}[on]+r.Name(), func(ctx context.Context, _ string) (func(), string, bool, error) {
		if err := w.svc.SetStar(ctx, repo, on); err != nil {
			return nil, "", false, fmt.Errorf("%s: %w (the login may not be allowed to star)", repo, err)
		}
		return func() {
			s := w.stars[repo]
			s.Starred = on
			s.Count = max(0, s.Count+map[bool]int{true: 1, false: -1}[on])
			w.stars[repo] = s
			w.redrawRows(repo)
		}, map[bool]string{true: "Starred ", false: "Removed the star from "}[on] + r.Name(), true, nil
	})
}

// row finds an addon of the list by its repository.
func (w *window) row(repo string) (app.Row, bool) {
	for _, r := range w.rows {
		if r.Repo == repo {
			return r, true
		}
	}
	return app.Row{}, false
}

// logo is the program's picture for the header, decoded once.
func (w *window) logo() image.Image {
	if w.logoImg == nil {
		img, err := png.Decode(bytes.NewReader(desktop.Logo()))
		if err != nil {
			img = noPicture
		}
		w.logoImg = img
	}
	return w.logoImg
}
