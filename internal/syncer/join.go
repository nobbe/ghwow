package syncer

import (
	"context"
	"strings"

	"ghwow/internal/config"
)

// Join finds the list a prefix should share with the person's other computers, when it has not got
// its own yet: the sync target has the addon lists of the other computers' prefixes, named by the
// prefix names ("battlenet.json"), and a prefix called something else on this computer would never
// meet them. If the target has no list under this prefix's name and exactly one list in all that no
// prefix of this computer uses, that is the one: its name is returned, for the prefix's SyncName.
// "" means there is nothing to join (the prefix has a list of its own, or says what to share
// already, or there are none or several to choose from).
func Join(ctx context.Context, tr Transport, p *config.Prefix, all []*config.Prefix) (string, error) {
	if p.SyncName != "" {
		return "", nil
	}
	if _, _, found, err := tr.Get(ctx, p.SyncKey()+".json"); err != nil || found {
		return "", err
	}
	l, ok := tr.(Lister)
	if !ok {
		return "", nil
	}
	names, err := l.Names(ctx)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, q := range all {
		used[strings.ToLower(q.SyncKey())] = true
	}
	var cands []string
	for _, n := range names {
		name, ok := listName(n)
		if ok && !used[strings.ToLower(name)] && config.ValidSyncName(name) {
			cands = append(cands, name)
		}
	}
	if len(cands) != 1 {
		return "", nil
	}
	return cands[0], nil
}

// listName is the prefix name of a file in the target that holds an addon list ("battlenet.json"),
// not one of the other files ghwow keeps there.
func listName(file string) (string, bool) {
	name, ok := strings.CutSuffix(file, ".json")
	if !ok || name == "" || file == programFile || strings.HasSuffix(file, ".settings.json") {
		return "", false
	}
	return name, true
}
