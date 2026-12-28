package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/install"
	"ghwow/internal/syncer"
)

func (a *App) cmdSync(ctx context.Context, args []string) error {
	var c common
	var repo, dir, branch, clientID string
	var dryRun, prune, allowPublic bool
	fs := a.newFlags("sync")
	c.register(fs)
	fs.StringVar(&repo, "repo", "", "setup: GitHub repo, owner/name (private is best)")
	fs.StringVar(&dir, "dir", "", "setup: a folder instead of GitHub (e.g. one Syncthing or Nextcloud keeps in sync)")
	fs.StringVar(&branch, "branch", "", "setup: branch to use (default: the repo's default)")
	fs.StringVar(&clientID, "client-id", "", "setup: GitHub App client id for `ghwow auth login`")
	fs.BoolVar(&dryRun, "dry-run", false, "show what would happen, change nothing")
	fs.BoolVar(&prune, "prune", false, "also uninstall addons that were removed on the other side")
	fs.BoolVar(&allowPublic, "allow-public", false, "upload the settings even if the GitHub repo is not private")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	action := "sync"
	if len(words) > 1 {
		return usagef("sync takes one of: sync, status, pull, push, setup")
	}
	if len(words) == 1 {
		action = words[0]
	}
	switch action {
	case "setup":
		return a.syncSetup(repo, dir, branch, clientID)
	case "sync", "status", "pull", "push":
		return a.syncRun(ctx, c, syncer.Options{Action: syncer.Action(action), DryRun: dryRun, Prune: prune, AllowPublic: allowPublic})
	}
	return usagef("sync takes one of: sync, status, pull, push, setup")
}

func (a *App) syncSetup(repo, dir, branch, clientID string) error {
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	if repo == "" && dir == "" {
		return usagef("give --repo owner/name or --dir FOLDER")
	}
	if repo != "" && dir != "" {
		return usagef("sync takes a repo or a dir, not both")
	}
	if repo != "" && !config.ValidRepo(repo) {
		return usagef("repo must look like owner/name")
	}
	if dir != "" {
		dir = config.ExpandUser(dir)
	}
	root.Sync = config.Sync{Repo: repo, Dir: dir, Branch: branch, ClientID: clientID}
	tr, err := syncer.New(root.Sync, a.Source)
	if err != nil {
		return err
	}
	if err := config.Save(a.Paths.Config, root); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "sync target: %s  (saved in %s)\n", tr.Where(), a.Paths.Config)
	if root.Sync.SyncsSettings() {
		fmt.Fprintln(a.Out, "The addons' settings (SavedVariables: account and character names, addon data) are synced too, and only to a private repo. Turn it off with `settings = false` under [sync].")
	}
	return nil
}

func (a *App) syncRun(ctx context.Context, c common, opt syncer.Options) error {
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	tr, err := syncer.New(root.Sync, a.Source)
	if err != nil {
		return err
	}
	sel := a.selector(c)
	prefixes := prefixesOf(root, sel)
	if len(prefixes) == 0 {
		return fmt.Errorf("no prefix named %q", sel.Prefix)
	}
	opt.Host, _ = os.Hostname()
	for _, l := range a.joinAll(ctx, root, tr, opt.LooksOnly()) {
		fmt.Fprintln(a.Out, l)
	}
	line, err := a.programSync(ctx, tr, opt)
	if err != nil {
		return err
	}
	if line != "" {
		fmt.Fprintln(a.Out, line)
	}
	failed := 0
	for _, p := range prefixes {
		n, err := a.syncPrefix(ctx, root, tr, p, opt)
		if err != nil {
			return err
		}
		failed += n
		if root.Sync.SyncsSettings() {
			if err := a.syncSettings(ctx, tr, p, opt); err != nil {
				return err
			}
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d addon(s) could not be synced", failed)
	}
	return nil
}

func (a *App) syncPrefix(ctx context.Context, root *config.Root, tr syncer.Transport, p *config.Prefix, opt syncer.Options) (int, error) {
	store := a.store()
	res, err := syncer.List(ctx, tr, store, p, &prefixApplier{a: a, p: p}, opt)
	a.printSync(res, opt)
	if err != nil {
		return 0, err
	}
	if res.Dirty {
		if err := config.Save(a.Paths.Config, root); err != nil {
			return 0, err
		}
	}
	return len(res.Failed), nil
}

func (a *App) printSync(res syncer.Result, opt syncer.Options) {
	if res.Prefix == "" {
		return
	}
	fmt.Fprintln(a.Out, res.Describe())
	for _, e := range res.Added {
		fmt.Fprintf(a.Out, "  + %s (%s)\n", e.Repo, e.Mode)
	}
	for _, e := range res.Dropped {
		what := "kept here, use --prune to remove"
		if opt.Prune {
			what = "removing"
		}
		fmt.Fprintf(a.Out, "  - %s  (removed on the other side; %s)\n", e.Repo, what)
	}
	for _, e := range res.Changed {
		fmt.Fprintf(a.Out, "  ~ %s  (settings changed on the other side; run `ghwow update --force` to reinstall)\n", e.Repo)
	}
	for repo, err := range res.Failed {
		fmt.Fprintf(a.Err, "  %s: %v\n", repo, err)
	}
	if res.Pushed {
		fmt.Fprintf(a.Out, "  pushed %d addon(s) to %s/%s\n", res.Merged, res.Where, res.File)
	}
}

// prefixApplier installs and uninstalls in every client of one prefix.
type prefixApplier struct {
	a *App
	p *config.Prefix
}

func (ap *prefixApplier) refs() []config.ClientRef {
	refs := make([]config.ClientRef, len(ap.p.Clients))
	for i, cl := range ap.p.Clients {
		refs[i] = config.ClientRef{Prefix: ap.p, Client: cl}
	}
	return refs
}

func (ap *prefixApplier) Install(ctx context.Context, e config.Addon) error {
	return ap.a.installNew(ctx, e, ap.refs(), false)
}

func (ap *prefixApplier) Uninstall(_ context.Context, e config.Addon) error {
	for _, ref := range ap.refs() {
		sess, err := ap.a.openSession(ref)
		if err != nil {
			return err
		}
		if err := sess.Remove(client.Resolve(ref).AddonsDir, e.Repo); err != nil {
			return fmt.Errorf("%s: %w", ref.Key(), err)
		}
	}
	return nil
}

// settingsSpecs says which settings to sync for a prefix: one per flavor of client.
func (a *App) settingsSpecs(p *config.Prefix) ([]syncer.Spec, error) {
	var specs []syncer.Spec
	done := map[string]bool{}
	for _, cl := range p.Clients {
		ref := config.ClientRef{Prefix: p, Client: cl}
		v := client.Resolve(ref)
		if v.Err != nil || v.Flavor == "" || done[v.Flavor] {
			continue
		}
		done[v.Flavor] = true
		sess, err := a.openSession(ref)
		if err != nil {
			return nil, err
		}
		specs = append(specs, syncer.Spec{Prefix: p.SyncKey(), Flavor: v.Flavor, WTF: wtfDir(v.AddonsDir), Folders: settingsFolders(v.AddonsDir, sess)})
	}
	return specs, nil
}

// syncSettings syncs the SavedVariables of the prefix's addons, once for each flavor of client.
func (a *App) syncSettings(ctx context.Context, tr syncer.Transport, p *config.Prefix, opt syncer.Options) error {
	specs, err := a.settingsSpecs(p)
	if err != nil {
		return err
	}
	for _, spec := range specs {
		res, err := syncer.Settings(ctx, tr, a.store(), spec, a.settingsOptions(opt))
		a.printSettings(spec, res, opt)
		if err != nil {
			return fmt.Errorf("settings (%s): %w", spec.Flavor, err)
		}
	}
	return nil
}

func (a *App) settingsOptions(opt syncer.Options) syncer.SettingsOptions {
	dir := filepath.Join(filepath.Dir(a.Paths.State), "settings-backup", a.now().Format("2006-01-02"))
	return syncer.SettingsOptions{
		Pull:      opt.Action == syncer.Both || opt.Action == syncer.Pull || opt.Action == syncer.Status,
		Push:      opt.Action == syncer.Both || opt.Action == syncer.Push || opt.Action == syncer.Status,
		DryRun:    opt.Action == syncer.Status || opt.DryRun,
		Running:   a.WoWRunning,
		BackupDir: dir,
		Host:      opt.Host,

		AllowPublic: opt.AllowPublic,
	}
}

func (a *App) printSettings(spec syncer.Spec, res syncer.SettingsResult, opt syncer.Options) {
	verb := [2]string{"pulled", "pushed"}
	if opt.Action == syncer.Status || opt.DryRun {
		verb = [2]string{"to pull", "to push"}
	}
	fmt.Fprintf(a.Out, "[%s] settings (%s): %d %s, %d %s\n", spec.Prefix, spec.Flavor, len(res.Pulled), verb[0], len(res.Pushed), verb[1])
	for _, k := range res.RemoteWon {
		fmt.Fprintf(a.Out, "  changed on both sides, the other side's is newer and replaced yours (kept in settings-backup): %s\n", k)
	}
	for _, k := range res.LocalWon {
		fmt.Fprintf(a.Out, "  changed on both sides, yours is newer and was sent: %s\n", k)
	}
	for _, k := range res.TooBig {
		fmt.Fprintf(a.Out, "  too big to sync (over %d MB), left out: %s\n", syncer.MaxSyncFile/1_000_000, k)
	}
	if res.Skipped != "" {
		fmt.Fprintf(a.Out, "  not written here: %s\n", res.Skipped)
	}
}

// wtfDir is the WTF folder of the client whose AddOns folder this is.
func wtfDir(addonsDir string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(addonsDir)), "WTF")
}

// settingsFolders are the names whose settings files are synced for a client: the addons ghwow put
// in place and the others in its AddOns folder (the ones not from GitHub), by the names their
// .toc files give their SavedVariables. A settings file is only written where its addon is.
func settingsFolders(addonsDir string, sess *install.Session) []string {
	have := installedFolders(sess)
	return install.SettingsNames(addonsDir, append(have, install.LocalFolders(addonsDir, have)...))
}

// installedFolders are the addon folders ghwow has put in place for the client.
func installedFolders(sess *install.Session) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range sess.Entries() {
		for _, f := range e.Folders {
			if !seen[f] {
				seen[f] = true
				out = append(out, f)
			}
		}
	}
	sort.Strings(out)
	return out
}

// SyncNow does what `ghwow sync` does, for the window, and says in a few words what happened.
func (a *App) SyncNow(ctx context.Context) (string, error) {
	var buf bytes.Buffer
	q := *a
	q.Out, q.Err = &buf, &buf
	// the same lock `ghwow sync` takes: not beside an update, and not while a switch of the
	// settings is being changed (the config is read, and the settings sent, under it)
	unlock, err := q.lockFor(ctx, "sync", nil)
	if err != nil {
		return "", err
	}
	if unlock != nil {
		defer unlock()
	}
	err = q.syncRun(ctx, common{}, syncer.Options{Action: syncer.Action("sync")})
	return strings.TrimSpace(buf.String()), err
}

// JoinSync lets the prefixes of this computer share the addon list that another computer left in the
// sync target, when theirs have different names (see syncer.Join). It answers with what it did,
// one line each; the window calls it when it starts, so that nobody has to edit the config.
func (a *App) JoinSync(ctx context.Context) ([]string, error) {
	q := *a
	unlock, err := q.lockFor(ctx, "sync", nil)
	if err != nil {
		return nil, err
	}
	if unlock != nil {
		defer unlock()
	}
	root, err := config.Load(q.Paths.Config)
	if err != nil {
		return nil, err
	}
	tr, err := q.transport(root)
	if tr == nil || err != nil {
		return nil, err
	}
	return q.joinAll(ctx, root, tr, false), nil
}
