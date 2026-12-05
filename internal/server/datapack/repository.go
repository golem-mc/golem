package datapack

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
)

type Source int

const (
	SourceBuiltIn Source = iota
	SourceFeature
	SourceWorld
)

type Pack struct {
	ID             string
	Source         Source
	Title          string
	TitleKey       bool
	Description    json.RawMessage
	DescriptionKey bool
	Flags          []string
	Dir            string
}

var bundled = []Pack{
	{ID: "minecart_improvements", Source: SourceFeature, Title: "dataPack.minecart_improvements.name", TitleKey: true,
		Description: json.RawMessage(`"dataPack.minecart_improvements.description"`), DescriptionKey: true,
		Flags: []string{"minecraft:minecart_improvements"}},
	{ID: "redstone_experiments", Source: SourceFeature, Title: "dataPack.redstone_experiments.name", TitleKey: true,
		Description: json.RawMessage(`"dataPack.redstone_experiments.description"`), DescriptionKey: true,
		Flags: []string{"minecraft:redstone_experiments"}},
	{ID: "trade_rebalance", Source: SourceFeature, Title: "dataPack.trade_rebalance.name", TitleKey: true,
		Description: json.RawMessage(`"dataPack.trade_rebalance.description"`), DescriptionKey: true,
		Flags: []string{"minecraft:trade_rebalance"}},
	{ID: "vanilla", Source: SourceBuiltIn, Title: "dataPack.vanilla.name", TitleKey: true,
		Description: json.RawMessage(`"dataPack.vanilla.description"`), DescriptionKey: true},
}

type Repository struct {
	worldDir  string
	skip      func(file string, err error)
	mu        sync.RWMutex
	available []Pack
	selected  []string
}

func Open(worldDir string, enabled, disabled []string, skip func(file string, err error)) (*Repository, error) {
	r, err := OpenOnly(worldDir, enabled, skip)
	if err != nil {
		return nil, err
	}
	selected := r.selected
	for _, p := range r.available {
		if p.Source == SourceFeature || slices.Contains(disabled, p.ID) || slices.Contains(selected, p.ID) {
			continue
		}
		selected = append(selected, p.ID)
	}
	if len(selected) == 0 {
		selected = []string{"vanilla"}
	}
	r.selected = selected
	return r, nil
}

func OpenOnly(worldDir string, ids []string, skip func(file string, err error)) (*Repository, error) {
	r := &Repository{worldDir: worldDir, skip: skip}
	if err := r.scan(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, ok := r.packLocked(id); ok && !slices.Contains(r.selected, id) {
			r.selected = append(r.selected, id)
		}
	}
	return r, nil
}

func (r *Repository) scan() error {
	dirs, err := folderPacks(r.worldDir, r.skip)
	if err != nil {
		return err
	}
	available := slices.Clone(bundled)
	for _, dir := range dirs {
		name := filepath.Base(dir)
		available = append(available, Pack{
			ID: "file/" + name, Source: SourceWorld, Title: name, Dir: dir,
			Description: readDescription(dir),
		})
	}
	slices.SortFunc(available, func(a, b Pack) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	r.available = available
	return nil
}

func readDescription(dir string) json.RawMessage {
	fsys, err := packFS(dir)
	if err != nil {
		return json.RawMessage(`""`)
	}
	data, err := fs.ReadFile(fsys, "pack.mcmeta")
	if err != nil {
		return json.RawMessage(`""`)
	}
	var meta struct {
		Pack struct {
			Description json.RawMessage `json:"description"`
		} `json:"pack"`
	}
	if json.Unmarshal(data, &meta) != nil || len(meta.Pack.Description) == 0 {
		return json.RawMessage(`""`)
	}
	return meta.Pack.Description
}

func (r *Repository) Reload() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.scan(); err != nil {
		return err
	}
	r.selected = slices.DeleteFunc(r.selected, func(id string) bool {
		_, ok := r.packLocked(id)
		return !ok
	})
	return nil
}

func (r *Repository) Pack(id string) (Pack, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.packLocked(id)
}

func (r *Repository) packLocked(id string) (Pack, bool) {
	for _, p := range r.available {
		if p.ID == id {
			return p, true
		}
	}
	return Pack{}, false
}

func (r *Repository) Available() []Pack {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.available)
}

func (r *Repository) SelectedIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.selected)
}

func (r *Repository) Selected() []Pack {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.selectedLocked()
}

func (r *Repository) selectedLocked() []Pack {
	out := make([]Pack, 0, len(r.selected))
	for _, id := range r.selected {
		p, _ := r.packLocked(id)
		out = append(out, p)
	}
	return out
}

func (r *Repository) IsSelected(id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Contains(r.selected, id)
}

func (r *Repository) SetSelected(ids []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.selected = r.selected[:0:0]
	for _, id := range ids {
		if _, ok := r.packLocked(id); ok {
			r.selected = append(r.selected, id)
		}
	}
}

func (r *Repository) Config() (enabled, disabled []string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.available {
		if !slices.Contains(r.selected, p.ID) {
			disabled = append(disabled, p.ID)
		}
	}
	return slices.Clone(r.selected), disabled
}

func (r *Repository) Dirs() []string { return r.DirsOf(r.SelectedIDs()) }

func (r *Repository) DirsOf(ids []string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var dirs []string
	for _, id := range ids {
		if p, ok := r.packLocked(id); ok && p.Dir != "" {
			dirs = append(dirs, p.Dir)
		}
	}
	return dirs
}

func (r *Repository) Create(name string, description json.RawMessage) error {
	root := filepath.Join(r.worldDir, Dir)
	pack := filepath.Join(root, name)
	var minFormat any = PackFormat
	if PackMinorFormat != 0 {
		minFormat = []int{PackFormat, PackMinorFormat}
	}
	meta, err := json.MarshalIndent(struct {
		Pack packMeta `json:"pack"`
	}{packMeta{description, minFormat, PackFormat}}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode pack.mcmeta: %w", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(pack, 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(pack, "data"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(pack, "pack.mcmeta"), meta, 0o644)
}

const PackFormat = 121

const PackMinorFormat = 0

type packMeta struct {
	Description json.RawMessage `json:"description"`
	MinFormat   any             `json:"min_format"`
	MaxFormat   int             `json:"max_format"`
}

func (r *Repository) Exists(name string) bool {
	_, err := os.Lstat(filepath.Join(r.worldDir, Dir, name))
	return err == nil
}

var (
	strictSegment   = regexp.MustCompile(`^[-._a-z0-9]+$`)
	reservedWindows = regexp.MustCompile(`(?i)^(?:.*\.|(?:COM|CLOCK\$|CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\..*)?)$`)
)

func ValidName(name string) bool {
	return name != "." && name != ".." && strictSegment.MatchString(name)
}

func PortableName(name string) bool { return !reservedWindows.MatchString(name) }
