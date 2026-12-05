package advancement

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const timeLayout = "2006-01-02 15:04:05 -0700"

const dataVersionKey = "DataVersion"

type savedProgress struct {
	Criteria map[string]string `json:"criteria,omitempty"`
	Done     bool              `json:"done"`
}

func Parse(tree *Tree, data []byte) (*Progress, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return NewProgress(tree), err
	}
	p := NewProgress(tree)
	version := DefaultDataVersion
	if raw, ok := root[dataVersionKey]; ok {
		var v int
		if json.Unmarshal(raw, &v) == nil {
			version = v
		}
	}
	current := make(map[string]json.RawMessage, len(root))
	for id, raw := range root {
		if id == dataVersionKey {
			continue
		}
		if to := RenameAdvancementID(id, version); to != id {
			if _, held := root[to]; held {
				continue
			}
			id = to
		}
		current[id] = raw
	}
	for id, raw := range current {
		n := tree.Get(id)
		if n == nil {
			if p.unknown == nil {
				p.unknown = map[string][]byte{}
			}
			p.unknown[id] = raw
			continue
		}
		var saved savedProgress
		if json.Unmarshal(raw, &saved) != nil {
			continue
		}
		for _, renamed := range []bool{true, false} {
			for old, when := range saved.Criteria {
				name := RenameCriterion(id, old, version)
				if (name != old) != renamed {
					continue
				}
				at, err := time.Parse(timeLayout, when)
				if err != nil || !hasCriterion(n, name) {
					continue
				}
				if p.obtained[n.index] == nil {
					p.obtained[n.index] = map[string]time.Time{}
				}
				p.obtained[n.index][name] = at
			}
		}
		p.changed[n] = struct{}{}
		p.rootsToUpdate[n.Root()] = struct{}{}
	}
	return p, nil
}

func Load(tree *Tree, path string) (*Progress, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return NewProgress(tree), nil
	}
	if err != nil {
		return NewProgress(tree), err
	}
	p, err := Parse(tree, data)
	if err != nil {
		return p, fmt.Errorf("parse %s: %w", path, err)
	}
	return p, nil
}

func (p *Progress) Reload(tree *Tree) {
	data, err := p.Encode(0)
	if err != nil {
		return
	}
	fresh, err := Parse(tree, data)
	if err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tree, p.obtained, p.visible = fresh.tree, fresh.obtained, fresh.visible
	p.changed, p.rootsToUpdate, p.unknown = fresh.changed, fresh.rootsToUpdate, fresh.unknown
	p.first, p.selectedTab = true, nil
}

func (p *Progress) Tree() *Tree {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tree
}

func (p *Progress) Encode(dataVersion int32) ([]byte, error) {
	p.mu.Lock()
	entries := make(map[string]json.RawMessage, len(p.unknown))
	for id, raw := range p.unknown {
		entries[id] = raw
	}
	for _, n := range p.tree.nodes {
		got := p.obtained[n.index]
		if len(got) == 0 {
			continue
		}
		saved := savedProgress{Criteria: map[string]string{}, Done: p.isDone(n)}
		for name, at := range got {
			saved.Criteria[name] = at.Format(timeLayout)
		}
		raw, err := json.Marshal(saved)
		if err != nil {
			p.mu.Unlock()
			return nil, err
		}
		entries[n.ID] = raw
	}
	p.mu.Unlock()

	ids := make([]string, 0, len(entries))
	for id := range entries {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var b bytes.Buffer
	b.WriteString("{\n")
	for _, id := range ids {
		key, _ := json.Marshal(id)
		var value bytes.Buffer
		if err := json.Indent(&value, entries[id], "  ", "  "); err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "  %s: %s,\n", key, value.Bytes())
	}
	fmt.Fprintf(&b, "  %q: %d\n}", dataVersionKey, dataVersion)
	return b.Bytes(), nil
}

func (p *Progress) Save(path string, dataVersion int32) error {
	data, err := p.Encode(dataVersion)
	if err != nil {
		return err
	}
	return WriteFile(path, data)
}

func WriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temp := path + ".tmp"
	file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync %s: %w", temp, err)
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temp, path)
}
