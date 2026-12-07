package protocol

import (
	"maps"
	"slices"

	"github.com/golem-mc/golem/nbt"
)

const (
	MapPostProcessingLock  = 0
	MapPostProcessingScale = 1
)

func (s *ItemStack) SetMapPostProcessing(op int32) {
	s.setRaw(DataComponentMapPostProcessing, func(value *Buffer) {
		value.PutVarInt(op)
	})
}

func (s *ItemStack) RemoveMapPostProcessing() {
	s.dropRaw(DataComponentMapPostProcessing)
}

func (s ItemStack) MapPostProcessingOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentMapPostProcessing)
	if !ok {
		return 0, false
	}
	op := r.ReadVarInt()
	return op, r.Err() == nil && r.Remaining() == 0
}

func readMapPostProcessing(r *Reader) bool {
	r.ReadVarInt()
	return r.Err() == nil
}

func readMapID(r *Reader) bool {
	r.ReadVarInt()
	return r.Err() == nil
}

func (s *ItemStack) SetMapID(id int32) {
	s.setRaw(DataComponentMapID, func(value *Buffer) {
		value.PutVarInt(id)
	})
}

func (s ItemStack) MapIDOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentMapID)
	if !ok {
		return 0, false
	}
	id := r.ReadVarInt()
	if r.Err() != nil || r.Remaining() != 0 {
		return 0, false
	}
	return id, true
}

type MapDecoration struct {
	Type     string
	X, Z     float64
	Rotation float32
}

var ResolveMapDecorationType func(string) (string, bool)

func mapDecorationsTag(entries map[string]MapDecoration, keys []string) *nbt.OrderedCompound {
	out := nbt.NewOrderedCompound(len(entries))
	for _, key := range keys {
		d := entries[key]
		entry := nbt.NewOrderedCompound(4)
		entry.Set("type", nbt.String(d.Type))
		entry.Set("x", nbt.Double(d.X))
		entry.Set("z", nbt.Double(d.Z))
		entry.Set("rotation", nbt.Float(d.Rotation))
		out.Set(key, entry)
	}
	return out
}

func MapDecorationsOf(value nbt.Tag) (map[string]MapDecoration, bool) {
	entries, ok := nbt.CompoundView(value)
	if !ok {
		return nil, false
	}
	decorations := make(map[string]MapDecoration, len(entries))
	for key, entry := range entries {
		d, ok := nbt.CompoundView(entry)
		if !ok {
			return nil, false
		}
		name, ok := nbt.Get[nbt.String](d, "type")
		if !ok || ResolveMapDecorationType == nil {
			return nil, false
		}
		qualified, ok := ResolveMapDecorationType(string(name))
		if !ok {
			return nil, false
		}
		_, xok := nbt.FloatField(d, "x")
		_, zok := nbt.FloatField(d, "z")
		rot, rok := nbt.FloatField(d, "rotation")
		if !xok || !zok || !rok {
			return nil, false
		}
		decorations[key] = MapDecoration{Type: qualified, X: nbt.DoubleFieldOr(d, "x", 0), Z: nbt.DoubleFieldOr(d, "z", 0), Rotation: rot}
	}
	return decorations, true
}

func (s *ItemStack) SetMapDecorations(value nbt.Tag) bool {
	entries, ok := MapDecorationsOf(value)
	if !ok {
		return false
	}
	tag, _ := value.(nbt.CompoundTag)
	s.MapDecorations = entries
	s.kept &^= keptMapDecorations
	s.mapDecorationOrder = nbt.HashOrderedKeys(tag)
	s.clearRemoval(DataComponentMapDecorations)
	s.NotePatch(DataComponentMapDecorations)
	return true
}

func (s ItemStack) MapDecorationsTag() *nbt.OrderedCompound {
	return mapDecorationsTag(s.MapDecorations, s.mapDecorationKeys())
}

func (s ItemStack) mapDecorationKeys() []string {
	keys := make([]string, 0, len(s.MapDecorations))
	for _, key := range s.mapDecorationOrder {
		if _, present := s.MapDecorations[key]; present {
			keys = append(keys, key)
		}
	}
	if len(keys) == len(s.MapDecorations) {
		return keys
	}
	for _, key := range slices.Sorted(maps.Keys(s.MapDecorations)) {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

func (s *ItemStack) SetMapDecoration(key string, value MapDecoration) {
	keys := s.mapDecorationKeys()
	if _, present := s.MapDecorations[key]; !present {
		keys = append(keys, key)
	}
	entries := make(map[string]MapDecoration, len(s.MapDecorations)+1)
	maps.Copy(entries, s.MapDecorations)
	entries[key] = value
	s.MapDecorations, s.mapDecorationOrder = entries, keys
	s.clearRemoval(DataComponentMapDecorations)
	s.NotePatch(DataComponentMapDecorations)
}
