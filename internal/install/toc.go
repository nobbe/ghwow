package install

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
