package world

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const sessionLockFile = "session.lock"

var errSessionLocked = errors.New("already locked (possibly by other Minecraft instance?)")

type SessionLock struct {
	mu   sync.Mutex // guards file, which Release clears
	file *os.File
}

func Lock(dir string) (*SessionLock, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, sessionLockFile)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if _, err := file.WriteString("\u2603"); err != nil {
		file.Close()
		return nil, err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return nil, err
	}
	if err := lockSession(file); err != nil {
		file.Close()
		if errors.Is(err, errSessionLocked) {
			// vanilla names the lock's absolute path in the error.
			if abs, aerr := filepath.Abs(path); aerr == nil {
				path = abs
			}
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return &SessionLock{file: file}, nil
}

func (l *SessionLock) Release() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	file := l.file
	l.file = nil
	l.mu.Unlock()
	if file == nil {
		return nil
	}
	if err := unlockSession(file); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
