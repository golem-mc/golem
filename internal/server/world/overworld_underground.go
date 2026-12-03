package world

import (
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

// placedDef is a placed feature's modifiers short of the biome filter, and the
// feature they feed.
type placedDef = struct {
	mods  []placementMod
	place func(*decorRegion, [3]int32)
}

// forestRock is the forest_rock feature's configuration.
var forestRock = blockBlobConfig{
	state: registry.BlockMossyCobblestone.DefaultState(),
	canPlace: func(r *decorRegion, p [3]int32) bool {
		return stateInTag(r.get(p[0], p[1], p[2]), registry.TagIDForestRockCanPlaceOn)
	},
}

// localDefs are the lakes' neighbours in the decoration steps: the monster
// rooms, the geodes, the forest rock.
func localDefs() map[string]placedDef {
	const top = worldMinY + worldHeight - 1
	room := func(count, lo, hi int32) placedDef {
		return placedDef{[]placementMod{countMod(count), inSquareMod, heightUniformMod(lo, hi)},
			(*decorRegion).monsterRoomAt}
	}
	return map[string]placedDef{
		"minecraft:monster_room":      room(10, 0, top),
		"minecraft:monster_room_deep": room(4, worldMinY+6, -1),
		"minecraft:amethyst_geode": {[]placementMod{
			rarityMod(24), inSquareMod, heightUniformMod(worldMinY+6, 30),
		}, func(r *decorRegion, p [3]int32) { r.placeGeode(p) }},
		"minecraft:blue_ice": {[]placementMod{
			countUniformMod(0, 19), inSquareMod, heightUniformMod(30, 61),
		}, func(r *decorRegion, p [3]int32) { r.placeBlueIce(p) }},
		"minecraft:forest_rock": {[]placementMod{
			countMod(2), inSquareMod, heightmapMotionBlockingMod,
		}, func(r *decorRegion, p [3]int32) { r.placeBlockBlob(p, &forestRock) }},
	}
}

func (r *decorRegion) monsterRoomAt(p [3]int32) { r.placeMonsterRoom(p) }

// placeBlueIce is BlueIceFeature: a blue ice core grown through the water and
// packed ice under the sea.
// vanilla: BlueIceFeature.place
func (r *decorRegion) placeBlueIce(p [3]int32) bool {
	if p[1] > decorSeaLevel(r)-1 {
		return false
	}
	water, packed, ice, blue := registry.BlockWater, registry.BlockPackedIce, registry.BlockIce, registry.BlockBlueIce
	is := func(x, y, z int32, b registry.Block) bool { return registry.BlockOf(r.get(x, y, z)) == b }
	x, y, z := p[0], p[1], p[2]
	if !is(x, y, z, water) && !is(x, y-1, z, water) {
		return false
	}
	// The six neighbours in Direction.values() order, DOWN skipped for the
	// packed ice test only.
	dirs := [6][3]int32{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}
	touches := func(x, y, z int32, b registry.Block, skipDown bool) bool {
		for i, d := range dirs {
			if (i > 0 || !skipDown) && is(x+d[0], y+d[1], z+d[2], b) {
				return true
			}
		}
		return false
	}
	if !touches(x, y, z, packed, true) {
		return false
	}
	blueState := blue.DefaultState()
	r.set(x, y, z, blueState)
	for range 200 {
		yOff := r.rng.NextIntN(5) - r.rng.NextIntN(6)
		xz := int32(3)
		if yOff < 2 {
			xz += yOff / 2
		}
		if xz < 1 {
			continue
		}
		px := x + r.rng.NextIntN(xz) - r.rng.NextIntN(xz)
		py := y + yOff
		pz := z + r.rng.NextIntN(xz) - r.rng.NextIntN(xz)
		if !r.isAir(px, py, pz) && !is(px, py, pz, water) && !is(px, py, pz, packed) && !is(px, py, pz, ice) {
			continue
		}
		if touches(px, py, pz, blue, false) {
			r.set(px, py, pz, blueState)
		}
	}
	return true
}

// decorSeaLevel is the sea level of the dimension a region decorates.
func decorSeaLevel(r *decorRegion) int32 {
	if s, ok := r.src.(interface{ SeaLevel() int32 }); ok {
		return s.SeaLevel()
	}
	return levelgen.OverworldSeaLevel
}
