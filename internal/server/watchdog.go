package server

import (
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const watchdogExitDelay = 10 * time.Second

func (s *Server) StartWatchdog(dir string, out io.Writer, exit func(code int)) {
	ms := s.Config.MaxTickTime
	if ms <= 0 {
		return
	}
	maxTick := time.Duration(min(ms, math.MaxInt64/int64(time.Millisecond))) * time.Millisecond
	go s.watchdog(dir, out, maxTick, exit)
}

func (s *Server) watchdog(dir string, out io.Writer, maxTick time.Duration, exit func(code int)) {
	stop := s.StopRequested()
	for {
		clock := s.loopClock()
		now := clock.Now()
		deadline := now.Add(maxTick)
		if next := s.nextTickNanos.Load(); next != 0 {
			start := time.Unix(0, next)
			if overrun := now.Sub(start); overrun > maxTick {
				s.watchdogCrash(dir, out, overrun, exit)
				return
			}
			deadline = start.Add(maxTick + 1)
		}
		if !clock.Wait(deadline, stop) {
			return
		}
	}
}

func (s *Server) watchdogCrash(dir string, out io.Writer, overrun time.Duration, exit func(code int)) {
	slog.Error(fmt.Sprintf("A single server tick took %.2f seconds (should be max %.2f)",
		overrun.Seconds(), float64(s.tickRate.NanosPerTick())/float64(time.Second)))
	slog.Error("Considering it to be crashed, server will forcibly shutdown.")

	now := time.Now()
	report := watchdogReport(now, s.Config.ServerID)
	fmt.Fprintln(out, "Crash report:\n"+report)
	path := filepath.Join(dir, "crash-reports", "crash-"+now.Format("2006-01-02_15.04.05")+"-server.txt")
	if err := writeCrashReport(path, report); err != nil {
		slog.Error("We were unable to save this crash report to disk.", "error", err)
	} else {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		slog.Error("This crash report has been saved to: " + path)
	}

	clock := s.loopClock()
	deadline := clock.Now().Add(watchdogExitDelay)
	s.crashed.Store(true)
	s.RequestStop()
	clock.Wait(deadline, nil)
	exit(1)
}

func watchdogReport(now time.Time, serverID string) string {
	buf := make([]byte, 64<<10)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	var b strings.Builder
	b.WriteString("---- Minecraft Crash Report ----\n")
	b.WriteString("Time: " + now.Format("2006-01-02 15:04:05") + "\n")
	b.WriteString("Description: Watching Server\n")
	if serverID != "" {
		b.WriteString("Server Id: " + serverID + "\n")
	}
	b.WriteString("\n")
	b.WriteString(groupStacks(string(buf)))
	return b.String()
}

var (
	goroutineHeader = regexp.MustCompile(`^goroutine \d+ \[([^\],]*)(?:, [^\]]*)?\](?: (\{.*\}))?:$`)
	frameArgs       = regexp.MustCompile(`\(.*\)$`)
	frameOffset     = regexp.MustCompile(` \+0x[0-9a-f]+$`)
	createdByID     = regexp.MustCompile(` in goroutine \d+$`)
)

func groupStacks(dump string) string {
	type group struct {
		text  string
		count int
		tick  bool
	}
	var groups []*group
	index := map[string]*group{}
	for block := range strings.SplitSeq(strings.TrimSpace(dump), "\n\n") {
		lines := strings.Split(block, "\n")
		m := goroutineHeader.FindStringSubmatch(lines[0])
		if m == nil {
			groups = append(groups, &group{text: block, count: 1})
			continue
		}
		key := []string{m[1], m[2]}
		for _, l := range lines[1:] {
			if !strings.HasPrefix(l, "\t") {
				l = frameArgs.ReplaceAllString(l, "")
			}
			l = frameOffset.ReplaceAllString(l, "")
			key = append(key, createdByID.ReplaceAllString(l, ""))
		}
		k := strings.Join(key, "\n")
		if g := index[k]; g != nil {
			g.count++
			continue
		}
		g := &group{text: block, count: 1, tick: strings.Contains(block, ".tickLoop(")}
		index[k] = g
		groups = append(groups, g)
	}
	var b strings.Builder
	write := func(g *group) {
		text := g.text
		if g.count > 1 {
			lines := strings.SplitN(text, "\n", 2)
			hm := goroutineHeader.FindStringSubmatch(lines[0])
			state, labels := hm[1], hm[2]
			if labels != "" {
				labels = " " + labels
			}
			rest := ""
			if len(lines) > 1 {
				rest = "\n" + lines[1]
			}
			text = fmt.Sprintf("%d goroutines [%s]%s:%s", g.count, state, labels, rest)
		}
		b.WriteString(text + "\n\n")
	}
	for _, g := range groups {
		if g.tick {
			write(g)
		}
	}
	for _, g := range groups {
		if !g.tick {
			write(g)
		}
	}
	return b.String()
}

func writeCrashReport(path, report string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(report), 0o644)
}
