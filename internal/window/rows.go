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

// textWidth keeps the text of every line as wide as the column, so that the button around a line
// (which centres what is in it) fills it.
const (
	textWidth = 210 // the text of a line is at least this wide
	nameWidth = 340 // the width of the column of names

	childIndent = 28 // how far a sub-addon is moved in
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
}

// nameCell is the first cell of a line: the icon, the name and the author. Pressing it opens the
// line to show everything there is to say, and shuts it again; refresh draws the list again.
func (w *window) nameCell(e entry, refresh func()) ui.View {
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
	case e.brief != "":
		lines = append(lines, ui.Label(truncate(e.brief, 70)).Style(modern.MutedText).WrapMode(gui.WrapWordChar))
	}
	text := ui.VBox(lines...).Spacing(3).CrossAlign(layout.CrossStart).MinWidth(textWidth)
	indent := float32(0)
	if e.child {
		indent = childIndent
	}
	body := ui.HBox(ui.Image(w.pic(e.repo, e.icon)).ContentSize(picSide, picSide), text.MainWeight(1)).
		Spacing(10).CrossAlign(layout.CrossStart).MinWidth(nameWidth - 12 - indent)
	if e.child {
		body = ui.HBox(body).Paddings(geometry.Insets{Left: indent})
	}
	return ui.Button().Style(modern.Flat).Content(body).OnClick(func() {
		w.opened[e.id] = !open
		refresh()
		w.app.RequestUpdate()
	})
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
	return strings.Join(list, ", ")
}

func versionLine(version string) []string {
	if version == "" {
		return nil
	}
	return []string{fmt.Sprintf("Version %s", version)}
}
