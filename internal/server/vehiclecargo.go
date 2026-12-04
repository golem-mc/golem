package server

import (
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// The vehicle's lock guards cargo slots and pending loot.
type vehicleCargo struct {
	slots   []protocol.ItemStack
	version uint64 // slot writes, guarded by the vehicle lock

	lootTable string
	lootSeed  int64
}

func newVehicleCargo(n int) vehicleCargo {
	if n == 0 {
		return vehicleCargo{}
	}
	return vehicleCargo{slots: make([]protocol.ItemStack, n)}
}

func (v *vehicleCargo) putTag(tag nbt.CompoundTag) {
	if v.lootTable != "" {
		tag.Set("LootTable", nbt.String(v.lootTable))
		if v.lootSeed != 0 {
			tag.Set("LootTableSeed", nbt.Long(v.lootSeed))
		}
		return
	}
	registry.PutSlottedItems(tag, v.slots, len(v.slots) > 0)
}

func readVehicleCargo(compound nbt.Compound, n int) vehicleCargo {
	v := newVehicleCargo(n)
	if n == 0 {
		return v
	}
	if table, ok := nbt.Get[nbt.String](compound, "LootTable"); ok && table != "" {
		v.lootTable = string(table)
		if !strings.Contains(v.lootTable, ":") {
			v.lootTable = "minecraft:" + v.lootTable
		}
		v.lootSeed, _ = nbt.LongValue(compound["LootTableSeed"])
		return v
	}
	registry.LoadSlottedItems(compound, v.slots)
	return v
}

func (s *Server) unpackVehicleLoot(w *world.World, x, y, z float64, v *vehicleCargo, opener lootOpener) string {
	table := v.lootTable
	if table == "" || v.slots == nil {
		return ""
	}
	if !s.fillContainerLoot(w, rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z), table, v.lootSeed, v.slots, opener) {
		return ""
	}
	v.version++
	v.lootTable, v.lootSeed = "", 0
	return table
}
