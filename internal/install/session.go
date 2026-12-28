package install

import (
	"strings"
	"sync"

	"ghwow/internal/state"
)

// Session is what is installed for one client, kept in step with the state file: every change is
// written out at once, so an interrupted run loses nothing that was done.
type Session struct {
	store   *state.Store
	key     string
	mu      sync.Mutex
	entries map[string]state.Entry
}

// OpenSession reads what is recorded for the client ("prefix/client").
func OpenSession(store *state.Store, key string) (*Session, error) {
	entries, err := store.Client(key)
	if err != nil {
		return nil, err
	}
	return &Session{store: store, key: key, entries: entries}, nil
}

// Get returns what is recorded for an addon (by repo).
func (s *Session) Get(repo string) (state.Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[repo]
	return e, ok
}

// Entries returns a copy of everything recorded.
func (s *Session) Entries() map[string]state.Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]state.Entry, len(s.entries))
	for k, v := range s.entries {
		out[k] = v
	}
	return out
}

func (s *Session) put(repo string, e state.Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[repo] = e
	return s.store.SaveClient(s.key, s.entries)
}

func (s *Session) drop(repo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, repo)
	return s.store.SaveClient(s.key, s.entries)
}

// othersFolders are the folders that addons other than repo have installed.
func (s *Session) othersFolders(repo string) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]bool{}
	for r, e := range s.entries {
		if r == repo {
			continue
		}
		for _, f := range e.Folders {
			out[strings.ToLower(f)] = true // lower case: the disk may not tell Lib from lib
		}
	}
	return out
}
