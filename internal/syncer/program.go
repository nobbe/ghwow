package syncer

import (
	"context"
	"encoding/json"
	"fmt"

	"ghwow/internal/prefs"
	"ghwow/internal/state"
)

// programFile is where the shared program settings are kept in the sync target. The name has a
// dot in it, as no prefix file has: a prefix called "ghwow" has ghwow.json.
const programFile = "ghwow.program.json"

// maxProgramFile is how much of the file is believed: it holds a few switches.
const maxProgramFile = 64 << 10

// ProgramResult is what a sync of the program settings found and did.
type ProgramResult struct {
	Where    string
	Merged   prefs.Shared // what the settings are after the merge
	Pulled   bool         // the other side had a change to take: the caller saves Merged (never set when only looking)
	Differs  bool         // the merge is not what this machine has
	WillPush bool         // the other side lacks this machine's settings
	Pushed   bool
}

// mergeShared is the three-way merge of the shared settings against what was last agreed on: a
// setting changed on this machine goes up, otherwise the other side's value is taken.
func mergeShared(base, local, remote prefs.Shared) prefs.Shared {
	out := remote
	if local.AutoUpdate != base.AutoUpdate {
		out.AutoUpdate = local.AutoUpdate
	}
	if local.SkipLaunchUpdate != base.SkipLaunchUpdate {
		out.SkipLaunchUpdate = local.SkipLaunchUpdate
	}
	return out
}

// Program syncs the shared program settings, which are small enough to need no ceremony: the file
// is whole replaced, and a change made here wins over one made at the same time on the other side.
// It changes nothing here: the caller saves Merged when Pulled is set.
func Program(ctx context.Context, tr Transport, store *state.Store, local prefs.Shared, opt Options) (ProgramResult, error) {
	res := ProgramResult{Where: tr.Where(), Merged: local}
	base, err := store.ProgramBase()
	if err != nil {
		return res, err
	}
	remote, token, found, err := fetchProgram(ctx, tr)
	if err != nil {
		return res, err
	}
	if !found {
		remote = local // nothing there to disagree with
	}
	res.Merged = mergeShared(base, local, remote)
	res.Differs = res.Merged != local
	res.Pulled = opt.pulls() && res.Differs && !opt.looksOnly()
	res.WillPush = res.Merged != remote || (!found && res.Merged != prefs.Shared{})
	if opt.looksOnly() {
		return res, nil
	}
	after := base
	if opt.pushes() && res.WillPush {
		if err := putProgram(ctx, tr, token, opt.Host, res.Merged); err != nil {
			return res, err
		}
		res.Pushed, after = true, res.Merged
	} else if opt.pulls() {
		after = remote
		if !found {
			after = prefs.Shared{}
		}
	}
	if after == base {
		return res, nil
	}
	return res, store.SaveProgramBase(after)
}

func fetchProgram(ctx context.Context, tr Transport) (v prefs.Shared, token string, found bool, err error) {
	data, token, found, err := tr.Get(ctx, programFile)
	if err != nil || !found {
		return v, token, found, err
	}
	if len(data) > maxProgramFile {
		return v, token, true, fmt.Errorf("%s is too big to be the program settings", programFile)
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return v, token, true, fmt.Errorf("%s: %w", programFile, err)
	}
	return v, token, true, nil
}

func putProgram(ctx context.Context, tr Transport, token, host string, v prefs.Shared) error {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return tr.Put(ctx, programFile, append(out, '\n'), token, "ghwow: program settings from "+host)
}
