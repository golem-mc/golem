package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

type config struct {
	Server                  string         `json:"server"`
	Plugins                 []string       `json:"plugins"`
	Channel                 *updateChannel `json:"channel,omitempty"`
	AllowDependencyUpgrades bool           `json:"allow-dependency-upgrades,omitempty"`
	UpdateCheck             *bool          `json:"updateCheck,omitempty"`
}

type updateChannel string

const (
	stableChannel updateChannel = "stable"
	devChannel    updateChannel = "dev"
)

func (ch updateChannel) valid() bool { return ch == stableChannel || ch == devChannel }

func (c config) updateChannel() updateChannel {
	if c.Channel == nil {
		return stableChannel
	}
	return *c.Channel
}

type pluginSpec struct {
	Path, Version, Dir string
	Module, ModDir     string
}

func (p pluginSpec) String() string {
	if p.Dir != "" {
		return p.Dir
	}
	return p.Path + "@" + p.Version
}

var commit = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

func isPinned(v string) bool {
	return semver.IsValid(v) && semver.Canonical(v) == strings.TrimSuffix(v, "+incompatible") || commit.MatchString(v)
}

func isLocalPath(s string) bool { return strings.HasPrefix(s, ".") || filepath.IsAbs(s) }

func (c config) serverDir(base string) (string, error) {
	if !isLocalPath(c.Server) {
		return "", nil
	}
	dir := c.Server
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(base, dir)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || modfile.ModulePath(data) != serverModule {
		return "", fmt.Errorf("server %s: not a %s checkout (no go.mod for that module)", c.Server, serverModule)
	}
	return dir, nil
}

func checkoutRoot(dir string) string {
	for {
		if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && modfile.ModulePath(data) == serverModule {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func defaultServer(dir string, latest func() (string, error)) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if root := checkoutRoot(abs); root != "" {
		rel, err := filepath.Rel(abs, root)
		if err != nil {
			return "", err
		}
		return filepath.ToSlash(rel), nil
	}
	if v := ownVersion(); v != "" {
		return v, nil
	}
	v, err := latest()
	if err != nil {
		return "", err
	}
	if !isPinned(v) {
		return "", fmt.Errorf("the latest release %q is not a version; put a commit or a local checkout in \"server\"", v)
	}
	return v, nil
}

func loadConfig(path string, latest func() (string, error)) (config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		server, err := defaultServer(filepath.Dir(path), latest)
		if err != nil {
			return config{}, fmt.Errorf("%s is missing and no server version could be chosen for it: %w", path, err)
		}
		cfg := config{Server: server, Plugins: []string{}}
		if err := writeConfig(path, cfg); err != nil {
			return config{}, err
		}
		return cfg, nil
	}
	if err != nil {
		return config{}, err
	}
	var cfg config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return config{}, fmt.Errorf("read %s: %w", path, err)
	}
	if !isLocalPath(cfg.Server) && !isPinned(cfg.Server) {
		return config{}, fmt.Errorf("%s: server %q is not a version: give a release tag (v1.2.3), a pseudo-version, a commit or a local checkout (./path)", path, cfg.Server)
	}
	if ch := cfg.updateChannel(); !ch.valid() {
		return config{}, fmt.Errorf("%s: unknown channel %q (want stable or dev)", path, ch)
	}
	return cfg, nil
}

func writeConfig(path string, cfg config) error {
	data, _ := json.MarshalIndent(cfg, "", "  ")
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func (c config) pluginSpecs(base string) ([]pluginSpec, error) {
	var specs []pluginSpec
	for _, s := range c.Plugins {
		var p pluginSpec
		if isLocalPath(s) {
			var err error
			if p, err = localPlugin(base, s); err != nil {
				return nil, err
			}
		} else {
			path, v, ok := strings.Cut(s, "@")
			if !ok || !isPinned(v) {
				return nil, fmt.Errorf("plugin %q: give an exact version, e.g. %s@v1.2.3 or a commit", s, path)
			}
			if err := module.CheckImportPath(path); err != nil {
				return nil, fmt.Errorf("plugin %q: %w", s, err)
			}
			p = pluginSpec{Path: path, Version: v}
		}
		if p.Module == serverModule || p.Path == serverModule || strings.HasPrefix(p.Path, serverModule+"/") {
			return nil, fmt.Errorf("plugin %s: the server itself is not a plugin", s)
		}
		for _, q := range specs {
			if q.Path == p.Path {
				return nil, fmt.Errorf("plugin %s is listed twice", p.Path)
			}
			if p.Module != "" && q.Module == p.Module && q.ModDir != p.ModDir {
				return nil, fmt.Errorf("plugins %s and %s: module %s is in both %s and %s", q.Dir, p.Dir, p.Module, q.ModDir, p.ModDir)
			}
			for _, lr := range [][2]pluginSpec{{q, p}, {p, q}} {
				l, r := lr[0], lr[1]
				if l.Module != "" && r.Module == "" && (r.Path == l.Module || strings.HasPrefix(r.Path, l.Module+"/")) {
					return nil, fmt.Errorf("plugins %s and %s: module %s is local in %s, so %s cannot be remote", q, p, l.Module, l.ModDir, r.Path)
				}
			}
		}
		specs = append(specs, p)
	}
	return specs, nil
}

func localPlugin(base, s string) (pluginSpec, error) {
	dir := s
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(base, dir)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return pluginSpec{}, err
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return pluginSpec{}, fmt.Errorf("plugin %s: not a directory", s)
	}
	for modDir := dir; ; {
		if data, err := os.ReadFile(filepath.Join(modDir, "go.mod")); err == nil {
			mod := modfile.ModulePath(data)
			if mod == "" {
				return pluginSpec{}, fmt.Errorf("plugin %s: %s has no module line", s, filepath.Join(modDir, "go.mod"))
			}
			rel, err := filepath.Rel(modDir, dir)
			if err != nil {
				return pluginSpec{}, err
			}
			path := mod
			if rel != "." {
				path += "/" + filepath.ToSlash(rel)
			}
			return pluginSpec{Path: path, Dir: dir, Module: mod, ModDir: modDir}, nil
		}
		parent := filepath.Dir(modDir)
		if parent == modDir {
			return pluginSpec{}, fmt.Errorf("plugin %s: no go.mod in it or above it", s)
		}
		modDir = parent
	}
}
