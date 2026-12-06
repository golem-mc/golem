package entity

import (
	"maps"
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type SpawnerHost interface {
	World() SpawnWorld
	Rand() *rand.Rand
	SpawnersWork() bool
	Players() []SpawnPlayer
	Bodies(area AABB) []SpawnBody
	MobBodies(t MobType, area AABB) []SpawnBody
	CountEntities(id string, area AABB) int
	SummonEntity(spawner [3]int32, id string, x, y, z float64, yaw float32, tag nbt.Compound) bool
	StandUp(t MobType, x, y, z float64, yaw float32, tag nbt.Compound, plain bool, equip func(*Mob)) (int32, bool)
	Loot(table string) []protocol.ItemStack
	SpawnDataRolled(x, y, z int32)
	DelayRolled(x, y, z int32)
	Spawned(x, y, z int32, mobID int32)
}

type spawnerRoll struct{ data, delay bool }

func SpawnerSpawnPos(rng *rand.Rand, x, y, z int32, spawnRange int) (float64, float64, float64) {
	r := float64(spawnRange)
	fx := float64(x) + (rng.Float64()-rng.Float64())*r + 0.5
	fy := float64(y + int32(rng.Intn(3)) - 1)
	fz := float64(z) + (rng.Float64()-rng.Float64())*r + 0.5
	return fx, fy, fz
}

func SpawnerAllows(w SpawnWorld, rng *rand.Rand, t MobType, x, y, z float64) bool {
	if boxCollidesBlocks(w, t, x, y, z) {
		return false
	}
	bx, by, bz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	if !AllowedAt(t, w.Difficulty()) {
		return false
	}
	return spawnerSpawnRules(w, rng, t, bx, by, bz, false)
}

func spawnerSpawnRules(w SpawnWorld, rng *rand.Rand, t MobType, x, y, z int32, ignoresLight bool) bool {
	switch {
	case t == TypeSlime, t == TypeMagmaCube:
		return w.Difficulty() != rules.DifficultyPeaceful
	case t == TypeDrowned:
		return w.Difficulty() != rules.DifficultyPeaceful && (ignoresLight || isDarkEnoughToSpawn(w, x, y, z, GoDice{rng}))
	case t == TypeSquid, t == TypeDolphin, t == TypeCod, t == TypeSalmon, t == TypePufferfish:
		sea := w.SeaLevel()
		return y >= sea-13 && y <= sea && rules.IsWater(w.BlockAt(x, y-1, z)) && registry.BlockOf(w.BlockAt(x, y+1, z)) == registry.BlockWater
	case t == TypeGlowSquid:
		return y <= w.SeaLevel()-33 && rawBrightness(w, x, y, z) == 0 && registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockWater
	case t == TypeSilverfish:
		return w.Difficulty() != rules.DifficultyPeaceful
	case golemKind(t), t == TypePhantom, t == TypeShulker, t == TypeEnderDragon:
		return true
	case t == TypeBlaze, t == TypeBreeze, t == TypeZoglin, t == TypeEndermite:
		return true
	case t == TypeGhast:
		return rng.Intn(20) == 0
	case t == TypeZombifiedPiglin, t == TypePiglin, t == TypeHoglin:
		return registry.BlockOf(w.BlockAt(x, y-1, z)) != registry.BlockNetherWartBlock
	case t == TypePillager:
		return w.BlockLightAt(x, y, z) <= 8
	case t == TypeGuardian, t == TypeElderGuardian:
		return (rng.Intn(20) == 0 || !seesSkyBelowWater(w, x, y, z)) && rules.IsWater(w.BlockAt(x, y-1, z))
	case t == TypeZombieNautilus:
		return true
	case MonsterKind(t):
		return ignoresLight || isDarkEnoughToSpawn(w, x, y, z, GoDice{rng})
	case t == TypeTurtle:
		return turtleSpawnOk(w, x, y, z)
	case t == TypeSkeletonHorse:
		return rawBrightness(w, x, y, z) > 8
	case t == TypeAxolotl:
		return registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(axolotlGround)
	case t == TypeTropicalFish:
		sea := w.SeaLevel()
		return rules.IsWater(w.BlockAt(x, y-1, z)) && registry.BlockOf(w.BlockAt(x, y+1, z)) == registry.BlockWater &&
			(w.Biome(x, y, z).InTag(registry.BiomeTagIDAllowsTropicalFishSpawnsAtAnyHeight) || (y >= sea-13 && y <= sea))
	case t == TypeNautilus:
		sea := w.SeaLevel()
		return y >= sea-25 && y <= sea-5 && rules.IsWater(w.BlockAt(x, y-1, z)) && registry.BlockOf(w.BlockAt(x, y+1, z)) == registry.BlockWater
	case t == TypeBat:
		return batSpawnOk(w, GoDice{rng}, x, y, z)
	case t == TypeOcelot:
		return rng.Intn(3) != 0
	case t == TypeStrider:
		for y++; registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockLava; y++ {
		}
		return rules.IsAir(w.BlockAt(x, y, z))
	case t == TypeChicken, t == TypeCow, t == TypeDonkey, t == TypeHorse,
		t == TypeLlama, t == TypeMule, t == TypePig, t == TypeSheep,
		t == TypeCat, t == TypePanda, t == TypeTraderLlama, t == TypeHappyGhast,
		t == TypeMooshroom, t == TypeGoat, t == TypeRabbit, t == TypeFox,
		t == TypeArmadillo, t == TypeCamel, t == TypeWolf, t == TypeFrog,
		t == TypeParrot, t == TypePolarBear:
		return creatureGroundSpawnOk(w, t, x, y, z)
	default:
		return true
	}
}

func rawBrightness(w SpawnWorld, x, y, z int32) int {
	raw := int(w.SkyLightAt(x, y, z))
	if block := int(w.BlockLightAt(x, y, z)); block > raw {
		raw = block
	}
	return raw
}

func SpawnerMobFits(w SpawnWorld, t MobType, x, y, z float64, bodies []SpawnBody) bool {
	bx, by, bz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	if pathfinderMobSpawn(t) && (&Mob{Type: t}).walkTargetValue(w, Waypoint{bx, by, bz}) < 0 {
		return false
	}
	return TrialMobFits(w, t, x, y, z, bodies)
}

func SpawnerDelay(rng *rand.Rand, minDelay, maxDelay int) int {
	if maxDelay <= minDelay {
		return minDelay
	}
	return minDelay + rng.Intn(maxDelay-minDelay)
}

func TickSpawner(h SpawnerHost, be *world.BlockEntity) {
	var x, y, z int32
	var requiredRange int
	be.UseLive(func(b *world.BlockEntity) {
		x, y, z, requiredRange = b.X, b.Y, b.Z, b.RequiredPlayerRange
	})
	if !h.SpawnersWork() || !spawnerPlayerNear(h.Players(), x, y, z, requiredRange) {
		return
	}
	rng := h.Rand()

	var (
		due                             bool
		spawnRange, count, nearbyCap    int
		spawnData, toSpawn, customRules nbt.Compound
		hasCustom                       bool
		roll                            spawnerRoll
	)
	be.UseLive(func(b *world.BlockEntity) {
		if b.Delay == -1 {
			roll = delaySpawner(rng, b)
		}
		if b.Delay > 0 {
			b.Delay--
			return
		}
		due = true
		if b.SpawnData == nil {
			if b.RollSpawnPotential(rng.Intn) {
				roll.data = true
			}
			if b.SpawnData == nil {
				b.SpawnData = nbt.Compound{"entity": nbt.Compound{}}
				roll.data = true
			}
		}
		spawnData = nbt.PlainCopy(b.SpawnData).(nbt.Compound)
		toSpawn, _ = nbt.Get[nbt.Compound](spawnData, "entity")
		customRules, hasCustom = nbt.Get[nbt.Compound](spawnData, "custom_spawn_rules")
		spawnRange, count, nearbyCap = b.SpawnRange, b.SpawnCount, b.MaxNearbyEntities
	})
	tell := func(r spawnerRoll) {
		if r.data {
			h.SpawnDataRolled(x, y, z)
		}
		if r.delay {
			h.DelayRolled(x, y, z)
		}
	}
	tell(roll)
	if !due {
		return
	}
	giveUp := func() {
		var r spawnerRoll
		be.UseLive(func(b *world.BlockEntity) { r = delaySpawner(rng, b) })
		tell(r)
	}

	id, _ := nbt.Get[nbt.String](toSpawn, "id")
	kind := MobTypeOf(string(id))
	if id == "" {
		giveUp()
		return
	}
	if !SpawnableKind(kind) {
		if typ, ok := registry.EntityTypeByName(string(id)); ok {
			tickSpawnerEntity(h, typ, string(id), x, y, z, spawnerParams{spawnRange, count, nearbyCap}, spawnData, giveUp)
		} else {
			giveUp()
		}
		return
	}
	plain := len(toSpawn) == 1
	fixedPos, hasPos := nbt.Get[nbt.List](toSpawn, "Pos")
	w := h.World()

	var bodies, mobs []SpawnBody
	nearArea := spawnerNearArea(x, y, z, spawnRange)
	var spawnArea AABB
	if hasPos && len(fixedPos.Items) == 3 {
		spawnArea = spawnBox(kind, listDouble(fixedPos, 0), listDouble(fixedPos, 1), listDouble(fixedPos, 2)).aabb()
	} else {
		spawnArea = spawnerSpawnArea(kind, x, y, z, spawnRange)
	}
	stale := true
	spawned := false
	for range count {
		var fx, fy, fz float64
		if hasPos && len(fixedPos.Items) == 3 {
			fx, fy, fz = listDouble(fixedPos, 0), listDouble(fixedPos, 1), listDouble(fixedPos, 2)
		} else {
			fx, fy, fz = SpawnerSpawnPos(rng, x, y, z, spawnRange)
		}
		if hasCustom {
			if boxCollidesBlocks(w, kind, fx, fy, fz) || !AllowedAt(kind, w.Difficulty()) ||
				!customSpawnRulesAllow(nbt.Compound{"custom_spawn_rules": customRules}, w,
					int32(math.Floor(fx)), int32(math.Floor(fy)), int32(math.Floor(fz))) {
				continue
			}
		} else if !SpawnerAllows(w, rng, kind, fx, fy, fz) {
			continue
		}
		if stale {
			bodies, mobs, stale = h.Bodies(spawnArea), h.MobBodies(kind, nearArea), false
		}
		if spawnerMobsNear(mobs, x, y, z, spawnRange) >= nearbyCap {
			giveUp()
			return
		}
		yaw := rng.Float32() * 360
		fits := SpawnerMobFits
		if hasCustom {
			fits = TrialMobFits
		}
		if !fits(w, kind, fx, fy, fz, bodies) {
			continue
		}
		var tag nbt.Compound
		if !plain {
			tag = maps.Clone(toSpawn)
			delete(tag, "Pos")
		}
		mobID, ok := h.StandUp(kind, fx, fy, fz, yaw, tag, plain, spawnEquipment(h.Loot, spawnData))
		if !ok {
			giveUp()
			return
		}
		stale = true
		h.Spawned(x, y, z, mobID)
		spawned = true
	}
	if spawned {
		giveUp()
	}
}

type spawnerParams struct{ spawnRange, count, nearbyCap int }

func tickSpawnerEntity(h SpawnerHost, typ registry.EntityType, id string, x, y, z int32, p spawnerParams, spawnData nbt.Compound, giveUp func()) {
	toSpawn, _ := nbt.Get[nbt.Compound](spawnData, "entity")
	customRules, hasCustom := nbt.Get[nbt.Compound](spawnData, "custom_spawn_rules")
	fixedPos, hasPos := nbt.Get[nbt.List](toSpawn, "Pos")
	hasPos = hasPos && len(fixedPos.Items) == 3
	size := typ.Size()
	w, rng := h.World(), h.Rand()
	spawned := false
	for range p.count {
		var fx, fy, fz float64
		if hasPos {
			fx, fy, fz = listDouble(fixedPos, 0), listDouble(fixedPos, 1), listDouble(fixedPos, 2)
		} else {
			fx, fy, fz = SpawnerSpawnPos(rng, x, y, z, p.spawnRange)
		}
		if sizedBoxCollidesBlocks(w, size.Width, size.Height, fx, fy, fz) {
			continue
		}
		if hasCustom && !customSpawnRulesAllow(nbt.Compound{"custom_spawn_rules": customRules}, w,
			int32(math.Floor(fx)), int32(math.Floor(fy)), int32(math.Floor(fz))) {
			continue
		}
		if h.CountEntities(id, spawnerNearArea(x, y, z, p.spawnRange)) >= p.nearbyCap {
			giveUp()
			return
		}
		tag := maps.Clone(toSpawn)
		delete(tag, "Pos")
		if !h.SummonEntity([3]int32{x, y, z}, id, fx, fy, fz, rng.Float32()*360, tag) {
			giveUp()
			return
		}
		spawned = true
	}
	if spawned {
		giveUp()
	}
}

func delaySpawner(rng *rand.Rand, b *world.BlockEntity) spawnerRoll {
	b.Delay = SpawnerDelay(rng, b.MinSpawnDelay, b.MaxSpawnDelay)
	return spawnerRoll{data: b.RollSpawnPotential(rng.Intn), delay: true}
}

func spawnerPlayerNear(players []SpawnPlayer, x, y, z int32, requiredRange int) bool {
	cx, cy, cz := float64(x)+0.5, float64(y)+0.5, float64(z)+0.5
	r := float64(requiredRange)
	for _, p := range players {
		if p.Spectator {
			continue
		}
		dx, dy, dz := p.X-cx, p.Y-cy, p.Z-cz
		if r < 0 || dx*dx+dy*dy+dz*dz < r*r {
			return true
		}
	}
	return false
}

func spawnerNearArea(x, y, z int32, spawnRange int) AABB {
	r := float64(spawnRange)
	return NewAABB(float64(x)-r, float64(y)-r, float64(z)-r, float64(x)+1+r, float64(y)+1+r, float64(z)+1+r)
}

func spawnerSpawnArea(t MobType, x, y, z int32, spawnRange int) AABB {
	r := math.Abs(float64(spawnRange))
	k := kindOf(t)
	hw := k.width / 2
	return NewAABB(
		float64(x)+0.5-r-hw, float64(y-1), float64(z)+0.5-r-hw,
		float64(x)+0.5+r+hw, float64(y+1)+k.height, float64(z)+0.5+r+hw,
	)
}

func spawnerMobsNear(bodies []SpawnBody, x, y, z int32, spawnRange int) int {
	r := float64(spawnRange)
	minX, minY, minZ := float64(x)-r, float64(y)-r, float64(z)-r
	maxX, maxY, maxZ := float64(x)+1+r, float64(y)+1+r, float64(z)+1+r
	n := 0
	for _, b := range bodies {
		if b.MinX < maxX && b.MaxX > minX &&
			b.MinY < maxY && b.MaxY > minY &&
			b.MinZ < maxZ && b.MaxZ > minZ {
			n++
		}
	}
	return n
}

func listDouble(list nbt.List, i int) float64 {
	v, _ := list.Items[i].(nbt.Double)
	return float64(v)
}
