// Package state reads and writes ghwow's state file (state.json): what is installed for each
// client, and the last-synced addon list of each prefix (the base of the three-way merge).
//
// One file holds all clients, so every write re-reads the file first and only replaces its own
// part: another client's entry, or a key this version does not know, is never lost.
package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"ghwow/internal/atomicfile"
	"ghwow/internal/config"
	"ghwow/internal/prefs"
)

// Entry is what is installed for one addon of one client.
type Entry struct {
	Version      string   // the installed release tag or commit
	Incompatible string   // set instead of Version when the addon has nothing for this client: the version that was refused
	Folders      []string // the addon folders it put in AddOns
	Mode         string   // "main" or "release"
	// Files are the files the install put in the addon folders (path below AddOns, with slashes) and
	// a short hash of each, so that a file that was changed or lost afterwards can be told.
	Files map[string]string
	// Extra keeps keys this version does not know, so that they survive a write.
	Extra map[string]json.RawMessage
}

// UnmarshalJSON reads the known keys and keeps the rest.
func (e *Entry) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*e = Entry{}
	known := map[string]any{"version": &e.Version, "incompatible": &e.Incompatible, "folders": &e.Folders, "mode": &e.Mode, "files": &e.Files}
	for k, v := range raw {
		if dst, ok := known[k]; ok {
			if err := json.Unmarshal(v, dst); err != nil {
				return fmt.Errorf("%q: %w", k, err)
			}
			continue
		}
		if e.Extra == nil {
			e.Extra = map[string]json.RawMessage{}
		}
		e.Extra[k] = v
	}
	return nil
}

// MarshalJSON writes folders and mode always, version or incompatible when set, and the extras.
func (e Entry) MarshalJSON() ([]byte, error) {
	m := map[string]any{"folders": e.Folders, "mode": e.Mode}
	if e.Folders == nil {
		m["folders"] = []string{}
	}
	if e.Version != "" {
		m["version"] = e.Version
	}
	if e.Incompatible != "" {
		m["incompatible"] = e.Incompatible
	}
	if len(e.Files) > 0 {
		m["files"] = e.Files
	}
	for k, v := range e.Extra {
		if _, taken := m[k]; !taken {
			m[k] = v
		}
	}
	return marshal(m)
}

// marshal is json.Marshal without the escaping of < > &, with a stable (sorted) key order.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Store is the state file. One Store is meant to be shared by the goroutines of a command.
type Store struct {
	path string
	mu   sync.Mutex
}

// New returns the store for the file at path. The file need not exist yet.
func New(path string) *Store { return &Store{path: path} }

// Path is where the file is.
func (s *Store) Path() string { return s.path }

type top map[string]json.RawMessage

func (s *Store) read() (top, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return top{}, nil
	}
	if err != nil {
		return nil, err
	}
	var t top
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	if t == nil {
		t = top{}
	}
	return t, nil
}

func (s *Store) write(t top) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(t); err != nil {
		return err
	}
	return atomicfile.Write(s.path, bytes.TrimSuffix(buf.Bytes(), []byte("\n")), 0o644)
}

// section reads t[name] as an object of raw values; a missing section is empty.
func section(t top, name string) (map[string]json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	if raw, ok := t[name]; ok {
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("%q: %w", name, err)
		}
	}
	return m, nil
}

// modify re-reads the file, sets one entry of one section, and writes the file back.
func (s *Store) modify(name, key string, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.read()
	if err != nil {
		return err
	}
	sec, err := section(t, name)
	if err != nil {
		return err
	}
	raw, err := marshal(value)
	if err != nil {
		return err
	}
	sec[key] = raw
	if t[name], err = marshal(sec); err != nil {
		return err
	}
	return s.write(t)
}

// Key names a client in the file: "prefix/client".
func Key(prefix, client string) string { return prefix + "/" + client }

// Client returns what is installed for the client (keyed by repo), empty if nothing yet.
func (s *Store) Client(key string) (map[string]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.read()
	if err != nil {
		return nil, err
	}
	clients, err := section(t, "clients")
	if err != nil {
		return nil, err
	}
	out := map[string]Entry{}
	if raw, ok := clients[key]; ok {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, fmt.Errorf("%s: client %q: %w", s.path, key, err)
		}
	}
	return out, nil
}

// SaveClient replaces the entries of one client and leaves everything else in the file as it is.
func (s *Store) SaveClient(key string, entries map[string]Entry) error {
	if entries == nil {
		entries = map[string]Entry{}
	}
	return s.modify("clients", key, entries)
}

// SyncBase returns the addon list of the prefix as it was at the last sync (file order).
func (s *Store) SyncBase(prefix string) ([]config.Addon, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.read()
	if err != nil {
		return nil, err
	}
	bases, err := section(t, "sync")
	if err != nil {
		return nil, err
	}
	var out []config.Addon
	if raw, ok := bases[prefix]; ok {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, fmt.Errorf("%s: sync base of %q: %w", s.path, prefix, err)
		}
	}
	return out, nil
}

// SaveSyncBase records the addon list that was just synced.
func (s *Store) SaveSyncBase(prefix string, entries []config.Addon) error {
	if entries == nil {
		entries = []config.Addon{}
	}
	return s.modify("sync", prefix, entries)
}

// SettingsBase returns, for one prefix and flavor, the hash each settings file had when it was
// last synced (file name -> hash), empty if there was no sync yet.
func (s *Store) SettingsBase(key string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.read()
	if err != nil {
		return nil, err
	}
	bases, err := section(t, "settings")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if raw, ok := bases[key]; ok {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, fmt.Errorf("%s: settings base of %q: %w", s.path, key, err)
		}
	}
	return out, nil
}

// SaveSettingsBase records the hashes of the settings files that were just synced.
func (s *Store) SaveSettingsBase(key string, hashes map[string]string) error {
	if hashes == nil {
		hashes = map[string]string{}
	}
	return s.modify("settings", key, hashes)
}

// ProgramBase returns the shared program settings as they were at the last sync, zero if there was
// no sync yet.
func (s *Store) ProgramBase() (prefs.Shared, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.read()
	if err != nil {
		return prefs.Shared{}, err
	}
	bases, err := section(t, "program")
	if err != nil {
		return prefs.Shared{}, err
	}
	var out prefs.Shared
	if raw, ok := bases["shared"]; ok {
		if err := json.Unmarshal(raw, &out); err != nil {
			return prefs.Shared{}, fmt.Errorf("%s: sync base of the program settings: %w", s.path, err)
		}
	}
	return out, nil
}

// SaveProgramBase records the shared program settings that were just synced.
func (s *Store) SaveProgramBase(v prefs.Shared) error { return s.modify("program", "shared", v) }

// ByRepo indexes addons by lower-cased repo, which is how lists are compared.
func ByRepo(addons []config.Addon) map[string]config.Addon {
	m := make(map[string]config.Addon, len(addons))
	for _, a := range addons {
		m[strings.ToLower(a.Repo)] = a
	}
	return m
}
