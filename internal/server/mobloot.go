package server

import (
	"cmp"
	"slices"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// Decide under mobsMu, claim under itemsMu, then equip under mobsMu.

type mobLootTake struct {
	w        *world.World
	it       *itemEntity
	take     entity.LootTake
	stack    protocol.ItemStack
	consumed bool

	mobUUID uuid.UUID

	leads *raiderRef

	thrower uuid.UUID
}

type mobEquipped struct {
	w          *world.World
	uuid       uuid.UUID
	fx         equipFx
	item       registry.EquippableItem
	equippable bool // the new stack has an equippable component
}

type mobThrownPickup struct {
	w         *world.World
	thrower   uuid.UUID
	item      protocol.ItemStack
	collector advancement.Entity
}

const foxSpitPickupDelay = 40

type mobLootDropped struct {
	w       *world.World
	stack   protocol.ItemStack
	x, y, z float64

	spat       bool
	spatSilent bool

	mouthX, mouthY, mouthZ float64
}

func (s *Server) tickMobLoot() {
	s.lockTick(&s.itemsMu)
	empty := len(s.items) == 0
	s.unlockTick(&s.itemsMu)
	if empty {
		return
	}

	dims := s.allDims()
	gate := s.newEntityGate()
	anyLoot := false
	s.lockTick(&s.mobsMu)
	for _, dim := range dims {
		dim.mobLootAreas = dim.mobLootAreas[:0]
		for _, m := range dim.mobs.herd {
			chunk := herdChunk(m)
			m.Dormant = !entityTicksIn(dim.w, gate.centres[dim.w], gate.reach, chunk)
			if m.Dormant || !m.Alive() || (!m.LootPickupEnabled() && !m.BannerGrabbing()) {
				continue
			}
			dim.mobLootAreas = append(dim.mobLootAreas, lootAreaOf(m))
		}
		anyLoot = anyLoot || len(dim.mobLootAreas) != 0
	}
	s.unlockTick(&s.mobsMu)
	if !anyLoot {
		return
	}

	s.lockTick(&s.itemsMu)
	for _, dim := range dims {
		s.gatherLootItems(dim)
	}
	s.unlockTick(&s.itemsMu)

	var takes []mobLootTake
	s.lockTick(&s.mobsMu)
	for _, dim := range dims {
		ground, view := dim.mobLootGround, dim.mobLootView
		if len(ground) == 0 {
			continue
		}
		herd := dim.mobs.herd
		mobGriefing := dim.w.BoolRule(world.RuleMobGriefing)
		grid := herd.PrepareLootGrid(view, &dim.mobLootGrid, mobGriefing)
		herd.SenseWantedItemsWithGrid(dim.w, view, grid, mobGriefing)
		takes = append(takes, s.bannerTakes(dim, mobGriefing)...)
		if mobGriefing {
			for _, take := range herd.TakeLootWithPreparedGrid(view, grid) {
				takes = append(takes, mobLootTake{
					w:     dim.w,
					it:    ground[take.Item],
					take:  take,
					stack: view[take.Item].Stack,
				})
				if ent := dim.mobs.book[take.Mob]; ent != nil {
					takes[len(takes)-1].mobUUID = ent.uuid
				}
			}
		}
		clear(ground)
		clear(view)
		dim.mobLootGround, dim.mobLootView = ground[:0], view[:0]
	}
	s.unlockTick(&s.mobsMu)
	if len(takes) == 0 {
		return
	}

	var claimed []mobLootTake
	var shrunk []itemMetadataUpdate
	s.lockTick(&s.itemsMu)
	for _, t := range takes {
		if t.it.item.Dead || t.it.item.Stack.Count < t.take.Count {
			continue
		}
		t.it.item.Stack.Count -= t.take.Count
		if empty := t.it.item.Stack.Empty(); !empty {
			update := itemMetadataUpdate{it: t.it, metadata: itemMetadataPayload(t.it)}
			for id := range t.it.tracked.all() {
				update.watchers = append(update.watchers, id)
			}
			shrunk = append(shrunk, update)
		} else {
			t.it.item.Dead = true
			s.itemHasDead = true
			t.consumed = true
		}
		t.thrower = t.it.thrower
		claimed = append(claimed, t)
	}
	s.unlockTick(&s.itemsMu)

	var dropped []mobLootDropped
	var sounds []mobSend
	var equips []mobEquipped
	s.lockTick(&s.mobsMu)
	var thrown []mobThrownPickup
	for _, t := range claimed {
		if t.thrower != uuid.Nil && t.take.Mob.Alive() {
			thrown = append(thrown, mobThrownPickup{w: t.w, thrower: t.thrower, item: t.stack,
				collector: advancement.Entity{Loot: s.mobLoot(s.herdOf(t.w).book[t.take.Mob])}})
		}
		m := t.take.Mob
		before, worn := m.LootSlotStack(t.take.Slot)
		stack := m.TookLoot(t.take, t.stack)
		if after, _ := m.LootSlotStack(t.take.Slot); worn && m.Alive() && !before.Same(after) {
			ev := mobEquipped{w: t.w, uuid: t.mobUUID, fx: equipFx{x: m.X, y: m.Y, z: m.Z, category: mobSoundCategory(m.Type),
				silent: m.Silent, sound: m.EquipSoundOverride(t.take.Slot)}}
			if eq, ok := registry.StackEquippable(after); ok && !after.Empty() {
				ev.item, ev.equippable = eq, true
				ev.fx.skipSound = eq.Slot != t.take.Slot
			}
			ev.fx.event = true
			equips = append(equips, ev)
		}
		if !stack.Empty() {
			d := mobLootDropped{w: t.w, stack: stack, x: t.take.Mob.X, y: t.take.Mob.Y, z: t.take.Mob.Z}
			if t.take.Mob.Type == entity.TypeFox {
				lx, _, lz := entity.LookVector(t.take.Mob.Yaw, t.take.Mob.Pitch)
				d.mouthX, d.mouthY, d.mouthZ = d.x, d.y, d.z
				d.x, d.y, d.z, d.spat, d.spatSilent = d.x+lx, d.y+1, d.z+lz, true, t.take.Mob.Silent
			}
			dropped = append(dropped, d)
		}
	}
	for _, t := range claimed {
		if t.take.Mob.Type == entity.TypeSulfurCube {
			if sound, ok := mobVoiceIDSend(t.w, t.take.Mob, registry.SoundEntitySulfurCubeAbsorb, 1, 1); ok {
				sounds = append(sounds, sound)
			}
		}
	}
	var leaders []*raiderRef
	for _, t := range claimed {
		if t.leads != nil && t.take.Mob.Alive() {
			leaders = append(leaders, t.leads)
		}
	}
	s.unlockTick(&s.mobsMu)
	s.sendMobSends(sounds)
	for _, e := range equips {
		e.fx.ctx = rules.GameEventContext{Mob: e.uuid}
		if e.equippable {
			s.equipFeedback(e.w, e.item, e.fx)
		} else {
			s.gameEvent(e.w, rules.GameEventUnequip, e.fx.x, e.fx.y, e.fx.z, e.fx.ctx)
		}
	}
	for _, ref := range leaders {
		s.raiderTookBanner(ref)
	}

	removals := make(map[*world.World][]int32)
	for _, t := range claimed {
		s.lockTick(&s.itemsMu)
		watchers := trackedWatchers(t.it.tracked)
		s.unlockTick(&s.itemsMu)
		s.tellPickup(t.w, watchers, nil, pickupItemPayload(t.it.item.ID, t.take.Mob.ID, t.take.Count))
		if t.consumed {
			removals[t.w] = append(removals[t.w], t.it.item.ID)
			s.entityDestroyed(t.it.uuid)
		}
	}
	for w, ids := range removals {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}
	s.sendItemMetadata(shrunk)
	for _, p := range thrown {
		s.thrownItemPickedUpAdvancements(p.w, p.thrower, p.item, nil, p.collector)
	}

	for _, d := range dropped {
		vx, vy, vz := entity.PopVelocity(s.popRng)
		delay := entity.BreakPickupDelay
		if d.spat {
			delay = foxSpitPickupDelay
			if !d.spatSilent {
				s.broadcastSoundID(d.w, registry.SoundEntityFoxSpit, mobSoundCategory(entity.TypeFox), d.mouthX, d.mouthY, d.mouthZ, 1, 1)
			}
		}
		s.spawnItem(d.w, d.stack, d.x, d.y, d.z, vx, vy, vz, delay)
	}
}

type lootArea struct{ minX, minZ, maxX, maxZ int32 }

func lootAreaOf(m *entity.Mob) lootArea {
	reach := 2.0
	switch {
	case m.Type == entity.TypePiglin || m.Type == entity.TypeAllay || m.Type == entity.TypeVillager:
		reach = 33
	case m.BannerGrabbing():
		reach = 17
	case m.Type == entity.TypeSulfurCube:
		reach = 9
	}
	return lootArea{world.ChunkOf(m.X - reach), world.ChunkOf(m.Z - reach), world.ChunkOf(m.X + reach), world.ChunkOf(m.Z + reach)}
}

// Hold itemsMu and preserve item registration order.
func (s *Server) gatherLootItems(dim *dimension) {
	if len(dim.mobLootAreas) == 0 {
		return
	}
	if dim.mobLootSeen == nil {
		dim.mobLootSeen = make(map[world.ChunkPos]struct{})
	}
	clear(dim.mobLootSeen)
	ground := dim.mobLootGround[:0]
	for _, a := range dim.mobLootAreas {
		for x := a.minX; x <= a.maxX; x++ {
			for z := a.minZ; z <= a.maxZ; z++ {
				pos := world.ChunkPos{X: x, Z: z}
				if _, ok := dim.mobLootSeen[pos]; ok || !s.itemChunks.Has(pos) {
					continue
				}
				dim.mobLootSeen[pos] = struct{}{}
				for it := range s.itemChunks.In(pos) {
					if it.w == dim.w && !it.item.Dead && !it.item.Stack.Empty() && it.item.PickupDue() {
						ground = append(ground, it)
					}
				}
			}
		}
	}
	slices.SortFunc(ground, func(a, b *itemEntity) int { return cmp.Compare(a.order, b.order) })
	view := dim.mobLootView[:0]
	for _, it := range ground {
		view = append(view, entity.LootItem{X: it.item.X, Y: it.item.Y, Z: it.item.Z, Stack: it.item.Stack})
	}
	dim.mobLootGround, dim.mobLootView = ground, view
}
