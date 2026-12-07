package server

import (
	"maps"
	"math"
	"math/rand"
	"slices"
	"strconv"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

type trialHost struct {
	s       *Server
	dim     *dimension
	spawn   *spawnerHost
	now     int64
	clients []*client
	read    bool
	bodies  []entity.TrialPlayer
}

func (h *trialHost) GameTime() int64 { return h.now }

func (h *trialHost) Rand() *rand.Rand { return h.s.levelRng }

func (h *trialHost) CanSpawn() bool {
	w := h.s.world
	return w.BoolRule(world.RuleSpawnerBlocks) && w.Difficulty() != rules.DifficultyPeaceful &&
		w.BoolRule(world.RuleSpawnMobs)
}

func (h *trialHost) World() entity.SpawnWorld { return h.dim.w }

func (h *trialHost) Bodies(area entity.AABB) []entity.SpawnBody { return h.spawn.Bodies(area) }

func (h *trialHost) players() []*client {
	if !h.read {
		h.s.mu.RLock()
		all := slices.Collect(maps.Values(h.s.clients))
		h.s.mu.RUnlock()
		h.clients = slices.DeleteFunc(all, func(c *client) bool { return c.theWorld() != h.dim.w })
		h.read = true
	}
	return h.clients
}

func (h *trialHost) Players() []entity.TrialPlayer {
	out := h.bodies[:0]
	for _, c := range h.players() {
		pos := c.player.Position()
		dims := c.dims(c.player.Appearance().Pose)
		_, trial := c.player.Effect(registry.MobEffectTrialOmen)
		_, bad := c.player.Effect(registry.MobEffectBadOmen)
		out = append(out, entity.TrialPlayer{
			UUID: c.player.UUID, Mode: c.player.GameMode(),
			X: pos.X, Y: pos.Y, Z: pos.Z, Eye: dims.EyeHeight, Height: dims.Height,
			Alive: c.Alive(), TrialOmen: trial, BadOmen: bad,
		})
	}
	h.bodies = out
	return out
}

func (h *trialHost) LineClear(x, y, z int32, px, py, pz float64) bool {
	cx, cy, cz := float64(x)+0.5, float64(y)+0.5, float64(z)+0.5
	hit, found := h.dim.w.ClipBlocks(px, py, pz, cx-px, cy-py, cz-pz, nil)
	return !found || (hit.X == x && hit.Y == y && hit.Z == z)
}

func (h *trialHost) Mob(id uuid.UUID) (entity.TrialMob, bool) {
	h.s.mobsMu.Lock()
	m := h.mobLocked(id)
	if m != nil {
		_, minY, _, _, maxY, _ := m.BlastBox()
		tm := entity.TrialMob{X: m.X, Y: m.Y, Z: m.Z, Height: maxY - minY, Alive: m.Alive()}
		h.s.mobsMu.Unlock()
		return tm, true
	}
	h.s.mobsMu.Unlock()
	found := h.spawn.scope().Entities(command.EntityQuery{UUID: &id, Dimension: h.dim.name, Limit: 1})
	if len(found) == 0 {
		return entity.TrialMob{}, false
	}
	pos := found[0].Position()
	_, minY, _, _, maxY, _ := found[0].Box()
	return entity.TrialMob{X: pos.X, Y: pos.Y, Z: pos.Z, Height: maxY - minY, Alive: found[0].Alive()}, true
}

func (h *trialHost) SummonEntity(id string, x, y, z float64, yaw float32, tag nbt.Compound) (uuid.UUID, bool) {
	tag["Rotation"] = nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(yaw), nbt.Float(0)}}
	scope := h.spawn.scope()
	scope.spawnReason = spawnReasonCode(plugin.SpawnTrialSpawner)
	_, identity, err := scope.Summon(id, x, y, z, tag)
	if err != nil {
		return uuid.Nil, false
	}
	h.s.gameEvent(h.dim.w, rules.GameEventEntityPlace, math.Floor(x)+0.5, math.Floor(y)+0.5, math.Floor(z)+0.5,
		rules.GameEventContext{Mob: identity})
	return identity, true
}

func (h *trialHost) mobLocked(id uuid.UUID) *entity.Mob {
	herd := h.dim.mobs
	m := herd.byUUID[id]
	if m == nil || herd.book[m] == nil {
		return nil
	}
	return m
}

func (h *trialHost) StandUp(kind entity.MobType, x, y, z float64, yaw float32, tag nbt.Compound, plain bool, equip func(*entity.Mob)) (uuid.UUID, bool) {
	face := func(ent *mobEntity) {
		ent.spawnReason = spawnReasonCode(plugin.SpawnTrialSpawner)
		ent.mob.Yaw, ent.mob.HeadYaw, ent.mob.Pitch = yaw, yaw, 0
		ent.mob.Persistence = true
		if equip != nil {
			equip(ent.mob)
		}
	}
	var id int32
	if plain {
		id = h.s.spawnMobArriving(h.dim, kind, x, y, z, 0, nil, false, "", true, face)
	} else {
		var err error
		if id, err = h.s.spawnSummonedMobFacing(h.dim, kind, x, y, z, tag, face); err != nil {
			return uuid.Nil, false
		}
	}
	ent := h.s.mobByEntityID(h.dim.w, id)
	if ent == nil {
		return uuid.Nil, false
	}
	h.s.postEntityPlace(h.dim.w, id)
	return ent.uuid, true
}

func (h *trialHost) LevelEvent(event, x, y, z, data int32) {
	h.s.broadcastLevelEvent(h.dim.w, event, x, y, z, data)
}

func (h *trialHost) Loot(table string) []protocol.ItemStack {
	stacks, _ := h.s.rollLootWith(&rules.LootContext{Level: h.s.lootLevelWithoutOrigin(h.dim.w)}, table, 0)
	return stacks
}

func (h *trialHost) DropItem(stack protocol.ItemStack, x, y, z, vx, vy, vz float64) {
	h.s.spawnItem(h.dim.w, stack, x, y, z, vx, vy, vz, 0)
}

func (h *trialHost) Sound(sound registry.Sound, x, y, z int32) {
	h.s.broadcastSoundID(h.dim.w, sound, protocol.SoundCategoryBlock,
		float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1, 1)
}

func (h *trialHost) BadOmenToTrialOmen(id uuid.UUID) {
	for _, c := range h.players() {
		if c.player.UUID != id {
			continue
		}
		const badOmen = registry.MobEffectBadOmen
		bad, ok := c.player.Effect(badOmen)
		if !ok {
			return
		}
		c.RemoveEffect(badOmen)
		c.AddEffect(effect.New(registry.MobEffectTrialOmen,
			entity.TrialOmenPerBadOmenLevel*(bad.Amplifier+1), 0, false, true, true))
		return
	}
}

func (h *trialHost) Discard(id uuid.UUID) (x, y, z float64, ok bool) {
	h.s.mobsMu.Lock()
	m := h.mobLocked(id)
	if m == nil {
		h.s.mobsMu.Unlock()
		for _, e := range h.spawn.scope().Entities(command.EntityQuery{UUID: &id, Dimension: h.dim.name, Limit: 1}) {
			if snap, ok := e.(*entitySnapshot); ok {
				pos := snap.Position()
				snap.ops.kill(h.s, snap.ref)
				return pos.X, pos.Y, pos.Z, true
			}
		}
		return 0, 0, 0, false
	}
	drops := m.TakePreservedEquipment()
	m.Discarded = true
	x, y, z = m.X, m.Y, m.Z
	h.s.mobsMu.Unlock()
	for _, stack := range drops {
		h.s.spawnItemAtFeet(h.dim.w, stack, x, y, z)
	}
	return x, y, z, true
}

func (h *trialHost) OminousItems(table string, x, y, z int32) []protocol.ItemStack {
	cell := entity.PackBlockPos(int32(math.Floor(float64(float32(x)/30))),
		int32(math.Floor(float64(float32(y)/20))), int32(math.Floor(float64(float32(z)/30))))
	key := ominousLootKey{table, cell}
	if stacks, ok := h.s.ominousLoot[key]; ok {
		return stacks
	}
	stacks, _ := h.s.rollLootWith(&rules.LootContext{Level: h.s.lootLevelWithoutOrigin(h.dim.w)}, table, h.s.world.SeedValue()+cell)
	if h.s.ominousLoot == nil {
		h.s.ominousLoot = map[ominousLootKey][]protocol.ItemStack{}
	}
	h.s.ominousLoot[key] = stacks
	return stacks
}

type ominousLootKey struct {
	table string
	cell  int64
}

func (h *trialHost) ClipUp(x, y, z, dy float64) (int32, int32, int32) {
	if hit, found := h.dim.w.ClipBlocks(x, y, z, 0, dy, 0, nil); found {
		return hit.X, hit.Y, hit.Z
	}
	return int32(math.Floor(x)), int32(math.Floor(y + dy)), int32(math.Floor(z))
}

func (h *trialHost) CollisionEmpty(x, y, z int32) bool { return h.dim.w.CollisionEmpty(x, y, z) }

func (h *trialHost) SpawnItemSpawner(stack protocol.ItemStack, x, y, z float64, afterTicks int) {
	h.s.spawnOminousItemSpawner(h.dim.w, stack, x, y, z, afterTicks)
}

func (h *trialHost) SoundAt(sound registry.Sound, x, y, z float64, volume, pitch float32) {
	h.s.broadcastSoundID(h.dim.w, sound, protocol.SoundCategoryBlock, x, y, z, volume, pitch)
}

func (s *Server) tickTrialSpawners(dim *dimension, spawn *spawnerHost, now int64, ticks func(world.ChunkPos) bool) {
	dim.spawnerBuf = dim.w.AppendTrialSpawners(dim.spawnerBuf[:0])
	spawners := dim.spawnerBuf
	defer clear(spawners)
	if len(spawners) == 0 {
		return
	}
	host := &trialHost{s: s, dim: dim, spawn: spawn, now: now}
	canSpawn := host.CanSpawn()
	for _, at := range spawners {
		if ticks != nil && !ticks(blockChunk(at.X, at.Z)) {
			continue
		}
		if entity.TrialIdle(at.Tag, at.State, at.Ominous, at.X, at.Y, at.Z, now, canSpawn) {
			continue
		}
		t := entity.ParseTrialSpawner(at.Tag)
		t.Ominous = at.Ominous
		next := entity.TickTrialSpawner(host, t, at.X, at.Y, at.Z, at.State)
		if t.Dirty || t.Updated {
			dim.w.ReplaceCarried(at.X, at.Y, at.Z, t.Store(at.Tag))
		}
		if next != at.State || t.Ominous != at.Ominous {
			s.setTrialSpawnerState(dim.w, at, next, t.Ominous)
		} else if t.Updated {
			s.tellTrialSpawner(dim.w, at.X, at.Y, at.Z)
		}
	}
}

func (s *Server) setTrialSpawnerState(w *world.World, at world.TrialSpawnerAt, next string, ominous bool) {
	state := w.BlockAt(at.X, at.Y, at.Z)
	if registry.BlockOf(state) != registry.BlockTrialSpawner {
		return
	}
	state, ok := registry.WithProps(state,
		registry.PropValue{P: registry.PropTrialSpawnerState, V: next},
		registry.PropValue{P: registry.PropOminous, V: strconv.FormatBool(ominous)})
	if !ok {
		return
	}
	s.setBlockAndTell(w, at.X, at.Y, at.Z, state)
}

func (s *Server) tellTrialSpawner(w *world.World, x, y, z int32) {
	tag, ok := w.BlockEntityTag(x, y, z)
	if !ok {
		return
	}
	data := world.CarriedUpdateTag("minecraft:trial_spawner", tag, world.TrialSpawnerActive(w.BlockAt(x, y, z)))
	s.broadcastBlockChunkExcept(w, nil, x, z, protocol.IDPlayBlockEntityData,
		blockEntityData(x, y, z, protocol.BlockEntityTrialSpawner, data))
}
