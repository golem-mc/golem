package server

import (
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func (s *Server) nonLivingDied(w *world.World, x, y, z float64, ctx rules.GameEventContext) {
	s.gameEvent(w, rules.GameEventEntityDie, x, y, z, ctx)
}

func (s *Server) gameEvent(w *world.World, ev rules.GameEvent, x, y, z float64, ctx rules.GameEventContext) {
	if seam := s.gameEventSeam.Load(); seam != nil {
		(*seam)(ev.Name(), x, y, z, ctx)
	}
	radius := 0
	if s.plugins != nil && s.plugins.Has(pluginruntime.GenericGameEvent) {
		r, ok := s.pluginGameEvent(w, ev, x, y, z, ctx)
		if !ok {
			return
		}
		if r < gameEventRadius {
			radius = r
		}
	}
	s.broadcastDebugGameEvent(w, ev, x, y, z)
	if rules.HiddenBySneaking(ev, ctx) && s.physicsFor(w).SneakedPast(x, y, z) {
		if c := s.clientByUUID(ctx.Player); c != nil {
			c.avoidVibrationAdvancements()
		}
	}
	if source, owner := wardenVibrationSource(ev, ctx); s.herdOf(w).wardens.Load() != 0 &&
		entity.WardenListensFor(ev) &&
		!ctx.Spectator && !ctx.Dampens && (!ctx.Sneaking || !ev.InTag(registry.GameEventTagIDIgnoreVibrationsSneaking)) &&
		!registry.BlockOf(ctx.Affected).InTag(registry.TagIDDampensVibrations) {
		s.offerWardenVibrations(w, ev, x, y, z, source, owner, radius)
	}
	if v, ok := rules.VibrationOf(ev, x, y, z, ctx); ok {
		v.Radius = radius
		s.physicsFor(w).Vibrate(v)
	}
}

func wardenVibrationSource(event registry.GameEvent, ctx rules.GameEventContext) (source, owner uuid.UUID) {
	if event == registry.GameEventProjectileLand {
		return uuid.Nil, ctx.Player
	}
	if ctx.Mob != uuid.Nil {
		return ctx.Mob, ctx.ProjectileOwner
	}
	return ctx.Player, ctx.ProjectileOwner
}

func (s *Server) offerWardenVibrations(w *world.World, event registry.GameEvent, x, y, z float64, sourceID, owner uuid.UUID, radius int) {
	h := s.herdOf(w)
	if h.wardens.Load() == 0 || event == rules.GameEventEntityDie {
		return
	}
	var source *entity.WardenSource
	if sourceID != uuid.Nil {
		source = &entity.WardenSource{ID: sourceID, Player: s.wardenVibrationSourcePlayer(w, sourceID)}
	}
	s.mobsMu.Lock()
	if source != nil && source.Player == nil {
		source.Mob = h.byUUID[sourceID]
	}
	h.mobsNearBoxes(listenerBox(x, y, z, entity.WardenVibrationRadius), func(m *entity.Mob) bool {
		if m.Type != entity.TypeWarden {
			return true
		}
		if radius > 0 && (m.X-x)*(m.X-x)+(m.Y-y)*(m.Y-y)+(m.Z-z)*(m.Z-z) > float64(radius*radius) {
			return true
		}
		m.WardenIdentities = h
		m.WardenOfferVibration(w, event, x, y, z, source, owner)
		return true
	})
	s.mobsMu.Unlock()
}

func (s *Server) wardenVibrationSourcePlayer(w *world.World, id uuid.UUID) *entity.Player {
	c := s.clientInWorld(w, id)
	if c == nil {
		return nil
	}
	pos, vitals, mode := c.player.Position(), c.player.Vitals(), c.player.GameMode()
	team := ""
	if name, onTeam := s.scoreboard.PlayerTeam(c.player.Name); onTeam {
		team = name
	}
	dims := c.dims(c.player.Appearance().Pose)
	return &entity.Player{
		Width: dims.Width, Height: dims.Height, EyeHeight: dims.EyeHeight,
		X: pos.X, Y: pos.Y, Z: pos.Z, UUID: c.player.UUID, EntityID: c.player.EntityID,
		Team: team, Huntable: !vitals.Dead && mode != protocol.GameModeCreative &&
			mode != protocol.GameModeSpectator,
		Spectator: mode == protocol.GameModeSpectator, Dead: vitals.Dead,
		Creative: mode == protocol.GameModeCreative,
	}
}

func (c *client) containerEvent(ev rules.GameEvent, w *world.World, cell [3]int32, viewers int) {
	if c.srv.containerOpenerCount(w, cell[0], cell[1], cell[2]) != viewers {
		return
	}
	c.srv.gameEvent(w, ev, float64(cell[0])+0.5, float64(cell[1])+0.5, float64(cell[2])+0.5, c.gameEventContext(0))
}

func (c *client) gameEventAtCell(ev rules.GameEvent, x, y, z int32) {
	c.srv.gameEvent(c.theWorld(), ev, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, c.gameEventContext(0))
}

func (c *client) gameEventAt(ev rules.GameEvent, x, y, z float64, affected uint16) {
	c.srv.gameEvent(c.theWorld(), ev, x, y, z, c.gameEventContext(affected))
}

func (s *Server) attackerEventContext(id int32) rules.GameEventContext {
	if c := s.clientByEntityID(id); c != nil {
		return c.gameEventContext(0)
	}
	return rules.GameEventContext{}
}

func (c *client) gameEventContext(affected uint16) rules.GameEventContext {
	return rules.GameEventContext{
		Spectator: c.player.GameMode() == protocol.GameModeSpectator,
		Sneaking:  c.player.Appearance().Sneaking,
		Affected:  affected,
		Player:    c.player.UUID,
	}
}
