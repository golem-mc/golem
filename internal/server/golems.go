package server

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func (s *Server) trySpawnGolem(w *world.World, x, y, z int32, oldState uint16) {
	block := registry.BlockOf(w.BlockAt(x, y, z))
	if block != registry.BlockCarvedPumpkin && block != registry.BlockJackOLantern {
		return
	}
	if registry.BlockOf(oldState) == block {
		return
	}
	spawn, ok := rules.GolemSpawnOf(w, x, y, z)
	if !ok {
		return
	}

	for _, cell := range spawn.Clear {
		s.clearGolemCell(w, cell[0], cell[1], cell[2])
	}
	dim := s.dimensionOfWorld(w)
	gx, gy, gz := float64(spawn.Feet[0])+0.5, float64(spawn.Feet[1])+0.05, float64(spawn.Feet[2])+0.5
	builtGolem := s.spawnBuiltGolem(dim, entity.MobTypeOf(string(spawn.Kind)), gx, gy, gz, spawn.Weather)
	golem := builtGolem.mob.ID
	s.summonedBuildAdvancements(w, builtGolem, gx, gy, gz, 5)
	if spawn.Kind == rules.CopperGolem {
		cell := spawn.Clear[1]
		state := rules.CopperChestState(w, spawn, cell[0], cell[1], cell[2])
		s.setBlockAndTell(w, cell[0], cell[1], cell[2], state)
		s.ensureBlockEntity(w, cell[0], cell[1], cell[2], state)
		s.broadcastEntitySoundID(w, nil, golem, registry.SoundEntityCopperGolemSpawn, protocol.SoundCategoryNeutral, gx, gy, gz, 1, 1)
	}
}

func (s *Server) summonedBuildAdvancements(w *world.World, built *mobEntity, x, y, z, reach float64) {
	kind := built.mob.Type
	width, height := entity.KindDims(kind)
	loot := s.mobLoot(built)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	for _, c := range clients {
		if c.theWorld() != w {
			continue
		}
		p := c.player.Position()
		d := c.dims(c.player.Appearance().Pose)
		if math.Abs(p.X-x) < (width+d.Width)/2+reach && math.Abs(p.Z-z) < (width+d.Width)/2+reach &&
			p.Y < y+height+reach && p.Y+d.Height > y-reach {
			c.summonedEntityAdvancements(kind.Name(), loot)
		}
	}
}

func (s *Server) clearGolemCell(w *world.World, x, y, z int32) {
	state := w.BlockAt(x, y, z)
	if state == airBlockState {
		return
	}
	s.setBlockAndTell(w, x, y, z, airBlockState)
	s.broadcastLevelEvent(w, 2001, x, y, z, int32(state))
}

func (s *Server) spawnBuiltGolem(dim *dimension, kind entity.MobType, x, y, z float64, weather int) *mobEntity {
	return s.standMobArriving(dim, kind, x, y, z, 0, nil, false, "", false, func(ent *mobEntity) {
		if kind == entity.TypeIronGolem {
			ent.mob.SetMetadataPlayerCreated(true)
		}
		if kind == entity.TypeCopperGolem {
			ent.mob.SetCopperWeather(weather)
		}
	})
}

func (s *Server) mobLaidSnow(lay mobGraze) {
	if lay.w.BoolRule(world.RuleMobGriefing) && lay.w.IsAirAt(lay.x, lay.y, lay.z) &&
		lay.w.SnowLayerSurvives(lay.x, lay.y, lay.z) {
		snow := registry.BlockSnow.DefaultState()
		if !s.mobMayChange(lay.w, lay.mob, lay.x, lay.y, lay.z, snow) {
			return
		}
		s.setBlockAndTell(lay.w, lay.x, lay.y, lay.z, snow)
		s.gameEvent(lay.w, rules.GameEventBlockPlace, float64(lay.x)+0.5, float64(lay.y)+0.5, float64(lay.z)+0.5,
			rules.GameEventContext{Affected: snow})
	}
}

func carvedPumpkinPlaces(w *world.World, d world.Dispense) bool {
	tx, ty, tz := faceOffset(d.X, d.Y, d.Z, int32(d.Dir))
	return world.IsKnownAirState(w.BlockAt(tx, ty, tz)) && rules.GolemBaseNear(w, tx, ty, tz)
}

func (s *Server) dispenseCarvedPumpkin(w *world.World, d world.Dispense) bool {
	if !carvedPumpkinPlaces(w, d) {
		return false
	}
	tx, ty, tz := faceOffset(d.X, d.Y, d.Z, int32(d.Dir))
	state := registry.BlockCarvedPumpkin.DefaultState()
	s.setBlockAndTell(w, tx, ty, tz, state)
	s.gameEvent(w, rules.GameEventBlockPlace, float64(tx)+0.5, float64(ty)+0.5, float64(tz)+0.5, rules.GameEventContext{Affected: state})
	return true
}
