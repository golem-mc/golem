package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

// Run the selector predicate after releasing the stands lock.
type standLocated struct {
	ent        *armorStandEntity
	x, y, z    float64
	vx, vy, vz float64
	onGround   bool
	changed    int32 // the event's Level: entity.LocatedMoved and a bit per changed piece
}

func (s *Server) standLocated(l standLocated) []mobDisk {
	ent := l.ent
	ctx := entityItemEnchContext(ent.w, l.x, l.y, l.z, int32(registry.EntityTypeArmorStand))
	ctx.World = ent.w
	s.lockTick(&s.armorStandsMu)
	st := ent.stand
	if st.Dead {
		s.unlockTick(&s.armorStandsMu)
		return nil
	}
	ctx.Rand = s.levelRng
	minX, minY, _, maxX, maxY, _ := st.BlastBox()
	ctx.Body = bodyLootEntity(ent.w, "minecraft:armor_stand", l.x, l.y, l.z, (maxX-minX)/2,
		rules.LootEntityFlags{OnGround: l.onGround}, int64(st.Age), [3]float64{l.vx, l.vy, l.vz})
	apply, remove, ticked := locatedPieces(st.Located(), st.EnchEquipment(), l.changed, ctx)
	var data []byte
	if len(apply)+len(remove) > 0 {
		a := st.Attributes()
		entity.ApplyLocatedMods(a, apply, remove)
		if st.OnAttributeUpdated() {
			standTracker.invalidatePistonGrid(s, ent)
		}
		if dirty := a.TakeDirty(); len(dirty) > 0 {
			data = attributesPayload(st.ID, dirty)
		}
	}
	watchers := trackedWatchers(ent.tracked)
	s.unlockTick(&s.armorStandsMu)
	if data != nil {
		s.tellWatchers(ent.w, watchers, []outbound{{id: protocol.IDPlayUpdateAttributes, data: data}})
	}
	body := enchantTarget{uuid: ent.uuid, x: l.x, y: l.y, z: l.z, width: maxX - minX, height: maxY - minY, vx: l.vx, vy: l.vy, vz: l.vz, entityID: st.ID}
	return s.applyLocated(ent.w, body, apply, ticked)
}

func locatedPieces(state *rules.LocatedState, pieces []rules.EnchPiece, changedMask int32, ctx *rules.EnchContext) (apply, remove, ticked []rules.LocatedAction) {
	for i, p := range pieces {
		changed := changedMask&(1<<i) != 0
		if changed || changedMask&entity.LocatedMoved != 0 {
			a, r := state.Step(p.Slot, p.Stack, ctx, changed)
			apply, remove = append(apply, a...), append(remove, r...)
		}
		if changedMask&entity.LocatedTick != 0 {
			ticked = append(ticked, rules.LocatedEffects(p.Stack, p.Slot, true, ctx, ctx.Rand)...)
		}
	}
	return apply, remove, ticked
}

func (s *Server) applyLocated(w *world.World, body enchantTarget, apply, ticked []rules.LocatedAction) []mobDisk {
	var disks []mobDisk
	for _, a := range append(apply, ticked...) {
		e := a.Entry.Effect
		if d, ok := diskOf(w, &e, a.Level, body); ok {
			disks = append(disks, d)
		}
		s.applyPackEffects(w, e, a.Level, body)
	}
	return disks
}
