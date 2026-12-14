package server

import (
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type mannequinLocated struct {
	ent        *mannequinEntity
	x, y, z    float64
	vx, vy, vz float64
	changed    int32
	onGround   bool
}

func (s *Server) mannequinLocated(l mannequinLocated) []mobDisk {
	ent := l.ent
	ctx := entityItemEnchContext(ent.w, l.x, l.y, l.z, int32(registry.EntityTypeMannequin))
	ctx.World = ent.w
	ctx.Rand = s.levelRng
	s.lockTick(&s.mannequinsMu)
	m := ent.mannequin
	if m.Dead {
		s.unlockTick(&s.mannequinsMu)
		return nil
	}
	minX, minY, _, maxX, maxY, _ := m.BlastBox()
	ctx.Body = bodyLootEntity(ent.w, mannequinEntityID, l.x, l.y, l.z, (maxX-minX)/2,
		rules.LootEntityFlags{OnGround: l.onGround}, int64(m.Age), [3]float64{l.vx, l.vy, l.vz})
	apply, remove, ticked := locatedPieces(m.Located(), m.EnchEquipment(), l.changed, ctx)
	entity.ApplyLocatedMods(m.Attributes, apply, remove)
	s.unlockTick(&s.mannequinsMu)
	body := enchantTarget{uuid: ent.uuid, x: l.x, y: l.y, z: l.z, width: maxX - minX, height: maxY - minY, vx: l.vx, vy: l.vy, vz: l.vz, entityID: m.ID}
	return s.applyLocated(ent.w, body, apply, ticked)
}
