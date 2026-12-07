package server

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

const (
	sulfurNauseaEvery = 10
	sulfurNauseaTicks = 80

	sulfurCountdownEvery = 20

	sulfurLaunchSpeed = float64(float32(0.3))
	sulfurLaunchForce = float64(float32(0.2))

	geyserSalt = -904011478
)

func (s *Server) tickPotentSulfur(dim *dimension, be *world.BlockEntity, age int64) {
	w := dim.w
	state := w.BlockAt(be.X, be.Y, be.Z)
	if registry.BlockOf(state) != registry.BlockPotentSulfur {
		return
	}
	switch registry.StateValue(state, world.PotentSulfurStateProp) {
	case "wet":
		s.sulfurNausea(dim, be, age)
	case "dormant":
		s.sulfurCountdown(dim, be, state, age)
		s.sulfurNausea(dim, be, age)
	case "erupting":
		s.sulfurLaunch(dim, be)
		s.sulfurCountdown(dim, be, state, age)
	case "continuous":
		s.sulfurLaunch(dim, be)
	}
}

type sulfurLaunchBox struct {
	box   [6]float64
	limit float64
	area  chunkArea
}

type sulfurCapper interface{ CapFall() }

type sulfurRead struct {
	box        [6]float64
	vy         *float64
	capFall    sulfurCapper
	controlled bool
	ok         bool
}

func pushSulfurKind[B comparable, S any](s *Server, k *trackedKind[B, S], w *world.World, launches []sulfurLaunchBox, read func(B) sulfurRead) {
	mu := k.lock(s)
	mu.Lock()
	defer mu.Unlock()
	ix := k.chunks(s)
	for i, l := range launches {
		l.area.each(func(pos world.ChunkPos) bool {
			for _, e := range launches[:i] {
				if e.area.contains(pos) {
					return true
				}
			}
			return ix.Visit(pos, func(b B) bool {
				if k.dead(b) || k.world(b) != w {
					return true
				}
				r := read(b)
				if !r.ok {
					return true
				}
				for _, l := range launches[i:] {
					if !boxesTouch(l.box, r.box) {
						continue
					}
					if r.capFall != nil {
						r.capFall.CapFall()
					}
					if !r.controlled && *r.vy < l.limit {
						*r.vy += sulfurLaunchForce
					}
				}
				return true
			})
		})
	}
}

func sulfurBoxOf(x0, y0, z0, x1, y1, z1 float64) [6]float64 {
	return [6]float64{x0, y0, z0, x1, y1, z1}
}

type sulfurPlayer struct {
	c   *client
	box [6]float64
	eye [3]float64
}

func (s *Server) sulfurPlayersIn(w *world.World, box [6]float64, yield func(sulfurPlayer)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clients {
		pos := c.player.Position()
		if pos.X+0.3 <= box[0] || pos.X-0.3 >= box[3] || pos.Z+0.3 <= box[2] || pos.Z-0.3 >= box[5] ||
			c.theWorld() != w || c.player.GameMode() == protocol.GameModeSpectator || c.player.Vitals().Dead {
			continue
		}
		h := c.dims(c.player.Appearance().Pose).EyeHeight
		p := sulfurPlayer{c, [6]float64{pos.X - 0.3, pos.Y, pos.Z - 0.3, pos.X + 0.3, pos.Y + h + 0.18, pos.Z + 0.3}, [3]float64{pos.X, pos.Y + h, pos.Z}}
		if boxesTouch(box, p.box) {
			yield(p)
		}
	}
}

func (s *Server) pushSulfurOthers(w *world.World, launches []sulfurLaunchBox) {
	pushSulfurKind(s, &endCrystalTracker, w, launches, func(it *endCrystalEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.crystal.BlastBox()), vy: &it.crystal.VY, capFall: it.crystal, ok: true}
	})
	pushSulfurKind(s, &orbTracker, w, launches, func(it *orbEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.orb.BlastBox()), vy: &it.orb.VY, capFall: it.orb, ok: true}
	})
	pushSulfurKind(s, &tntTracker, w, launches, func(it *tntEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.tnt.BlastBox()), vy: &it.tnt.VY, capFall: it.tnt, ok: true}
	})
	pushSulfurKind(s, &fallingTracker, w, launches, func(it *fallingEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.fb.BlastBox()), vy: &it.fb.VY, capFall: it.fb, ok: true}
	})
	pushSulfurKind(s, &arrowTracker, w, launches, func(it *arrowEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.arrow.BlastBox()), vy: &it.arrow.VY, ok: true}
	})
	pushSulfurKind(s, &boatTracker, w, launches, func(it *boatEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.boat.BlastBox()), vy: &it.boat.VY, capFall: it.boat,
			controlled: it.driver() != nil, ok: true}
	})
	pushSulfurKind(s, &minecartTracker, w, launches, func(it *minecartEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.cart.BlastBox()), vy: &it.cart.VY, capFall: it.cart, ok: true}
	})
	pushSulfurKind(s, &thrownTracker, w, launches, func(it *thrownEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.throwable.BlastBox()), vy: &it.throwable.VY, ok: true}
	})
	pushSulfurKind(s, &standTracker, w, launches, func(it *armorStandEntity) sulfurRead {
		st := it.stand
		return sulfurRead{box: sulfurBoxOf(st.BlastBox()), vy: &st.VY, capFall: st, ok: !st.Marker}
	})
	pushSulfurKind(s, &bobberTracker, w, launches, func(it *bobberEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.hook.BlastBox()), vy: &it.hook.VY, capFall: it.hook, ok: true}
	})
	pushSulfurKind(s, &fireworkTracker, w, launches, func(it *fireworkEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.rocket.Box().Corners()), vy: &it.rocket.VY, ok: true}
	})
	pushSulfurKind(s, &eyeTracker, w, launches, func(it *eyeEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.eye.Box().Corners()), vy: &it.eye.VY, ok: true}
	})
	pushSulfurKind(s, &mannequinTracker, w, launches, func(it *mannequinEntity) sulfurRead {
		return sulfurRead{box: sulfurBoxOf(it.mannequin.BlastBox()), vy: &it.mannequin.VY, capFall: it.mannequin, ok: !it.mannequin.Dying()}
	})
}

func (s *Server) sulfurNausea(dim *dimension, be *world.BlockEntity, age int64) {
	if age%sulfurNauseaEvery != 0 {
		return
	}
	w := dim.w
	sy, ok := w.PotentSulfurGasSource(be.X, be.Y, be.Z)
	if !ok {
		return
	}
	sx, sz := be.X, be.Z
	const nausea = registry.MobEffectNausea
	box := [6]float64{float64(sx) - 2.5, float64(sy), float64(sz) - 2.5, float64(sx) + 3.5, float64(sy) + 1, float64(sz) + 3.5}
	var tells []splashMobTell
	if area, ok := chunkAreaOf(&box); ok {
		s.mobsMu.Lock()
		bodiesInChunks(&dim.mobs.chunks, nil, &area, func(m *entity.Mob) bool {
			if !m.Alive() {
				return true
			}
			hw := m.BbWidth() / 2
			if !boxesTouch(box, [6]float64{m.X - hw, m.Y, m.Z - hw, m.X + hw, m.Y + m.BbHeight(), m.Z + hw}) {
				return true
			}
			ex, ey, ez := m.EyePosition()
			if !w.PotentSulfurGasReaches(sx, sy, sz, ex, ey, ez) {
				return true
			}
			ch, added := m.AddEffect(effect.New(nausea, sulfurNauseaTicks, 0, true, true, true))
			if !added {
				return true
			}
			if tell, ok := mobEffectTell(dim, m, []effect.Change{ch}); ok {
				tells = append(tells, tell)
			}
			return true
		})
		s.mobsMu.Unlock()
	}
	for _, t := range tells {
		s.tellSplashMob(w, t)
	}
	s.sulfurPlayersIn(w, box, func(p sulfurPlayer) {
		if w.PotentSulfurGasReaches(sx, sy, sz, p.eye[0], p.eye[1], p.eye[2]) {
			p.c.AddEffect(effect.New(nausea, sulfurNauseaTicks, 0, true, true, true))
		}
	})
}

func (s *Server) sulfurCountdown(dim *dimension, be *world.BlockEntity, state uint16, age int64) {
	if age%sulfurCountdownEvery != 0 {
		return
	}
	w := dim.w
	sy, ok := w.PotentSulfurGasSource(be.X, be.Y, be.Z)
	if !ok {
		return
	}
	dormant := registry.StateValue(state, world.PotentSulfurStateProp) == "dormant"
	var zero, live bool
	be.UseLive(func(b *world.BlockEntity) {
		live = true
		if b.Countdown <= 0 {
			water := int(sy - be.Y - 1)
			r := levelgen.NewXoroshiroRandom(w.SeedValue()^geyserSalt).ForkPositional().At(be.X, be.Y, be.Z)
			if dormant {
				b.Countdown = 10*(water-1) + int(r.NextIntN(16)) + 15
			} else {
				r.NextInt()
				b.Countdown = water - 1 + int(r.NextIntN(2)) + 1
			}
		}
		if b.Countdown > 0 {
			b.Countdown--
		}
		zero = b.Countdown == 0
	})
	if !live || !zero {
		return
	}
	next, _ := registry.WithProp(state, world.PotentSulfurStateProp, map[bool]string{true: "erupting", false: "dormant"}[dormant])
	s.setBlockAndTell(w, be.X, be.Y, be.Z, next)
	if dormant {
		s.tellEffect(w, world.PotentSulfurGeyserStart(next, be.X, be.Y, be.Z))
	} else {
		s.tellEffect(w, world.Effect{GameEvent: registry.GameEventBlockDeactivate, X: be.X, Y: be.Y, Z: be.Z})
	}
}

func (s *Server) sulfurLaunch(dim *dimension, be *world.BlockEntity) {
	w := dim.w
	sy, ok := w.PotentSulfurGasSource(be.X, be.Y, be.Z)
	if !ok {
		return
	}
	water := int(sy - be.Y - 1)
	height := w.PotentSulfurLaunchHeight(be.X, be.Y, be.Z, water)
	grow := float64(height - 1)
	box := [6]float64{float64(be.X), float64(be.Y+1) + math.Min(0, grow), float64(be.Z),
		float64(be.X + 1), float64(be.Y+2) + math.Max(0, grow), float64(be.Z + 1)}
	limit := sulfurLaunchSpeed + float64(water)*0.1

	area, ok := chunkAreaOf(&box)
	if ok {
		dim.sulfurLaunches = append(dim.sulfurLaunches, sulfurLaunchBox{box, limit, area})
		s.mobsMu.Lock()
		bodiesInChunks(&dim.mobs.chunks, nil, &area, func(m *entity.Mob) bool {
			hw := m.BbWidth() / 2
			if !m.Alive() || !boxesTouch(box, [6]float64{m.X - hw, m.Y, m.Z - hw, m.X + hw, m.Y + m.BbHeight(), m.Z + hw}) {
				return true
			}
			entity.CapFallAccumulation(m.VY, &m.FallDistance)
			if m.Vehicle == nil && !m.RidesVehicle && !m.Steered() && m.VY < limit &&
				!registry.EntityType(mobEntityType(m.Type)).InTag(registry.EntityTypeTagIDNotAffectedByGeysers) {
				m.VY += sulfurLaunchForce
			}
			return true
		})
		s.mobsMu.Unlock()

		s.itemsMu.Lock()
		bodiesInChunks(&s.itemChunks, nil, &area, func(it *itemEntity) bool {
			if it.w != dim.w || it.item.Dead {
				return true
			}
			x0, y0, z0, x1, y1, z1 := it.item.BlastBox()
			if boxesTouch(box, [6]float64{x0, y0, z0, x1, y1, z1}) {
				it.item.CapFall()
				if it.item.VY < limit {
					it.item.Push(0, sulfurLaunchForce, 0)
				}
			}
			return true
		})
		s.itemsMu.Unlock()
	}

	s.sulfurPlayersIn(w, box, func(p sulfurPlayer) {
		if p.c.player.Velocity().Y > -0.5 {
			p.c.player.UpdateVitals(func(v *player.Vitals) { v.FallDistance = min(v.FallDistance, 1) })
		}
	})
}

func (s *Server) finishSulfurLaunches() {
	for _, dim := range s.allDims() {
		if len(dim.sulfurLaunches) > 0 {
			s.pushSulfurOthers(dim.w, dim.sulfurLaunches)
		}
		dim.sulfurLaunches = dim.sulfurLaunches[:0]
	}
}

func boxesTouch(a, b [6]float64) bool {
	return a[0] < b[3] && a[3] > b[0] && a[1] < b[4] && a[4] > b[1] && a[2] < b[5] && a[5] > b[2]
}
