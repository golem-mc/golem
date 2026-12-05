package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type queryAnswer struct {
	version string
	err     error
}

func (l *launcher) queryModule(ctx context.Context, q string) (string, error) {
	l.queriesMu.Lock()
	a, ok := l.queries[q]
	l.queriesMu.Unlock()
	if ok {
		return a.version, a.err
	}
	v, err := l.askModule(ctx, q)
	if ctx.Err() == nil {
		l.queriesMu.Lock()
		if l.queries == nil {
			l.queries = map[string]queryAnswer{}
		}
		l.queries[q] = queryAnswer{v, err}
		l.queriesMu.Unlock()
	}
	return v, err
}

func (l *launcher) askModule(ctx context.Context, q string) (string, error) {
	if v, ok, err := l.githubHead(ctx, q); ok {
		return v, err
	}
	gobin, err := l.goCommand(ctx)
	if err != nil {
		return "", err
	}
	g := &goRun{ctx: ctx, bin: gobin, toolchain: "local", dir: os.TempDir()}
	out, err := g.run("list", "-m", "-json", q)
	if err != nil {
		if ge, ok := errors.AsType[*goError](err); ok {
			if msg := strings.TrimSpace(ge.stderr); msg != "" {
				return "", fmt.Errorf("go %s: %w: %s", strings.Join(ge.args, " "), ge.err, msg)
			}
		}
		return "", err
	}
	var m struct{ Version string }
	if err := json.Unmarshal([]byte(out), &m); err != nil || m.Version == "" {
		return "", fmt.Errorf("resolve %s: go answered no version", q)
	}
	return m.Version, nil
}

func (l *launcher) pluginModule(ctx context.Context, path, v string) (mod, version string, err error) {
	var mods []string
	for m := path; ; m = m[:strings.LastIndex(m, "/")] {
		mods = append(mods, m)
		if !strings.Contains(m, "/") {
			break
		}
	}
	type answer struct {
		version string
		err     error
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make([]chan answer, len(mods))
	for i, m := range mods {
		done[i] = make(chan answer, 1)
		go func() {
			ver, err := l.queryModule(ctx, m+"@"+v)
			done[i] <- answer{ver, err}
		}()
	}
	var first error
	for i, m := range mods {
		a := <-done[i]
		if a.err == nil {
			return m, a.version, nil
		}
		if first == nil {
			first = a.err
		}
	}
	return "", "", fmt.Errorf("%s@%s: no module provides it: %w", path, v, first)
}

func (ch updateChannel) query() string {
	if ch == devChannel {
		return "HEAD"
	}
	return "latest"
}

var latestServerOverride func(ctx context.Context) (string, error)

func (l *launcher) latestServer(ctx context.Context, ch updateChannel) (string, error) {
	if ch == devChannel {
		return l.queryModule(ctx, serverModule+"@"+ch.query())
	}
	if latestServerOverride != nil {
		return latestServerOverride(ctx)
	}
	v, err := l.latestRelease(ctx)
	if err == nil && isPinned(v) {
		return v, nil
	}
	if err != nil && !strings.Contains(err.Error(), "no release yet") {
		return "", err
	}
	return l.queryModule(ctx, serverModule+"@latest")
}

func (l *launcher) latestPlugin(ctx context.Context, path string, ch updateChannel) (mod, latest string, err error) {
	return l.pluginModule(ctx, path, ch.query())
}

func (l *launcher) pin(ctx context.Context, path, v string) (string, error) {
	if isPinned(v) {
		return v, nil
	}
	var got string
	err := l.step("resolving "+path+"@"+v, func() (err error) {
		_, got, err = l.pluginModule(ctx, path, v)
		return err
	})
	if err != nil {
		return "", err
	}
	if !isPinned(got) {
		return "", errors.New("go resolved " + path + "@" + v + " to " + got + ", which is not a version")
	}
	return got, nil
}
