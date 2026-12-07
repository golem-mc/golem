package world

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// VaultAt is a carried vault and the state its block is in.
type VaultAt struct {
	X, Y, Z int32
	// State is the block's vault_state.
	State string
	// Ominous is the block's ominous property.
	Ominous bool
	// Tag is the carried compound. It is never modified in place: a change
	// replaces it (see ReplaceCarried).
	Tag nbt.Compound
}

// AppendVaults appends the vaults the loaded chunks carry whose block is still a
// vault to dst. It walks only the chunks that carry a ticking block entity.
func (w *World) AppendVaults(dst []VaultAt) []VaultAt {
	w.mu.RLock()
	defer w.mu.RUnlock()
	for pos := range w.tickingChunks {
		c := w.chunks[pos].chunk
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
