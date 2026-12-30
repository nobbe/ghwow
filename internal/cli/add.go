package cli

import (
	"context"
	"fmt"
	"strings"

	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/install"
)

// stringList is a flag that may be given several times.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// parseRepo accepts owner/name or a GitHub URL.
func parseRepo(s string) (string, error) {
	repo := strings.TrimPrefix(s, "https://github.com/")
	repo = strings.Trim(strings.TrimSuffix(repo, ".git"), "/")
	if !config.ValidRepo(repo) {
		return "", usagef("repo must look like owner/name")
	}
	return repo, nil
}

func (a *App) cmdAdd(ctx context.Context, args []string) error {
	var c common
	var mode, branch, asset string
	var subdirs stringList
	var allModules, overwrite bool
	fs := a.newFlags("add")
	c.register(fs)
	fs.StringVar(&mode, "mode", "release", `"release" (the newest release zip) or "main" (the newest commit)`)
	fs.StringVar(&branch, "branch", "", "branch for main mode (default: the repo's default)")
	fs.Var(&subdirs, "subdir", "addon folder inside the repo (repeatable)")
	fs.StringVar(&asset, "asset", "", "regex to choose the release zip")
	fs.BoolVar(&overwrite, "overwrite", false, "replace folders that are in AddOns already without being ghwow's (put there by hand)")
	fs.BoolVar(&allModules, "all-modules", false, "install every folder, also those for other clients")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 1 {
		return usagef("add takes one repo: owner/name or a GitHub URL")
	}
	repo, err := parseRepo(words[0])
	if err != nil {
		return err
	}
	entry, err := newEntry(repo, mode, branch, asset, subdirs, allModules)
	if err != nil {
		return usagef("%v", err)
	}
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	p, refs, err := prefixClients(root, a.selector(c), c.all)
	if err != nil {
		return err
	}
	for _, ad := range p.Addons {
		if strings.EqualFold(ad.Repo, repo) {
			return fmt.Errorf("%s already added", repo)
		}
	}
	if err := a.installNew(ctx, entry, refs, overwrite); err != nil {
		return err
	}
	p.Addons = append(p.Addons, entry)
	err = config.Save(a.Paths.Config, root)
	if err == nil {
		a.modulesTip()
	}
	return err
}

// modulesTip tells, after something was installed, that addons can have modules of their own.
func (a *App) modulesTip() {
	fmt.Fprintln(a.Out, "tip: some addons have modules (BigWigs has boss modules): `ghwow modules FOLDER` finds the ones for an addon you installed")
}

func newEntry(repo, mode, branch, asset string, subdirs []string, allModules bool) (config.Addon, error) {
	raw := map[string]any{"repo": repo, "mode": mode}
	if branch != "" {
		raw["branch"] = branch
	}
	if asset != "" {
		raw["asset"] = asset
	}
	if len(subdirs) > 0 {
		raw["subdir"] = []string(subdirs)
	}
	if allModules {
		raw["all_modules"] = true
	}
	return config.CleanEntry(raw)
}

// installNew installs a new addon in the chosen clients. It is an error only if it went in
// nowhere; the clients it did not fit are reported and left out.
func (a *App) installNew(ctx context.Context, entry config.Addon, refs []config.ClientRef, overwrite bool) error {
	inst := install.New(a.Source)
	var problems []string
	ok := 0
	for _, ref := range refs {
		v := client.Resolve(ref)
		lab := label(ref.Prefix.Name, ref.Client.Name, len(refs) > 1)
		if v.Err != nil {
			problems = append(problems, fmt.Sprintf("%s: skipped (%v)", ref.Key(), v.Err))
			continue
		}
		sess, err := a.openSession(ref)
		if err != nil {
			return err
		}
		res, err := inst.Install(ctx, sess, entry, install.Target{AddonsDir: v.AddonsDir, Interface: v.Interface, Flavor: v.Flavor, Overwrite: overwrite}, false)
		var ie *install.IncompatibleError
		switch {
		case asIncompatible(err, &ie):
			problems = append(problems, ref.Key()+": not for this client")
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %v", ref.Key(), err))
		default:
			a.printResult(lab, res)
			ok++
		}
	}
	if ok == 0 {
		return fmt.Errorf("%s could not be installed anywhere: %s", entry.Repo, strings.Join(problems, "; "))
	}
	for _, p := range problems {
		fmt.Fprintf(a.Err, "  %s\n", p)
	}
	return nil
}
