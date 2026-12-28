package syncer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ghwow/internal/state"
)

// SettingsOptions are what a settings sync is to do.
type SettingsOptions struct {
	Pull, Push bool
	DryRun     bool
	// Running says whether WoW is running. The game rewrites its settings when it quits, so while it
	// runs nothing is written to them.
	Running func() bool
	// BackupDir is where a local file is kept when a newer one from the other side replaces it.
	BackupDir string
	Host      string
	// AllowPublic lets the settings go to a GitHub repository that is not private. They hold
	// account and character names and what the addons store, so by default they do not.
	AllowPublic bool
}

// SettingsResult is what a settings sync found and did.
type SettingsResult struct {
	File, Where string
	Pulled      []string // files written here
	Pushed      []string // files sent
	RemoteWon   []string // changed on both sides, the other side's copy was newer: it replaced ours (backed up)
	LocalWon    []string // changed on both sides, ours was newer: it went out
	Skipped     string   // why nothing was written here, if so
}

// plan is the decision about each settings file.
type plan struct {
	pull, push          []string
	remoteWon, localWon []string
	agreed              map[string]string
}

// decide compares each file here with the one in the bundle and with what both had at the last
// sync. A file that changed on one side only goes the way of the change; one that exists on one
// side only goes to the other; when both changed, the newer wins (the older is backed up, never
// lost). Nothing is ever deleted.
func decide(local, remote map[string]file, base map[string]string) plan {
	p := plan{agreed: map[string]string{}}
	all := map[string]bool{}
	for k := range local {
		all[k] = true
	}
	for k := range remote {
		all[k] = true
	}
	for _, k := range sortedKeys(all) {
		l, lok := local[k]
		r, rok := remote[k]
		switch {
		case lok && rok && l.hash() == r.hash():
			p.agreed[k] = l.hash()
		case lok && !rok:
			p.push = append(p.push, k)
		case !lok:
			p.pull = append(p.pull, k)
		default:
			p.both(k, l, r, base)
		}
	}
	return p
}

// both handles a file that is on both sides and differs.
func (p *plan) both(k string, l, r file, base map[string]string) {
	b, hasBase := base[k]
	switch {
	case hasBase && b == l.hash():
		p.pull = append(p.pull, k)
	case hasBase && b == r.hash():
		p.push = append(p.push, k)
	case l.MTime >= r.MTime:
		p.push, p.localWon = append(p.push, k), append(p.localWon, k)
	default:
		p.pull, p.remoteWon = append(p.pull, k), append(p.remoteWon, k)
	}
}

// bundleName is the file in the sync target that holds one prefix's settings for one flavor.
func bundleName(prefix, flavor string) string { return prefix + "." + flavor + ".settings.json" }

// Settings syncs the SavedVariables of the addons in spec.
func Settings(ctx context.Context, tr Transport, store *state.Store, spec Spec, opt SettingsOptions) (SettingsResult, error) {
	res := SettingsResult{File: bundleName(spec.Prefix, spec.Flavor), Where: tr.Where()}
	acct, local, err := spec.here()
	if err != nil && !errors.Is(err, ErrNoAccount) {
		return res, err
	}
	noAccount := err != nil
	remote, token, err := fetchBundle(ctx, tr, res.File)
	if err != nil {
		return res, err
	}
	baseKey := spec.Prefix + "/" + spec.Flavor
	base, err := store.SettingsBase(baseKey)
	if err != nil {
		return res, err
	}
	p := decide(local, remote, base)
	if opt.DryRun {
		res.Pulled, res.Pushed, res.RemoteWon, res.LocalWon = p.pull, p.push, p.remoteWon, p.localWon
		return res, nil
	}
	if opt.Pull {
		if err := pullIfAllowed(spec, acct, noAccount, remote, p, &res, opt); err != nil {
			return res, err
		}
	}
	if opt.Push && len(p.push) > 0 {
		if err := pushFiles(ctx, tr, spec, remote, local, token, p, &res, opt); err != nil {
			return res, err
		}
	}
	for _, k := range res.Pulled {
		p.agreed[k] = remote[k].hash()
	}
	for _, k := range res.Pushed {
		p.agreed[k] = local[k].hash()
	}
	for k, h := range p.agreed {
		base[k] = h
	}
	return res, store.SaveSettingsBase(baseKey, base)
}

// pullIfAllowed writes the files that are to come here, unless there is no account folder to put
// them in or the game is running; then it says why not.
func pullIfAllowed(spec Spec, acct string, noAccount bool, remote map[string]file, p plan, res *SettingsResult, opt SettingsOptions) error {
	switch {
	case noAccount:
		res.Skipped = ErrNoAccount.Error()
	case opt.Running != nil && opt.Running():
		res.Skipped = "WoW is running; settings are written the next time it is not"
	default:
		return pullFiles(spec, acct, remote, p, res, opt)
	}
	return nil
}

// here finds the account folder and reads the settings in it; with no account folder there are none.
func (s Spec) here() (acct string, local map[string]file, err error) {
	acct, err = s.account()
	if err != nil {
		return "", map[string]file{}, err
	}
	local, err = s.collect(acct)
	return acct, local, err
}

func fetchBundle(ctx context.Context, tr Transport, name string) (map[string]file, string, error) {
	data, token, found, err := tr.Get(ctx, name)
	if err != nil || !found {
		return map[string]file{}, token, err
	}
	files, err := decodeBundle(data)
	return files, token, err
}

// pullFiles writes the files that are to come here. What has no place here is skipped.
func pullFiles(spec Spec, acct string, remote map[string]file, p plan, res *SettingsResult, opt SettingsOptions) error {
	won := map[string]bool{}
	for _, k := range p.remoteWon {
		won[k] = true
	}
	for _, k := range p.pull {
		dest, ok := spec.destination(acct, k)
		if !ok {
			continue
		}
		dir := ""
		if won[k] {
			dir = opt.BackupDir // only a file that loses a conflict is worth keeping
		}
		if err := install(dest, remote[k], dir, k); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		res.Pulled = append(res.Pulled, k)
		if won[k] {
			res.RemoteWon = append(res.RemoteWon, k)
		}
	}
	return nil
}

// pushFiles sends the files that are to go: the bundle in the sync target with these replaced.
func pushFiles(ctx context.Context, tr Transport, spec Spec, remote, local map[string]file, token string, p plan, res *SettingsResult, opt SettingsOptions) error {
	if err := ensurePrivate(ctx, tr, opt); err != nil {
		return err
	}
	out := make(map[string]file, len(remote)+len(p.push))
	for k, f := range remote {
		out[k] = f
	}
	for _, k := range p.push {
		out[k] = local[k]
	}
	data, err := encodeBundle(spec.Flavor, out)
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("ghwow: %s %s settings from %s (%s)", spec.Prefix, spec.Flavor, opt.Host, time.Now().Format("2006-01-02 15:04"))
	if err := tr.Put(ctx, res.File, data, token, msg); err != nil {
		return err
	}
	res.Pushed = p.push
	res.LocalWon = append(res.LocalWon, p.localWon...)
	return nil
}

// ensurePrivate refuses to upload settings to a target that is not private. When the check itself
// fails the settings stay where they are: nothing is sent on a guess.
func ensurePrivate(ctx context.Context, tr Transport, opt SettingsOptions) error {
	c, ok := tr.(Confidential)
	if !ok || opt.AllowPublic {
		return nil
	}
	private, err := c.Private(ctx)
	if err != nil {
		return fmt.Errorf("could not check that %s is private, so the settings were not uploaded: %w", tr.Where(), err)
	}
	if !private {
		return fmt.Errorf("%s is not private, so the settings (account and character names, addon data) were not uploaded; make the repository private or run `ghwow sync --allow-public`", tr.Where())
	}
	return nil
}
