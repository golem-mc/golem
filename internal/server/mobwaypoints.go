package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/scoreboard"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type mobWaypointLink struct {
	waypointLink
	w    *world.World
	icon player.LocatorIcon
	pass uint64
}

type waypointMob struct {
	ent *mobEntity // nil for armor stands and mannequins
	id  uuid.UUID
	w   *world.World
	waypointPoint
	transmit float64
	icon     player.LocatorIcon
}

func (s *Server) mobWaypointSources() []waypointMob {
	out := s.bodyWaypointSources(nil)
	s.lockTick(&s.mobsMu)
	defer s.unlockTick(&s.mobsMu)
	for _, dim := range s.allDims() {
		for _, m := range dim.mobs.herd {
			a := m.Attributes()
			if a == nil {
				continue
			}
			if !a.Instantiated(registry.AttributeWaypointTransmitRange) || !m.Alive() {
				continue
			}
			transmit := a.Value(registry.AttributeWaypointTransmitRange)
			if transmit <= 0 {
				continue
			}
			ent := dim.mobs.book[m]
			if ent == nil {
				continue
			}
			out = append(out, waypointMob{ent: ent, id: ent.uuid, w: dim.w, waypointPoint: waypointPointAt(m.X, m.Y, m.Z),
				transmit: transmit, icon: s.teamStyledIcon(ent.uuid, ent.locator.icon)})
		}
	}
	return out
}

func (s *Server) bodyWaypointSources(out []waypointMob) []waypointMob {
	s.lockTick(&s.armorStandsMu)
	for _, ent := range s.armorStands {
		if transmit := ent.stand.Attributes().Value(registry.AttributeWaypointTransmitRange); transmit > 0 && !ent.stand.Dead {
			out = append(out, waypointMob{id: ent.uuid, w: ent.w, waypointPoint: waypointPointAt(ent.stand.X, ent.stand.Y, ent.stand.Z),
				transmit: transmit, icon: s.teamStyledIcon(ent.uuid, ent.locator.icon)})
		}
	}
	s.unlockTick(&s.armorStandsMu)
	s.lockTick(&s.mannequinsMu)
	for _, ent := range s.mannequins {
		if transmit := ent.mannequin.Attributes.Value(registry.AttributeWaypointTransmitRange); transmit > 0 && !ent.mannequin.Dead {
			out = append(out, waypointMob{id: ent.uuid, w: ent.w, waypointPoint: waypointPointAt(ent.mannequin.X, ent.mannequin.Y, ent.mannequin.Z),
				transmit: transmit, icon: s.teamStyledIcon(ent.uuid, ent.locator.icon)})
		}
	}
	s.unlockTick(&s.mannequinsMu)
	return out
}

// The board lock may nest inside mobsMu, and never the reverse.
func (s *Server) teamStyledIcon(id uuid.UUID, icon player.LocatorIcon) player.LocatorIcon {
	if icon.HasColor {
		return icon
	}
	if c := s.scoreboard.MemberTeamColor(id.String()); c != scoreboard.NoColor {
		icon.Color, icon.HasColor = scoreboard.TeamIconRGB(c), true
	}
	return icon
}

func (s *Server) tickMobWaypoints(rule bool, present []waypointPlayer) {
	if len(present) == 0 {
		return
	}
	held, eligible := false, false
	for i := range present {
		held = held || len(present[i].c.mobWaypoints) > 0
		eligible = eligible || rule && present[i].receive > 0
	}
	var mobs []waypointMob
	if eligible {
		mobs = s.mobWaypointSources()
	}
	if len(mobs) == 0 && !held {
		return
	}
	s.waypointPass++
	for i := range present {
		v := &present[i]
		if !v.c.joined() {
			continue
		}
		for j := range mobs {
			if mobs[j].w == v.w {
				settleMobWaypoint(rule, s.waypointPass, &mobs[j], v)
			}
		}
		for id, link := range v.c.mobWaypoints {
			if link.pass != s.waypointPass {
				delete(v.c.mobWaypoints, id)
				v.c.sendIn(nil, protocol.IDPlayWaypoint, waypointUntrackPayload(id))
			}
		}
	}
}

func settleMobWaypoint(rule bool, pass uint64, m *waypointMob, v *waypointPlayer) {
	v0 := waypointViewOf(&m.waypointPoint, v)
	view := &v0
	if !rule || v.receive <= 0 || m.ent != nil && m.ent == v.c.mount.Load() ||
		rules.WaypointIgnoresReceiver(false, v.spectator, view.Dist, m.transmit, v.receive) {
		return
	}
	id := m.id
	link := v.c.mobWaypoints[id]
	if link != nil && link.icon != m.icon {
		v.c.sendIn(nil, protocol.IDPlayWaypoint, waypointUntrackPayload(id))
		link = nil
	}
	if link == nil {
		link = &mobWaypointLink{w: m.w, icon: m.icon, pass: pass}
		link.viewer, link.WaypointConnection = v.c, rules.NewWaypointConnection(view)
		if v.c.mobWaypoints == nil {
			v.c.mobWaypoints = map[uuid.UUID]*mobWaypointLink{}
		}
		v.c.mobWaypoints[id] = link
		v.c.sendIn(m.w, protocol.IDPlayWaypoint, waypointFormData(id, m.icon, protocol.WaypointTrack, &link.waypointLink))
		return
	}
	link.pass = pass
	switch link.Step(view) {
	case rules.WaypointRetrack:
		link.WaypointConnection = rules.NewWaypointConnection(view)
		v.c.sendIn(m.w, protocol.IDPlayWaypoint, waypointFormData(id, m.icon, protocol.WaypointTrack, &link.waypointLink))
	case rules.WaypointUpdate:
		v.c.sendIn(m.w, protocol.IDPlayWaypoint, waypointFormData(id, m.icon, protocol.WaypointUpdate, &link.waypointLink))
	}
}
