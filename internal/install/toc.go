package install

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

var (
	tocInterface = regexp.MustCompile(`^##\s*Interface[\w\-]*\s*:\s*(.+)`)
	tocDeps      = regexp.MustCompile(`(?mi)^##\s*(?:Dependencies|RequiredDeps|Dep\d*|OptionalDeps)\s*:\s*(.+)$`)
	digits       = regexp.MustCompile(`\d+`)
)

// TocInterfaces returns the Interface numbers a .toc file lists. The line may be
// "## Interface: 11508", "## Interface-Classic: 11508, 20505" and so on.
func TocInterfaces(text string) map[int]bool {
	nums := map[int]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		m := tocInterface.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		for _, d := range digits.FindAllString(m[1], -1) {
			if n, err := strconv.Atoi(d); err == nil {
				nums[n] = true
			}
		}
	}
	return nums
}

var (
	tocField   = regexp.MustCompile(`^##\s*([A-Za-z][\w]*)\s*:\s*(.*)$`)
	gameCode   = regexp.MustCompile(`\|c[0-9a-fA-F]{8}|\|r|\|T[^|]*\|t|\|A[^|]*\|a|\|H[^|]*\|h|\|K[^|]*\|k`)
	maxTocText = 600 // runes kept of one field
)

// TocFields returns the "## Key: value" lines of a .toc file, by lower case key (the first line of a
// key counts; keys with a language, such as Title-deDE, are left out). The values are cleaned for
// showing: the game's colour codes and textures are removed, and so is anything that is not
// printable, since the text can come from a repository nobody has vetted.
func TocFields(text string) map[string]string {
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		m := tocField.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		if k := strings.ToLower(m[1]); fields[k] == "" {
			fields[k] = cleanTocText(m[2])
		}
	}
	return fields
}

func cleanTocText(s string) string {
	s = strings.ReplaceAll(gameCode.ReplaceAllString(s, ""), "|n", " ")
	s = strings.ReplaceAll(s, "||", "|")
	s = strings.Map(func(r rune) rune {
		if r == ' ' || unicode.IsPrint(r) && !unicode.Is(unicode.Bidi_Control, r) {
			return r
		}
		return -1
	}, s)
	if r := []rune(s); len(r) > maxTocText {
		s = string(r[:maxTocText]) + "..."
	}
	return strings.Join(strings.Fields(s), " ")
}

var depKey = regexp.MustCompile(`^dep\d+$`)

// TocRequires returns, in lower case, the addons a .toc (as TocFields read it) cannot work without:
// the Dependencies, RequiredDeps and Dep1, Dep2... lines. OptionalDeps are not included.
func TocRequires(fields map[string]string) []string {
	var out []string
	seen := map[string]bool{}
	for k, v := range fields {
		if k != "dependencies" && k != "requireddeps" && !depKey.MatchString(k) {
			continue
		}
		for _, name := range strings.Split(v, ",") {
			if name = strings.ToLower(strings.TrimSpace(name)); name != "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// tocMeta reads all .toc files of an addon folder: the Interface numbers they list and the names
// of the addons they depend on.
func tocMeta(folder string) (nums map[int]bool, deps map[string]bool) {
	nums, deps = map[int]bool{}, map[string]bool{}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nums, deps
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".toc") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(folder, e.Name()))
		if err != nil {
			continue
		}
		text := strings.ReplaceAll(strings.ToValidUTF8(string(data), "\uFFFD"), "\r", "")
		for n := range TocInterfaces(text) {
			nums[n] = true
		}
		for _, d := range tocDependencies(text) {
			deps[d] = true
		}
	}
	return nums, deps
}

// tocDependencies lists the addon names a .toc names as needed or optional.
func tocDependencies(text string) []string {
	var out []string
	for _, m := range tocDeps.FindAllStringSubmatch(text, -1) {
		for _, d := range strings.Split(m[1], ",") {
			if d = strings.TrimSpace(d); d != "" {
				out = append(out, d)
			}
		}
	}
	return out
}

// hasToc reports whether the folder itself holds a .toc file.
func hasToc(folder string) bool {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".toc") {
			return true
		}
	}
	return false
}
