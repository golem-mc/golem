package server

import (
	"slices"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

// Read rider state without taking the seat lock.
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
	return b.mountPairing(packets)
}

func (b *bodySeat) mountPairing(packets []outbound) []outbound {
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

// bodyMount's vehicleID, vehicleRef and seatList belong to fixturesMu.
type bodyMount struct {
	body    bodyRider
	w       *world.World
	rider   uuid.UUID
	id      int32
	vehicle uuid.UUID

	vehicleID  int32
	vehicleRef any
	seatList   []int32
	packet     atomic.Pointer[outbound]

	itemCollisionRoot uuid.UUID
	itemSeat          seatVehicle // Written and read by the item tick.

	live  func() bool
	place func(float64, float64, float64) bool
	save  func() nbt.CompoundTag
}

type bodyMountGroup struct {
	riders []*bodyMount
	items  int
}

// The caller holds the body's kind lock.
func mountBody[B bodyRider, S any](s *Server, k *trackedKind[B, S], b B, vehicle uuid.UUID, id int32,
	set func(B, float64, float64, float64), tag func(B) *nbt.OrderedCompound,
	prepare func(B, float64) float64,
) *bodyMount {
	mu := k.lock(s)
	_, fixture := any(b).(*fixtureEntity)
	present := func() bool {
		return (fixture || !k.dead(b)) && k.chunks(s).Contains(k.filing(b))
	}
	m := &bodyMount{body: b, w: k.world(b), rider: k.uuid(b), id: k.id(b), vehicle: vehicle, vehicleID: id}
	m.live = func() bool {
		mu.Lock()
		defer mu.Unlock()
		return present()
	}
	m.place = func(x, y, z float64) bool {
		mu.Lock()
		defer mu.Unlock()
		if b.riderSeat().mount.Load() != m || !present() {
			return false
		}
		if prepare != nil {
			y = prepare(b, y)
		}
		if p := k.pose(b); p.x != x || p.y != y || p.z != z {
			set(b, x, y, z)
			k.markTeleportedLocked(s, b)
		}
		return true
	}
	m.save = func() nbt.CompoundTag {
		mu.Lock()
		defer mu.Unlock()
		if b.riderSeat().mount.Load() != m || !present() {
			return nil
		}
		saved := tag(b)
		stripPassengerPluginData([]nbt.Tag{saved})
		return saved
	}
	return m
}

func (s *Server) newBodyMount(r bodyRider, vehicle uuid.UUID, id int32) *bodyMount {
	switch b := r.(type) {
	case *fixtureEntity:
		return mountBody(s, &fixtureTracker, b, vehicle, id, func(b *fixtureEntity, x, y, z float64) {
			b.x, b.y, b.z = x, y, z
			b.Refile(entity.ChunkAt(x, z))
		}, func(b *fixtureEntity) *nbt.OrderedCompound {
			return fixtureTagWithMode(b, b.kind, commandEntityTag)
		}, nil)
	case *armorStandEntity:
		return mountBody(s, &standTracker, b, vehicle, id, func(b *armorStandEntity, x, y, z float64) {
			b.stand.SetPos(x, y, z)
		}, func(b *armorStandEntity) *nbt.OrderedCompound {
			tag := armorStandDataTag(b)
			tag.Set("id", nbt.String(armorStandEntityID))
			return tag
		}, func(b *armorStandEntity, y float64) float64 {
			b.stand.ResetRidingMotion()
			return y
		})
	case *mannequinEntity:
		return mountBody(s, &mannequinTracker, b, vehicle, id, func(b *mannequinEntity, x, y, z float64) {
			b.mannequin.SetPos(x, y, z)
		}, func(b *mannequinEntity) *nbt.OrderedCompound {
			tag := mannequinTagAs(b, "")
			tag.Set("id", nbt.String(mannequinEntityID))
			return tag
		}, func(b *mannequinEntity, y float64) float64 {
			b.mannequin.ResetRidingMotion()
			return y - b.mannequin.VehicleAttachmentY()
		})
	case *itemEntity:
		return mountBody(s, &itemTracker, b, vehicle, id, s.setItemSeat, itemTag, nil)
	case *orbEntity:
		return mountBody(s, &orbTracker, b, vehicle, id, func(b *orbEntity, x, y, z float64) {
			b.orb.SetPos(x, y, z)
		}, orbTag, nil)
	case *tntEntity:
		return mountBody(s, &tntTracker, b, vehicle, id, func(b *tntEntity, x, y, z float64) {
			b.tnt.SetPos(x, y, z)
		}, tntTag, nil)
	case *fallingEntity:
		return mountBody(s, &fallingTracker, b, vehicle, id, func(b *fallingEntity, x, y, z float64) {
			b.fb.SetPos(x, y, z)
		}, fallingTag, nil)
	case *arrowEntity:
		return mountBody(s, &arrowTracker, b, vehicle, id, func(b *arrowEntity, x, y, z float64) {
			b.arrow.SetPos(x, y, z)
		}, arrowTag, nil)
	case *thrownEntity:
		return mountBody(s, &thrownTracker, b, vehicle, id, func(b *thrownEntity, x, y, z float64) {
			b.throwable.SetPos(x, y, z)
		}, thrownTag, nil)
	case *fireworkEntity:
		return mountBody(s, &fireworkTracker, b, vehicle, id, func(b *fireworkEntity, x, y, z float64) {
			b.rocket.SetPos(x, y, z)
		}, fireworkTag, nil)
	case *frameEntity:
		return snappedBodyMount(mountBody(s, &frameTracker, b, vehicle, id, func(b *frameEntity, x, y, z float64) {
			s.rehangFrameLocked(b, int32(x), int32(y), int32(z), b.dir)
			b.Refile(frameTracker.chunkOf(b))
		}, frameTag, nil))
	case *paintingEntity:
		return snappedBodyMount(mountBody(s, &paintingTracker, b, vehicle, id, func(b *paintingEntity, x, y, z float64) {
			paintingTracker.setPos(s, b, player.Position{X: x, Y: y, Z: z})
		}, paintingTag, nil))
	case *knotEntity:
		return snappedBodyMount(mountBody(s, &knotTracker, b, vehicle, id, func(b *knotEntity, x, y, z float64) {
			knotTracker.setPos(s, b, player.Position{X: x, Y: y, Z: z})
		}, func(b *knotEntity) *nbt.OrderedCompound { return knotTagAs(b, knotEntityID) }, nil))
	case *fangsEntity:
		return mountBody(s, &fangsTracker, b, vehicle, id, func(b *fangsEntity, x, y, z float64) {
			b.fangs.SetPos(x, y, z)
		}, fangsTag, nil)
	case *eyeEntity:
		return mountBody(s, &eyeTracker, b, vehicle, id, func(b *eyeEntity, x, y, z float64) {
			b.eye.SetPos(x, y, z)
		}, eyeTag, nil)
	case *endCrystalEntity:
		return mountBody(s, &endCrystalTracker, b, vehicle, id, func(b *endCrystalEntity, x, y, z float64) {
			b.crystal.SetPos(x, y, z)
		}, endCrystalTag, nil)
	case *boatEntity:
		return mountBody(s, &boatTracker, b, vehicle, id, func(b *boatEntity, x, y, z float64) {
			b.boat.SetPos(x, y, z)
		}, boatTag, func(b *boatEntity, y float64) float64 {
			b.boat.VX, b.boat.VY, b.boat.VZ = 0, 0, 0
			return y
		})
	case *minecartEntity:
		return mountBody(s, &minecartTracker, b, vehicle, id, func(b *minecartEntity, x, y, z float64) {
			b.cart.SetPos(x, y, z)
		}, minecartTag, func(b *minecartEntity, y float64) float64 {
			b.cart.VX, b.cart.VY, b.cart.VZ = 0, 0, 0
			return y
		})
	case *cloudEntity:
		return mountBody(s, &cloudTracker, b, vehicle, id, func(b *cloudEntity, x, y, z float64) {
			b.cloud.SetPos(x, y, z)
		}, cloudTag, nil)
	}
	return nil
}

func snappedBodyMount(m *bodyMount) *bodyMount {
	place := m.place
	m.place = func(x, y, z float64) bool {
		return place(float64(rules.BlockOf(x)), float64(rules.BlockOf(y)), float64(rules.BlockOf(z)))
	}
	return m
}

func (s *Server) linkBodyRider(r bodyRider, vehicle uuid.UUID, id int32) *bodyMount {
	m := s.newBodyMount(r, vehicle, id)
	if m == nil || !m.live() {
		return nil
	}
	s.mobsMu.Lock()
	s.fixturesMu.Lock()
	if !r.riderSeat().mount.CompareAndSwap(nil, m) {
		s.fixturesMu.Unlock()
		s.mobsMu.Unlock()
		return nil
	}
	s.bodyMounts = append(s.bodyMounts, m)
	if s.bodyMountsByVehicle == nil {
		s.bodyMountsByVehicle = make(map[uuid.UUID]bodyMountGroup)
	}
	group := s.bodyMountsByVehicle[vehicle]
	group.riders = append(slices.Clip(group.riders), m)
	if s.bodyMountsByRider == nil {
		s.bodyMountsByRider = make(map[uuid.UUID]*bodyMount)
	}
	s.bodyMountsByRider[m.rider] = m
	if _, ok := r.(*itemEntity); ok {
		s.ridingItems.Add(1)
		group.items++
	}
	s.bodyMountsByVehicle[vehicle] = group
	s.ridingBodies.Store(int32(len(s.bodyMounts)))
	var send mobSend
	var playSound bool
	if mount := s.happyGhastSeatVehicleLocked(m); mount != nil {
		sound := mount.SetSharedSeatOccupied(true)
		send, playSound = mobVoiceIDSend(m.w, mount, sound, 1, 1)
	}
	s.fixturesMu.Unlock()
	s.mobsMu.Unlock()
	if playSound {
		s.sendMobSends([]mobSend{send})
	}
	if ent, ok := r.(*mannequinEntity); ok {
		s.mannequinsMu.Lock()
		ent.mannequin.Pose = protocol.PoseStanding
		s.mannequinsMu.Unlock()
	}
	return m
}

// The caller holds mobsMu.
func (s *Server) happyGhastSeatVehicleLocked(m *bodyMount) *entity.Mob {
	mount, _ := s.mobByUUIDLocked(m.vehicle, s.dimensionOfWorld(m.w))
	if mount != nil && mount.w == m.w && mount.mob.Type == entity.TypeHappyGhast {
		return mount.mob
	}
	return nil
}

func (s *Server) bodyMountsOn(identity uuid.UUID, dst []*bodyMount) []*bodyMount {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	return append(dst, s.bodyMountsByVehicle[identity].riders...)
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
	s.mobsMu.Lock()
	s.fixturesMu.Lock()
	if !m.body.riderSeat().mount.CompareAndSwap(m, nil) {
		s.fixturesMu.Unlock()
		s.mobsMu.Unlock()
		return false
	}
	if i := slices.Index(s.bodyMounts, m); i >= 0 {
		s.bodyMounts = slices.Delete(s.bodyMounts, i, i+1)
	}
	group := s.bodyMountsByVehicle[m.vehicle]
	if _, ok := m.body.(*itemEntity); ok {
		s.ridingItems.Add(-1)
		group.items--
	}
	if len(group.riders) == 1 {
		delete(s.bodyMountsByVehicle, m.vehicle)
	} else {
		i := slices.Index(group.riders, m)
		group.riders = slices.Concat(group.riders[:i], group.riders[i+1:])
		s.bodyMountsByVehicle[m.vehicle] = group
	}
	if s.bodyMountsByRider[m.rider] == m {
		delete(s.bodyMountsByRider, m.rider)
	}
	s.ridingBodies.Store(int32(len(s.bodyMounts)))
	var send mobSend
	var playSound bool
	if mount := s.happyGhastSeatVehicleLocked(m); mount != nil {
		occupied := slices.ContainsFunc(s.bodyMounts, func(other *bodyMount) bool {
			return other.vehicle == m.vehicle && other.w == m.w
		})
		sound := mount.SetSharedSeatOccupied(occupied)
		send, playSound = mobVoiceIDSend(m.w, mount, sound, 1, 1)
	}
	s.fixturesMu.Unlock()
	s.mobsMu.Unlock()
	if playSound {
		s.sendMobSends([]mobSend{send})
	}
	return true
}
