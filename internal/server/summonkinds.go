package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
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
	command.SummonOrb:          {(*Server).summonOrb, ridersAll},
	command.SummonItem:         {(*Server).summonItem, ridersAll},
	command.SummonTNT:          {(*Server).summonTNT, ridersAll},
	command.SummonArmorStand:   {(*Server).summonArmorStandKind, ridersAll},
	command.SummonFallingBlock: {(*Server).summonFallingBlock, ridersAll},
	command.SummonArrow:        {(*Server).summonArrow, ridersAll},
	command.SummonThrown:       {(*Server).summonThrown, ridersAll},
	command.SummonPainting:     {summonLoadedKind(paintingOfTag, &paintingTracker, paintingEntityID, true), ridersAll},
	command.SummonFrame:        {summonLoadedKind(frameOfTag, &frameTracker, "", true), ridersAll},
	command.SummonFixture:      {summonLoadedKind(fixtureOfTag, &fixtureTracker, "", false), ridersBodies},
	command.SummonSaved:        {(*Server).summonSaved, ridersAll},
	command.SummonBoat:         {(*Server).summonBoat, ridersNone},
	command.SummonMinecart:     {(*Server).summonMinecart, ridersNone},
}

func summonLoadedKind[B comparable, S any](ofTag func(*Server, *world.World, nbt.Compound) B, k *trackedKind[B, S], typeID string, hung bool) func(*Server, *world.World, plugin.SpawnReason, string, float64, float64, float64, nbt.Compound) (int32, uuid.UUID, error) {
	return func(s *Server, w *world.World, _ plugin.SpawnReason, name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
		if typeID != "" {
			name = typeID
		}
		compound := summonTag(tag, name, x, y, z)
		if hung {
			compound["block_pos"] = nbt.IntArray{rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z)}
		}
		b, err := summonLoaded(s, w, x, z, compound, ofTag, k.uuid)
		if err != nil {
			return 0, uuid.Nil, err
		}
		k.register(s, b)
		return k.id(b), k.uuid(b), nil
	}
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

func (s *Server) summonArmorStandKind(w *world.World, reason plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	e, err := s.summonArmorStand(w, x, y, z, tag, reason)
	if err != nil {
		return 0, uuid.Nil, err
	}
	return e.stand.ID, e.uuid, nil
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

func (s *Server) summonOrb(w *world.World, _ plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	identity, err := s.summonIdentity(tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	value, _ := nbt.ShortField(tag, "Value")
	it := s.newOrbEntity(w, x, y, z, 0, 0, 0, int(value))
	applyOrbTag(it, tag)
	it.uuid = identity
	it.orb.SetPos(x, y, z)
	it.orb.Value = int(value)
	it.sentVX, it.sentVY, it.sentVZ = it.orb.VX, it.orb.VY, it.orb.VZ
	orbTracker.register(s, it)
	return it.orb.ID, it.uuid, nil
}

func (s *Server) summonTNT(w *world.World, _ plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	identity, err := s.summonIdentity(tag)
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
	it.uuid = identity
	it.tnt.SetPos(x, y, z)
	it.tnt.Fuse = fuse
	it.tnt.OwnerID = s.resolveOwner(it.ownerUUID)
	tntTracker.register(s, it)
	return it.tnt.ID, it.uuid, nil
}

func (s *Server) summonItem(w *world.World, reason plugin.SpawnReason, _ string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	var stack protocol.ItemStack
	if item, has := nbt.Get[nbt.Compound](tag, "Item"); has {
		var whole bool
		if stack, whole = registry.StoredStack(item); !whole {
			return 0, uuid.Nil, errNotSimulated
		}
	}
	identity, err := s.summonIdentity(tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	pickupDelay, _ := nbt.LongValue(tag["PickupDelay"])
	vx, vy, vz := entityMotionOfTag(tag)
	it := s.newItemEntity(w, stack, x, y, z, vx, vy, vz, int(pickupDelay))
	applyItemTag(it, tag)
	it.uuid = identity
	it.item.SetPos(x, y+entity.ItemHalfSize, z)
	it.item.Stack = stack
	it.item.PickupDelay = int(pickupDelay)
	it.spawnReason = spawnReasonCode(reason)
	s.registerItem(it)
	s.itemsSpawned(reason, it)
	return it.item.ID, it.uuid, nil
}
