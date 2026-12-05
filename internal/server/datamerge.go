package server

import (
	"bytes"
	"reflect"
	"sync"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

type dataMerger interface {
	mergeData(e *entitySnapshot, data nbt.Compound)
}

// apply runs under the kind's lock and returns the metadata payload to tell the watchers, if any.
func mergeData[B any, S any](s *Server, k *trackedKind[B, S], ref B, apply func() []byte) []uuid.UUID {
	mu := k.lock(s)
	mu.Lock()
	payload := apply()
	k.invalidatePistonGrid(s, ref)
	watchers := trackedWatchers(k.track(ref).tracked)
	w := k.world(ref)
	mu.Unlock()
	s.sendEntityMetadata(w, watchers, payload)
	return watchers
}

func mergeFields[B any, S any](s *Server, k *trackedKind[B, S], ref B, fields func(B) metaFields, apply func()) {
	mergeData(s, k, ref, func() []byte {
		before := fields(ref)
		apply()
		return metadataChanges(k.id(ref), before, fields(ref))
	})
}

func (e *entitySnapshot) renameTo(tag nbt.Tag) {
	e.baseName, e.nameOnce = nil, sync.Once{}
	e.setCustomName(tag)
}

func (b *orbEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	mergeFields(e.srv, &orbTracker, b, orbFields, func() { applyOrbTag(b, data) })
}

func (b *tntEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	owner := e.srv.resolveOwner(entityUUIDFieldOf(data, "owner"))
	mergeData(e.srv, &tntTracker, b, func() []byte {
		before := tntMetadataStateOf(b)
		applyTNTTag(b, data)
		b.tnt.OwnerID = owner
		now := tntMetadataStateOf(b)
		return tntMetadataTable(b.tnt.ID, &now, &before, false)
	})
}

func (b *endCrystalEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	mergeData(e.srv, &endCrystalTracker, b, func() []byte {
		applyEndCrystalTag(b, data)
		b.teleported = true
		return endCrystalMetadata(b, true)
	})
}

func (b *arrowEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	mergeData(e.srv, &arrowTracker, b, func() []byte { applyArrowTag(b, data); return nil })
}

func (b *minecartEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	mergeData(e.srv, &minecartTracker, b, func() []byte { applyMinecartTag(b, data); return nil })
}

func (b *boatEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	var (
		w       *world.World
		id      int32
		held    int32
		leashed bool
	)
	mergeData(e.srv, &boatTracker, b, func() []byte {
		before := boatFields(b)
		held = b.holder
		applyBoatTag(b, data)
		w, id, leashed = b.w, b.boat.ID, b.leash.set()
		return metadataChanges(b.boat.ID, before, boatFields(b))
	})
	if held != 0 && !leashed {
		e.srv.leashLetGo(w, id, held)
	}
}

func (b *cloudEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	mergeData(e.srv, &cloudTracker, b, func() []byte {
		before, name := b.cloudState(), b.custom
		applyCloudTag(b, data)
		b.teleported = true
		e.renameTo(b.custom.tag())
		return cloudMetadataTable(b, before, true, name)
	})
}

func (b *fireworkEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	owner := e.srv.resolveOwner(entityUUIDFieldOf(data, "Owner"))
	mergeData(e.srv, &fireworkTracker, b, func() []byte {
		before := fireworkMetadataStateOf(b)
		applyFireworkTag(b, data)
		b.ownerID, b.rocket.OwnerID = owner, owner
		b.teleported = true
		e.renameTo(b.custom.tag())
		return fireworkMetadataTable(b, &before)
	})
}

func (b *paintingEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	mergeData(e.srv, &paintingTracker, b, func() []byte {
		before := paintingMetadataStateOf(b)
		applyPaintingTag(b, data)
		b.teleported = true
		e.renameTo(b.custom.tag())
		return paintingMetadataTable(b, &before)
	})
}

func (b *fallingEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	mergeFields(e.srv, &fallingTracker, b, fallingFields, func() { applyFallingTag(b, data) })
}

func (b *thrownEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	owner := e.srv.resolveOwner(entityUUIDFieldOf(data, "Owner"))
	target := e.srv.resolveOwner(entityUUIDFieldOf(data, "Target"))
	mergeData(e.srv, &thrownTracker, b, func() []byte {
		applyThrownTag(b, data)
		b.throwable.OwnerID = owner
		b.throwable.SetBulletTarget(target)
		return thrownMetadataPayload(b, true)
	})
}

func (b *fangsEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	owner := e.srv.resolveOwner(entityUUIDFieldOf(data, "Owner"))
	mergeFields(e.srv, &fangsTracker, b, (*fangsEntity).fields, func() {
		applyFangsTag(b, data, owner)
		e.renameTo(b.custom.tag())
		b.teleported = true
	})
}

func (b *boltEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	mergeFields(e.srv, &boltTracker, b, (*boltEntity).fields, func() {
		applyBoltTag(b, data)
		e.renameTo(b.custom.tag())
		b.teleported = true
	})
}

func (b *eyeEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	var (
		w      *world.World
		motion []byte
	)
	watchers := mergeData(e.srv, &eyeTracker, b, func() []byte {
		before := eyeFields(b)
		vx, vy, vz := b.eye.VX, b.eye.VY, b.eye.VZ
		applyEyeTag(b, data)
		e.renameTo(b.custom.tag())
		b.teleported = true
		w = b.w
		if vx != b.eye.VX || vy != b.eye.VY || vz != b.eye.VZ {
			motion = entityVelocityPayload(b.eye.ID, b.eye.VX, b.eye.VY, b.eye.VZ)
		}
		return metadataChanges(b.eye.ID, before, eyeFields(b))
	})
	if motion != nil {
		e.srv.tellWatchers(w, watchers, []outbound{{id: protocol.IDPlaySetEntityMotion, data: motion}})
	}
}

func (b *armorStandEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	s := e.srv
	s.armorStandsMu.Lock()
	before := armorStandEquipment(b)
	applyArmorStandTag(b, data)
	standTracker.invalidatePistonGrid(s, b)
	payload := armorStandMetadataPayload(b, true)
	markArmorStandMetadata(b)
	equipment := armorStandEquipment(b)
	watchers := trackedWatchers(b.tracked)
	w := b.w
	s.armorStandsMu.Unlock()
	packets := []outbound{{id: protocol.IDPlayEntityMetadata, data: payload}}
	if !bytes.Equal(before, equipment) {
		packets = append(packets, outbound{id: protocol.IDPlayEntityEquipment, data: equipment})
	}
	s.tellWatchers(w, watchers, packets)
}

func (b *frameEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	s := e.srv
	s.framesMu.Lock()
	before, rot := b.item, b.rotation
	applyFrameFields(b, data)
	if dir := frameFacingOf(data); dir != b.dir {
		s.rehangFrameLocked(b, b.x, b.y, b.z, dir)
	}
	payload := frameMetadataPayload(b, true)
	tell := frameTellOf(b)
	changed := rot != b.rotation || !reflect.DeepEqual(before, b.item)
	watchers := trackedWatchers(b.tracked)
	s.framesMu.Unlock()
	s.sendEntityMetadata(tell.w, watchers, payload)
	if changed {
		s.frameSignalChanged(tell)
	}
}

func (b *mannequinEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	e.srv.setMannequinData(b, data)
}

func (b *fixtureEntity) mergeData(e *entitySnapshot, data nbt.Compound) {
	e.srv.setFixtureData(b, data)
}
