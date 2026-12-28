package discover

import (
	"bytes"
	"context"
	"ghwow/internal/quiet"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var (
	wowProc  = regexp.MustCompile(`(?i)(^|[\\/ ])wow[a-z0-9_-]*\.exe`)
	bnetProc = regexp.MustCompile(`(?i)battle\.net[a-z0-9_. -]*\.exe`)
	macApp   = regexp.MustCompile(`(?mi)^\s*(/\S.*?\.app)/Contents/MacOS/(world of warcraft|wow)`)
)

// run is how a program is asked for its output (it is replaced in tests).
var run = func(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return quiet.CommandContext(ctx, name, args...).Output()
}

// Running looks at the processes on this computer for the game (and Battle.net, whose Wine prefix
// tells where the game is kept). It returns paths that lie in the game's folder, and Wine prefixes.
func Running() (paths, prefixes []string) { return runningOn(runtime.GOOS, "/proc") }

func runningOn(goos, procRoot string) (paths, prefixes []string) {
	switch goos {
	case "linux":
		return fromProc(procRoot)
	case "windows":
		// only this person's own session: another user's game says nothing about where ours is
		out, _ := run("powershell", "-NoProfile", "-NonInteractive", "-Command",
			`$s = (Get-Process -Id $PID).SessionId; `+
				`Get-CimInstance Win32_Process -Filter "Name like 'Wow%.exe'" | `+
				`Where-Object { $_.SessionId -eq $s } | ForEach-Object { $_.ExecutablePath }`)
		return nonEmptyLines(out), nil
	case "darwin":
		out, _ := run("ps", "-U", strconv.Itoa(os.Getuid()), "-o", "args=") // our own processes only
		return macApps(out), nil
	}
	return nil, nil
}

func nonEmptyLines(out []byte) []string {
	var res []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			res = append(res, l)
		}
	}
	return res
}

func macApps(out []byte) []string {
	var res []string
	for _, m := range macApp.FindAllStringSubmatch(string(out), -1) {
		res = append(res, m[1])
	}
	return res
}

// fromProc reads a /proc: a game started by Wine has the game's folder as its working folder, and
// the Wine prefix in its environment.
func fromProc(root string) (paths, prefixes []string) {
	dirs, _ := filepath.Glob(filepath.Join(root, "[0-9]*"))
	for _, d := range dirs {
		raw, err := os.ReadFile(filepath.Join(d, "cmdline"))
		if err != nil {
			continue
		}
		line := strings.ReplaceAll(string(raw), "\x00", " ")
		game := wowProc.MatchString(line)
		if !game && !bnetProc.MatchString(line) {
			continue
		}
		if game {
			paths = append(paths, links(d)...)
		}
		prefixes = append(prefixes, winePrefixOf(d)...)
	}
	return paths, prefixes
}

// links are where a process is running from and which folder it works in.
func links(d string) []string {
	var out []string
	for _, link := range []string{"cwd", "exe"} {
		if p, err := os.Readlink(filepath.Join(d, link)); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// winePrefixOf is the WINEPREFIX in the environment of a process (none if it has none or is not ours).
func winePrefixOf(d string) []string {
	env, err := os.ReadFile(filepath.Join(d, "environ"))
	if err != nil {
		return nil
	}
	var out []string
	for _, kv := range bytes.Split(env, []byte{0}) {
		if v, ok := strings.CutPrefix(string(kv), "WINEPREFIX="); ok && v != "" {
			out = append(out, v)
		}
	}
	return out
}
