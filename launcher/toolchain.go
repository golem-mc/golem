package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
	"golang.org/x/mod/sumdb"
	"golang.org/x/mod/sumdb/dirhash"
	modzip "golang.org/x/mod/zip"
)

const sumGolangOrg = "sum.golang.org+033de0ae+Ac4zctda0e5eza+HJyk9SxEdh+s3Ux18htTTAD8OuAn8"

var goRelease = regexp.MustCompile(`^go1\.\d+\.\d+$`)

func (l *launcher) goCommand(ctx context.Context) (string, error) {
	if path, err := exec.LookPath("go"); err == nil {
		out, err := exec.CommandContext(ctx, path, "env", "GOVERSION").Output()
		if v := strings.TrimSpace(string(out)); err == nil && goRelease.MatchString(v) &&
			semver.Compare("v"+strings.TrimPrefix(v, "go"), "v1.21.0") >= 0 {
			return path, nil
		}
	}
	v := runtime.Version()
	if !goRelease.MatchString(v) {
		return "", fmt.Errorf("no go command on the PATH, and this launcher was built by %s, not a Go release, so it cannot fetch one", v)
	}
	return l.toolchain(ctx, v)
}

func (l *launcher) toolchain(ctx context.Context, v string) (string, error) {
	m := module.Version{Path: "golang.org/toolchain", Version: "v0.0.1-" + v + "." + runtime.GOOS + "-" + runtime.GOARCH}
	dir := filepath.Join(l.cache, "toolchains", toolchainName(v))
	gobin := filepath.Join(dir, "bin", exe("go"))
	if _, err := os.Stat(gobin); err == nil {
		return gobin, nil
	}
	l.toolchainMu.Lock()
	defer l.toolchainMu.Unlock()
	if _, err := os.Stat(gobin); err == nil {
		return gobin, nil
	}
	escPath, _ := module.EscapePath(m.Path)
	escVer, _ := module.EscapeVersion(m.Version)
	data, err := l.get(ctx, goProxy()+"/"+escPath+"/@v/"+escVer+".zip", false, "Go toolchain "+v)
	if errors.Is(err, errNotFound) {
		return "", fmt.Errorf("no toolchain of Go %s for %s/%s", v, runtime.GOOS, runtime.GOARCH)
	}
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	zipFile := dir + ".zip"
	if err := os.WriteFile(zipFile, data, 0o644); err != nil {
		return "", err
	}
	defer os.Remove(zipFile)
	if err := l.step("checking the toolchain against sum.golang.org", func() error { return l.checkSum(m, zipFile) }); err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", dir, os.Getpid())
	defer os.RemoveAll(tmp)
	err = l.step("unpacking the toolchain", func() error {
		if err := modzip.Unzip(tmp, m, zipFile); err != nil {
			return err
		}
		if runtime.GOOS != "windows" {
			for _, d := range []struct{ dir, pattern string }{{"pkg/tool", ""}, {"lib", "*.sh"}, {"bin", ""}} {
				if err := allowExec(filepath.Join(tmp, d.dir), d.pattern); err != nil {
					return err
				}
			}
		}
		return os.Rename(tmp, dir)
	})
	if err != nil {
		return "", err
	}
	return gobin, nil
}

func (l *launcher) checkSum(m module.Version, zipFile string) error {
	ops := &sumOps{l: l, dir: filepath.Join(l.cache, "sumdb")}
	lines, err := sumdb.NewClient(ops).Lookup(m.Path, m.Version)
	if err != nil {
		return fmt.Errorf("look up %s in the checksum database: %w", m, err)
	}
	got, err := dirhash.HashZip(zipFile, dirhash.Hash1)
	if err != nil {
		return err
	}
	if slices.Contains(lines, m.Path+" "+m.Version+" "+got) {
		return nil
	}
	return fmt.Errorf("%s does not match the checksum database: SECURITY ERROR", m)
}

func allowExec(dir, pattern string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == dir {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() {
			return err
		}
		if ok, _ := filepath.Match(pattern, d.Name()); pattern != "" && !ok {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return os.Chmod(path, info.Mode()&0o777|0o111)
	})
}

func goProxy() string {
	first, _, _ := strings.Cut(os.Getenv("GOPROXY"), ",")
	first, _, _ = strings.Cut(first, "|")
	if strings.HasPrefix(first, "https://") || strings.HasPrefix(first, "http://") {
		return strings.TrimSuffix(first, "/")
	}
	return "https://proxy.golang.org"
}

func toolchainName(v ...string) string {
	rel := runtime.Version()
	if len(v) > 0 {
		rel = v[0]
	}
	return rel + "." + runtime.GOOS + "-" + runtime.GOARCH
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

type sumOps struct {
	l   *launcher
	dir string
	mu  sync.Mutex
}

func (o *sumOps) ReadRemote(path string) ([]byte, error) {
	return o.l.fetch(context.Background(), "https://sum.golang.org"+path, false)
}

func (o *sumOps) ReadConfig(file string) ([]byte, error) {
	if file == "key" {
		return []byte(sumGolangOrg), nil
	}
	data, err := os.ReadFile(filepath.Join(o.dir, "config", file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func (o *sumOps) WriteConfig(file string, old, new []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	cur, err := o.ReadConfig(file)
	if err != nil {
		return err
	}
	if !bytes.Equal(cur, old) {
		return sumdb.ErrWriteConflict
	}
	path := filepath.Join(o.dir, "config", file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, new, 0o644)
}

func (o *sumOps) ReadCache(file string) ([]byte, error) {
	return os.ReadFile(filepath.Join(o.dir, "cache", file))
}

func (o *sumOps) WriteCache(file string, data []byte) {
	path := filepath.Join(o.dir, "cache", file)
	if os.MkdirAll(filepath.Dir(path), 0o755) == nil {
		_ = os.WriteFile(path, data, 0o644)
	}
}

func (o *sumOps) Log(string) {}

func (o *sumOps) SecurityError(msg string) { o.l.ui.Warn("%s", msg) }
