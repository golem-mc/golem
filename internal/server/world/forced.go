package world

import (
	"cmp"
	"errors"
	"log/slog"
	"slices"

	"github.com/golem-mc/golem/nbt"
)

const chunkTicketsFile = "data/minecraft/chunk_tickets.dat"

const (
	forcedTicketType   = "minecraft:forced"
	forcedTicketLevel  = 31
	MaxForceLoadChunks = 256
)

const forcedReach = 2

type forcedChunks struct {
	set    map[ChunkPos]struct{}
	others []nbt.Tag
	dirty  bool
}

func (w *World) loadForcedChunks() {
	w.forced = &forcedChunks{set: map[ChunkPos]struct{}{}}
	data, version, err := readSavedDataVersion(w.storage, chunkTicketsFile, MaxSavedData, false)
	switch {
	case errors.Is(err, errNoSavedData):
		return
	case err != nil:
		slog.Warn("could not read the chunk tickets", "dimension", w.dimName, "error", err)
		return
	}
	upgradeForcedTickets(data, version)
	list, _ := nbt.Get[nbt.List](data, "tickets")
	for _, tag := range list.Items {
		entry, ok := tag.(nbt.Compound)
		if !ok {
			continue
		}
		typ, _ := nbt.Get[nbt.String](entry, "type")
		cpos, ok := ticketPos(entry["chunk_pos"])
		if typ != forcedTicketType || !ok {
			if pos, isLong := entry["chunk_pos"].(nbt.Long); isLong {
				entry["chunk_pos"] = nbt.IntArray{int32(uint64(pos) & 0xFFFFFFFF), int32(uint64(pos) >> 32)}
			}
			w.forced.others = append(w.forced.others, entry)
			continue
		}
		w.forced.set[cpos] = struct{}{}
	}
}

func upgradeForcedTickets(data nbt.Compound, version int32) {
	if version >= 4297 {
		return
	}
	forced, ok := data["Forced"].(nbt.LongArray)
	if !ok {
		return
	}
	tickets := nbt.List{Elem: nbt.TypeCompound}
	if old, ok := data["tickets"].(nbt.List); ok {
		tickets = old
	}
	for _, packed := range forced {
		tickets.Items = append(tickets.Items, nbt.Compound{
			"type": nbt.String(forcedTicketType), "level": nbt.Int(forcedTicketLevel),
			"ticks_left": nbt.Long(0), "chunk_pos": nbt.Long(packed),
		})
	}
	data["tickets"] = tickets
	delete(data, "Forced")
}

func ticketPos(tag nbt.Tag) (ChunkPos, bool) {
	switch v := tag.(type) {
	case nbt.IntArray:
		if len(v) != 2 {
			return ChunkPos{}, false
		}
		return ChunkPos{X: v[0], Z: v[1]}, true
	case nbt.Long:
		return ChunkPos{X: int32(uint64(v) & 0xFFFFFFFF), Z: int32(uint64(v) >> 32)}, true
	}
	return ChunkPos{}, false
}

func forcedFootprint(pos ChunkPos) []ChunkPos {
	out := make([]ChunkPos, 0, (2*forcedReach+1)*(2*forcedReach+1))
	for dz := -forcedReach; dz <= forcedReach; dz++ {
		for dx := -forcedReach; dx <= forcedReach; dx++ {
			out = append(out, ChunkPos{X: pos.X + int32(dx), Z: pos.Z + int32(dz)})
		}
	}
	return out
}

func (w *World) HoldForcedChunks() int {
	var held []ChunkPos
	distinct := map[ChunkPos]struct{}{}
	for _, pos := range w.ForcedChunks() {
		for _, c := range forcedFootprint(pos) {
			held = append(held, c)
			distinct[c] = struct{}{}
		}
	}
	for range w.AcquireMany(held) {
	}
	return len(distinct)
}

func (w *World) SetChunkForced(pos ChunkPos, forced bool) bool {
	w.mu.Lock()
	_, was := w.forced.set[pos]
	if was == forced {
		w.mu.Unlock()
		return false
	}
	if forced {
		w.forced.set[pos] = struct{}{}
	} else {
		delete(w.forced.set, pos)
	}
	w.forced.dirty = true
	w.forcedGen.Add(1)
	w.mu.Unlock()
	if forced {
		for range w.AcquireMany(forcedFootprint(pos)) {
		}
	} else {
		for _, c := range forcedFootprint(pos) {
			w.Release(c)
		}
	}
	return true
}

func (w *World) ForcedChunks() []ChunkPos {
	w.mu.RLock()
	out := make([]ChunkPos, 0, len(w.forced.set))
	for pos := range w.forced.set {
		out = append(out, pos)
	}
	w.mu.RUnlock()
	slices.SortFunc(out, func(a, b ChunkPos) int {
		if c := cmp.Compare(a.Z, b.Z); c != 0 {
			return c
		}
		return cmp.Compare(uint32(a.X), uint32(b.X))
	})
	return out
}

func (w *World) AnyChunkForced() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return len(w.forced.set) > 0
}

func (w *World) ChunkForced(pos ChunkPos) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	_, ok := w.forced.set[pos]
	return ok
}

func (w *World) saveForcedChunks() {
	w.mu.Lock()
	if !w.forced.dirty {
		w.mu.Unlock()
		return
	}
	w.forced.dirty = false
	w.mu.Unlock()
	items := slices.Clone(w.forced.others)
	for _, pos := range w.ForcedChunks() {
		items = append(items, nbt.Compound{
			"chunk_pos": nbt.IntArray{pos.X, pos.Z},
			"type":      nbt.String(forcedTicketType),
			"level":     nbt.Int(forcedTicketLevel),
		})
	}
	data := nbt.Compound{"tickets": nbt.List{Elem: nbt.TypeCompound, Items: items}}
	if err := writeSavedData(w.storage, chunkTicketsFile, data); err != nil {
		slog.Error("could not save the chunk tickets", "dimension", w.dimName, "error", err)
		w.mu.Lock()
		w.forced.dirty = true
		w.mu.Unlock()
	}
}
