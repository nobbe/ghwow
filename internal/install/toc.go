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
	tocField   = regexp.MustCompile(`^##\s*([Xx]-[\w-]+|[A-Za-z]\w*)\s*:\s*(.*)$`)
	gameCode   = regexp.MustCompile(`\|c[0-9a-fA-F]{8}|\|r|\|T[^|]*\|t|\|A[^|]*\|a|\|H[^|]*\|h|\|K[^|]*\|k`)
	maxTocText = 600 // runes kept of one field
)

// TocFields returns the "## Key: value" lines of a .toc file, by lower case key (the first line of a
// key counts; keys with a language, such as Title-deDE, are left out, but the addon author's own X-keys are kept). The values are cleaned for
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
// FitsClient says whether the .toc files in an addon folder list the client's Interface number, or
// list none at all (then nothing says it does not fit).
func FitsClient(folder string, iface int) bool {
	nums, _ := tocMeta(folder)
	return len(nums) == 0 || nums[iface]
}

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

// githubURL finds owner/repo in a link to GitHub.
var githubURL = regexp.MustCompile(`(?i)github\.com[/:]([A-Za-z0-9][A-Za-z0-9-]{0,38})/([A-Za-z0-9._-]{1,100})`)

// bareRepo is a field that is just owner/repo.
var bareRepo = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]{0,38})/([A-Za-z0-9._-]{1,100})$`)

// notRepos are the first parts of GitHub links that are not a user's repository.
var notRepos = map[string]bool{"sponsors": true, "orgs": true, "topics": true, "marketplace": true, "apps": true,
	"features": true, "settings": true, "login": true, "collections": true, "about": true, "users": true}

// GuessRepo is the GitHub repository that a .toc's own fields point to (X-Website, X-GitHub and the
// like), as owner/repo; "" if none does. It is only a guess: the author may link somewhere else, so
// the repository has to be looked at before anything is installed from it.
func GuessRepo(fields map[string]string) string {
	for _, key := range []string{"x-github", "x-github-repo", "x-repository", "x-source", "x-website", "website", "x-url", "url", "x-homepage", "x-sourcecode", "x-curse-source"} {
		v := strings.TrimSpace(fields[key])
		if v == "" {
			continue
		}
		m := githubURL.FindStringSubmatch(v)
		if m == nil && strings.HasPrefix(key, "x-github") {
			m = bareRepo.FindStringSubmatch(v)
		}
		if m == nil || notRepos[strings.ToLower(m[1])] {
			continue
		}
		repo := strings.TrimRight(strings.TrimSuffix(m[2], ".git"), ".")
		if repo != "" {
			return m[1] + "/" + repo
		}
	}
	return ""
}
