package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/golem-mc/golem/launcher/ui"
)

const (
	updateCheckTimeout = 2 * time.Second
	versionCacheTTL    = 24 * time.Hour
	launcherKey        = "golem-launcher"
)

var startServer = runServer

var updateCheckDone = func() {}

type clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

func (l *launcher) debugf(format string, args ...any) {
	if os.Getenv("GOLEM_LAUNCHER_DEBUG") != "" {
		l.ui.Info("debug: "+format, args...)
	}
}

type cachedVersion struct {
	Version string    `json:"version"`
	Checked time.Time `json:"checked"`
}

func (l *launcher) versionCachePath() string { return filepath.Join(l.cache, "latest-versions.json") }

// versionsMu must be held.
func (l *launcher) readVersionCache() map[string]cachedVersion {
	m := map[string]cachedVersion{}
	if data, err := os.ReadFile(l.versionCachePath()); err == nil {
		if err := json.Unmarshal(data, &m); err != nil {
			l.debugf("ignoring %s: %v", l.versionCachePath(), err)
			return map[string]cachedVersion{}
		}
	}
	return m
}

func (l *launcher) latest(ctx context.Context, key string, cached bool, look func(context.Context) (string, error)) (string, error) {
	now := l.clock.Now()
	if cached {
		l.versionsMu.Lock()
		e, ok := l.readVersionCache()[key]
		l.versionsMu.Unlock()
		if age := now.Sub(e.Checked); ok && age >= 0 && age < versionCacheTTL {
			return e.Version, nil
		}
	}
	v, err := look(ctx)
	if err != nil {
		return "", err
	}
	l.versionsMu.Lock()
	defer l.versionsMu.Unlock()
	m := l.readVersionCache()
	m[key] = cachedVersion{Version: v, Checked: now}
	data, _ := json.MarshalIndent(m, "", "  ")
	if err := writeFileAtomic(l.versionCachePath(), data, 0o644); err != nil {
		l.debugf("write %s: %v", l.versionCachePath(), err)
	}
	return v, nil
}

func (l *launcher) latestOf(ctx context.Context, path string, ch updateChannel, cached bool) (string, error) {
	key := path
	if ch == devChannel {
		key += "@" + ch.query()
	}
	if path == serverModule {
		return l.latest(ctx, key, cached, func(ctx context.Context) (string, error) {
			return l.latestServer(ctx, ch)
		})
	}
	return l.latest(ctx, key, cached, func(ctx context.Context) (string, error) {
		_, v, err := l.latestPlugin(ctx, path, ch)
		return v, err
	})
}

type outdatedItem struct{ path, current, latest string }

func (c *cli) outdatedItems(ctx context.Context, st state, cached bool) ([]outdatedItem, error) {
	var pinned []outdatedItem
	if st.srvDir == "" {
		pinned = append(pinned, outdatedItem{path: serverModule, current: st.cfg.Server})
	}
	for _, p := range st.plugins {
		if p.Dir == "" {
			pinned = append(pinned, outdatedItem{path: p.Path, current: p.Version})
		}
	}
	errs := make([]error, len(pinned))
	ch := st.cfg.updateChannel()
	var wg sync.WaitGroup
	for i := range pinned {
		wg.Go(func() { pinned[i].latest, errs[i] = c.l.latestOf(ctx, pinned[i].path, ch, cached) })
	}
	wg.Wait()
	var items []outdatedItem
	for i, it := range pinned {
		if errs[i] == nil && newer(it.current, it.latest) {
			items = append(items, it)
		}
	}
	return items, errors.Join(errs...)
}

func updateCheckOn(cfg config) bool {
	if off, err := strconv.ParseBool(os.Getenv("GOLEM_NO_UPDATE_CHECK")); err == nil && off {
		return false
	}
	return cfg.UpdateCheck == nil || *cfg.UpdateCheck
}

func (c *cli) startUpdateCheck(ctx context.Context, st state) func() []notice {
	if !updateCheckOn(st.cfg) {
		return func() []notice { return nil }
	}
	expiry := c.l.clock.After(updateCheckTimeout)
	ctx, cancel := context.WithCancel(ctx)
	expired := make(chan struct{})
	go func() {
		select {
		case <-expiry:
			close(expired)
			cancel()
		case <-ctx.Done():
		}
	}()
	// Read before the goroutine: a check cut short outlives the start.
	own, finished := ownVersion(), updateCheckDone
	done := make(chan []notice, 1)
	go func() {
		done <- c.updateNotices(ctx, st, own)
		finished()
	}()
	return func() []notice {
		defer cancel()
		select {
		case n := <-done:
			return n
		default:
		}
		select {
		case n := <-done:
			return n
		case <-expired:
			c.l.debugf("update check: no answer within %v", updateCheckTimeout)
			return nil
		}
	}
}

type notice struct {
	text string
	hint bool
}

func (n notice) String() string {
	if n.hint {
		return "  " + n.text
	}
	return "↑ " + n.text
}

func printNotices(u *ui.UI, ns []notice) {
	for _, n := range ns {
		if n.hint {
			u.Hint(n.text)
		} else {
			u.Update("%s", n.text)
		}
	}
}

func (c *cli) updateNotices(ctx context.Context, st state, own string) []notice {
	var launcherLatest string
	var wg sync.WaitGroup
	if own != "" {
		wg.Go(func() {
			v, err := c.l.latest(ctx, launcherKey, true, c.l.latestRelease)
			if err != nil {
				c.l.debugf("update check: %s: %v", launcherKey, err)
			}
			launcherLatest = v
		})
	}
	items, err := c.outdatedItems(ctx, st, true)
	wg.Wait()
	if err != nil {
		c.l.debugf("update check: %v", err)
	}
	if ctx.Err() != nil {
		return nil
	}
	var lines []notice
	for _, it := range items {
		name := it.path
		if name == serverModule {
			name = "golem"
		}
		lines = append(lines, notice{text: fmt.Sprintf("%s %s is out (you run %s)", name, it.latest, it.current)})
	}
	if launcherLatest != "" && newer(own, launcherLatest) {
		lines = append(lines, notice{text: fmt.Sprintf("%s %s is out (you run %s): https://%s/releases/latest", launcherKey, launcherLatest, own, serverModule)})
	}
	if len(items) > 0 {
		lines = append(lines, notice{text: "run `golem-launcher update` to update the server and plugins", hint: true})
	}
	return lines
}
