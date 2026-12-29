package install

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// An addon that is installed from its repository, not from a release, has not been through the
// packager: the libraries its .pkgmeta lists under "externals" are not in it. Those that live on
// GitHub are fetched here, at the version the .pkgmeta names; the rest are reported.

const (
	maxExternals  = 20      // fetched for one addon, at most
	maxPkgmetaLen = 1 << 20 // a .pkgmeta that is bigger is not read
)

// External is a library a .pkgmeta asks for.
type External struct {
	Dir  string // where it goes, below the addon's folder: Libs/LibStub
	Repo string // owner/name on GitHub; "" if it is not on GitHub
	Ref  string // tag, commit or branch; "" is the default branch
	Why  string // what is wrong, when Repo is ""
}

// Extra says what became of the externals of one install.
type Extra struct {
	Fetched []string // Libs/LibStub (owner/name)
	Missing []string // Libs/Other (why)
}

var (
	githubRepo = regexp.MustCompile(`^[A-Za-z0-9_.\-]+/[A-Za-z0-9_.\-]+$`)
	plainRef   = regexp.MustCompile(`^[A-Za-z0-9_.\-/]+$`)
)

// GitHubRepo is owner/name for a git URL on github.com, "" for any other.
func GitHubRepo(url string) string {
	u := strings.TrimSpace(url)
	for _, p := range []string{"https://", "http://", "git://", "ssh://git@", "git@"} {
		if rest, ok := strings.CutPrefix(u, p); ok {
			u = rest
			break
		}
	}
	u = strings.TrimPrefix(u, "www.")
	u, ok := strings.CutPrefix(u, "github.com")
	if !ok || u == "" || (u[0] != '/' && u[0] != ':') {
		return ""
	}
	u = strings.TrimSuffix(strings.Trim(u[1:], "/"), ".git")
	if !githubRepo.MatchString(u) || strings.Contains(u, "..") || strings.HasPrefix(u, ".") || strings.Contains(u, "/.") {
		return ""
	}
	return u
}

// ParseExternals reads the "externals:" part of a .pkgmeta (a small, fixed shape of YAML: a folder,
// and either a URL or url/tag/branch/commit/type below it).
func ParseExternals(text string) []External {
	var p extParser
	in, base := false, -1
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		line := strings.TrimRight(raw, " \t")
		body := strings.TrimLeft(line, " \t")
		if body == "" || strings.HasPrefix(body, "#") {
			continue
		}
		indent := len(line) - len(body)
		k, v := splitKV(body)
		switch {
		case indent == 0:
			p.finish()
			in, base = k == "externals", -1
		case !in:
		case base < 0 || indent <= base:
			base = indent
			p.finish()
			p.start(k, v)
		default:
			p.attr(k, v)
		}
	}
	p.finish()
	return p.out
}

// extParser collects the externals as their lines come.
type extParser struct {
	out        []External
	cur        *External
	url, typ   string
	tag, br, c string
}

func (p *extParser) start(dir, url string) {
	p.cur, p.url, p.typ, p.tag, p.br, p.c = &External{Dir: dir}, url, "", "", "", ""
}

// attr takes one line below a folder.
func (p *extParser) attr(k, v string) {
	switch k {
	case "url":
		p.url = v
	case "type":
		p.typ = strings.ToLower(v)
	case "tag":
		p.tag = v
	case "branch":
		p.br = v
	case "commit":
		p.c = v
	}
}

// finish closes the external that was being read, if there is one.
func (p *extParser) finish() {
	if p.cur == nil {
		return
	}
	e := *p.cur
	e.Ref = firstOf(p.c, p.tag, p.br)
	switch {
	case p.typ != "" && p.typ != "git":
		e.Why = otherType(p.typ)
	case p.url == "":
		e.Why = "no url"
	case GitHubRepo(p.url) == "":
		e.Why = "not on GitHub"
	case e.Ref != "" && !okRef(e.Ref):
		e.Why = "odd version"
	default:
		e.Repo = GitHubRepo(p.url)
	}
	p.out, p.cur = append(p.out, e), nil
}

func firstOf(list ...string) string {
	for _, s := range list {
		if s != "" {
			return s
		}
	}
	return ""
}

// splitKV splits "key: value" (the colon is the first one followed by a space, or the last
// character), drops quotes and a trailing comment.
func splitKV(line string) (k, v string) {
	k = line
	if i := strings.Index(line, ": "); i >= 0 {
		k, v = line[:i], line[i+2:]
	} else {
		k = strings.TrimSuffix(line, ":")
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = v[:i]
	}
	unquote := func(s string) string { return strings.Trim(strings.TrimSpace(s), `"'`) }
	return unquote(k), unquote(v)
}

// otherType names a version control system that is not git; what a .pkgmeta says it is is not shown
// as it stands (it could be anything, control characters among it).
func otherType(typ string) string {
	if typ == "svn" || typ == "hg" {
		return typ
	}
	return "not git"
}

// okRef says whether a tag, commit or branch name is fit to put in a URL: git's own rules keep ".."
// and empty parts out of names, and so do these.
func okRef(ref string) bool {
	return plainRef.MatchString(ref) && plainPath(ref) && !strings.Contains(ref, "..")
}

// externalsBudget is all that the libraries of one install may unpack to, together; a library is
// small, so this is far less than what the addon itself may be.
var externalsBudget = Limits{MaxBytes: 128 << 20, MaxFiles: 10_000}

// externalDir says whether dir can be a folder below the addon's: plain names all the way.
func externalDir(dir string) bool {
	if !plainPath(dir) {
		return false
	}
	for _, part := range strings.Split(dir, "/") {
		if !folderOK(part) {
			return false
		}
	}
	return true
}

// addExternals fetches what root's .pkgmeta lists as externals from GitHub into root. A folder that
// the repository holds already is left alone. Only the end of ctx is an error.
func (i *Installer) addExternals(ctx context.Context, root, tmp string) (Extra, error) {
	var ex Extra
	data, err := os.ReadFile(filepath.Join(root, ".pkgmeta"))
	if err != nil || len(data) > maxPkgmetaLen {
		return ex, nil
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return ex, nil
	}
	left := externalsBudget
	if i.Limits.MaxBytes < left.MaxBytes {
		left.MaxBytes = i.Limits.MaxBytes
	}
	if i.Limits.MaxFiles < left.MaxFiles {
		left.MaxFiles = i.Limits.MaxFiles
	}
	for n, e := range ParseExternals(string(data)) {
		if err := ctx.Err(); err != nil {
			return ex, err
		}
		why := ""
		switch {
		case !externalDir(e.Dir):
			why = "unsafe folder"
		case carried(realRoot, e.Dir):
			why = "in the repository"
		case e.Repo == "":
			why = e.Why
		case n >= maxExternals:
			why = "too many"
		default:
			why = i.fetchExternal(ctx, e, realRoot, filepath.Join(tmp, fmt.Sprintf("ext%d", n)), &left)
		}
		switch {
		case why == "":
			ex.Fetched = append(ex.Fetched, fmt.Sprintf("%s (%s)", e.Dir, e.Repo))
		case why != "in the repository":
			ex.Missing = append(ex.Missing, fmt.Sprintf("%s (%s)", shownDir(e.Dir), why))
		}
	}
	return ex, ctx.Err()
}

// shownDir is dir fit for a line of text: the name of a folder that failed the check may be anything.
func shownDir(dir string) string {
	if externalDir(dir) {
		return dir
	}
	return fmt.Sprintf("%q", dir)
}

// fetchExternal puts one library into place below realRoot; it returns why not, or "".
// left is what the libraries may still unpack to, and is reduced by what this one took.
func (i *Installer) fetchExternal(ctx context.Context, e External, realRoot, work string, left *Limits) string {
	defer os.RemoveAll(work) // what is not moved into place is not kept
	dest := filepath.Join(realRoot, filepath.FromSlash(e.Dir))
	ref := e.Ref
	if ref == "" {
		b, err := i.Source.DefaultBranch(ctx, e.Repo)
		if err != nil {
			return "not found"
		}
		if !okRef(b) {
			return "not found"
		}
		ref = b
	}
	tar, err := i.Source.Tarball(ctx, e.Repo, ref)
	if err != nil {
		return "not found"
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return "no room"
	}
	src, err := ExtractTar(tar, work, *left)
	if err != nil {
		return "not readable"
	}
	files, size := usage(work)
	left.MaxFiles, left.MaxBytes = max(left.MaxFiles-files, 0), max(left.MaxBytes-size, 0)
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "no room"
	}
	// the folders above may have been links in the repository: nothing may end up outside it
	if real, err := filepath.EvalSymlinks(parent); err != nil || (real != realRoot && !strings.HasPrefix(real, realRoot+string(filepath.Separator))) {
		return "unsafe folder"
	}
	_ = os.Remove(dest) // an empty folder, if there is one
	if err := os.Rename(src, dest); err != nil {
		return "no room"
	}
	return ""
}

// carried says whether the repository has the folder already, with something in it, or has
// something else in its place: then it is left alone.
func carried(realRoot, dir string) bool {
	p := filepath.Join(realRoot, filepath.FromSlash(dir))
	st, err := os.Lstat(p)
	if err != nil {
		return false
	}
	list, _ := os.ReadDir(p)
	return !st.IsDir() || len(list) > 0
}

// usage counts the files below dir and their size.
func usage(dir string) (files int, size int64) {
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				files, size = files+1, size+info.Size()
			}
		}
		return nil
	})
	return files, size
}
