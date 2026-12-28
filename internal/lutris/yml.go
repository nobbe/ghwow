// Package lutris keeps ghwow's pre-launch command in a Lutris game file. The file is edited as
// text, line by line, so that everything else in it (comments, order, quoting) stays as Lutris
// wrote it.
package lutris

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

// systemBlock finds the top-level "system:" block: the index of its line and of the first line
// after it (the block is the indented and blank lines that follow).
func systemBlock(lines []string) (start, end int, ok bool) {
	for i, l := range lines {
		if strings.TrimRight(l, " \t\r") != "system:" {
			continue
		}
		j := i + 1
		for j < len(lines) && (strings.HasPrefix(lines[j], " ") || strings.TrimSpace(lines[j]) == "") {
			j++
		}
		return i, j, true
	}
	return 0, 0, false
}

// value reads one setting of the system block ("" if not set).
func value(text, name string) string {
	lines := strings.Split(text, "\n")
	start, end, ok := systemBlock(lines)
	if !ok {
		return ""
	}
	re := regexp.MustCompile(`^  ` + regexp.QuoteMeta(name) + `:\s*(.*)$`)
	out := ""
	for _, l := range lines[start+1 : end] {
		if m := re.FindStringSubmatch(l); m != nil {
			out = unquote(strings.TrimSpace(m[1]))
		}
	}
	return out
}

// Get reads the pre-launch command and the wait setting of a game file ("" if not set).
func Get(text string) (command, wait string) {
	return value(text, "prelaunch_command"), value(text, "prelaunch_wait")
}

// GetPost reads the command that Lutris runs after the game has exited ("" if not set).
func GetPost(text string) string { return value(text, "postexit_command") }

// unquote reads a YAML scalar written plain, 'single-quoted' or "double-quoted".
func unquote(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		var s string
		if json.Unmarshal([]byte(v), &s) == nil {
			return s
		}
		return v[1 : len(v)-1]
	}
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return strings.ReplaceAll(v[1:len(v)-1], "''", "'")
	}
	return v
}

// unsetKeys returns text without the given settings of the system block.
func unsetKeys(text string, names ...string) string {
	lines := splitLines(text)
	if start, end, ok := systemBlock(lines); ok {
		re := regexp.MustCompile(`^  (` + strings.Join(names, "|") + `):`)
		kept := lines[:0:0]
		for k, l := range lines {
			if k > start && k < end && re.MatchString(l) {
				continue
			}
			kept = append(kept, l)
		}
		lines = kept
	}
	return strings.Join(lines, "\n") + "\n"
}

// setKeys returns text with the given setting lines first in the system block, which is added if
// there is none. The lines must be "  name: value".
func setKeys(text string, add ...string) string {
	lines := splitLines(text)
	if start, _, ok := systemBlock(lines); ok {
		lines = append(lines[:start+1], append(add, lines[start+1:]...)...)
	} else {
		lines = append(append(lines, "system:"), add...)
	}
	return strings.Join(lines, "\n") + "\n"
}

// Unset returns text without a pre-launch command and wait setting.
func Unset(text string) string { return unsetKeys(text, "prelaunch_command", "prelaunch_wait") }

// Set returns text with the pre-launch command set (and Lutris told to wait for it) in the
// top-level system block, which is added if there is none.
func Set(text, command string) string {
	return setKeys(Unset(text), "  prelaunch_command: "+quote(command), "  prelaunch_wait: true")
}

// UnsetPost returns text without a post-exit command.
func UnsetPost(text string) string { return unsetKeys(text, "postexit_command") }

// SetPost returns text with the post-exit command set.
func SetPost(text, command string) string {
	return setKeys(UnsetPost(text), "  postexit_command: "+quote(command))
}

// splitLines is like strings.Split, but a final newline does not make an empty last line.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// quote writes s as a YAML double-quoted string (JSON strings are valid ones).
func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}

// marks are the program names that tell a pre-launch command is ours. The old name still counts.
var marks = []string{"ghwow", "wow-addons"}

// Ours reports whether a pre-launch command is one of ghwow's prelaunch commands.
func Ours(command string) bool { return ours(command, "prelaunch") }

// OursPost reports whether a post-exit command is one of ghwow's postexit commands.
func OursPost(command string) bool { return ours(command, "postexit") }

func ours(command, sub string) bool {
	if command == "" || !strings.Contains(command, sub) {
		return false
	}
	for _, m := range marks {
		if strings.Contains(command, m) {
			return true
		}
	}
	return false
}
