// Package cache keeps answers from GitHub for a while in a file, so that the same search or look at
// a repository does not use up GitHub's rate limit again and again.
package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"ghwow/internal/atomicfile"
)

// maxEntries is how many answers one cache file keeps; the newest stay.
const maxEntries = 400

// Store is a folder of cache files, one per kind of answer. It is safe to use from several
// goroutines.
type Store struct {
	Dir string
	Now func() time.Time // nil is time.Now

	mu sync.Mutex
}

type entry struct {
	At int64           `json:"t"`
	V  json.RawMessage `json:"v"`
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) read(name string) map[string]entry {
	data := map[string]entry{}
	if b, err := os.ReadFile(filepath.Join(s.Dir, name+".json")); err == nil {
		if json.Unmarshal(b, &data) != nil {
			return map[string]entry{} // damaged: start over
		}
	}
	return data
}

// Get puts the answer saved under (name, key) in v, if there is one that is not older than ttl.
func (s *Store) Get(name, key string, ttl time.Duration, v any) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.read(name)[key]
	if !ok || s.now().Sub(time.Unix(e.At, 0)) > ttl {
		return false
	}
	return json.Unmarshal(e.V, v) == nil
}

// Put saves an answer. A cache that cannot be written is only a cache that does not help, so the
// error is for whoever wants to know.
func (s *Store) Put(name, key string, v any) error {
	if s == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data := s.read(name)
	data[key] = entry{At: s.now().Unix(), V: raw}
	if len(data) > maxEntries {
		keys := make([]string, 0, len(data))
		for k := range data {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return data[keys[i]].At < data[keys[j]].At })
		for _, k := range keys[:len(keys)-maxEntries] {
			delete(data, k)
		}
	}
	out, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(s.Dir, name+".json"), out, 0o644)
}
