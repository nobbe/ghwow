//go:build gui

package window

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"

	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/icon/svg"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
)

const (
	nameWidth   = 340 // the least width of the column of names; it takes what is left over
	childIndent = 28  // how far a sub-addon is moved in
)

const picSide = 32 // the size of an addon's icon in the lists

// The stars are drawn, so they do not depend on the font.
const starPath = "M12 2.5 L14.7 8.8 L21.5 9.4 L16.4 13.9 L17.9 20.6 L12 17.1 L6.1 20.6 L7.6 13.9 L2.5 9.4 L9.3 8.8 Z"

func drawn(body string) *svg.Source {
	src, err := svg.Parse(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24">` + body + `</svg>`))
	if err != nil {
		panic(err) // the text is part of the program
	}
	return src.WithRawColors()
}

var (
	starFilled = drawn(`<path d="` + starPath + `" fill="#F2B632" stroke="#F2B632" stroke-width="1.2" stroke-linejoin="round"/>`)
	starEmpty  = drawn(`<path d="` + starPath + `" fill="none" stroke="#9AA0AC" stroke-width="1.6" stroke-linejoin="round"/>`)
	noPicture  = blank()
)

// blank is what stands where an addon has no icon of its own: a quiet square.
func blank() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, picSide, picSide))
	for y := 0; y < picSide; y++ {
		for x := 0; x < picSide; x++ {
			if x < 2 || y < 2 || x >= picSide-2 || y >= picSide-2 {
				img.SetNRGBA(x, y, color.NRGBA{0x3A, 0x3D, 0x4A, 0xFF})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{0x26, 0x28, 0x32, 0xFF})
			}
		}
	}
	return img
}

// pic is the picture of an addon, decoded once; the empty square if it has none.
func (w *window) pic(id string, data []byte) image.Image {
	if len(data) == 0 {
		return noPicture
	}
	key := id + ":" + strconv.Itoa(len(data))
	if img, ok := w.pics[key]; ok {
		return img
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		img = noPicture
	}
	w.pics[key] = img
	return img
}

// entry is what one list line says about an addon.
type entry struct {
	id, repo, title, author string
	icon                    []byte
	brief                   string   // one line, when the line is shut
	full                    string   // the whole text, when it is open
	extra                   []string // facts, shown when open
	child                   bool     // a sub-addon: it is moved in, under what it needs
	needs                   string   // what it needs, said on the line
	action                  ui.View  // a button shown when open, or nil
}

// nameCell is the first cell of a line: the icon, the name and the author, and under them as much of
// the text as there is room for. The line is opened by the table (see openRow) and then says
// everything there is to say.
func (w *window) nameCell(e entry) ui.View {
	open := w.opened[e.id]
	name, sub := e.title, e.repo
	if name == "" {
		name, sub = e.repo, ""
	}
	lines := []ui.View{ui.Label(name)}
	if sub != "" {
		lines = append(lines, ui.Label(sub).Style(modern.MutedText).WrapMode(gui.WrapWordChar))
	}
	if e.needs != "" {
		lines = append(lines, ui.Label("Requires "+e.needs).Style(modern.Warning).WrapMode(gui.WrapWordChar))
	}
	if e.author != "" {
		lines = append(lines, ui.Label("by "+e.author).Style(modern.MutedText).WrapMode(gui.WrapWordChar))
	}
	switch {
	case open:
		if e.full != "" {
			lines = append(lines, ui.Label(e.full).WrapMode(gui.WrapWordChar))
		}
		for _, x := range e.extra {
			lines = append(lines, ui.Label(x).Style(modern.MutedText).WrapMode(gui.WrapWordChar))
		}
		if e.action != nil {
			lines = append(lines, e.action)
		}
	case e.brief != "":
		lines = append(lines, ui.Label(truncate(e.brief, 160)).Style(modern.MutedText).WrapMode(gui.WrapWordChar))
	}
	text := ui.VBox(lines...).Spacing(3).CrossAlign(layout.CrossStart).MainWeight(1)
	body := ui.HBox(ui.Image(w.pic(e.repo, e.icon)).ContentSize(picSide, picSide), text).Spacing(10).CrossAlign(layout.CrossStart)
	insets := geometry.Insets{Left: 8, Top: 8, Right: 8, Bottom: 8}
	if e.child {
		insets.Left += childIndent
	}
	return ui.HBox(body.MainWeight(1)).Paddings(insets).CrossAlign(layout.CrossStart)
}

// openRow is what pressing a line does: an open line is shut, a shut one is opened, and the line that
// was open is shut. group says which list the line is in.
func (w *window) openRow(group, id string, redraw func(ids ...string)) {
	key := group + id
	was := w.opened[key]
	changed := []string{id}
	for k := range w.opened {
		if strings.HasPrefix(k, group) {
			changed = append(changed, strings.TrimPrefix(k, group))
			delete(w.opened, k)
		}
	}
	if !was {
		w.opened[key] = true
		if group == "my:" {
			w.askModules(id)
		}
	}
	redraw(changed...) // only those lines: the table keeps its place
	w.app.RequestUpdate()
}

// starButton is the star with the count beside it. Pressing it stars or unstars.
func (w *window) starButton(count int, starred bool, onClick func()) ui.View {
	icon := starEmpty
	if starred {
		icon = starFilled
	}
	content := ui.HBox(ui.Icon(icon).Size(18), ui.Label(strconv.Itoa(count))).Spacing(6).CrossAlign(layout.CrossCenter)
	return ui.HBox(ui.Button().Content(content).Enabled(!w.busy).OnClick(onClick)).Padding(4)
}

func joinFolders(list []string) string {
	if len(list) == 0 {
		return ""
	}
	names := make([]string, len(list))
	for i, d := range list {
		if names[i] = d; d == "" {
			names[i] = "(top folder)" // the addon that is the repository itself
		}
	}
	return strings.Join(names, ", ")
}

func versionLine(version string) []string {
	if version == "" {
		return nil
	}
	return []string{fmt.Sprintf("Version %s", version)}
}
