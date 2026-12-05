package server

import (
	"math"

	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/google/uuid"
)

func (s *Server) summonSaved(w *world.World, _ plugin.SpawnReason, name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	compound := summonTag(tag, name, x, y, z)
	if woken, fresh := s.wakeChunkOnce(s.dimensionOfWorld(w),
		world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}); fresh {
		s.registerWake(woken)
	}
	var (
		id       int32
		identity uuid.UUID
		register func()
	)
	if k := savedByType[name]; k != nil {
		if i, who, reg, ok := k.summon(s, w, compound); ok {
			id, identity, register = i, who, reg
		}
	}
	switch name {
	case "minecraft:lightning_bolt":
		if e := s.boltOfTag(w, compound); e != nil {
			id, identity, register = e.bolt.ID, e.uuid, func() { boltTracker.register(s, e) }
		}
	case knotEntityID:
		cx, cy, cz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
		var ok bool
		if identity, ok = entityUUIDOfTag(compound); !ok {
			return 0, uuid.Nil, errNotSimulated
		}
		k := &knotEntity{id: s.nextEntity(), uuid: identity, w: w, x: cx, y: cy, z: cz,
			entityCounters: entityCountersOf(compound),
			invulnerable:   nbt.BoolField(compound, "Invulnerable"), custom: customNameOfTag(compound),
			look: entityLookOf(compound)}
		k.tags.Reset(tagsOfTag(compound))
		id, register = k.id, func() { knotTracker.register(s, k) }
	}
	if register == nil {
		return 0, uuid.Nil, errNotSimulated
	}
	if s.liveEntityUUID(identity) {
		return 0, uuid.Nil, command.ErrDuplicateUUID
	}
	register()
	return id, identity, nil
}

func (s *Server) summonIdentity(tag nbt.Compound) (uuid.UUID, error) {
	identity, tagged := entityUUIDOfTag(tag)
	if !tagged {
		return uuid.New(), nil
	}
	if s.liveEntityUUID(identity) {
		return uuid.Nil, command.ErrDuplicateUUID
	}
	return identity, nil
}

func (s *Server) fangsOfTag(w *world.World, compound nbt.Compound) *fangsEntity {
	x, y, z, ok := entityPositionOfTag(compound)
	if !ok {
		return nil
	}
	identity, ok := entityUUIDOfTag(compound)
	if !ok {
		return nil
	}
	yaw, _ := entityRotationOfTag(compound)
	it := &fangsEntity{
		fangs: entity.NewEvokerFangs(s.nextEntity(), x, y, z, float64(yaw)*math.Pi/180, 0, 0),
		w:     w,
		uuid:  identity,
	}
	applyFangsTag(it, compound, 0)
	return it
}

func (s *Server) boltOfTag(w *world.World, tag nbt.Compound) *boltEntity {
	x, y, z, ok := entityPositionOfTag(tag)
	if !ok {
		return nil
	}
	identity, ok := entityUUIDOfTag(tag)
	if !ok {
		return nil
	}
	id := s.nextEntity()
	it := &boltEntity{bolt: entity.NewBolt(id, x, y, z, false, entity.NewDice(s.entitySeed(id))), w: w, uuid: identity}
	applyBoltTag(it, tag)
	return it
}
