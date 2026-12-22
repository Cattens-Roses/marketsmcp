package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	maxEntries = 1000
	maxLogFile = 5 << 20 // then it becomes marketsmcp.log.1, replacing the previous one
)

var logLevels = []string{"debug", "info", "warn", "error", "off"}

// entry is one log line. Event is a fixed code so the panel can translate it;
// tokens, passwords and proxy addresses must never be put in any field.
type entry struct {
	Time   time.Time `json:"time"`
	Level  string    `json:"level"`
	Event  string    `json:"event"`
	Source string    `json:"source,omitempty"`
	Target string    `json:"target,omitempty"`
	Detail string    `json:"detail,omitempty"`
	MS     int64     `json:"ms,omitempty"`
	Error  string    `json:"error,omitempty"`
}

// logger keeps recent entries in memory and, if asked to, in a file.
type logger struct {
	cfg     *Config
	path    string
	mu      sync.Mutex
	entries []entry // newest last
	fileErr string
}

func newLogger(cfg *Config) *logger {
	l := &logger{cfg: cfg, path: filepath.Join(filepath.Dir(cfg.path), "marketsmcp.log")}
	if cfg.get().LogFile {
		raw, _ := os.ReadFile(l.path)
		for line := range bytes.Lines(raw) {
			var e entry
			if json.Unmarshal(line, &e) == nil {
				l.entries = append(l.entries, e)
			}
		}
		l.trim()
	}
	return l
}

func (l *logger) trim() {
	if n := len(l.entries); n > maxEntries {
		l.entries = slices.Clone(l.entries[n-maxEntries:])
	}
}

func (l *logger) add(e entry) {
	o := l.cfg.get().options
	if slices.Index(logLevels, e.Level) < slices.Index(logLevels, o.LogLevel) {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
	l.trim()
	l.fileErr = ""
	if o.LogFile {
		if err := l.write(e); err != nil {
			l.fileErr = err.Error()
		}
	}
}

// write opens the file each time, so a second process (-stdio) can share it.
func (l *logger) write(e entry) error {
	if st, err := os.Stat(l.path); err == nil && st.Size() > maxLogFile {
		if err := os.Rename(l.path, l.path+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(e)
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

func (l *logger) recent() ([]entry, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := append([]entry{}, l.entries...)
	slices.Reverse(out)
	return out, l.fileErr
}

// export returns JSON lines: the files if there are any, else what is in memory.
func (l *logger) export() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	older, _ := os.ReadFile(l.path + ".1")
	newer, _ := os.ReadFile(l.path)
	if out := append(older, newer...); len(out) > 0 {
		return out
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	for _, e := range l.entries {
		enc.Encode(e)
	}
	return b.Bytes()
}

func (l *logger) clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
	var errs []error
	for _, p := range []string{l.path, l.path + ".1"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
