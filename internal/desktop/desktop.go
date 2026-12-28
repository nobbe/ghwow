// Package desktop gives the GUI its place in a Linux desktop: an icon in the user's icon theme and
// a menu entry, so that the window shows the icon in the taskbar and the program can be found in
// the menu. The program installs them itself, the way Discord and other single-file apps do, so a
// downloaded binary needs no installer. (Windows has the icon inside the .exe, see goui.toml.)
package desktop

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ghwow/internal/atomicfile"
)

// ID is the application id: the window class the GUI reports (see goui.toml), the name of the
// menu entry and of the icon.
const ID = "io.github.nobbe.ghwow"

//go:embed icons
var icons embed.FS

// sizes are the PNG icons that are embedded, (the small ones are simplified so they stay readable).
var sizes = []int{16, 32, 48, 128, 256, 512}

// Logo is the small picture of the program (simplified, so that it stays clear at 40 px or so), for
// the window's own header. It is a PNG.
func Logo() []byte { return mustRead("icons/96.png") }

// Ensure installs the icon and the menu entry for the program at exe under dataHome (usually
// ~/.local/share), and brings them up to date when the icon changed or the program moved. It only
// writes what differs. A program that a package installed under /usr is left alone: the package
// brings its own entry.
func Ensure(dataHome, exe string) error {
	if dataHome == "" || !filepath.IsAbs(exe) {
		return fmt.Errorf("desktop: need a data folder and the program's full path")
	}
	if strings.HasPrefix(exe, "/usr/") {
		return nil
	}
	for _, f := range files(dataHome, exe) {
		if err := put(f.path, f.data); err != nil {
			return err
		}
	}
	return nil
}

type file struct {
	path string
	data []byte
}

func files(dataHome, exe string) []file {
	theme := filepath.Join(dataHome, "icons", "hicolor")
	out := []file{{filepath.Join(dataHome, "applications", ID+".desktop"), []byte(entry(exe))}}
	// Some panels only look in "scalable" for the icon, so the PNG is wrapped in an SVG there (the simplified picture: a panel shows it small).
	out = append(out, file{filepath.Join(theme, "scalable", "apps", ID+".svg"), mustRead("icons/icon.svg")})
	for _, n := range sizes {
		dir := fmt.Sprintf("%dx%d", n, n)
		out = append(out, file{filepath.Join(theme, dir, "apps", ID+".png"), mustRead(fmt.Sprintf("icons/%d.png", n))})
	}
	return out
}

func mustRead(name string) []byte {
	b, err := icons.ReadFile(name)
	if err != nil {
		panic(err) // the files are part of the program: this is a build mistake
	}
	return b
}

// entry is the menu entry. StartupWMClass ties a running window to it.
func entry(exe string) string {
	return "[Desktop Entry]\nType=Application\nName=ghwow\nComment=Install and update WoW addons from GitHub\n" +
		"Exec=" + quoteExec(exe) + " gui\nIcon=" + ID + "\nStartupWMClass=" + ID + "\nTerminal=false\nCategories=Utility;\n"
}

// quoteExec quotes a path for the Exec key, where a space or one of a few characters would split it.
func quoteExec(p string) string {
	if !strings.ContainsAny(p, " \t\"'\\<>~|&;$*?#()`") {
		return p
	}
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", "$", `\\$`)
	return `"` + r.Replace(p) + `"`
}

// put writes a file unless it already has these contents.
func put(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return atomicfile.Write(path, data, 0o644)
}
