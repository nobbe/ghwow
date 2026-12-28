package cli

import (
	"context"
	"fmt"
	"os"

	"ghwow/internal/prefs"
	"ghwow/internal/syncer"
)

// programSync keeps the program's own settings (the window's, in ui.json) in step with the other
// machines. What comes from the other side is saved here; what was changed here goes up. It says
// what it did in a line, or "" when everything was in step.
func (a *App) programSync(ctx context.Context, tr syncer.Transport, opt syncer.Options) (string, error) {
	path := prefs.Path(a.Paths.State)
	p := prefs.Load(path)
	opt.Host, _ = os.Hostname()
	r, err := syncer.Program(ctx, tr, a.store(), p.Shared, opt)
	if err != nil {
		return "", fmt.Errorf("program settings: %w", err)
	}
	if r.Pulled {
		p.Shared = r.Merged
		if err := prefs.Save(path, p); err != nil {
			return "", fmt.Errorf("program settings: %w", err)
		}
	}
	switch {
	case r.Pulled && r.Pushed:
		return "program settings: pulled and pushed", nil
	case r.Pulled || (r.Differs && opt.Action != syncer.Push):
		return "program settings: " + verb(opt, "pulled", "would be pulled"), nil
	case r.Pushed || r.WillPush && opt.Action != syncer.Pull:
		return "program settings: " + verb(opt, "pushed", "would be pushed"), nil
	}
	return "", nil
}

// verb is the past tense when the sync did it, the conditional when it only looked.
func verb(opt syncer.Options, did, would string) string {
	if opt.Action == syncer.Status || opt.DryRun {
		return would
	}
	return did
}
