package syncer

import (
	"context"
	"fmt"
	"sort"

	"ghwow/internal/config"
	"ghwow/internal/state"
)

// Action is what a sync run is to do.
type Action string

const (
	Both   Action = "sync" // pull, then push
	Pull   Action = "pull"
	Push   Action = "push"
	Status Action = "status" // look, change nothing
)

// Options of a run.
type Options struct {
	Action Action
	DryRun bool
	Prune  bool // also uninstall what was removed on the other side
	Host   string
	// ReleasesOnly leaves addons that follow a branch (not a release) alone when they come from
	// the other side: they are not installed and stay on offer for a manual sync.
	ReleasesOnly bool
	// AllowPublic is passed on to the settings sync.
	AllowPublic bool
}

func (o Options) pulls() bool  { return o.Action == Both || o.Action == Pull }
func (o Options) pushes() bool { return o.Action == Both || o.Action == Push }

// LooksOnly says that the run must change nothing (status, or a dry run).
func (o Options) LooksOnly() bool {
	return o.Action == Status || o.DryRun
}

// Applier does the things a sync needs done to the machine: install a new addon, and uninstall
// one that was removed on the other side.
type Applier interface {
	Install(ctx context.Context, a config.Addon) error
	Uninstall(ctx context.Context, a config.Addon) error
}

// Result is what a run of one prefix found and did.
type Result struct {
	Prefix, File  string
	Where         string
	Local, Remote int
	Merged        int            // how many addons the list has after the merge
	Added         []config.Addon // new from the other side
	Dropped       []config.Addon // removed on the other side
	Changed       []config.Addon // settings changed on the other side
	Skipped       []config.Addon // from the other side, left alone because of ReleasesOnly
	Failed        map[string]error
	WillPush      bool
	Pushed        bool
	Pruned        bool
	Dirty         bool // the prefix's addon list was changed: save the config
}

// List syncs one prefix's addon list. It changes p.Addons (and sets Dirty) but does not save the
// config; the caller does.
func List(ctx context.Context, tr Transport, store *state.Store, p *config.Prefix, ap Applier, opt Options) (Result, error) {
	res := Result{Prefix: p.Name, File: p.SyncKey() + ".json", Where: tr.Where(), Failed: map[string]error{}}
	base, err := store.SyncBase(p.Name)
	if err != nil {
		return res, err
	}
	remote, token, found, err := fetchList(ctx, tr, res.File)
	if err != nil {
		return res, err
	}
	local := append([]config.Addon(nil), p.Addons...)
	merged := Merge(base, local, remote)
	res.Added, res.Changed, res.Dropped = diff(local, merged)
	res.Local, res.Remote, res.Merged = len(local), len(remote), len(merged)
	res.WillPush = (!found && len(merged) > 0) || !sameLists(merged, remote)
	if opt.LooksOnly() {
		return res, nil
	}
	pruned := map[string]bool{}
	if opt.pulls() {
		pruned = pull(ctx, p, ap, &res, opt)
	}
	if opt.pushes() && res.WillPush {
		if err := pushList(ctx, tr, res.File, token, p.SyncKey(), opt.Host, merged); err != nil {
			return res, err
		}
		res.Pushed, remote = true, merged
	}
	return res, store.SaveSyncBase(p.Name, agreed(base, p, remote, merged, res, pruned, opt))
}

// fetchList reads and checks the remote list; a file that is not there is an empty list.
func fetchList(ctx context.Context, tr Transport, file string) (list []config.Addon, token string, found bool, err error) {
	data, token, found, err := tr.Get(ctx, file)
	if err != nil || !found {
		return nil, token, found, err
	}
	list, err = ParseList(data)
	return list, token, true, err
}

func pushList(ctx context.Context, tr Transport, file, token, prefix, host string, merged []config.Addon) error {
	out, err := EncodeList(merged)
	if err != nil {
		return err
	}
	return tr.Put(ctx, file, out, token, "ghwow: "+prefix+" addon list from "+host)
}

// diff tells what the merge does to the local list: what is new, what changed, what is gone.
func diff(local, merged []config.Addon) (added, changed, dropped []config.Addon) {
	lo, mo := newOrdered(local), newOrdered(merged)
	for _, a := range merged {
		old, here := lo.get(key(a))
		switch {
		case !here:
			added = append(added, a)
		case !same(old, a):
			changed = append(changed, a)
		}
	}
	for _, a := range local {
		if _, kept := mo.get(key(a)); !kept {
			dropped = append(dropped, a)
		}
	}
	return added, changed, dropped
}

// pull brings what the other side has to this machine. An addon that could not be installed is
// left off the list and remembered in res.Failed, so the next run tries again.
func pull(ctx context.Context, p *config.Prefix, ap Applier, res *Result, opt Options) map[string]bool {
	res.Added, res.Changed = res.holdBack(res.Added, opt), res.holdBack(res.Changed, opt)
	for _, a := range res.Added {
		if err := ap.Install(ctx, a); err != nil {
			res.Failed[key(a)] = err
			continue
		}
		p.Addons = append(p.Addons, a)
		res.Dirty = true
	}
	for _, a := range res.Changed {
		for i := range p.Addons {
			if key(p.Addons[i]) == key(a) {
				p.Addons[i] = a
				res.Dirty = true
			}
		}
	}
	pruned := map[string]bool{}
	if !opt.Prune {
		return pruned
	}
	for _, a := range res.Dropped {
		if err := ap.Uninstall(ctx, a); err != nil {
			res.Failed[key(a)] = err
			continue
		}
		p.Addons = removeKey(p.Addons, key(a))
		pruned[key(a)] = true
		res.Pruned, res.Dirty = true, true
	}
	return pruned
}

// holdBack takes out of list what ReleasesOnly keeps from this machine (an addon that follows a
// branch) and notes it in Skipped.
func (r *Result) holdBack(list []config.Addon, opt Options) []config.Addon {
	if !opt.ReleasesOnly {
		return list
	}
	var keep []config.Addon
	for _, a := range list {
		if a.Mode == "release" {
			keep = append(keep, a)
		} else {
			r.Skipped = append(r.Skipped, a)
		}
	}
	return keep
}

func removeKey(list []config.Addon, k string) []config.Addon {
	out := list[:0:0]
	for _, a := range list {
		if key(a) != k {
			out = append(out, a)
		}
	}
	return out
}

// keepHeldBack puts into out what was held back from this machine as it was when both sides last
// agreed (if they did), and says which those are.
func keepHeldBack(out map[string]config.Addon, base ordered, held []config.Addon) map[string]bool {
	skipped := map[string]bool{}
	for _, a := range held {
		skipped[key(a)] = true
		if b, ok := base.get(key(a)); ok {
			out[key(a)] = b
		}
	}
	return skipped
}

// agreed is what both sides are known to agree on after a run: it becomes the base of the next.
// An addon that was removed on the other side but kept here (no --prune) stays in it, so that it
// keeps being offered for removal and is never pushed back.
func agreed(base []config.Addon, p *config.Prefix, remote, merged []config.Addon, res Result, pruned map[string]bool, opt Options) []config.Addon {
	here, rem, bo := newOrdered(p.Addons), newOrdered(remote), newOrdered(base)
	out := map[string]config.Addon{}
	skipped := keepHeldBack(out, bo, res.Skipped)
	for _, a := range merged {
		_, onRemote := rem.get(key(a))
		_, onHere := here.get(key(a))
		if onRemote && onHere && res.Failed[key(a)] == nil && !skipped[key(a)] {
			out[key(a)] = a
		}
	}
	for _, a := range res.Dropped {
		if b, ok := bo.get(key(a)); ok && !pruned[key(a)] {
			out[key(a)] = b
		}
	}
	if opt.Action == Pull { // a removal made here and not pushed yet must not come back
		for _, b := range base {
			_, onHere := here.get(key(b))
			if _, onRemote := rem.get(key(b)); !onHere && onRemote {
				out[key(b)] = b
			}
		}
	}
	return sortedByKey(out)
}

func sortedByKey(m map[string]config.Addon) []config.Addon {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	list := make([]config.Addon, len(keys))
	for i, k := range keys {
		list[i] = m[k]
	}
	return list
}

// Describe is a one-line summary of a result, as the command prints it.
func (r Result) Describe() string {
	push := "nothing to push"
	if r.WillPush {
		push = "will push"
	}
	return fmt.Sprintf("[%s] %s/%s: %d here, %d there, %d to add here, %d removed there, %s",
		r.Prefix, r.Where, r.File, r.Local, r.Remote, len(r.Added), len(r.Dropped), push)
}
