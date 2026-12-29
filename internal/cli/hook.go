package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ghwow/internal/atomicfile"
	"ghwow/internal/client"
	"ghwow/internal/config"
	"ghwow/internal/install"
	"ghwow/internal/lock"
	"ghwow/internal/lutris"
	"ghwow/internal/prefs"
	"ghwow/internal/syncer"
)

// keepsHook says whether a command first makes the Lutris game file match the config. init and
// hook do that on their own terms, prelaunch runs inside Lutris, and the rest does not need it.
func keepsHook(cmd string) bool {
	switch cmd {
	case "init", "hook", "prelaunch", "postexit", "version", "--version", "-V", "help", "--help", "-h":
		return false
	}
	return true
}

// keepHook makes the game file match [lutris] hook in every prefix. It is quiet: what it did is
// in hook.log, and a failure does not get in the way of the command that was asked for.
func (a *App) keepHook() {
	if a.Hook == nil {
		return
	}
	root, err := a.loadRoot()
	if err != nil {
		return
	}
	for _, p := range root.Prefixes {
		msg, err := a.Hook.Ensure(p, !root.Sync.IsZero())
		if err != nil {
			msg = "lutris hook: " + err.Error()
		}
		if msg != "" {
			a.logHook(msg)
		}
	}
}

// logLines are the most lines a log file keeps.
const (
	hookLogLines      = 200
	prelaunchLogLines = 300
)

// appendLog adds lines to a log file in the state folder and keeps only the last keep lines.
func (a *App) appendLog(name string, keep int, lines []string) {
	path := filepath.Join(filepath.Dir(a.Paths.State), name)
	var old []string
	if b, err := os.ReadFile(path); err == nil {
		old = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
	all := append(old, lines...)
	if len(all) > keep {
		all = all[len(all)-keep:]
	}
	_ = atomicfile.Write(path, []byte(strings.Join(all, "\n")+"\n"), 0o644) // a log that cannot be written is no reason to fail
}

// logHook records a message in hook.log, unless it is the same as the last one.
func (a *App) logHook(msg string) {
	path := filepath.Join(filepath.Dir(a.Paths.State), "hook.log")
	if b, err := os.ReadFile(path); err == nil {
		last := b[strings.LastIndex(strings.TrimSuffix(string(b), "\n"), "\n")+1:]
		if _, text, ok := strings.Cut(strings.TrimSuffix(string(last), "\n"), "] "); ok && text == msg {
			return
		}
	}
	a.appendLog("hook.log", hookLogLines, []string{"[" + a.now().Format("2006-01-02 15:04:05") + "] " + msg})
}

func (a *App) cmdHook(args []string) error {
	var c common
	var game string
	var timeout float64
	var releasesOnly, force bool
	fs := a.newFlags("hook")
	c.register(fs)
	fs.StringVar(&game, "game", "", "Lutris game (file name or title); default: the one using this client's prefix")
	fs.Float64Var(&timeout, "timeout", lutris.DefaultTimeout, "seconds before the hook gives up")
	fs.BoolVar(&releasesOnly, "releases-only", false, "only auto-update release addons, not main-branch ones")
	fs.BoolVar(&force, "force", false, "replace or remove a pre-launch command that is not ours")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) != 1 || (words[0] != "install" && words[0] != "remove" && words[0] != "status") {
		return usagef("hook takes install, remove or status")
	}
	if a.Hook == nil {
		return errors.New("Lutris is not set up in this build")
	}
	root, err := a.loadRoot()
	if err != nil {
		return err
	}
	p, err := root.OnePrefix(a.selector(c))
	if err != nil {
		return usagef("%v", err)
	}
	if len(p.Clients) == 0 {
		return fmt.Errorf("prefix %s has no client", p.Name)
	}
	if game == "" {
		game = p.Lutris.Game
	}
	file, err := lutris.Find(a.Hook.Games, a.Hook.Home, config.ExpandUser(p.Clients[0].AddonsDir), game)
	if err != nil {
		return err
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	cur, wait := lutris.Get(string(text))
	switch words[0] {
	case "status":
		a.hookStatus(p, file, cur, wait, lutris.GetPost(string(text)))
		return nil
	case "install":
		return a.hookInstall(root, p, file, string(text), cur, hookOptions{timeout, releasesOnly, force, game})
	}
	return a.hookRemove(root, p, file, string(text), cur, force)
}

type hookOptions struct {
	timeout      float64
	releasesOnly bool
	force        bool
	game         string
}

// hookTime is the time for a backup's name: the hook's clock if it has one.
func (a *App) hookTime() time.Time {
	if a.Hook.Now != nil {
		return a.Hook.Now()
	}
	return a.now()
}

func (a *App) hookStatus(p *config.Prefix, file, cur, wait, post string) {
	names := make([]string, len(p.Clients))
	for i, cl := range p.Clients {
		names[i] = cl.Name
	}
	fmt.Fprintf(a.Out, "prefix: %s  clients: %s\n", p.Name, strings.Join(names, ", "))
	fmt.Fprintf(a.Out, "Lutris game: %s\n", file)
	mark := ""
	if lutris.Ours(cur) {
		mark = "   <- ghwow"
	}
	fmt.Fprintf(a.Out, "pre-launch command: %s%s\n", or(cur, "(none)"), mark)
	fmt.Fprintf(a.Out, "wait for it:        %s\n", or(wait, "(not set)"))
	postMark := ""
	if lutris.OursPost(post) {
		postMark = "   <- ghwow"
	}
	fmt.Fprintf(a.Out, "post-exit command:  %s%s\n", or(post, "(none)"), postMark)
	hook := "(not set)"
	if p.Lutris.Hook != nil {
		hook = fmt.Sprint(*p.Lutris.Hook)
	}
	fmt.Fprintf(a.Out, "config:             hook = %s\n", hook)
}

func (a *App) hookInstall(root *config.Root, p *config.Prefix, file, text, cur string, o hookOptions) error {
	if cur != "" && !lutris.Ours(cur) && !o.force {
		return fmt.Errorf("the game already has another pre-launch command (%s); use --force to replace it", cur)
	}
	command := a.Hook.Command(o.timeout, o.releasesOnly, p.Name)
	running := a.Hook.IsRunning()
	next := lutris.Set(text, command)
	if !root.Sync.IsZero() { // with a sync target, the settings are sent up when the game closes
		next = lutris.SetPost(next, a.Hook.PostCommand(o.timeout, p.Name))
	}
	backup, err := lutris.Write(file, next, a.hookTime())
	if err != nil {
		return err
	}
	// remember the decision, so every later run keeps the game file in step with it
	yes := true
	p.Lutris.Hook, p.Lutris.Timeout, p.Lutris.ReleasesOnly = &yes, &o.timeout, &o.releasesOnly
	if o.game != "" {
		p.Lutris.Game = o.game
	}
	if err := config.Save(a.Paths.Config, root); err != nil {
		return err
	}
	a.hookDone("installed", file, backup, running, p)
	fmt.Fprintf(a.Out, "command: %s\n", command)
	return nil
}

func (a *App) hookRemove(root *config.Root, p *config.Prefix, file, text, cur string, force bool) error {
	if cur == "" {
		fmt.Fprintln(a.Out, "no pre-launch command set; nothing to do")
		return nil
	}
	if !lutris.Ours(cur) && !force {
		return fmt.Errorf("the pre-launch command is not ours (%s); use --force to remove it anyway", cur)
	}
	running := a.Hook.IsRunning()
	next := lutris.Unset(text)
	if lutris.OursPost(lutris.GetPost(text)) {
		next = lutris.UnsetPost(next)
	}
	backup, err := lutris.Write(file, next, a.hookTime())
	if err != nil {
		return err
	}
	no := false
	p.Lutris.Hook = &no
	if err := config.Save(a.Paths.Config, root); err != nil {
		return err
	}
	a.hookDone("removed", file, backup, running, p)
	return nil
}

func (a *App) hookDone(what, file, backup string, running bool, p *config.Prefix) {
	fmt.Fprintf(a.Out, "%s hook in %s\n", what, file)
	fmt.Fprintf(a.Out, "config: prefix %s [lutris] hook = %t in %s\n", p.Name, *p.Lutris.Hook, a.Paths.Config)
	fmt.Fprintf(a.Out, "backup: %s\n", backup)
	if running {
		fmt.Fprintln(a.Out, "NOTE: Lutris is running. Restart it, or it may overwrite this file the next time it saves the game.")
	}
}

// ---------------------------------------------------------------- prelaunch ---

// outcome is what a pre-launch run did.
type outcome struct {
	updated, errors []string
	notes           []string // things the user should hear about, like a settings file that was replaced
	info            []string // what the sync did, for the log only
	synced          []string // what a sync moved, short: it is told in the message that follows a sync
}

func firstLine(err error) string {
	first, _, _ := strings.Cut(err.Error(), "\n")
	return first
}

// cmdPrelaunch is run by Lutris before the game starts. It updates the addons of every client of
// the prefix, and it never blocks or fails the launch: a problem goes in the log and in a
// desktop message, not in the exit status.
func (a *App) cmdPrelaunch(ctx context.Context, args []string) error {
	var c common
	var timeout float64
	var releasesOnly bool
	fs := a.newFlags("prelaunch")
	c.register(fs)
	fs.Float64Var(&timeout, "timeout", lutris.DefaultTimeout, "give up after this many seconds")
	fs.BoolVar(&releasesOnly, "releases-only", false, "skip addons installed from a branch (main)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	unlock, err := a.lock(ctx, 0)
	if err != nil {
		return nil // another run is already going
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout*float64(time.Second)))
	defer cancel()
	// The setting is read here, where the Lutris hook and the watcher both end up.
	updateAddons := prefs.Load(prefs.Path(a.Paths.State)).UpdatesOnLaunch()
	res := a.prelaunchWork(ctx, a.selector(c), releasesOnly, updateAddons)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		res.errors = append(res.errors, fmt.Sprintf("stopped after %gs (will try again next start)", timeout))
	}
	a.logRun("prelaunch.log", res)
	a.notifyHook(res, true)
	return nil
}

// logRun adds a line about a run of a hook to its log.
func (a *App) logRun(name string, res outcome) {
	line := fmt.Sprintf("[%s] updated=%q errors=%q", a.now().Format("2006-01-02 15:04:05"), res.updated, res.errors)
	if len(res.notes) > 0 || len(res.info) > 0 {
		line += fmt.Sprintf(" notes=%q sync=%q", res.notes, res.info)
	}
	a.appendLog(name, prelaunchLogLines, []string{line})
}

// lock takes the lock that all of ghwow's work shares, waiting up to wait for another run to end.
func (a *App) lock(ctx context.Context, wait time.Duration) (func(), error) {
	return lock.Take(ctx, filepath.Dir(a.Paths.State), wait)
}

// prelaunchWork updates what it can until ctx ends. An addon that is in the middle of being put in
// place is finished first, so a timeout never leaves a half-installed folder.
//
// With updateAddons off (the setting "Update addons when Battle.net starts") no addon is installed
// or updated and no new addon from another machine is installed; the program settings and the
// addons' saved settings are still synced.
func (a *App) prelaunchWork(ctx context.Context, sel config.Selector, releasesOnly, updateAddons bool) outcome {
	var res outcome
	root, err := a.loadRoot()
	if err != nil {
		return outcome{errors: []string{firstLine(err)}}
	}
	if !updateAddons {
		if tr, err := a.transport(root); err != nil {
			res.errors = append(res.errors, firstLine(err))
		} else if tr != nil {
			res.add(a.programOutcome(ctx, tr, syncer.Pull))
		}
		res.add(a.autoSettings(ctx, root, sel, syncer.Pull))
		return res
	}
	res.add(a.autoList(ctx, root, sel, syncer.Pull, releasesOnly)) // addons added on the other machine come first
	views, err := readViews(root, sel)
	if err != nil {
		res.errors = append(res.errors, firstLine(err))
		return res
	}
	for _, v := range views {
		if v.Err != nil {
			continue // e.g. an installation that is not there yet
		}
		tag := ""
		if len(views) > 1 {
			tag = " (" + v.Ref.Client.Name + ")"
		}
		res.add(a.prelaunchClient(ctx, v, tag, releasesOnly))
	}
	res.add(a.autoSettings(ctx, root, sel, syncer.Pull)) // after the updates: it needs to know the folders
	return res
}

func (o *outcome) add(more outcome) {
	o.updated = append(o.updated, more.updated...)
	o.errors = append(o.errors, more.errors...)
	o.notes = append(o.notes, more.notes...)
	o.info = append(o.info, more.info...)
	o.synced = append(o.synced, more.synced...)
}

// prelaunchClient updates the addons of one client.
func (a *App) prelaunchClient(ctx context.Context, v client.View, tag string, releasesOnly bool) outcome {
	var res outcome
	sess, err := a.openSession(v.Ref)
	if err != nil {
		return outcome{errors: []string{firstLine(err)}}
	}
	inst := install.New(a.Source)
	t := install.Target{AddonsDir: v.AddonsDir, Interface: v.Interface, Flavor: v.Flavor}
	for _, ad := range v.Ref.Prefix.Addons {
		if ctx.Err() != nil {
			break
		}
		if releasesOnly && ad.Mode != "release" {
			continue
		}
		r, err := inst.Install(ctx, sess, ad, t, false)
		switch {
		case ctx.Err() != nil || isIncompatible(err):
			// nothing in it for this client is not a problem; a timeout is reported once, by the caller
		case err != nil:
			res.errors = append(res.errors, ad.Repo+tag+": "+firstLine(err))
		case r.Outcome == install.Updated:
			res.updated = append(res.updated, shortName(ad.Repo)+tag)
		}
	}
	return res
}

func isIncompatible(err error) bool {
	var ie *install.IncompatibleError
	return errors.As(err, &ie)
}

func shortName(repo string) string { return repo[strings.LastIndex(repo, "/")+1:] }

// notifyHook shows what a hook run did, if there is anything the user should hear about. Updates
// are only worth a message after pre-launch; a routine post-exit sync is silent.
func (a *App) notifyHook(res outcome, withUpdates bool) {
	var parts []string
	if withUpdates && len(res.updated) > 0 {
		parts = append(parts, "Updated: "+strings.Join(res.updated, ", "))
	}
	if len(res.synced) > 0 {
		parts = append(parts, "Synced: "+strings.Join(res.synced, ", "))
	}
	parts = append(parts, res.notes...)
	if len(res.errors) > 0 {
		parts = append(parts, "Problem: "+res.errors[0])
	}
	if a.Notify == nil {
		return
	}
	if v := a.newVersionNote(); v != "" {
		parts = append(parts, v)
	}
	if len(parts) == 0 {
		return
	}
	a.Notify("WoW addons", strings.Join(parts, "\n"))
}

// newVersionNote is a line about a newer ghwow, once for each version; "" if there is none. It is
// asked for only when a message is to be shown, and it does not wait long for GitHub.
func (a *App) newVersionNote() string {
	if a.NewVersion == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if v := a.NewVersion(ctx); v != "" {
		return "ghwow " + v + " is out: run ghwow self-update"
	}
	return ""
}
