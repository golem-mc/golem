package server

import (
	"encoding/json"
	"log/slog"
	"os"
	"sync"
	"time"
)

const (
	listTimeLayout   = "2006-01-02 15:04:05 -0700"
	listExpiresNever = "forever"
)

func listTime() string { return time.Now().Format(listTimeLayout) }

type jsonList[T any] struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	exists  bool
	entries []T
}

func newJSONList[T any](path string) *jsonList[T] { return &jsonList[T]{path: path} }

func (l *jsonList[T]) load() {
	if l.loaded {
		return
	}
	l.loaded = true
	data, err := os.ReadFile(l.path)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("could not read list file", "path", l.path, "error", err)
		}
		l.exists = false
		l.entries = nil
		return
	}
	l.exists = true
	if err := json.Unmarshal(data, &l.entries); err != nil {
		slog.Warn("could not parse list file", "path", l.path, "error", err)
		l.entries = nil
	}
}

func (l *jsonList[T]) snapshot() []T {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	return append([]T(nil), l.entries...)
}

func (l *jsonList[T]) setFile(path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.path = path
	l.loaded = false
	l.exists = false
	l.entries = nil
}

func (l *jsonList[T]) file() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.path
}

func (l *jsonList[T]) hasFile() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	return l.exists
}

func (l *jsonList[T]) reload() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loaded = false
}

func (l *jsonList[T]) update(f func([]T) ([]T, bool)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	entries, changed := f(l.entries)
	l.entries = entries
	if changed {
		l.write()
	}
}

func (l *jsonList[T]) write() {
	entries := l.entries
	if entries == nil {
		entries = []T{}
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		slog.Error("could not encode list file", "path", l.path, "error", err)
		return
	}
	if err := os.WriteFile(l.path, data, 0o644); err != nil {
		slog.Error("could not write list file", "path", l.path, "error", err)
		return
	}
	l.exists = true
}
