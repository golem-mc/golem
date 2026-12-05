package server

import (
	"slices"

	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/world"
)

type dimensionCrosser interface {
	crossTo(s *Server, to *dimension, move command.Move) (alive bool, from *world.World, oldID int32, register func())
}

func dropFromList[B comparable, S any](s *Server, k *trackedKind[B, S], b B) {
	k.unfile(b)
	list := k.list(s)
	*list = slices.DeleteFunc(*list, func(o B) bool { return o == b })
}

// The twin registers after the kind's lock is released, as that takes the player list lock.
func crossWith[B comparable, S any](s *Server, k *trackedKind[B, S], ref B, at command.Move, twinAt func() B, retire func(), arrive func(B) func()) (alive bool, from *world.World, oldID int32, register func()) {
	var twin B
	mu := k.lock(s)
	mu.Lock()
	if alive = !k.dead(ref) && slices.Contains(*k.list(s), ref); alive {
		if twin = twinAt(); twin != *new(B) {
			retire()
		}
	}
	mu.Unlock()
	if twin == *new(B) {
		return alive, nil, 0, nil
	}
	if k.crossed != nil {
		k.crossed(s, twin, at.Pos)
	}
	return alive, k.world(ref), k.id(ref), arrive(twin)
}

func crossKind[B comparable, S any](s *Server, k *trackedKind[B, S], ref B, at command.Move, twinAt func() B, retire func()) (bool, *world.World, int32, func()) {
	return crossWith(s, k, ref, at, twinAt, retire, func(twin B) func() { return func() { k.register(s, twin) } })
}

func (b *itemEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &itemTracker, b, m, func() *itemEntity { return s.itemTwinAt(b, to, m.Pos) },
		func() { b.item.Dead, s.itemHasDead = true, true })
}

func (b *arrowEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &arrowTracker, b, m, func() *arrowEntity { return s.arrowTwinAt(b, to, m.Pos) },
		func() { b.arrow.Dead, s.arrowHasDead = true, true })
}

func (b *orbEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &orbTracker, b, m, func() *orbEntity { return s.orbTwinAt(b, to, m.Pos) },
		func() { b.orb.Dead, s.orbHasDead = true, true })
}

func (b *tntEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &tntTracker, b, m, func() *tntEntity { return s.tntTwinAt(b, to, m.Pos) },
		func() { b.tnt.Dead, s.tntHasDead = true, true })
}

func (b *fallingEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &fallingTracker, b, m, func() *fallingEntity { return s.fallingTwinAt(b, to, m.Pos) },
		func() { b.fb.Dead, s.fallingHasDead = true, true })
}

func (b *thrownEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &thrownTracker, b, m, func() *thrownEntity { return s.thrownTwinAt(b, to, m.Pos) },
		func() { b.throwable.Dead = true; dropFromList(s, &thrownTracker, b) })
}

func (b *armorStandEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &standTracker, b, m, func() *armorStandEntity { return s.armorStandTwinAt(b, to, m.Pos) },
		func() { b.stand.Dead, s.standHasDead = true, true })
}

func (b *mannequinEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &mannequinTracker, b, m, func() *mannequinEntity { return s.mannequinTwinAt(b, to, m) },
		func() { b.mannequin.Dead = true; dropFromList(s, &mannequinTracker, b) })
}

func (b *cloudEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &cloudTracker, b, m, func() *cloudEntity { return s.cloudTwinAt(b, to, m.Pos) },
		func() { b.cloud.Dead = true; dropFromList(s, &cloudTracker, b) })
}

func (b *fireworkEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &fireworkTracker, b, m, func() *fireworkEntity { return s.fireworkTwinAt(b, to, m.Pos) },
		func() { b.rocket.Dead = true; dropFromList(s, &fireworkTracker, b) })
}

func (b *bobberEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &bobberTracker, b, m, func() *bobberEntity { return s.bobberTwinAt(b, to, m.Pos) },
		func() { b.hook.Dead = true; dropFromList(s, &bobberTracker, b) })
}

func (b *knotEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &knotTracker, b, m, func() *knotEntity { return s.knotTwinAt(b, to, m.Pos) },
		func() { dropFromList(s, &knotTracker, b) })
}

func (b *paintingEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &paintingTracker, b, m, func() *paintingEntity { return s.paintingTwinAt(b, to, m.Pos) },
		func() { paintingTracker.unlistLocked(s, b) })
}

func (b *frameEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &frameTracker, b, m, func() *frameEntity { return s.frameTwinAt(b, to, m.Pos) },
		func() { frameTracker.unlistLocked(s, b) })
}

func (b *endCrystalEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &endCrystalTracker, b, m, func() *endCrystalEntity { return s.endCrystalTwinAt(b, to.w, m.Pos) },
		func() { b.crystal.Dead = true; dropFromList(s, &endCrystalTracker, b) })
}

func (b *fixtureEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	k := fixtureTracker
	k.dead = func(f *fixtureEntity) bool { return f.dead }
	return crossKind(s, &k, b, m, func() *fixtureEntity { return s.fixtureTwinAt(b, to, m.Pos) },
		func() { k.unlistLocked(s, b) })
}

func (b *fangsEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &fangsTracker, b, m, func() *fangsEntity {
		twin := s.fangsOfTag(to.w, fangsTag(b).Entries())
		twin.fangs.SetPos(m.Pos.X, m.Pos.Y, m.Pos.Z)
		twin.transition(m)
		twin.fangs.Yaw = m.Pos.Yaw
		return twin
	}, func() { b.fangs.Dead = true; dropFromList(s, &fangsTracker, b) })
}

func (b *eyeEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &eyeTracker, b, m, func() *eyeEntity {
		twin := s.eyeOfTag(to.w, eyeTag(b).Entries())
		twin.eye.SetPos(m.Pos.X, m.Pos.Y, m.Pos.Z)
		twin.transition(m)
		twin.eye.VX, twin.eye.VY, twin.eye.VZ = twin.vx, twin.vy, twin.vz
		return twin
	}, func() { b.eye.Dead = true; dropFromList(s, &eyeTracker, b) })
}

func (b *boltEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	return crossKind(s, &boltTracker, b, m, func() *boltEntity {
		twin := s.boltOfTag(to.w, boltTag(b).Entries())
		twin.bolt.SetPos(m.Pos.X, m.Pos.Y, m.Pos.Z)
		twin.transition(m)
		return twin
	}, func() { dropFromList(s, &boltTracker, b) })
}

func (b *boatEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	var (
		riders []*client
		mobs   []*mobEntity
		turn   float32
		holder int32
	)
	return crossWith(s, &boatTracker, b, m, func() *boatEntity { return s.boatTwinAt(b, to, m.Pos) },
		func() {
			b.boat.Dead, b.boat.NoLoot, b.scoresSettled, b.cargo = true, true, true, nil
			for _, p := range b.passengers {
				if p.c != nil {
					riders = append(riders, p.c)
				}
			}
			mobs, turn = b.takeMobs(), m.Pos.Yaw-b.boat.Yaw
			holder = b.untie()
		},
		func(twin *boatEntity) func() {
			if holder != 0 {
				s.leashLetGo(b.w, b.boat.ID, holder)
			}
			crossed := s.carryRiders(riders, to, m, "boat")
			return func() {
				s.registerBoat(twin)
				for _, r := range crossed {
					s.mountBoat(r, twin, true)
				}
				s.reseatBoatMobs(mobs, b, twin, turn)
			}
		})
}

func (b *minecartEntity) crossTo(s *Server, to *dimension, m command.Move) (bool, *world.World, int32, func()) {
	var (
		riders []*client
		mobs   []*mobEntity
		turn   float32
	)
	return crossWith(s, &minecartTracker, b, m, func() *minecartEntity { return s.minecartTwinAt(b, to, m.Pos) },
		func() {
			b.cart.Dead, b.cart.NoLoot, b.scoresSettled, b.cargo = true, true, true, vehicleCargo{}
			riders = slices.Clone(b.passengers)
			mobs, b.mobs, turn = b.mobs, nil, m.Pos.Yaw-b.cart.Yaw
		},
		func(twin *minecartEntity) func() {
			crossed := s.carryRiders(riders, to, m, "cart")
			twin.boarding = true
			return func() {
				s.registerMinecart(twin)
				if seam := s.minecartBoardSeam; seam != nil {
					seam()
				}
				for _, r := range crossed {
					s.mountMinecart(r, twin, false)
				}
				s.reseatMinecartMobs(mobs, b, twin, turn)
				s.minecartsMu.Lock()
				twin.boarding = false
				s.minecartsMu.Unlock()
			}
		})
}

func (s *Server) carryRiders(riders []*client, to *dimension, m command.Move, vehicle string) []*client {
	var crossed []*client
	for _, r := range riders {
		if err := r.enterDimension(to, command.Move{Pos: m.Pos}, respawnNone, false); err != nil {
			r.log.Debug("carrying a rider across a "+vehicle+"'s teleport failed", "error", err)
			continue
		}
		if r.dimension() == to {
			crossed = append(crossed, r)
		}
	}
	return crossed
}

func tagTwin[B comparable](twin B, place func(B)) B {
	if twin != *new(B) {
		place(twin)
	}
	return twin
}
