package world

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

type ContainerStamp struct {
	chunk *loadedChunk
	gen   uint64
}

func (w *World) ContainerStamp(x, z int32) ContainerStamp {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	l := w.nearAt(pos)
	if l == nil {
		w.mu.RLock()
		l = w.chunks[pos]
		w.mu.RUnlock()
	}
	if l == nil {
		return ContainerStamp{}
	}
	return ContainerStamp{chunk: l, gen: l.containerGen.Load()}
}

func (b *BlockEntity) InventoryVersion() uint64 { return b.inventoryVersion.Load() }

type HopperTargets struct {
	Push, Pull  HopperTargetCache
	SelfStamp   ContainerStamp
	SelfState   uint16
	FullKnown   bool
	FullVersion uint64
	Full        bool
}

type HopperTargetCache struct {
	Known             bool
	Tags              uint64
	Position          [3]int32
	Stamp             ContainerStamp
	Partner           [2]int32
	PartnerStamp      ContainerStamp
	WatchPartnerChunk bool
	Entities          [2]*BlockEntity
	// Pair is immutable once published.
	Pair         *[2]*BlockEntity
	SpecialBlock registry.Block
	MouthBlocked bool
	Failed       bool
	SelfVersion  uint64
	Versions     [2]uint64
	VehicleSlots *protocol.ItemStack
}

// The caller holds b's lock and has set HopperTargets.
func (b *BlockEntity) HopperFull() bool {
	if b.FilledSlots() != 0x1f {
		return false
	}
	c := b.HopperTargets
	if v := b.InventoryVersion(); !c.FullKnown || c.FullVersion != v {
		c.FullKnown, c.FullVersion, c.Full = true, v, slotsFull(b.Slots)
	}
	return c.Full
}

func slotsFull(slots []protocol.ItemStack) bool {
	for i := range slots {
		if slots[i].Count <= 0 || slots[i].Count != registry.StackMaxStackSizePtr(&slots[i]) {
			return false
		}
	}
	return true
}
