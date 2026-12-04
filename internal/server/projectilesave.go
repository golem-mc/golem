package server

import (
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

func putProjectileFields(tag nbt.CompoundTag, owner uuid.UUID, leftOwner, shot bool) {
	if owner != uuid.Nil {
		tag.Set("Owner", nbt.UUIDToIntArray(owner))
	}
	if leftOwner {
		tag.Set("LeftOwner", boolTag(true))
	}
	tag.Set("HasBeenShot", boolTag(shot))
}

func thrownSavesItem(kind entity.ThrownKind) bool {
	switch kind {
	case entity.ThrownDragonFireball, entity.ThrownWindCharge, entity.ThrownBreezeWindCharge,
		entity.ThrownWitherSkull, entity.ThrownShulkerBullet, entity.ThrownLlamaSpit:
		return false
	}
	return true
}

func thrownDefaultItem(kind entity.ThrownKind, id string) string {
	switch kind {
	case entity.ThrownWindCharge, entity.ThrownBreezeWindCharge:
		return "minecraft:wind_charge"
	case entity.ThrownDragonFireball, entity.ThrownSmallFireball, entity.ThrownLargeFireball:
		return "minecraft:fire_charge"
	case entity.ThrownWitherSkull:
		return "minecraft:wither_skeleton_skull"
	case entity.ThrownShulkerBullet, entity.ThrownLlamaSpit:
		return "minecraft:shulker_shell"
	}
	return id
}

func putBulletFields(tag nbt.CompoundTag, ent *thrownEntity) {
	t := ent.throwable
	if t.Kind != entity.ThrownShulkerBullet || t.Bullet == nil {
		return
	}
	steps, dir, dx, dy, dz := t.BulletSave()
	if ent.targetUUID != uuid.Nil {
		tag.Set("Target", nbt.UUIDToIntArray(ent.targetUUID))
	}
	if dir >= 0 {
		tag.Set("Dir", nbt.Byte(uint8(dir)))
	}
	tag.Set("Steps", nbt.Int(steps))
	tag.Set("TXD", nbt.Double(dx))
	tag.Set("TYD", nbt.Double(dy))
	tag.Set("TZD", nbt.Double(dz))
}

func readBulletFields(t *entity.Thrown, compound nbt.Compound) uuid.UUID {
	if t.Kind != entity.ThrownShulkerBullet {
		return uuid.Nil
	}
	dir := int8(-1)
	if d, ok := nbt.Get[nbt.Tag](compound, "Dir"); ok {
		if v, ok := nbt.IntValue(d); ok {
			dir = int8(max(v%6, -(v % 6)))
		}
	}
	t.RestoreBullet(0, intFieldOr(compound, "Steps", 0), dir,
		nbt.DoubleFieldOr(compound, "TXD", 0), nbt.DoubleFieldOr(compound, "TYD", 0), nbt.DoubleFieldOr(compound, "TZD", 0))
	return entityUUIDFieldOf(compound, "Target")
}

// Call without player or mob locks. Resolving the target takes both.
func (s *Server) resolveBulletTarget(it *thrownEntity) {
	t := it.throwable
	if t.Kind != entity.ThrownShulkerBullet || t.Bullet == nil || it.targetUUID == uuid.Nil || t.BulletTargetID() != 0 {
		return
	}
	t.SetBulletTarget(s.resolveOwner(it.targetUUID))
}

func (s *Server) entityIdentityOf(id int32) uuid.UUID {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clients {
		if c.player.EntityID == id {
			return c.player.UUID
		}
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for _, ent := range dim.mobs.book {
			if ent.mob.ID == id {
				return ent.uuid
			}
		}
	}
	return uuid.Nil
}
