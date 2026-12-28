package syncer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ghwow/internal/config"
)

// key is how addons are told apart: the repository, in lower case.
func key(a config.Addon) string { return strings.ToLower(a.Repo) }

// same says whether two entries are the same addon with the same settings.
func same(a, b config.Addon) bool {
	return a.AllModules == b.AllModules && a.Asset == b.Asset && a.Branch == b.Branch && a.Mode == b.Mode &&
		a.Name == b.Name && a.Repo == b.Repo && slices.Equal(a.Subdir, b.Subdir)
}

// ordered is a list of addons that can also be looked up by key.
type ordered struct {
	list []config.Addon
	by   map[string]config.Addon
}

func newOrdered(list []config.Addon) ordered {
	o := ordered{by: map[string]config.Addon{}}
	for _, a := range list {
		if _, dup := o.by[key(a)]; !dup {
			o.list = append(o.list, a)
		}
		o.by[key(a)] = a
	}
	return o
}

func (o ordered) get(k string) (config.Addon, bool) { a, ok := o.by[k]; return a, ok }

// Merge is the three-way merge of addon lists against what was last agreed on (base): an addon
// that is on one side only is new there (added) if base did not have it, and removed on the other
// side (dropped) if it did; when both sides changed an entry, the local one wins. The result is
// in the order of the local list, then the new ones from the other side.
func Merge(base, local, remote []config.Addon) []config.Addon {
	b, l, r := newOrdered(base), newOrdered(local), newOrdered(remote)
	keys := make([]string, 0, len(l.list)+len(r.list))
	for _, a := range l.list {
		keys = append(keys, key(a))
	}
	for _, a := range r.list {
		if _, ok := l.get(key(a)); !ok {
			keys = append(keys, key(a))
		}
	}
	var out []config.Addon
	for _, k := range keys {
		be, hasB := b.get(k)
		le, hasL := l.get(k)
		re, hasR := r.get(k)
		if a, keep := mergeOne(side{be, hasB}, side{le, hasL}, side{re, hasR}); keep {
			out = append(out, a)
		}
	}
	return out
}

// side is an addon entry on one side, if that side has it.
type side struct {
	a  config.Addon
	ok bool
}

// mergeOne decides about one addon: the entry to keep, or none.
func mergeOne(base, local, remote side) (config.Addon, bool) {
	switch {
	case !local.ok: // not here: removed here, or added on the other side
		return remote.a, !base.ok || !same(remote.a, base.a)
	case !remote.ok: // not there: removed there, or added here
		return local.a, !base.ok || !same(local.a, base.a)
	case base.ok && same(local.a, base.a) && !same(remote.a, base.a):
		return remote.a, true
	}
	return local.a, true
}

// ParseList reads the addon list file. Every entry is checked as strictly as an import: nothing
// that comes from the repository is trusted.
func ParseList(data []byte) ([]config.Addon, error) {
	var doc struct {
		Addons []map[string]any `json:"addons"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, errors.New("the file in the sync target is not JSON")
	}
	if doc.Addons == nil {
		return nil, errors.New("the file in the sync target is not a ghwow list (no addons)")
	}
	out := make([]config.Addon, 0, len(doc.Addons))
	for _, raw := range doc.Addons {
		a, err := config.CleanEntry(raw)
		if err != nil {
			return nil, fmt.Errorf("the file in the sync target: %w", err)
		}
		out = append(out, a)
	}
	return out, nil
}

// EncodeList writes the addon list file.
func EncodeList(addons []config.Addon) ([]byte, error) {
	if addons == nil {
		addons = []config.Addon{}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		Format int            `json:"format"`
		Addons []config.Addon `json:"addons"`
	}{1, addons}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// sameLists says whether two lists hold the same entries, in any order.
func sameLists(a, b []config.Addon) bool {
	if len(a) != len(b) {
		return false
	}
	bo := newOrdered(b)
	for _, x := range a {
		y, ok := bo.get(key(x))
		if !ok || !same(x, y) {
			return false
		}
	}
	return true
}
