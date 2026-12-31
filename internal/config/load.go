package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// ErrEmpty means the config has no prefix, or a prefix without a client: nothing to work on yet.
var ErrEmpty = errors.New("no clients")

// emptyError is a message that is also ErrEmpty.
type emptyError string

func (e emptyError) Error() string        { return string(e) }
func (e emptyError) Is(target error) bool { return target == ErrEmpty }

// ErrNotFound means there is no config file yet.
var ErrNotFound = errors.New("no config")

// Load reads and validates the config file at path.
func Load(path string) (*Root, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w at %s; run: ghwow init --dir <AddOns folder>", ErrNotFound, path)
	}
	if err != nil {
		return nil, err
	}
	root, err := Parse(data)
	if err != nil {
		// with ErrEmpty there can still be a root: the sync and the idle prefixes, to be kept
		return root, fmt.Errorf("%s: %w", path, err)
	}
	return root, nil
}

// SyncOf reads just the [sync] section of the file, for a config that is otherwise not usable yet
// (it has no client); the zero Sync if there is none or it cannot be read.
func SyncOf(path string) Sync {
	data, err := os.ReadFile(path)
	if err != nil {
		return Sync{}
	}
	var raw map[string]any
	if toml.Unmarshal(data, &raw) != nil {
		return Sync{}
	}
	s, _ := parseSync(raw["sync"])
	return s
}

// Parse reads and validates config text.
func Parse(data []byte) (*Root, error) {
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	if _, old := raw["client"]; old && raw["prefix"] == nil {
		return nil, errors.New("this is the old single-client format ([client] and [[addon]]); run the Python ghwow once to convert it to [[prefix]]")
	}
	items, _ := raw["prefix"].([]any)
	if len(items) == 0 {
		return nil, emptyError("no [[prefix]] defined")
	}
	root := &Root{}
	seen := map[string]bool{}
	for _, it := range items {
		p, err := parsePrefix(it)
		if err != nil {
			return nil, err
		}
		if seen[strings.ToLower(p.Name)] {
			return nil, errors.New("every [[prefix]] needs a unique name")
		}
		seen[strings.ToLower(p.Name)] = true
		if len(p.Clients) == 0 {
			root.Idle = append(root.Idle, p)
		} else {
			root.Prefixes = append(root.Prefixes, p)
		}
	}
	var err error
	if root.Sync, err = parseSync(raw["sync"]); err != nil {
		return nil, err
	}
	if len(root.Prefixes) == 0 {
		return root, emptyError("no [[prefix]] has a [[prefix.client]]")
	}
	return root, nil
}

func table(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func parsePrefix(v any) (*Prefix, error) {
	t, ok := table(v)
	if !ok {
		return nil, errors.New("[[prefix]] is not a table")
	}
	name, _ := t["name"].(string)
	if name == "" {
		return nil, errors.New("every [[prefix]] needs a unique name")
	}
	p := &Prefix{Name: name}
	if sn, has := t["sync_name"].(string); has {
		if !ValidSyncName(sn) {
			return nil, fmt.Errorf("prefix %q: %q cannot be a sync name", name, sn)
		}
		p.SyncName = sn
	}
	var err error
	if p.Lutris, err = parseLutris(t["lutris"]); err != nil {
		return nil, fmt.Errorf("prefix %q: %w", name, err)
	}
	if p.Addons, err = parseAddons(name, t["addon"]); err != nil {
		return nil, err
	}
	// without a client it has to have something worth keeping, else it is a mistake in the file
	if items, _ := t["client"].([]any); len(items) == 0 && len(p.Addons) > 0 {
		return p, nil
	}
	if p.Clients, err = parseClients(name, t["client"]); err != nil {
		return nil, err
	}
	return p, nil
}

func parseClients(prefix string, v any) ([]*Client, error) {
	items, _ := v.([]any)
	if len(items) == 0 {
		return nil, emptyError(fmt.Sprintf("prefix %q has no [[prefix.client]]", prefix))
	}
	var out []*Client
	seen := map[string]bool{}
	for _, it := range items {
		c, err := parseClient(prefix, it)
		if err != nil {
			return nil, err
		}
		if seen[strings.ToLower(c.Name)] {
			return nil, fmt.Errorf("two clients named %q in prefix %q", c.Name, prefix)
		}
		seen[strings.ToLower(c.Name)] = true
		out = append(out, c)
	}
	return out, nil
}

func parseClient(prefix string, v any) (*Client, error) {
	t, ok := table(v)
	dir, _ := t["addons_dir"].(string)
	if !ok || dir == "" {
		return nil, fmt.Errorf("a client in prefix %q has no addons_dir", prefix)
	}
	c := &Client{AddonsDir: ExpandUser(dir)}
	c.Name, _ = t["name"].(string)
	if c.Name == "" {
		c.Name = ClientName(c.AddonsDir)
	}
	if iv, has := t["interface"]; has {
		n, isInt := iv.(int64)
		if !isInt {
			return nil, fmt.Errorf("client %q in prefix %q: interface must be a whole number", c.Name, prefix)
		}
		i := int(n)
		c.Interface = &i
	}
	return c, nil
}

// parseAddons validates every entry and drops repeats (the first one of a repo wins).
func parseAddons(prefix string, v any) ([]Addon, error) {
	items, _ := v.([]any)
	var out []Addon
	seen := map[string]bool{}
	for _, it := range items {
		t, ok := table(it)
		if !ok {
			return nil, fmt.Errorf("prefix %q: an [[prefix.addon]] is not a table", prefix)
		}
		a, err := CleanEntry(t)
		if err != nil {
			return nil, fmt.Errorf("prefix %q: %w", prefix, err)
		}
		if k := strings.ToLower(a.Repo); !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	return out, nil
}

var lutrisKeys = "hook, game, timeout, releases_only"

func parseLutris(v any) (Lutris, error) {
	var l Lutris
	if v == nil {
		return l, nil
	}
	t, ok := table(v)
	if !ok {
		return l, errors.New("[lutris] must be a table")
	}
	for k, val := range t {
		if err := l.set(k, val); err != nil {
			return Lutris{}, err
		}
	}
	return l, nil
}

func (l *Lutris) set(k string, val any) error {
	var ok bool
	switch k {
	case "hook":
		var b bool
		if b, ok = val.(bool); ok {
			l.Hook = &b
		}
	case "releases_only":
		var b bool
		if b, ok = val.(bool); ok {
			l.ReleasesOnly = &b
		}
	case "game":
		l.Game, ok = val.(string)
	case "timeout":
		var f float64
		f, ok = number(val)
		l.Timeout = &f
	default:
		return fmt.Errorf("unknown key %q in [lutris] (use %s)", k, lutrisKeys)
	}
	if !ok {
		return fmt.Errorf("[lutris] %s has the wrong type", k)
	}
	return nil
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func parseSync(v any) (Sync, error) {
	var s Sync
	if v == nil {
		return s, nil
	}
	t, ok := table(v)
	if !ok {
		return s, errors.New("[sync] must be a table")
	}
	for k, val := range t {
		if k == "settings" {
			on, isBool := val.(bool)
			if !isBool {
				return Sync{}, errors.New("[sync] settings must be true or false")
			}
			s.Settings = &on
			continue
		}
		str, isStr := val.(string)
		if !isStr || str == "" {
			return Sync{}, fmt.Errorf("[sync] %q is not valid (use repo or dir, branch, client_id, settings)", k)
		}
		switch k {
		case "repo":
			s.Repo = str
		case "dir":
			s.Dir = str
		case "branch":
			s.Branch = str
		case "client_id":
			s.ClientID = str
		default:
			return Sync{}, fmt.Errorf("[sync] %q is not valid (use repo or dir, branch, client_id, settings)", k)
		}
	}
	return s, s.check()
}

func (s Sync) check() error {
	if s.Repo != "" && !ValidRepo(s.Repo) {
		return errors.New("[sync] repo must look like owner/name")
	}
	if s.Repo != "" && s.Dir != "" {
		return errors.New("[sync] takes repo or dir, not both")
	}
	return nil
}
