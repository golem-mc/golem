package server

import (
	"slices"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

// bodySeat links a nonliving rider to the seat pass without taking the seat
// lock in its physics, save or pairing code.
type bodySeat struct {
	mount      atomic.Pointer[bodyMount]
	passengers atomic.Pointer[outbound]
}

func (b *bodySeat) riderSeat() *bodySeat { return b }

func (b *bodySeat) riding() bool { return b.mount.Load() != nil }

func (b *bodySeat) seatPairing(packets []outbound) []outbound {
	if packet := b.passengers.Load(); packet != nil {
		packets = append(packets, *packet)
	}
	if m := b.mount.Load(); m != nil {
		if packet := m.packet.Load(); packet != nil {
			return append(packets, *packet)
		}
	}
	return packets
}

func (b *bodySeat) saveMounted(tag *nbt.OrderedCompound) *nbt.OrderedCompound {
	if m := b.mount.Load(); m != nil {
		tag.Set(savedVehicleKey, nbt.UUIDToIntArray(m.vehicle))
	}
	return tag
}

type savedBodySeat struct {
	body    bodyRider
	vehicle uuid.UUID
}

type bodyRider interface {
	riderSeat() *bodySeat
}

// bodyMount's vehicleID and seatList belong to fixturesMu. The paired packet
// is published for the tracker's readers under their own kind locks.
type bodyMount struct {
	body    bodyRider
	w       *world.World
	rider   uuid.UUID
	id      int32
	vehicle uuid.UUID

	vehicleID int32
	seatList  []int32
	packet    atomic.Pointer[outbound]

	live  func() bool
	place func(float64, float64, float64) bool
	save  func() nbt.CompoundTag
}

// mountBody uses the kind's filing and pose while its lock is held, so a
// rider unloaded or replaced since the seat pass began cannot be moved.
func mountBody[B bodyRider, S any](s *Server, k *trackedKind[B, S], b B, vehicle uuid.UUID, id int32,
	set func(B, float64, float64, float64), tag func(B) *nbt.OrderedCompound,
) *bodyMount {
	mu := k.lock(s)
	// A marker is excluded from tracking but can still ride.
	_, fixture := any(b).(*fixtureEntity)
	present := func() bool {
		return (fixture || !k.dead(b)) && k.chunks(s).Contains(k.filing(b))
	}
	return &bodyMount{
		body: b, w: k.world(b), rider: k.uuid(b), id: k.id(b), vehicle: vehicle, vehicleID: id,
		live: func() bool {
			mu.Lock()
			defer mu.Unlock()
			return present()
		},
		place: func(x, y, z float64) bool {
			mu.Lock()
			defer mu.Unlock()
			if !present() {
				return false
			}
			if p := k.pose(b); p.x != x || p.y != y || p.z != z {
				set(b, x, y, z)
				k.markTeleportedLocked(s, b)
			}
			return true
		},
		save: func() nbt.CompoundTag {
			mu.Lock()
			defer mu.Unlock()
			if !present() {
				return nil
			}
			return tag(b)
		},
	}
}

func (s *Server) newBodyMount(r bodyRider, vehicle uuid.UUID, id int32) *bodyMount {
	switch b := r.(type) {
	case *fixtureEntity:
		return mountBody(s, &fixtureTracker, b, vehicle, id, func(b *fixtureEntity, x, y, z float64) {
			b.x, b.y, b.z = x, y, z
			b.Refile(entity.ChunkAt(x, z))
		}, func(b *fixtureEntity) *nbt.OrderedCompound {
			return fixtureTagWithMode(b, b.kind, commandEntityTag)
		})
	case *itemEntity:
		return mountBody(s, &itemTracker, b, vehicle, id, func(b *itemEntity, x, y, z float64) {
			b.item.SetPos(x, y+entity.ItemHalfSize, z)
			if s.itemCols != nil {
				s.itemCols.add(b)
			}
		}, itemTag)
	case *orbEntity:
		return mountBody(s, &orbTracker, b, vehicle, id, func(b *orbEntity, x, y, z float64) {
			b.orb.SetPos(x, y, z)
		}, orbTag)
	case *tntEntity:
		return mountBody(s, &tntTracker, b, vehicle, id, func(b *tntEntity, x, y, z float64) {
			b.tnt.SetPos(x, y, z)
		}, tntTag)
	case *fallingEntity:
		return mountBody(s, &fallingTracker, b, vehicle, id, func(b *fallingEntity, x, y, z float64) {
			b.fb.SetPos(x, y, z)
		}, fallingTag)
	case *frameEntity:
		m := mountBody(s, &frameTracker, b, vehicle, id, func(b *frameEntity, x, y, z float64) {
			s.rehangFrameLocked(b, int32(x), int32(y), int32(z), b.dir)
			b.Refile(frameTracker.chunkOf(b))
		}, frameTag)
		place := m.place
		m.place = func(x, y, z float64) bool {
			// vanilla: BlockAttachedEntity.setPos
			return place(float64(rules.BlockOf(x)), float64(rules.BlockOf(y)), float64(rules.BlockOf(z)))
		}
		return m
	case *endCrystalEntity:
		return mountBody(s, &endCrystalTracker, b, vehicle, id, func(b *endCrystalEntity, x, y, z float64) {
			b.crystal.SetPos(x, y, z)
		}, endCrystalTag)
	case *cloudEntity:
		return mountBody(s, &cloudTracker, b, vehicle, id, func(b *cloudEntity, x, y, z float64) {
			b.cloud.SetPos(x, y, z)
		}, cloudTag)
	}
	return nil
}

func (s *Server) linkBodyRider(r bodyRider, vehicle uuid.UUID, id int32) *bodyMount {
	m := s.newBodyMount(r, vehicle, id)
	if m == nil || !m.live() {
		return nil
	}
	s.fixturesMu.Lock()
	if !r.riderSeat().mount.CompareAndSwap(nil, m) {
		s.fixturesMu.Unlock()
		return nil
	}
	s.bodyMounts = append(s.bodyMounts, m)
	s.ridingBodies.Store(int32(len(s.bodyMounts)))
	s.fixturesMu.Unlock()
	return m
}

func (s *Server) restoreBodyRider(seat savedBodySeat) {
	m := s.linkBodyRider(seat.body, seat.vehicle, 0)
	if m == nil {
		return
	}
	// A loaded rider is already aboard when the mob ticks before the seat pass.
	s.mobsMu.Lock()
	if mount, _ := s.mobByUUIDLocked(m.vehicle, s.dimensionOfWorld(m.w)); mount != nil && mount.w == m.w {
		mount.mob.SetFixtureOccupied(true)
	}
	s.mobsMu.Unlock()
}

func (s *Server) bodyMountsOn(identity uuid.UUID, dst []*bodyMount) []*bodyMount {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	for _, m := range s.bodyMounts {
		if m.vehicle == identity {
			dst = append(dst, m)
		}
	}
	return dst
}

func (s *Server) bodyMountSnapshot(w *world.World, identity uuid.UUID) *entitySnapshot {
	for _, e := range (worldScope{srv: s}).Entities(command.EntityQuery{UUID: &identity, Dimension: s.dimensionOfWorld(w).name}) {
		if snap, ok := e.(*entitySnapshot); ok {
			return snap
		}
	}
	return nil
}

func (s *Server) unlinkBodyRider(m *bodyMount) bool {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	if !m.body.riderSeat().mount.CompareAndSwap(m, nil) {
		return false
	}
	if i := slices.Index(s.bodyMounts, m); i >= 0 {
		s.bodyMounts = slices.Delete(s.bodyMounts, i, i+1)
	}
	s.ridingBodies.Store(int32(len(s.bodyMounts)))
	return true
}
