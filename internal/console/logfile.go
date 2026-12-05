package console

import (
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const latestLog = "latest.log"

const dayFormat = "2006-01-02"

var errClosed = errors.New("the log file is closed")

type LogFile struct {
	dir  string
	now  func() time.Time
	gzip func(string) error

	mu     sync.Mutex
	file   *os.File
	day    time.Time
	closed bool
}

func OpenLogFile(dir string) (*LogFile, error) {
	return openLogFile(dir, gzipLatest)
}

func openLogFile(dir string, gzip func(string) error) (*LogFile, error) {
	f := &LogFile{dir: dir, now: time.Now, gzip: gzip}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.roll(); err != nil {
		file, openErr := openLatest(dir)
		if openErr != nil {
			return nil, err
		}
		f.file, f.day = file, f.now()
		return f, err
	}
	return f, nil
}

func (f *LogFile) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, errClosed
	}
	now := f.now()
	if !sameDay(f.day, now) {
		if err := f.roll(); err != nil {
			f.day = now
			n, writeErr := f.file.Write(b)
			if writeErr != nil {
				return n, writeErr
			}
			return n, err
		}
	}
	return f.file.Write(b)
}

func (f *LogFile) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.file == nil {
		return nil
	}
	err := f.file.Close()
	f.file = nil
	return err
}

func (f *LogFile) roll() error {
	if err := f.gzip(f.dir); err != nil {
		return err
	}
	file, err := createLatest(f.dir)
	if err != nil {
		return err
	}
	if f.file != nil {
		_ = f.file.Close()
	}
	f.file, f.day = file, f.now()
	return nil
}

func openLatest(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, latestLog), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
}

func createLatest(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, latestLog), os.O_WRONLY|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o644)
}

func gzipLatest(dir string) error {
	path := filepath.Join(dir, latestLog)
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return nil
	}
	base := filepath.Join(dir, info.ModTime().Format(dayFormat)+"-")
	var target string
	for n := 1; ; n++ {
		target = base + strconv.Itoa(n) + ".log.gz"
		if _, err := os.Stat(target); err != nil {
			break
		}
	}

	old, err := os.Open(path)
	if err != nil {
		return err
	}
	defer old.Close()
	gz, err := os.Create(target)
	if err != nil {
		return err
	}
	w := gzip.NewWriter(gz)
	_, copyErr := io.Copy(w, old)
	gzErr := w.Close()
	if err := gz.Close(); err != nil {
		gzErr = err
	}
	if copyErr != nil || gzErr != nil {
		_ = os.Remove(target)
		if copyErr != nil {
			return copyErr
		}
		return gzErr
	}
	return nil
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
