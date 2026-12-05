package server

import (
	"slices"

	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
)

type crossing struct {
	alive    bool
	from     *world.World
	oldID    int32
	register func()
}

func posTwin[B any](f func(*Server, B, *dimension, player.Position) B) func(*Server, B, *dimension, command.Move) B {
	return func(s *Server, b B, to *dimension, m command.Move) B { return f(s, b, to, m.Pos) }
}

// The twin registers after the kind's lock is released, as that takes the player list lock.
func crossWith[B, S any](s *Server, k *trackedKind[B, S], ref B, at command.Move, twinAt func() B, retire func(), arrive func(B) func()) crossing {
	var twin B
	mu := k.lock(s)
	mu.Lock()
	alive := !k.dead(ref) && slices.ContainsFunc(*k.list(s), func(o B) bool { return any(o) == any(ref) })
	if alive {
		if twin = twinAt(); any(twin) != any(*new(B)) {
			retire()
		}
	}
	mu.Unlock()
	if any(twin) == any(*new(B)) {
		return crossing{alive: alive}
	}
	if k.crossed != nil {
		k.crossed(s, twin, at.Pos)
	}
	return crossing{alive, k.world(ref), k.id(ref), arrive(twin)}
}

func (k *trackedKind[B, S]) cross(s *Server, ref B, to *dimension, m command.Move) crossing {
	return crossWith(s, k, ref, m, func() B { return k.twinAt(s, ref, to, m) },
		func() {
			if k.setDead != nil {
				k.setDead(ref)
			}
			if k.hasDead != nil {
				*k.hasDead(s) = true
			} else {
				k.unlistLocked(s, ref)
			}
		},
		func(twin B) func() { return func() { k.register(s, twin) } })
}

func (s *Server) crossFixture(b *fixtureEntity, to *dimension, m command.Move) crossing {
	k := fixtureTracker
	k.dead = func(f *fixtureEntity) bool { return f.dead }
	return k.cross(s, b, to, m)
}

func (s *Server) fangsTwinAt(b *fangsEntity, to *dimension, m command.Move) *fangsEntity {
	twin := s.fangsOfTag(to.w, fangsTag(b).Entries())
	twin.fangs.SetPos(m.Pos.X, m.Pos.Y, m.Pos.Z)
	twin.transition(m)
	twin.fangs.Yaw = m.Pos.Yaw
	return twin
}

func (s *Server) eyeTwinAt(b *eyeEntity, to *dimension, m command.Move) *eyeEntity {
	twin := s.eyeOfTag(to.w, eyeTag(b).Entries())
	twin.eye.SetPos(m.Pos.X, m.Pos.Y, m.Pos.Z)
	twin.transition(m)
	twin.eye.VX, twin.eye.VY, twin.eye.VZ = twin.vx, twin.vy, twin.vz
	return twin
}

func (s *Server) boltTwinAt(b *boltEntity, to *dimension, m command.Move) *boltEntity {
	twin := s.boltOfTag(to.w, boltTag(b).Entries())
	twin.bolt.SetPos(m.Pos.X, m.Pos.Y, m.Pos.Z)
	twin.transition(m)
	return twin
}

func (s *Server) crossBoat(b *boatEntity, to *dimension, m command.Move) crossing {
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

func (s *Server) crossMinecart(b *minecartEntity, to *dimension, m command.Move) crossing {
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
	if any(twin) != any(*new(B)) {
		place(twin)
	}
	return twin
}
