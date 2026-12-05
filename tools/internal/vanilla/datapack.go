package vanilla

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

func (r Ref) ServerJar() string {
	return filepath.Join(r.Dir, "versions", r.Version, "server-"+r.Version+".jar")
}

func (r Ref) Libraries() string {
	return filepath.Join(r.Dir, "libraries")
}

type DataPack struct {
	fs.FS
	closer io.Closer
}

func (d *DataPack) Close() error {
	if d.closer == nil {
		return nil
	}
	return d.closer.Close()
}

func (r Ref) DataPack() (*DataPack, error) {
	zr, err := zip.OpenReader(r.ServerJar())
	if err == nil {
		sub, err := fs.Sub(zr, "data")
		if err != nil {
			zr.Close()
			return nil, err
		}
		return &DataPack{FS: sub, closer: zr}, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	extracted := filepath.Join(r.Dir, "data-extract", "data")
	if _, statErr := os.Stat(extracted); statErr == nil {
		return &DataPack{FS: os.DirFS(extracted)}, nil
	}
	return nil, fmt.Errorf("%s is missing; run `mise run reference:setup` and `mise run reference:run` once so the server unpacks it", r.ServerJar())
}

func Files(fsys fs.FS, dir, suffix string) ([]string, error) {
	var out []string
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, suffix) {
			out = append(out, strings.TrimPrefix(p, dir+"/"))
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	slices.Sort(out)
	return out, err
}

func ReadJSON(fsys fs.FS, name string, v any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func Stem(name string) string {
	base := path.Base(name)
	return strings.TrimSuffix(base, path.Ext(base))
}
