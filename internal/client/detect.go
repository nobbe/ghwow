// Package client works out what a WoW client is from its own files: its flavor (the _retail_,
// _classic_era_ ... folder name), its build version and the TOC "Interface" number that addons are
// checked against.
package client

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Info is what could be found out. Interface is 0 when it is unknown.
type Info struct {
	Flavor    string // "forever", "classic_era" ... from the _name_ folder; empty if the folder is not of that kind
	Version   string // the build, e.g. "1.60.1.71619"
	Interface int    // Blizzard's TOC number: major*10000 + minor*100 + patch
	Source    string // ".build.info" or "Config.wtf": where Interface came from
}

var (
	versionNumbers = regexp.MustCompile(`\d+`)
	surveyPatch    = regexp.MustCompile(`SET engineSurveyPatch "(\d+)"`)
)

// InterfaceFromVersion turns "1.60.1.71619" into 16001.
func InterfaceFromVersion(version string) (int, error) {
	parts := versionNumbers.FindAllString(version, 3)
	if len(parts) < 3 {
		return 0, fmt.Errorf("cannot read a client version from %q", version)
	}
	n := make([]int, 3)
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return 0, fmt.Errorf("cannot read a client version from %q", version)
		}
		n[i] = v
	}
	return n[0]*10000 + n[1]*100 + n[2], nil
}

// FlavorWords are the words to look for in release asset names and repo topics for this client.
func FlavorWords(flavor string) []string {
	if flavor == "" {
		return nil
	}
	var out []string
	for _, sep := range []string{"_", "-", " ", ""} {
		out = append(out, strings.ReplaceAll(flavor, "_", sep))
	}
	return out
}

// readBuildInfo reads a .build.info file: a '|'-separated table whose header names look like
// "Version!STRING:0". Each row is returned as a map by column name.
func readBuildInfo(path string) []map[string]string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var lines []string
	for _, l := range strings.Split(strings.ToValidUTF8(string(data), "\uFFFD"), "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) < 2 {
		return nil
	}
	hdr := strings.Split(lines[0], "|")
	for i, h := range hdr {
		hdr[i], _, _ = strings.Cut(h, "!")
	}
	var rows []map[string]string
	for _, l := range lines[1:] {
		row := map[string]string{}
		for i, v := range strings.Split(l, "|") {
			if i < len(hdr) {
				row[hdr[i]] = v
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// configPatch reads the build number the client wrote to its own WTF/Config.wtf.
func configPatch(clientDir string) (int, bool) {
	data, err := os.ReadFile(filepath.Join(clientDir, "WTF", "Config.wtf"))
	if err != nil {
		return 0, false
	}
	m := surveyPatch.FindSubmatch(data)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(string(m[1]))
	return n, err == nil
}

// hasGameBinary reports whether the folder holds a Wow*.exe (Wow.exe, WowClassic.exe ...).
func hasGameBinary(clientDir string) bool {
	entries, err := os.ReadDir(clientDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		n := e.Name()
		if (strings.HasPrefix(n, "Wow") || strings.HasPrefix(n, "wow")) && strings.HasSuffix(n, ".exe") {
			return true
		}
	}
	return false
}

// uninstalled says whether the game was removed from the client's folder while files stayed behind.
// Battle.net leaves Interface and WTF, and Config.wtf there would still give an Interface number.
// Only a folder that shows it held a game counts (the install's .build.info, or the client's own
// Config.wtf), so that an AddOns folder of another shape, or one made ahead of an install, does not.
func uninstalled(addonsDir, flavor string) bool {
	if flavor == "" {
		return false
	}
	clientDir := filepath.Dir(filepath.Dir(filepath.Clean(addonsDir)))
	if hasGameBinary(clientDir) || hasMacApp(clientDir) {
		return false
	}
	for _, p := range []string{filepath.Join(filepath.Dir(clientDir), ".build.info"), filepath.Join(clientDir, "WTF", "Config.wtf")} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// hasMacApp reports whether the folder holds the game as macOS has it (World of Warcraft.app).
func hasMacApp(clientDir string) bool {
	apps, err := os.ReadDir(clientDir)
	if err != nil {
		return false
	}
	for _, e := range apps {
		if strings.HasPrefix(e.Name(), "World of Warcraft") && strings.HasSuffix(e.Name(), ".app") {
			return true
		}
	}
	return false
}

// withVersion keeps the rows that say which version they are.
func withVersion(rows []map[string]string) []map[string]string {
	var out []map[string]string
	for _, r := range rows {
		if r["Version"] != "" {
			out = append(out, r)
		}
	}
	return out
}

// rowForFlavor returns the row whose Product names the flavor ("wow_classic_era" for classic_era).
// matched is false when there was none and the only row there is has to do.
func rowForFlavor(rows []map[string]string, flavor string) (row map[string]string, matched bool) {
	want := strings.ReplaceAll(flavor, "_", "")
	if want != "" {
		for _, r := range rows {
			if strings.Contains(strings.ReplaceAll(r["Product"], "_", ""), want) {
				return r, true
			}
		}
	}
	if len(rows) == 1 {
		return rows[0], false
	}
	return nil, false
}

// plausible says whether a row that does not name this client can still be this client's: the
// folder needs a game binary and, when the client wrote its own build number, major.minor agree.
func plausible(clientDir string, iface int) bool {
	if !hasGameBinary(clientDir) {
		return false
	}
	patch, ok := configPatch(clientDir)
	return !ok || patch/100 == iface/100
}

// pickRow chooses the .build.info row that belongs to this client, or none. An unreadable
// version is no answer: the next source gets its turn.
func pickRow(rows []map[string]string, flavor, clientDir string) (map[string]string, int) {
	row, matched := rowForFlavor(withVersion(rows), flavor)
	if row == nil {
		return nil, 0
	}
	iface, err := InterfaceFromVersion(row["Version"])
	if err != nil || (!matched && !plausible(clientDir, iface)) {
		return nil, 0
	}
	return row, iface
}

// Detect works out the client that an AddOns folder belongs to:
// <install>/_flavor_/Interface/AddOns. Nothing is an error: what cannot be found is left empty.
func Detect(addonsDir string) Info {
	var info Info
	d := filepath.Clean(addonsDir)
	if !strings.EqualFold(filepath.Base(d), "addons") || !strings.EqualFold(filepath.Base(filepath.Dir(d)), "interface") {
		return info
	}
	clientDir := filepath.Dir(filepath.Dir(d))
	if n := filepath.Base(clientDir); len(n) > 1 && strings.HasPrefix(n, "_") && strings.HasSuffix(n, "_") {
		info.Flavor = strings.Trim(n, "_")
	}
	for _, root := range []string{filepath.Dir(clientDir), clientDir} {
		rows := readBuildInfo(filepath.Join(root, ".build.info"))
		if row, iface := pickRow(rows, info.Flavor, clientDir); row != nil {
			info.Version, info.Interface, info.Source = row["Version"], iface, ".build.info"
			return info
		}
	}
	if patch, ok := configPatch(clientDir); ok {
		info.Interface, info.Source = patch, "Config.wtf"
	}
	return info
}
