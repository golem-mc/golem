package server

import (
	"math/rand"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	shriekWarningRadius = 10

	shriekDarknessRadius = 40

	wardenSearchRadius = 16
)

var shriekWarningSounds = map[int]registry.Sound{
	1: registry.SoundEntityWardenNearbyClose,
	2: registry.SoundEntityWardenNearbyCloser,
	3: registry.SoundEntityWardenNearbyClosest,
	4: registry.SoundEntityWardenListeningAngry,
}

func (s *Server) clientInWorld(w *world.World, id uuid.UUID) *client {
	if c := s.clientByUUID(id); c != nil && c.theWorld() == w {
		return c
	}
	return nil
}

func (c *client) tickWardenSpawn() {
	c.srv.wardenMu.Lock()
	c.wardenTracker.Tick()
	c.srv.wardenMu.Unlock()
}

func (c *client) stepOnShrieker(pos player.Position, around rules.Habitat) {
	if !around.OnGround || registry.BlockOf(around.Ground) != registry.BlockSculkShrieker {
		return
	}
	dims := c.dims(c.player.Appearance().Pose)
	x, y, z, _ := rules.OnPosCell(c.theWorld(), pos.X, pos.Y, pos.Z, dims.Width/2)
	c.srv.tryShriek(c.theWorld(), x, y, z, c)
}

func (c *client) stepOnSculkSensor(pos player.Position, around rules.Habitat) {
	if c.player.GameMode() == protocol.GameModeSpectator || !around.OnGround {
		return
	}
	if b := registry.BlockOf(around.Ground); b != registry.BlockSculkSensor && b != registry.BlockCalibratedSculkSensor {
		return
	}
	dims := c.dims(c.player.Appearance().Pose)
	x, y, z, _ := rules.OnPosCell(c.theWorld(), pos.X, pos.Y, pos.Z, dims.Width/2)
	c.srv.stepOnSculkSensor(c.theWorld(), x, y, z, pos.X, pos.Y, pos.Z, c.player.UUID, uuid.Nil)
}

type groundStep struct {
	w       *world.World
	x, y, z int32
	at      [3]float64
	sensor  bool
}

func groundStepOf(w *world.World, x, y, z, halfWidth float64, ore bool) (groundStep, bool) {
	cx, cy, cz, state := rules.OnPosCell(w, x, y, z, halfWidth)
	b := registry.BlockOf(state)
	sensor := b == registry.BlockSculkSensor || b == registry.BlockCalibratedSculkSensor
	if !sensor && (!ore || !rules.IsRedstoneOre(state) || registry.StateLit(state)) {
		return groundStep{}, false
	}
	return groundStep{w: w, x: cx, y: cy, z: cz, at: [3]float64{x, y, z}, sensor: sensor}, true
}

func (s *Server) runGroundSteps(steps []groundStep) {
	for _, st := range steps {
		if st.sensor {
			s.stepOnSculkSensor(st.w, st.x, st.y, st.z, st.at[0], st.at[1], st.at[2], uuid.Nil, uuid.Nil)
		} else {
			s.lightRedstoneOre(st.w, st.x, st.y, st.z)
		}
	}
}

func (s *Server) stepOnSculkSensor(w *world.World, x, y, z int32, bx, by, bz float64, player, mob uuid.UUID) {
	const event = registry.GameEventStep
	s.physicsFor(w).StepOnSensor(x, y, z, world.Vibration{
		X: bx, Y: by, Z: bz, Event: event, Frequency: world.VibrationFrequency(event), Player: player, Mob: mob,
	})
}

func (s *Server) shriekerCanRespond(w *world.World, canSummon bool) bool {
	return canSummon && w.Difficulty() != rules.DifficultyPeaceful && w.BoolRule(world.RuleSpawnWardens)
}

func (s *Server) tryShriek(w *world.World, x, y, z int32, c *client) {
	if c == nil {
		return
	}
	phys := s.physicsFor(w)
	shrieking, canSummon, ok := phys.ShriekerAt(x, y, z)
	if !ok || shrieking {
		return
	}
	warning := 0
	if s.shriekerCanRespond(w, canSummon) {
		if s.nearbyWarden(w, x, y, z) {
			return
		}
		level, warned := s.warnPlayersAround(w, x, y, z, c)
		if !warned {
			return
		}
		warning = level
	}
	changes, effects := phys.StartShriek(x, y, z, warning)
	s.gameEvent(w, rules.GameEventShriek, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5,
		rules.GameEventContext{Player: c.player.UUID})
	s.tellBlockChanges(w, changes)
	for _, e := range effects {
		s.tellEffect(w, e)
	}
}

func (s *Server) warnPlayersAround(w *world.World, x, y, z int32, trigger *client) (int, bool) {
	cx, cy, cz := float64(x)+0.5, float64(y)+0.5, float64(z)+0.5
	var near []*client
	s.mu.RLock()
	for _, c := range s.clients {
		if c.theWorld() != w || c == trigger {
			continue
		}
		p := c.player.Position()
		dx, dy, dz := p.X-cx, p.Y-cy, p.Z-cz
		if c.player.GameMode() != protocol.GameModeSpectator && !c.player.Vitals().Dead &&
			dx*dx+dy*dy+dz*dz < wardenSearchRadius*wardenSearchRadius {
			near = append(near, c)
		}
	}
	s.mu.RUnlock()
	near = append(near, trigger)
	trackers := make([]*rules.WardenSpawnTracker, len(near))
	s.wardenMu.Lock()
	defer s.wardenMu.Unlock()
	for i, c := range near {
		trackers[i] = &c.wardenTracker
	}
	return rules.WardenWarn(trackers)
}

func (s *Server) shriekRespond(w *world.World, r world.ShriekResponse) {
	if !s.shriekerCanRespond(w, r.CanSummon) || r.Warning <= 0 {
		return
	}
	summoned := r.Warning >= 4 && s.summonShriekerWarden(w, r.X, r.Y, r.Z)
	if sound, ok := shriekWarningSounds[r.Warning]; ok && !summoned {
		spread := func() float64 { return float64(rand.Intn(2*shriekWarningRadius+1) - shriekWarningRadius) }
		s.broadcastSoundID(w, sound, protocol.SoundCategoryHostile,
			float64(r.X)+spread(), float64(r.Y)+spread(), float64(r.Z)+spread(), 5, 1)
	}
	s.applyWardenDarkness(wardenDarkness{w: w, x: float64(r.X) + 0.5, y: float64(r.Y) + 0.5, z: float64(r.Z) + 0.5, radius: shriekDarknessRadius})
}

func (s *Server) shriekerRemoved(w *world.World, x, y, z int32, old uint16, be *world.BlockEntity) {
	if be == nil || be.Kind != world.KindSculkShrieker || registry.BlockOf(old) != registry.BlockSculkShrieker ||
		!registry.StateBool(old, registry.PropShrieking) {
		return
	}
	var warning int
	be.Use(func(b *world.BlockEntity) { warning = b.WarningLevel })
	s.shriekRespond(w, world.ShriekResponse{X: x, Y: y, Z: z, Warning: warning, CanSummon: registry.StateBool(old, registry.PropCanSummon)})
}

type wardenDarkness struct {
	w               *world.World
	x, y, z, radius float64
}

func (s *Server) applyWardenDarkness(at wardenDarkness) {
	darkness := effect.New(registry.MobEffectDarkness, 260, 0, false, false, false)
	cx, cy, cz := at.x, at.y, at.z
	s.mu.RLock()
	var targets []*client
	for _, c := range s.clients {
		p := c.player.Position()
		dx, dy, dz := p.X-cx, p.Y-cy, p.Z-cz
		if c.theWorld() != at.w || dx*dx+dy*dy+dz*dz >= at.radius*at.radius {
			continue
		}
		if m := c.player.GameMode(); m != protocol.GameModeSurvival && m != protocol.GameModeAdventure {
			continue
		}
		if have, ok := c.player.Effect(darkness.ID); ok && have.Amplifier >= darkness.Amplifier && (have.IsInfinite() || have.Duration >= 200) {
			continue
		}
		targets = append(targets, c)
	}
	s.mu.RUnlock()
	for _, c := range targets {
		c.AddEffect(darkness)
	}
}

func (s *Server) nearbyWarden(w *world.World, x, y, z int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	h := s.herdOf(w)
	for _, m := range h.herd {
		if m.WardenSuppressesShrieker(x, y, z) {
			return true
		}
	}
	for _, corpse := range h.dying {
		if corpse.ent.mob.WardenSuppressesShrieker(x, y, z) {
			return true
		}
	}
	return false
}

func (s *Server) summonShriekerWarden(w *world.World, x, y, z int32) bool {
	dim := s.dimensionOfWorld(w)
	s.mu.RLock()
	var clients []*client
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.RUnlock()
	bodies := s.appendSpawnBodies(nil, dim, spawnPlayersOf(clients, w), entity.WardenSpawnArea(x, y, z), true)
	sx, sy, sz, ok := entity.FindWardenSpawnSpot(w, x, y, z, s.levelRng.Intn, bodies)
	if !ok {
		return false
	}
	s.spawnMobArriving(dim, entity.TypeWarden, float64(sx)+0.5, float64(sy), float64(sz)+0.5,
		0, nil, false, "", true, func(ent *mobEntity) { ent.mob.WardenEmerging() })
	s.broadcastSoundID(w, registry.SoundEntityWardenAgitated, protocol.SoundCategoryHostile,
		float64(sx)+0.5, float64(sy), float64(sz)+0.5, 5, 1)
	return true
}
