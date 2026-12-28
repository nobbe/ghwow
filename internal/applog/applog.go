// Package applog is ghwow's own log: one line for each thing worth knowing when something was slow
// or went wrong (a request to GitHub, a search, an install), with the time it took. It is a plain
// text file in the state folder, ghwow.log, that is rotated when it gets big. A log that cannot be
// written is no reason to fail, and a nil *Log writes nothing.
package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// maxSize is how big the file gets before it is moved to ghwow.log.1 (replacing the one there).
const maxSize = 1 << 20

// Log appends to a file. It is safe to use from several goroutines, and several programs may share
// the file: every line is written with one append.
type Log struct {
	mu   sync.Mutex
	path string
	now  func() time.Time
}

// Open makes a log that writes to path. The file is made when the first line is written.
func Open(path string) *Log { return &Log{path: path, now: time.Now} }

// Path is where the log is, "" for no log.
func (l *Log) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Printf adds a line, with the time in front of it.
func (l *Log) Printf(format string, args ...any) {
	if l == nil || l.path == "" {
		return
	}
	line := l.now().Format("2006-01-02 15:04:05.000") + " " + fmt.Sprintf(format, args...) + "\n"
	l.mu.Lock()
	defer l.mu.Unlock()
	if st, err := os.Stat(l.path); err == nil && st.Size() > maxSize {
		_ = os.Rename(l.path, l.path+".1")
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}
