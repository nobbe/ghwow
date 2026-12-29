package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"ghwow/internal/config"
	"ghwow/internal/state"
	"ghwow/internal/syncer"
)

// quiet is the app with its output thrown away, for the work a hook does: Lutris is not reading it.
func (a *App) quiet() *App {
	q := *a
	q.Out, q.Err = io.Discard, io.Discard
	return &q
}

// transport is the sync target, or nil if none is set up.
func (a *App) transport(root *config.Root) (syncer.Transport, error) {
	if root.Sync.IsZero() {
		return nil, nil
	}
	return syncer.New(root.Sync, a.Source)
}

// joinAll lets each prefix that has no list of its own in the sync target share the one list that
// another computer left there (see syncer.Join), and saves the config if one did. It answers with
// the lines about it, for whoever is told. Not being able to ask is not an error worth stopping for:
// the sync goes on with the names it has.
func (a *App) joinAll(ctx context.Context, root *config.Root, tr syncer.Transport, look bool) []string {
	var told []string
	changed := false
	for _, p := range root.Prefixes {
		name, err := syncer.Join(ctx, tr, p, root.Prefixes)
		if err != nil || name == "" {
			continue
		}
		p.SyncName = name // in a run that only looks, it holds for the run and is not saved
		if look {
			told = append(told, fmt.Sprintf("prefix %s would share the list %s with your other computers", p.Name, name))
			continue
		}
		changed = true
		told = append(told, fmt.Sprintf("prefix %s now shares the list %s with your other computers", p.Name, name))
	}
	if changed {
		if err := config.Save(a.Paths.Config, root); err != nil {
			return append(told, "could not save the config: "+firstLine(err))
		}
	}
	return told
}

func prefixesOf(root *config.Root, sel config.Selector) []*config.Prefix {
	var out []*config.Prefix
	for _, p := range root.Prefixes {
		if sel.Prefix == "" || strings.EqualFold(p.Name, sel.Prefix) {
			out = append(out, p)
		}
	}
	return out
}

// autoList syncs the addon lists of the selected prefixes for a hook: new addons come (pull) or the
// list goes up (push). Nothing is removed from this machine.
func (a *App) autoList(ctx context.Context, root *config.Root, sel config.Selector, action syncer.Action, releasesOnly bool) outcome {
	var res outcome
	tr, err := a.transport(root)
	if tr == nil || err != nil {
		if err != nil {
			res.errors = append(res.errors, firstLine(err))
		}
		return res
	}
	a.joinAll(ctx, root, tr, false) // a hook is silent: what it did is in the config
	res.add(a.programOutcome(ctx, tr, action))
	for _, p := range prefixesOf(root, sel) {
		res.add(a.listOf(ctx, root, tr, p, syncer.Options{Action: action, ReleasesOnly: releasesOnly}))
	}
	return res
}

// programOutcome syncs the program settings for a hook.
func (a *App) programOutcome(ctx context.Context, tr syncer.Transport, action syncer.Action) outcome {
	var res outcome
	if line, err := a.programSync(ctx, tr, syncer.Options{Action: action}); err != nil {
		res.errors = append(res.errors, firstLine(err))
	} else if line != "" {
		res.info = append(res.info, line)
	}
	return res
}

// listOf syncs one prefix's addon list quietly.
func (a *App) listOf(ctx context.Context, root *config.Root, tr syncer.Transport, p *config.Prefix, opt syncer.Options) outcome {
	var res outcome
	opt.Host, _ = os.Hostname()
	r, err := syncer.List(ctx, tr, a.store(), p, &prefixApplier{a: a.quiet(), p: p}, opt)
	for _, e := range r.Skipped {
		res.info = append(res.info, shortName(e.Repo)+" waits: it follows a branch, not a release")
	}
	if opt.Action == syncer.Pull {
		for _, e := range r.Added {
			if r.Failed[e.Repo] == nil {
				res.updated = append(res.updated, shortName(e.Repo)+" (new)")
			}
		}
	}
	for repo, ferr := range r.Failed {
		res.errors = append(res.errors, repo+": "+firstLine(ferr))
	}
	if r.Pushed {
		res.synced = append(res.synced, "addon list sent")
	}
	if err != nil {
		res.errors = append(res.errors, firstLine(err))
	} else if r.Dirty {
		if err := config.Save(a.Paths.Config, root); err != nil {
			res.errors = append(res.errors, firstLine(err))
		}
	}
	return res
}

// autoSettings syncs the settings of the selected prefixes for a hook.
func (a *App) autoSettings(ctx context.Context, root *config.Root, sel config.Selector, action syncer.Action) outcome {
	var res outcome
	tr, err := a.transport(root)
	if tr == nil || err != nil || !root.Sync.SyncsSettings() {
		if err != nil {
			res.errors = append(res.errors, firstLine(err))
		}
		return res
	}
	host, _ := os.Hostname()
	opt := a.settingsOptions(syncer.Options{Action: action, Host: host})
	for _, p := range prefixesOf(root, sel) {
		specs, err := a.settingsSpecs(p)
		if err != nil {
			res.errors = append(res.errors, firstLine(err))
			continue
		}
		for _, spec := range specs {
			res.add(settingsOf(ctx, tr, a.store(), spec, opt))
		}
	}
	return res
}

// settingsOf syncs the settings of one client for a hook.
func settingsOf(ctx context.Context, tr syncer.Transport, store *state.Store, spec syncer.Spec, opt syncer.SettingsOptions) outcome {
	var res outcome
	r, err := syncer.Settings(ctx, tr, store, spec, opt)
	if err != nil {
		res.errors = append(res.errors, fmt.Sprintf("settings (%s): %s", spec.Flavor, firstLine(err)))
		return res
	}
	res.info = append(res.info, fmt.Sprintf("%s settings: %d pulled, %d pushed", spec.Flavor, len(r.Pulled), len(r.Pushed)))
	if len(r.Pushed)+len(r.Pulled) > 0 {
		res.synced = append(res.synced, settingsMoved(spec.Flavor, len(r.Pushed), len(r.Pulled)))
	}
	for _, k := range r.RemoteWon {
		res.notes = append(res.notes, "Settings replaced by a newer copy from another machine: "+k+" (yours is in settings-backup)")
	}
	return res
}

// cmdPostexit is run by Lutris after the game has closed: the settings (and the addon list) go up
// to the sync target. Like prelaunch it never fails; a problem goes in the log and a message.
func (a *App) cmdPostexit(ctx context.Context, args []string) error {
	var c common
	var timeout float64
	fs := a.newFlags("postexit")
	c.register(fs)
	fs.Float64Var(&timeout, "timeout", 60, "give up after this many seconds")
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
	var res outcome
	root, err := a.loadRoot()
	if err != nil {
		res.errors = append(res.errors, firstLine(err))
	} else {
		sel := a.selector(c)
		res.add(a.autoList(ctx, root, sel, syncer.Push, false))
		res.add(a.autoSettings(ctx, root, sel, syncer.Push))
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		res.errors = append(res.errors, fmt.Sprintf("stopped after %gs (will try again next time)", timeout))
	}
	a.logRun("postexit.log", res)
	a.notifyHook(res, false)
	return nil
}

// settingsMoved says in a few words how many settings files went up and came down.
func settingsMoved(flavor string, pushed, pulled int) string {
	var parts []string
	if pushed > 0 {
		parts = append(parts, fmt.Sprintf("%d sent", pushed))
	}
	if pulled > 0 {
		parts = append(parts, fmt.Sprintf("%d received", pulled))
	}
	return flavor + " settings: " + strings.Join(parts, ", ")
}
