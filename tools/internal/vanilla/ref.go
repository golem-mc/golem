package vanilla

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

const DefaultVersion = "26.3"

func VersionFromEnv() string {
	if v := os.Getenv("REFERENCE_VERSION"); v != "" {
		return v
	}
	return DefaultVersion
}

func RepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod above the working directory")
		}
		dir = parent
	}
}

type Ref struct {
	Dir     string
	Version string
}

func (r Ref) ReportPath(name string) string {
	return filepath.Join(r.Dir, "generated", "reports", name)
}

func (r Ref) readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is missing; run `mise run reference:setup` and `mise run reference:reports`", path)
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

type Entry struct {
	ProtocolID int `json:"protocol_id"`
}

type Registry struct {
	Entries Ordered[Entry] `json:"entries"`
}

type Registries map[string]Registry

func (r Ref) Registries() (Registries, error) {
	var rs Registries
	if err := r.readJSON(r.ReportPath("registries.json"), &rs); err != nil {
		return nil, err
	}
	return rs, nil
}

func (rs Registries) NamesByID(registry string) ([]string, error) {
	reg, ok := rs[registry]
	if !ok {
		return nil, fmt.Errorf("the registries report has no %s", registry)
	}
	names := slices.Clone(reg.Entries.Keys())
	slices.SortStableFunc(names, func(a, b string) int {
		ea, _ := reg.Entries.Get(a)
		eb, _ := reg.Entries.Get(b)
		return ea.ProtocolID - eb.ProtocolID
	})
	for want, name := range names {
		if e, _ := reg.Entries.Get(name); e.ProtocolID != want {
			return nil, fmt.Errorf("%s IDs are not contiguous: %s is %d, expected %d", registry, name, e.ProtocolID, want)
		}
	}
	return names, nil
}

type BlockState struct {
	ID         int               `json:"id"`
	Default    bool              `json:"default"`
	Properties map[string]string `json:"properties"`
}

type BlockDefinition struct {
	Type     string  `json:"type"`
	Concrete *string `json:"concrete"`
}

type Block struct {
	Definition BlockDefinition            `json:"definition"`
	Properties map[string]json.RawMessage `json:"properties"`
	States     []BlockState               `json:"states"`
}

type Blocks = Ordered[Block]

func (r Ref) Blocks() (Blocks, error) {
	var bs Blocks
	if err := r.readJSON(r.ReportPath("blocks.json"), &bs); err != nil {
		return Blocks{}, err
	}
	return bs, nil
}
