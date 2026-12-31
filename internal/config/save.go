package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"ghwow/internal/atomicfile"
)

// quote writes s as a TOML basic string. JSON strings are valid TOML ones, except that TOML
// also wants DEL escaped, and that Go's encoder would turn < > & into \u escapes.
func quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	out := strings.TrimSuffix(buf.String(), "\n")
	return strings.ReplaceAll(out, "\x7f", `\u007f`)
}

func quoteList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = quote(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// Marshal writes the config as text. The layout is the one the Python tool wrote, so both can
// share the file without it changing back and forth.
func Marshal(r *Root) []byte {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	writeSync(&b, r.Sync)
	for _, p := range append(append([]*Prefix{}, r.Prefixes...), r.Idle...) {
		line("[[prefix]]")
		line("name = %s", quote(p.Name))
		if p.SyncName != "" {
			line("sync_name = %s", quote(p.SyncName))
		}
		line("")
		writeLutris(&b, p.Lutris)
		for _, c := range p.Clients {
			line("[[prefix.client]]")
			line("name = %s", quote(c.Name))
			line("addons_dir = %s", quote(c.AddonsDir))
			if c.Interface != nil {
				line("interface = %d", *c.Interface)
			}
			line("")
		}
		for _, a := range p.Addons {
			writeAddon(&b, a)
		}
	}
	// Every block ends with a blank line, but the file ends after the last real line (the Python
	// tool joined its lines with newlines, so its file had no empty line at the end).
	return []byte(strings.TrimSuffix(b.String(), "\n"))
}

func writeSync(b *strings.Builder, s Sync) {
	if s.IsZero() {
		return
	}
	b.WriteString("[sync]\n")
	for _, kv := range [][2]string{{"repo", s.Repo}, {"dir", s.Dir}, {"branch", s.Branch}, {"client_id", s.ClientID}} {
		if kv[1] != "" {
			fmt.Fprintf(b, "%s = %s\n", kv[0], quote(kv[1]))
		}
	}
	if s.Settings != nil {
		fmt.Fprintf(b, "settings = %t\n", *s.Settings)
	}
	b.WriteString("\n")
}

func writeLutris(b *strings.Builder, l Lutris) {
	if l.IsZero() {
		return
	}
	b.WriteString("[prefix.lutris]\n")
	if l.Hook != nil {
		fmt.Fprintf(b, "hook = %t\n", *l.Hook)
	}
	if l.Timeout != nil {
		fmt.Fprintf(b, "timeout = %s\n", strconv.FormatFloat(*l.Timeout, 'g', -1, 64))
	}
	if l.ReleasesOnly != nil {
		fmt.Fprintf(b, "releases_only = %t\n", *l.ReleasesOnly)
	}
	if l.Game != "" {
		fmt.Fprintf(b, "game = %s\n", quote(l.Game))
	}
	b.WriteString("\n")
}

func writeAddon(b *strings.Builder, a Addon) {
	b.WriteString("[[prefix.addon]]\n")
	fmt.Fprintf(b, "repo = %s\nmode = %s\n", quote(a.Repo), quote(a.Mode))
	for _, kv := range [][2]string{{"branch", a.Branch}, {"asset", a.Asset}, {"name", a.Name}} {
		if kv[1] != "" {
			fmt.Fprintf(b, "%s = %s\n", kv[0], quote(kv[1]))
		}
	}
	if a.AllModules {
		b.WriteString("all_modules = true\n")
	}
	if len(a.Subdir) > 0 {
		fmt.Fprintf(b, "subdir = %s\n", quoteList(a.Subdir))
	}
	b.WriteString("\n")
}

// Save writes the config to path, atomically.
func Save(path string, r *Root) error {
	return atomicfile.Write(path, Marshal(r), 0o644)
}
