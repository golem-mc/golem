package entity

import (
	"encoding/binary"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type structureSpawnWorld interface {
	StructureContains(x, y, z int32, id string, piece bool) bool
}

type structureReferenceWorld interface {
	StructureReferences(x, z int32) []string
}

var overworldSpawnOverrides = []struct {
	id       string
	category SpawnCategory
	all      bool
	piece    bool
	spawns   []spawnData
}{
	{"minecraft:swamp_hut", CategoryMonster, false, true, []spawnData{{TypeWitch, 1, 1, 1}}},
	{"minecraft:swamp_hut", CategoryCreature, false, true, []spawnData{{TypeCat, 1, 1, 1}}},
	{"minecraft:monument", CategoryMonster, false, false, []spawnData{{TypeGuardian, 1, 2, 4}}},
	{"minecraft:monument", CategoryAxolotls, false, false, nil},
	{"minecraft:monument", CategoryUndergroundWater, false, false, nil},
	{"minecraft:pillager_outpost", CategoryMonster, false, false, []spawnData{{TypePillager, 1, 1, 1}}},
	{"minecraft:ancient_city", 0, true, false, nil},
	{"minecraft:trial_chambers", 0, true, true, nil},
}

func seesSkyBelowWater(w SpawnWorld, x, y, z int32) bool {
	sea := w.SeaLevel()
	if y >= sea {
		return w.SkyLightAt(x, y, z) == 15
	}
	if w.SkyLightAt(x, sea, z) != 15 {
		return false
	}
	for scan := sea - 1; scan > y; scan-- {
		state := w.BlockAt(x, scan, z)
		if registry.LightDampening(state) > 0 && registry.BlockOf(state) != registry.BlockWater && registry.BlockOf(state) != registry.BlockLava {
			return false
		}
	}
	return true
}

func CatInHut(w any, x, y, z int32) bool {
	sw, ok := w.(structureSpawnWorld)
	return ok && sw.StructureContains(x, y, z, "minecraft:swamp_hut", true)
}

func StructurePredicate(w any, x, y, z int32) func(string) bool {
	sw, ok := w.(structureSpawnWorld)
	if !ok {
		return nil
	}
	return func(id string) bool { return sw.StructureContains(x, y, z, id, true) }
}

const StructureNautilusKey = "golem:structure_nautilus"

func FinalizeStructureTag(tag nbt.Compound, dim string, biome registry.Biome, blackCat bool, local rules.LocalDifficulty, dice Dice) nbt.Compound {
	id, _ := nbt.Get[nbt.String](tag, "id")
	kind := MobTypeOf(string(id))
	if !KnownMobKind(kind) {
		return tag
	}
	var pos [3]float64
	if list, ok := nbt.Get[nbt.List](tag, "Pos"); ok && len(list.Items) == 3 {
		for i, item := range list.Items {
			if v, ok := item.(nbt.Double); ok {
				pos[i] = float64(v)
			}
		}
	}
	var rot [2]float32
	if list, ok := nbt.Get[nbt.List](tag, "Rotation"); ok && len(list.Items) == 2 {
		for i, item := range list.Items {
			if v, ok := item.(nbt.Float); ok {
				rot[i] = float32(v)
			}
		}
	}
	ids, _ := nbt.Get[nbt.IntArray](tag, "UUID")
	u, _ := nbt.UUIDFromIntArray(ids)
	m := NewMob(kind, 0, pos[0], pos[1], pos[2], uuidSeed(u))
	m.Yaw, m.Pitch, m.HeadYaw = rot[0], rot[1], rot[0]
	m.LoadFrom(tag, nil, func() int64 { return 0 })
	m.FinalizeStructureSpawn(dice, biome, blackCat, local)
	m.InitBruteHome(dim)
	m.SetSpawnSize(local.Special)
	saveStructureMob(m, tag)
	if IsRaiderType(kind) {
		tag["CanJoinRaid"] = nbt.Byte(1)
	}
	if m.Jockey != JockeyStructureNautilus {
		return tag
	}
	nu := uuid.NewSHA1(u, []byte("zombie_nautilus"))
	n := NewMob(TypeZombieNautilus, 0, pos[0], pos[1], pos[2], uuidSeed(nu))
	n.Yaw, n.HeadYaw = rot[0], rot[0]
	n.Persistence = true
	n.FinalizeStructureSpawn(dice, biome, false, local)
	vehicle := nbt.Compound{"id": nbt.String("minecraft:zombie_nautilus"), "UUID": nbt.UUIDToIntArray(nu),
		"Pos":        nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(pos[0]), nbt.Double(pos[1]), nbt.Double(pos[2])}},
		"Passengers": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{tag}}}
	saveStructureMob(n, vehicle)
	return vehicle
}

func uuidSeed(u uuid.UUID) int64 {
	return int64(binary.BigEndian.Uint64(u[:8]) ^ binary.BigEndian.Uint64(u[8:]))
}

func saveStructureMob(m *Mob, tag nbt.Compound) {
	for _, key := range MobSavedKeys {
		delete(tag, key)
	}
	tag["Rotation"] = nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(m.Yaw), nbt.Float(m.Pitch)}}
	m.SaveTo(tag, func() int64 { return 0 })
}
