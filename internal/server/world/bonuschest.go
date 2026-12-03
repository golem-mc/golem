package world

import (
	"math/rand"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// bonusChestLootTable is the chest's loot table.
const bonusChestLootTable = "minecraft:chests/spawn_bonus_chest"

// PlaceBonusChest puts the bonus chest and its torches in the spawn's chunk and
// reports whether a column took it. The rng is the level random.
// vanilla: BonusChestFeature.place
func (w *World) PlaceBonusChest(rng *rand.Rand) bool {
	spawn := w.Spawn()
	pos := ChunkPos{X: spawn.X >> 4, Z: spawn.Z >> 4}
	w.Acquire(pos)
	defer w.Release(pos)
	// The neighbours must be loaded: a torch on a chunk-edge column reads its
	// support block from the next chunk, and an unloaded one reads as air.
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			if dx != 0 || dz != 0 {
				n := ChunkPos{X: pos.X + dx, Z: pos.Z + dz}
				w.Acquire(n)
				defer w.Release(n)
			}
		}
	}
	changes, extras, ok := w.placeConfiguredFeature(ConfiguredFeature{Key: "minecraft:bonus_chest"}, rng.Int63(), spawn.X, spawn.Y, spawn.Z, nil)
	if !ok {
		return false
	}
	for _, c := range changes {
		w.SetBlock(c.X, c.Y, c.Z, c.State)
	}
	for _, tag := range extras.BlockEntities {
		id, _ := nbt.Get[nbt.String](tag, "id")
		x, _ := nbt.IntField(tag, "x")
		y, _ := nbt.IntField(tag, "y")
		z, _ := nbt.IntField(tag, "z")
		w.SetBlockEntityTag(x, y, z, string(id), tag)
	}
	return true
}

// placeBonusChest puts a chest on the first column of the origin's chunk, in
// a shuffled order, whose top cell is empty or has no collision, with a torch
// on each side that can hold one.
// vanilla: BonusChestFeature.place
func (r *decorRegion) placeBonusChest(p [3]int32) bool {
	cx, cz := p[0]&^15, p[2]&^15
	// vanilla: Util.toShuffledList
	shuffled := func(lo int32) [16]int32 {
		var v [16]int32
		for i := range v {
			v[i] = lo + int32(i)
		}
		for i := len(v); i > 1; i-- {
			j := r.rng.NextIntN(int32(i))
			v[i-1], v[j] = v[j], v[i-1]
		}
		return v
	}
	xs, zs := shuffled(cx), shuffled(cz)
	torch := registry.BlockTorch.DefaultState()
	for _, x := range xs {
		for _, z := range zs {
			// vanilla: Heightmap.Types.MOTION_BLOCKING_NO_LEAVES
			y := r.heightAt(func(s uint16) bool { return noLeavesBlockingByState[s] }, x, z)
			if here := r.get(x, y, z); !r.src.isAir(here) && len(CollisionBoxes(here)) != 0 {
				continue
			}
			chest := registry.BlockChest.DefaultState()
			r.set(x, y, z, chest)
			r.placeBlockEntity(x, y, z, chest, nbt.Compound{
				"id": nbt.String(KindChest.Name()), "LootTable": nbt.String(bonusChestLootTable),
			})
			for _, d := range [4][2]int32{{0, -1}, {1, 0}, {0, 1}, {-1, 0}} {
				if tx, tz := x+d[0], z+d[1]; placementSurvives(r, torch, tx, y, tz) {
					r.set(tx, y, tz, torch)
				}
			}
			return true
		}
	}
	return false
}
