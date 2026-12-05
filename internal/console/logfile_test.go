package console

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
)

var errRollFails = errors.New("the roll failed")

func readLatest(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, latestLog))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func gunzip(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func leaveLatest(t *testing.T, dir, content string, day time.Time) {
	t.Helper()
	path := filepath.Join(dir, latestLog)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, day, day); err != nil {
		t.Fatal(err)
	}
}

func TestLogFileTakesTheConsoleLines(t *testing.T) {
	dir := t.TempDir()
	logs, err := OpenLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	var out bytes.Buffer
	h := NewLogHandler(&out, slog.LevelInfo, true).WithFile(logs)
	line := protocol.Text{Text: "[Not Secure] ", Extra: []protocol.Text{{Text: "hi", Color: protocol.ColorRed}}}
	handle(t, h, slog.LevelInfo, line.Plain(), protocol.LogComponentKey, line)
	handle(t, h, slog.LevelWarn, "careful")

	want := "[21:04:05] [Server thread/INFO]: [Not Secure] hi\n[21:04:05] [Server thread/WARN]: careful\n"
	if got := readLatest(t, dir); got != want {
		t.Errorf("latest.log is %q, want %q", got, want)
	}
	if !strings.Contains(out.String(), "\x1b[0;91mhi\x1b[0m") {
		t.Errorf("the console lost its colours: %q", out.String())
	}
}

func TestLogFileRotatesTheRunBefore(t *testing.T) {
	dir := t.TempDir()
	leaveLatest(t, dir, "the run before\n", time.Date(2024, 5, 1, 12, 0, 0, 0, time.Local))

	logs, err := OpenLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	if got := gunzip(t, filepath.Join(dir, "2024-05-01-1.log.gz")); got != "the run before\n" {
		t.Errorf("the rolled log is %q, want the run before", got)
	}
	if got := readLatest(t, dir); got != "" {
		t.Errorf("the fresh latest.log is %q, want it empty", got)
	}
	if _, err := logs.Write([]byte("the new run\n")); err != nil {
		t.Fatal(err)
	}
	if got := readLatest(t, dir); got != "the new run\n" {
		t.Errorf("latest.log is %q, want the new run", got)
	}
}

func TestLogFileRollsWhenTheDayTurns(t *testing.T) {
	dir := t.TempDir()
	logs, err := OpenLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	if _, err := logs.Write([]byte("the day before\n")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, latestLog))
	if err != nil {
		t.Fatal(err)
	}
	day := info.ModTime()
	logs.now = func() time.Time { return day.AddDate(0, 0, 1) }

	if _, err := logs.Write([]byte("the day after\n")); err != nil {
		t.Fatal(err)
	}
	if got := gunzip(t, filepath.Join(dir, day.Format(dayFormat)+"-1.log.gz")); got != "the day before\n" {
		t.Errorf("the rolled log is %q, want the day before", got)
	}
	if got := readLatest(t, dir); got != "the day after\n" {
		t.Errorf("latest.log is %q, want the day after", got)
	}
}

func TestLogFileSurvivesAFailedRoll(t *testing.T) {
	dir := t.TempDir()
	logs, err := OpenLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	if _, err := logs.Write([]byte("the day before\n")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, latestLog))
	if err != nil {
		t.Fatal(err)
	}
	day := info.ModTime()
	logs.now = func() time.Time { return day.AddDate(0, 0, 1) }
	logs.gzip = func(string) error { return errRollFails }

	n, err := logs.Write([]byte("the day after\n"))
	if !errors.Is(err, errRollFails) {
		t.Errorf("the failed roll reported %v, want %v", err, errRollFails)
	}
	if n != len("the day after\n") {
		t.Errorf("the failed roll wrote %d bytes, want the line taken all the same", n)
	}
	if got := readLatest(t, dir); got != "the day before\nthe day after\n" {
		t.Errorf("latest.log is %q, want the line in the open file", got)
	}

	if _, err := logs.Write([]byte("more\n")); err != nil {
		t.Errorf("the failed roll was retried on the next line: %v", err)
	}
	if got := readLatest(t, dir); got != "the day before\nthe day after\nmore\n" {
		t.Errorf("latest.log is %q, want every line kept", got)
	}
}

func TestLogFileTakesConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	logs, err := OpenLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()

	const writers, lines = 4, 25
	allowed := make(map[string]bool, writers)
	for w := range writers {
		allowed[fmt.Sprintf("writer %d", w)] = true
	}
	var wg sync.WaitGroup
	for w := range writers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			line := []byte(fmt.Sprintf("writer %d\n", w))
			for range lines {
				if _, err := logs.Write(line); err != nil {
					t.Error(err)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	got := readLatest(t, dir)
	if count := strings.Count(got, "\n"); count != writers*lines {
		t.Errorf("latest.log took %d lines, want %d", count, writers*lines)
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(got, "\n"), "\n") {
		if !allowed[line] {
			t.Errorf("a line came out mangled: %q", line)
		}
	}
}

func TestLogFileCloseWaitsForARollInFlight(t *testing.T) {
	dir := t.TempDir()
	logs, err := OpenLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := logs.Write([]byte("the day before\n")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, latestLog))
	if err != nil {
		t.Fatal(err)
	}
	logs.now = func() time.Time { return info.ModTime().AddDate(0, 0, 1) }

	started := make(chan struct{})
	release := make(chan struct{})
	logs.gzip = func(d string) error {
		close(started)
		<-release
		return gzipLatest(d)
	}
	written := make(chan error, 1)
	go func() {
		_, err := logs.Write([]byte("the day after\n"))
		written <- err
	}()
	<-started
	closed := make(chan error, 1)
	go func() { closed <- logs.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("Close returned while the roll was still compressing: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)

	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, info.ModTime().Format(dayFormat)+"-1.log.gz")); err != nil {
		t.Errorf("the roll's archive is missing after Close: %v", err)
	}
	if got := readLatest(t, dir); got != "the day after\n" {
		t.Errorf("latest.log is %q, want the line the roll took", got)
	}
}
