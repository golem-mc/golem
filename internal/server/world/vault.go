package world

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type VaultAt struct {
	X, Y, Z int32
	State   string
	Ominous bool
	Tag     nbt.Compound // Read-only view of chunk storage. Write through ReplaceCarried or SetCarriedField.
}

func (w *World) AppendVaults(dst []VaultAt, chunks []ChunkPos) []VaultAt {
	w.mu.RLock()
	defer w.mu.RUnlock()
	for _, pos := range chunks {
		loaded, ok := w.chunks[pos]
		if !ok {
			continue
		}
		c := loaded.chunk
		for _, e := range c.ticking {
			if e.kind != tickingVault {
				continue
			}
			state := c.BlockAt(e.x&0xF, e.y, e.z&0xF)
			if registry.BlockOf(state) != registry.BlockVault {
				continue
			}
			compound, _ := nbt.CompoundView(c.carriedBlockEntities.Items[e.i])
			dst = append(dst, VaultAt{
				X: e.x, Y: e.y, Z: e.z,
				State:   registry.StateValue(state, registry.PropVaultState),
				Ominous: registry.StateBool(state, registry.PropOminous),
				Tag:     compound,
			})
		}
	}
	return dst
}
