package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type ridersOf uint8

const (
	ridersNone ridersOf = iota
	ridersBodies
	ridersAll
)

type summoner struct {
	spawn  func(s *Server, w *world.World, reason plugin.SpawnReason, name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	riders ridersOf
}

var summoners = map[command.SummonKind]summoner{
	command.SummonOrb:          {summonOrb, ridersAll},
	command.SummonItem:         {summonItem, ridersAll},
	command.SummonTNT:          {summonTNT, ridersAll},
	command.SummonArmorStand:   {summonArmorStand, ridersAll},
	command.SummonFallingBlock: {(*Server).summonFallingBlock, ridersAll},
	command.SummonArrow:        {(*Server).summonArrow, ridersAll},
	command.SummonThrown:       {(*Server).summonThrown, ridersAll},
	command.SummonPainting:     {(*Server).summonPainting, ridersAll},
	command.SummonFrame:        {(*Server).summonFrame, ridersAll},
	command.SummonFixture:      {(*Server).summonFixture, ridersBodies},
	command.SummonSaved:        {summonSaved, ridersAll},
	command.SummonBoat:         {(*Server).summonBoat, ridersNone},
	command.SummonMinecart:     {(*Server).summonMinecart, ridersNone},
}

func (ws worldScope) Summon(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	kind := command.SummonKindOf(name)
	if kind == command.SummonMob {
		return ws.summonMobTagged(name, x, y, z, tag)
	}
	sp, ok := summoners[kind]
	if !ok {
		return 0, uuid.Nil, errNotSimulated
	}
	var riders []nbt.Compound
	if sp.riders != ridersNone {
		tag, riders = splitBodyRiders(tag)
	}
	w := ws.in().w
	id, identity, err := sp.spawn(ws.srv, w, ws.summonReason(), name, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	switch sp.riders {
	case ridersBodies:
		ws.srv.standBodyRiders(w, identity, x, y, z, riders)
	case ridersAll:
		if typ, known := registry.EntityTypeByName(name); !known || typ.CanSerialize() {
			ws.srv.standBodyRiders(w, identity, x, y, z, riders)
			ws.seatSummonedMobs(identity, x, y, z, tag)
		}
	}
	ws.logSummon("summoned", "name", name, "x", x, "y", y, "z", z)
	return id, identity, nil
}

func summonArmorStand(s *Server, w *world.World, reason plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	e, err := s.summonArmorStand(w, x, y, z, tag, reason)
	if err != nil {
		return 0, uuid.Nil, err
	}
	return e.stand.ID, e.uuid, nil
}

func summonSaved(s *Server, w *world.World, _ plugin.SpawnReason, name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	return s.summonSaved(w, name, x, y, z, tag)
}

func (ws worldScope) summonMobTagged(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	id, snap, err := ws.summonMob(name, x, y, z, tag)
	if err != nil || snap == nil {
		return id, uuid.Nil, err
	}
	ws.srv.standBodyRiders(ws.in().w, snap.uuid, snap.pos.X, snap.pos.Y, snap.pos.Z, riders)
	return id, snap.uuid, nil
}

func summonOrb(s *Server, w *world.World, reason plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	identity, tagged, err := s.summonIdentity(tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	value, _ := nbt.ShortField(tag, "Value")
	it := s.newOrbEntity(w, x, y, z, 0, 0, 0, int(value))
	applyOrbTag(it, tag)
	if tagged {
		it.uuid = identity
	}
	it.orb.SetPos(x, y, z)
	it.orb.Value = int(value)
	it.orb.NoGravity = nbt.BoolField(tag, "NoGravity")
	it.sentVX, it.sentVY, it.sentVZ = it.orb.VX, it.orb.VY, it.orb.VZ
	s.registerOrb(it)
	return it.orb.ID, it.uuid, nil
}

func summonTNT(s *Server, w *world.World, reason plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	identity, tagged, err := s.summonIdentity(tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	fuse := entity.TNTDefaultFuse
	if v, ok := nbt.ShortField(tag, "fuse"); ok {
		fuse = int(v)
	}
	it := s.newTNTEntity(w, x, y, z, fuse, 0, uuid.Nil, false)
	if it == nil {
		return 0, uuid.Nil, errNotSimulated
	}
	applyTNTTag(it, tag)
	if tagged {
		it.uuid = identity
	}
	it.tnt.SetPos(x, y, z)
	it.tnt.Fuse = fuse
	it.tnt.NoGravity = nbt.BoolField(tag, "NoGravity")
	it.tnt.OwnerID = s.resolveOwner(it.ownerUUID)
	s.registerTNT(it)
	return it.tnt.ID, it.uuid, nil
}

func summonItem(s *Server, w *world.World, reason plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	var stack protocol.ItemStack
	if item, has := nbt.Get[nbt.Compound](tag, "Item"); has {
		var whole bool
		if stack, whole = registry.StoredStack(item); !whole {
			return 0, uuid.Nil, errNotSimulated
		}
	}
	identity, tagged, err := s.summonIdentity(tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	pickupDelay, _ := nbt.LongValue(tag["PickupDelay"])
	vx, vy, vz := entityMotionOfTag(tag)
	it := s.newItemEntity(w, stack, x, y, z, vx, vy, vz, int(pickupDelay))
	applyItemTag(it, tag)
	if tagged {
		it.uuid = identity
	}
	it.item.SetPos(x, y+entity.ItemHalfSize, z)
	it.item.Stack = stack
	it.item.NoGravity = nbt.BoolField(tag, "NoGravity")
	it.item.PickupDelay = int(pickupDelay)
	it.spawnReason = spawnReasonCode(reason)
	s.registerItem(it)
	s.itemsSpawned(reason, it)
	return it.item.ID, it.uuid, nil
}

func pair(err error, ident func() (int32, uuid.UUID)) (int32, uuid.UUID, error) {
	if err != nil {
		return 0, uuid.Nil, err
	}
	id, who := ident()
	return id, who, nil
}
