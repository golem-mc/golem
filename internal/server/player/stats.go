package player

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type Stat struct {
	Type registry.StatType
	Key  int32
}

func Custom(key registry.CustomStat) Stat {
	return Stat{Type: registry.StatTypeCustom, Key: int32(key)}
}

func StatNamed(statType, key string) (Stat, bool) {
	typeID, keyID, ok := registry.StatID(statType, key)
	return Stat{Type: registry.StatType(typeID), Key: keyID}, ok
}

func (s Stat) Names() (statType, key string, ok bool) {
	return registry.StatName(int32(s.Type), s.Key)
}

const (
	statPlayOneMinute   = "minecraft:play_one_minute"
	playTimeRenameFixed = 2710
)

type Stats struct {
	mu     sync.Mutex
	values map[Stat]int32
	dirty  map[Stat]struct{}
}

func NewStats() *Stats {
	return &Stats{values: map[Stat]int32{}, dirty: map[Stat]struct{}{}}
}

func (s *Stats) Award(stat Stat, n int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[stat] = int32(min(int64(s.values[stat])+int64(n), math.MaxInt32))
	s.dirty[stat] = struct{}{}
}

func (s *Stats) Reset(stat Stat) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[stat] = 0
	s.dirty[stat] = struct{}{}
}

func (s *Stats) Value(stat Stat) int32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values[stat]
}

func (s *Stats) MarkAllDirty() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for stat := range s.values {
		s.dirty[stat] = struct{}{}
	}
}

func (s *Stats) TakeDirty() map[Stat]int32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[Stat]int32, len(s.dirty))
	for stat := range s.dirty {
		out[stat] = s.values[stat]
	}
	clear(s.dirty)
	return out
}

type statsFile struct {
	Stats       map[string]map[string]int32 `json:"stats"`
	DataVersion int32                       `json:"DataVersion"`
}

func (s *Stats) Encode(dataVersion int32) ([]byte, error) {
	file := statsFile{Stats: map[string]map[string]int32{}, DataVersion: dataVersion}
	s.mu.Lock()
	for stat, n := range s.values {
		typ, key, ok := stat.Names()
		if !ok {
			continue
		}
		group := file.Stats[typ]
		if group == nil {
			group = map[string]int32{}
			file.Stats[typ] = group
		}
		group[key] = n
	}
	s.mu.Unlock()
	return json.MarshalIndent(file, "", "  ")
}

func ParseStats(data []byte) (*Stats, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	version := int32(1343)
	if raw, ok := root["DataVersion"]; ok {
		var v float64
		if json.Unmarshal(raw, &v) == nil {
			version = int32(v)
		}
	}
	s := NewStats()
	var groups map[string]map[string]json.RawMessage
	if raw, ok := root["stats"]; ok {
		if err := json.Unmarshal(raw, &groups); err != nil {
			return s, nil
		}
	}
	for typ, group := range groups {
		for _, renamed := range []bool{true, false} {
			for old, raw := range group {
				key := renameStatKey(typ, old, version)
				if (key != old) != renamed {
					continue
				}
				if typ == registry.StatCustom && key == statPlayOneMinute && version < playTimeRenameFixed {
					key = registry.CustomStatPlayTime.Name()
				}
				stat, ok := StatNamed(typ, key)
				if !ok {
					continue
				}
				var n float64
				if json.Unmarshal(raw, &n) != nil {
					continue
				}
				s.values[stat] = int32(max(min(n, math.MaxInt32), math.MinInt32))
			}
		}
	}
	return s, nil
}

func LoadStats(path string) (*Stats, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return NewStats(), nil
	}
	if err != nil {
		return NewStats(), err
	}
	s, err := ParseStats(data)
	if err != nil {
		return NewStats(), fmt.Errorf("parse %s: %w", path, err)
	}
	return s, nil
}

func (s *Stats) Save(path string, dataVersion int32) error {
	data, err := s.Encode(dataVersion)
	if err != nil {
		return err
	}
	return WriteStatsFile(path, data)
}

func WriteStatsFile(path string, data []byte) error {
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

func renameStatKey(typ, key string, version int32) string {
	switch typ {
	case "minecraft:mined":
		return world.RenameOldBlock(key, version)
	case "minecraft:crafted", "minecraft:used", "minecraft:broken", "minecraft:picked_up", "minecraft:dropped":
		return world.RenameOldItem(key, version)
	case "minecraft:killed", "minecraft:killed_by":
		return world.RenameOldEntity(key, version)
	}
	return key
}
