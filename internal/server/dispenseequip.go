package server

import (
	"cmp"
	"github.com/google/uuid"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

var dispenseEquipSlots = map[string]command.ItemSlot{
	"head":    command.ItemSlotHead,
	"chest":   command.ItemSlotChest,
	"legs":    command.ItemSlotLegs,
	"feet":    command.ItemSlotFeet,
	"offhand": command.ItemSlotOffHand,
	"body":    command.ItemSlotBody,
	"saddle":  command.ItemSlotSaddle,
}

const equipReach = 9.0

type equipCell struct {
	w     *world.World
	box   entity.AABB
	x, z  float64
	stack protocol.ItemStack
	item  registry.EquippableItem
}

type equipTarget struct {
	id   int32
	uuid uuid.UUID
	fits func() bool // whether try would succeed, changing nothing
	try  func() (equipFx, bool)
}

type equipFx struct {
	x, y, z   float64
	category  int32
	silent    bool
	skipSound bool           // sound was emitted already or the component names another slot
	sound     registry.Sound // replaces the item's equip sound when set
	event     bool
	ctx       rules.GameEventContext
}

// Equipment targets use entity ID order instead of vanilla's section order.
func (s *Server) dispenseEquipment(w *world.World, visit dispenseVisit, d world.Dispense, dice *rules.JavaRandom) dispenseAct {
	if registry.Item(visit.taken.ItemID) == registry.ItemWitherSkeletonSkull && s.dispenseWitherSkull(w, d) {
		s.dispenseDefaultSound(w, d)
		s.dispenseAnimation(w, d)
		return dispenseAct{}
	}
	if registry.Item(visit.taken.ItemID) == registry.ItemCarvedPumpkin && s.dispenseCarvedPumpkin(w, d) {
		s.dispenseDefaultSound(w, d)
		s.dispenseAnimation(w, d)
		return dispenseAct{}
	}
	item, _ := registry.StackEquippable(visit.taken)
	targets := s.equipTargets(w, visit.taken, d)
	for _, target := range targets {
		if fx, ok := target.try(); ok {
			s.equipFeedback(w, item, fx)
			s.dispenseDefaultSound(w, d)
			s.dispenseAnimation(w, d)
			return dispenseAct{}
		}
	}
	if visit.behaviour == inventory.DispenseOptionalEquipment {
		s.broadcastLevelEvent(w, protocol.WorldEventDispenseFail, d.X, d.Y, d.Z, 0)
		s.dispenseAnimation(w, d)
		return dispenseAct{back: visit.taken}
	}
	s.dispenseItem(w, visit.taken, d, dice)
	s.dispenseDefaultSound(w, d)
	s.dispenseAnimation(w, d)
	return dispenseAct{}
}

func (s *Server) equipTargets(w *world.World, taken protocol.ItemStack, d world.Dispense) []equipTarget {
	item, _ := registry.StackEquippable(taken)
	tx, ty, tz := faceOffset(d.X, d.Y, d.Z, int32(d.Dir))
	cell := equipCell{
		w: w, box: entity.NewAABB(float64(tx), float64(ty), float64(tz), float64(tx+1), float64(ty+1), float64(tz+1)),
		x: float64(tx) + 0.5, z: float64(tz) + 0.5, stack: taken, item: item,
	}
	var targets []equipTarget
	if item.Dispensable {
		targets = s.equipPlayersIn(cell)
		targets = s.equipMobsIn(cell, targets)
		targets = s.equipStandsIn(cell, targets)
		targets = s.equipMannequinsIn(cell, targets)
	}
	slices.SortStableFunc(targets, func(a, b equipTarget) int { return cmp.Compare(a.id, b.id) })
	return targets
}

func (s *Server) equipFeedback(w *world.World, item registry.EquippableItem, fx equipFx) {
	if !fx.silent && !fx.skipSound {
		sound := item.EquipSound
		if fx.sound != registry.SoundNone {
			sound = fx.sound.Holder()
		}
		s.broadcastSoundHolder(w, sound, fx.category, fx.x, fx.y, fx.z, 1, 1)
	}
	if fx.event {
		s.gameEvent(w, rules.GameEventEquip, fx.x, fx.y, fx.z, fx.ctx)
	}
}

func (s *Server) slotEquipFeedback(w *world.World, wire int, old, now protocol.ItemStack, fx equipFx) {
	if old.Same(now) {
		return
	}
	eq, ok := registry.StackEquippable(now)
	if !ok || now.Empty() {
		s.gameEvent(w, rules.GameEventUnequip, fx.x, fx.y, fx.z, fx.ctx)
		return
	}
	fx.skipSound = eq.Slot != [...]string{"mainhand", "offhand", "feet", "legs", "chest", "head"}[wire]
	fx.event = true
	s.equipFeedback(w, eq, fx)
}

func (s *Server) slotEventFeedback(w *world.World, old, now protocol.ItemStack, fx equipFx) {
	if old.Same(now) {
		return
	}
	event := rules.GameEventEquip
	if _, ok := registry.StackEquippable(now); !ok || now.Empty() {
		event = rules.GameEventUnequip
	}
	s.gameEvent(w, event, fx.x, fx.y, fx.z, fx.ctx)
}

func (c *client) armorChanged(slot int, old, now protocol.ItemStack) {
	if c.player.GameMode() == protocol.GameModeSpectator || (old.Empty() && now.Empty()) || old.Same(now) {
		return
	}
	at := c.player.Position()
	w := c.theWorld()
	if eq, ok := registry.StackEquippable(now); ok && !now.Empty() {
		if worn, ok := player.EquipmentSlotOf(eq.Slot); ok && worn == slot {
			c.srv.broadcastSoundHolder(w, eq.EquipSound, protocol.SoundCategoryPlayer, at.X, at.Y, at.Z, 1, 1)
		}
		c.srv.gameEvent(w, rules.GameEventEquip, at.X, at.Y, at.Z, c.gameEventContext(0))
		return
	}
	c.srv.gameEvent(w, rules.GameEventUnequip, at.X, at.Y, at.Z, c.gameEventContext(0))
}

func (s *Server) equipPlayersIn(cell equipCell) []equipTarget {
	slot, ok := dispenseEquipSlots[cell.item.Slot]
	if !ok || !cell.item.AllowsEntity("minecraft:player") {
		return nil
	}
	one := cell.stack
	one.Count = 1
	var targets []equipTarget
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clients {
		if c.theWorld() != cell.w || c.player.GameMode() == protocol.GameModeSpectator || c.player.Vitals().Dead {
			continue
		}
		pos := c.player.Position()
		d := c.dims(c.player.Appearance().Pose)
		if !cell.box.Crosses(entity.NewAABB(pos.X-d.Width/2, pos.Y, pos.Z-d.Width/2,
			pos.X+d.Width/2, pos.Y+d.Height, pos.Z+d.Width/2)) {
			continue
		}
		put := func(commit bool) bool {
			equipped := false
			c.UpdateItemIn(slot, func(worn protocol.ItemStack) (protocol.ItemStack, bool) {
				equipped = worn.Empty()
				return one, equipped && commit
			})
			return equipped
		}
		targets = append(targets, equipTarget{id: c.player.EntityID, uuid: c.UUID(), fits: func() bool { return put(false) }, try: func() (equipFx, bool) {
			equipped := put(true)
			at := c.player.Position()
			armor := slot >= command.ItemSlotFeet && slot < command.ItemSlotFeet+player.ArmorSlots
			return equipFx{x: at.X, y: at.Y, z: at.Z, category: protocol.SoundCategoryPlayer,
				skipSound: armor, event: !armor && slot != command.ItemSlotOffHand, ctx: c.gameEventContext(0)}, equipped
		}})
	}
	return targets
}

func (s *Server) equipMobsIn(cell equipCell, targets []equipTarget) []equipTarget {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	h := s.herdOf(cell.w)
	for _, m := range h.herd {
		if math.Abs(m.X-cell.x) > equipReach || math.Abs(m.Z-cell.z) > equipReach || !cell.box.Crosses(entity.NewAABB(m.BlastBox())) {
			continue
		}
		ent := h.book[m]
		targets = append(targets, equipTarget{id: m.ID, uuid: ent.uuid, fits: func() bool {
			s.mobsMu.Lock()
			defer s.mobsMu.Unlock()
			_, live := h.book[m]
			return live && m.CanDispenserEquip(cell.stack)
		}, try: func() (equipFx, bool) {
			s.mobsMu.Lock()
			defer s.mobsMu.Unlock()
			if _, live := h.book[m]; !live || !m.DispenserEquip(cell.stack) {
				return equipFx{}, false
			}
			return equipFx{x: m.X, y: m.Y, z: m.Z, category: mobSoundCategory(m.Type), silent: m.Silent, event: true,
				sound: m.EquipSoundOverride(cell.item.Slot)}, true
		}})
	}
	return targets
}

func (s *Server) equipStandsIn(cell equipCell, targets []equipTarget) []equipTarget {
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	for _, ent := range s.armorStands {
		if ent.w != cell.w || !cell.box.Crosses(entity.NewAABB(ent.stand.BlastBox())) {
			continue
		}
		targets = append(targets, equipTarget{id: ent.stand.ID, uuid: ent.uuid, fits: func() bool {
			s.armorStandsMu.Lock()
			defer s.armorStandsMu.Unlock()
			return ent.stand.CanDispenserEquip(cell.stack)
		}, try: func() (equipFx, bool) {
			s.armorStandsMu.Lock()
			if !ent.stand.DispenserEquip(cell.stack) {
				s.armorStandsMu.Unlock()
				return equipFx{}, false
			}
			equipment := armorStandEquipment(ent)
			fx := equipFx{x: ent.stand.X, y: ent.stand.Y, z: ent.stand.Z, category: protocol.SoundCategoryNeutral, event: true}
			s.armorStandsMu.Unlock()
			s.broadcastWorld(cell.w, protocol.IDPlayEntityEquipment, equipment)
			return fx, true
		}})
	}
	return targets
}

func (s *Server) equipMannequinsIn(cell equipCell, targets []equipTarget) []equipTarget {
	s.mannequinsMu.Lock()
	defer s.mannequinsMu.Unlock()
	for _, ent := range s.mannequins {
		if ent.w != cell.w || !cell.box.Crosses(entity.NewAABB(ent.mannequin.BlastBox())) {
			continue
		}
		m := ent.mannequin
		targets = append(targets, equipTarget{id: m.ID, uuid: ent.uuid, fits: func() bool {
			s.mannequinsMu.Lock()
			defer s.mannequinsMu.Unlock()
			return m.CanDispenserEquip(cell.stack)
		}, try: func() (equipFx, bool) {
			s.mannequinsMu.Lock()
			if !m.DispenserEquip(cell.stack) {
				s.mannequinsMu.Unlock()
				return equipFx{}, false
			}
			slots := mannequinEquipmentNow(m)
			fx := equipFx{x: m.X, y: m.Y, z: m.Z, category: protocol.SoundCategoryNeutral, event: true}
			s.mannequinsMu.Unlock()
			s.broadcastWorld(cell.w, protocol.IDPlayEntityEquipment, equipmentEntriesPayload(m.ID, slots[:], []int{0, 1, 2, 3, 4, 5}))
			return fx, true
		}})
	}
	return targets
}

func (s *Server) dispenseEquipTarget(w *world.World, visit dispenseVisit, d world.Dispense) (uuid.UUID, bool) {
	if visit.behaviour != inventory.DispenseEquipment && visit.behaviour != inventory.DispenseOptionalEquipment {
		return uuid.UUID{}, false
	}
	switch registry.Item(visit.taken.ItemID) {
	case registry.ItemWitherSkeletonSkull:
		if s.witherSkullPlaces(w, d) {
			return uuid.UUID{}, false
		}
	case registry.ItemCarvedPumpkin:
		if carvedPumpkinPlaces(w, d) {
			return uuid.UUID{}, false
		}
	}
	for _, target := range s.equipTargets(w, visit.taken, d) {
		if target.fits() {
			return target.uuid, true
		}
	}
	return uuid.UUID{}, false
}

func (s *Server) dispenseHoneycomb(w *world.World, visit dispenseVisit, d world.Dispense, dice *rules.JavaRandom) dispenseAct {
	tx, ty, tz := faceOffset(d.X, d.Y, d.Z, int32(d.Dir))
	use, ok := rules.HoneycombWax(w.BlockAt(tx, ty, tz))
	if !ok {
		s.dispenseDefaultDrop(w, visit, d, dice)
		return dispenseAct{}
	}
	s.setBlockAndTell(w, tx, ty, tz, use.State)
	s.broadcastLevelEvent(w, use.LevelEvent, tx, ty, tz, 0)
	s.broadcastSoundID(w, use.Sound, protocol.SoundCategoryBlock, float64(tx)+0.5, float64(ty)+0.5, float64(tz)+0.5, 1, 1)
	s.dispenseDefaultSound(w, d)
	s.dispenseAnimation(w, d)
	return dispenseAct{}
}
