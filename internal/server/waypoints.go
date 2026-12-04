package server

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type waypointLink struct {
	viewer *client
	rules.WaypointConnection
}

func waypointPayload(op int32, id uuid.UUID, icon player.LocatorIcon, kind int32, fill func(b *protocol.Buffer)) []byte {
	var b protocol.Buffer
	b.PutVarInt(op)
	b.PutBool(true) // the identifier's Either: a UUID
	b.PutUUID(id)
	b.PutString(icon.StyleName())
	b.PutBool(icon.HasColor)
	if icon.HasColor {
		b.PutU8(uint8(icon.Color >> 16))
		b.PutU8(uint8(icon.Color >> 8))
		b.PutU8(uint8(icon.Color))
	}
	b.PutVarInt(kind)
	if fill != nil {
		fill(&b)
	}
	return b.Bytes()
}

func waypointPosition(op int32, id uuid.UUID, icon player.LocatorIcon, x, y, z int32) []byte {
	return waypointPayload(op, id, icon, protocol.WaypointTypeVec3i, func(b *protocol.Buffer) {
		b.PutVarInt(x)
		b.PutVarInt(y)
		b.PutVarInt(z)
	})
}

func waypointChunkNames(op int32, id uuid.UUID, icon player.LocatorIcon, x, z int32) []byte {
	return waypointPayload(op, id, icon, protocol.WaypointTypeChunk, func(b *protocol.Buffer) {
		b.PutVarInt(x)
		b.PutVarInt(z)
	})
}

func waypointBearing(op int32, id uuid.UUID, icon player.LocatorIcon, angle float32) []byte {
	return waypointPayload(op, id, icon, protocol.WaypointTypeAzimuth, func(b *protocol.Buffer) {
		b.PutF32(angle)
	})
}

func waypointUntrackPayload(id uuid.UUID) []byte {
	return waypointPayload(protocol.WaypointUntrack, id, player.LocatorIcon{}, protocol.WaypointTypeEmpty, nil)
}

type waypointPoint struct {
	x, y, z                float64
	blockX, blockY, blockZ int32
	chunk                  world.ChunkPos
}

func waypointPointAt(x, y, z float64) waypointPoint {
	return waypointPoint{x: x, y: y, z: z,
		blockX: int32(math.Floor(x)), blockY: int32(math.Floor(y)), blockZ: int32(math.Floor(z)),
		chunk: world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}}
}

type waypointPlayer struct {
	c *client
	w *world.World
	waypointPoint
	radius            int32
	transmit, receive float64
	spectator         bool
	changed           bool
	// Queued payloads are immutable and shared by receivers of the same form.
	payloads [protocol.WaypointUpdate + 1][2][]byte
}

type waypointStamp struct {
	w                 *world.World
	x, y, z           float64
	radius            int32
	transmit, receive float64
	spectator, joined bool
	rule              bool
}

func (s *Server) tickWaypoints() {
	rule := s.world.BoolRule(world.RuleLocatorBar)
	s.mu.RLock()
	old := len(s.waypointBuf)
	present := s.waypointBuf[:0]
	for _, c := range s.clients {
		if c.player == nil || c.keepAlive == nil {
			continue
		}
		pos := c.player.Position()
		present = append(present, waypointPlayer{
			c: c, w: c.theWorld(), waypointPoint: waypointPointAt(pos.X, pos.Y, pos.Z),
			radius: c.chunkRadius(),
		})
	}
	s.mu.RUnlock()

	// Release s.mu before reading attributes to avoid blocking the tick's attribute refresh.
	changed := s.waypointChanged[:0]
	for i := range present {
		p := &present[i]
		p.c.player.Attributes(func(a *player.Attributes) {
			p.transmit = a.Value(registry.AttributeWaypointTransmitRange)
			p.receive = a.Value(registry.AttributeWaypointReceiveRange)
		})
		p.spectator = p.c.player.GameMode() == protocol.GameModeSpectator
		stamp := waypointStamp{w: p.w, joined: p.c.joined(), rule: rule}
		if rule {
			stamp.x, stamp.y, stamp.z = p.x, p.y, p.z
			stamp.radius = p.radius
			stamp.transmit, stamp.receive = p.transmit, p.receive
			stamp.spectator = p.spectator
		}
		forgot := p.c.waypointsForgot.Swap(false)
		p.changed = forgot || stamp != p.c.waypointSeen
		p.c.waypointSeen = stamp
		if p.changed {
			changed = append(changed, i)
		}
	}
	s.waypointChanged = changed
	if len(changed) != 0 {
		for i := range present {
			t := &present[i]
			t.c.trackMu.Lock()
			if t.changed {
				for j := range present {
					if i != j {
						settleWaypointLocked(rule, t, &present[j])
					}
				}
			} else {
				for _, j := range changed {
					settleWaypointLocked(rule, t, &present[j])
				}
			}
			t.c.trackMu.Unlock()
		}
	}
	s.tickMobWaypoints(rule, present)
	s.waypointBuf = present
	if n := len(present); n < old {
		clear(s.waypointBuf[n:old])
	}
}

func waypointViewOf(t *waypointPoint, v *waypointPlayer) rules.WaypointView {
	dx, dy, dz := t.x-v.x, t.y-v.y, t.z-v.z
	return rules.WaypointView{
		Dist:   math.Sqrt(dx*dx + dy*dy + dz*dz),
		BlockX: t.blockX, BlockY: t.blockY, BlockZ: t.blockZ,
		ChunkX: t.chunk.X, ChunkZ: t.chunk.Z,
		DX: v.x - t.x, DZ: v.z - t.z,
		ViewerChunkX: v.chunk.X, ViewerChunkZ: v.chunk.Z, ViewerRadius: v.radius,
	}
}

func sendWaypoint(t, v *waypointPlayer, op int32, l *waypointLink) {
	var data []byte
	if l.Form == rules.WaypointAzimuth {
		data = waypointData(t.c, op, l)
	} else {
		cached := &t.payloads[op][l.Form]
		if *cached == nil {
			*cached = waypointData(t.c, op, l)
		}
		data = *cached
	}
	v.c.sendIn(t.w, protocol.IDPlayWaypoint, data)
}

func waypointData(t *client, op int32, l *waypointLink) []byte {
	return waypointFormData(t.player.UUID, t.player.LocatorIcon(), op, l)
}

func waypointFormData(id uuid.UUID, icon player.LocatorIcon, op int32, l *waypointLink) []byte {
	switch l.Form {
	case rules.WaypointAzimuth:
		return waypointBearing(op, id, icon, l.Angle)
	case rules.WaypointChunk:
		return waypointChunkNames(op, id, icon, l.X, l.Z)
	default:
		return waypointPosition(op, id, icon, l.X, l.Y, l.Z)
	}
}

func (c *client) retrackWaypoints() {
	w := c.theWorld()
	c.trackMu.Lock()
	defer c.trackMu.Unlock()
	for _, link := range c.waypoints.all() {
		link.viewer.sendIn(w, protocol.IDPlayWaypoint, waypointUntrackPayload(c.player.UUID))
		link.viewer.sendIn(w, protocol.IDPlayWaypoint, waypointData(c, protocol.WaypointTrack, link))
	}
}

// Hold the transmitter's trackMu while settling its waypoint.
func settleWaypointLocked(rule bool, t, v *waypointPlayer) {
	if !v.c.joined() {
		return
	}
	v0 := waypointViewOf(&t.waypointPoint, v)
	view := &v0
	hold := rule && t.transmit > 0 && v.receive > 0 &&
		!rules.WaypointIgnoresReceiver(t.spectator, v.spectator, view.Dist, t.transmit, v.receive)

	link, held := t.c.waypoints.get(v.c)
	if held && link.viewer == v.c && t.c.theWorld() != v.c.theWorld() {
		t.c.waypoints.delete(v.c)
		v.c.sendIn(nil, protocol.IDPlayWaypoint, waypointUntrackPayload(t.c.player.UUID))
		return
	}
	if t.w != v.w {
		return
	}
	if t.c.theWorld() != t.w || v.c.theWorld() != t.w || !t.c.joined() || !v.c.joined() {
		return
	}
	if !hold {
		if held {
			t.c.waypoints.delete(v.c)
			v.c.sendIn(t.w, protocol.IDPlayWaypoint, waypointUntrackPayload(t.c.player.UUID))
		}
		return
	}
	if !held {
		trackWaypointPair(t, v, view)
		return
	}
	switch link.Step(view) {
	case rules.WaypointRetrack:
		trackWaypointPair(t, v, view)
	case rules.WaypointUpdate:
		sendWaypoint(t, v, protocol.WaypointUpdate, link)
	}
}

func trackWaypointPair(t, v *waypointPlayer, view *rules.WaypointView) {
	link := &waypointLink{viewer: v.c, WaypointConnection: rules.NewWaypointConnection(view)}
	sendWaypoint(t, v, protocol.WaypointTrack, link)
	t.c.waypoints.set(v.c, link)
}

func (s *Server) forgetWaypoints(c *client, w *world.World) {
	id := c.player.UUID
	s.mu.RLock()
	for _, other := range s.clients {
		if other == c || other.player == nil || other.theWorld() != w {
			continue
		}
		other.trackMu.Lock()
		if _, held := other.waypoints.get(c); held {
			other.waypoints.delete(c)
			c.sendIn(nil, protocol.IDPlayWaypoint, waypointUntrackPayload(other.player.UUID))
		}
		other.trackMu.Unlock()
	}
	s.mu.RUnlock()

	c.trackMu.Lock()
	for _, link := range c.waypoints.all() {
		if link.viewer.theWorld() != w {
			continue
		}
		c.waypoints.delete(link.viewer)
		link.viewer.sendIn(w, protocol.IDPlayWaypoint, waypointUntrackPayload(id))
	}
	c.trackMu.Unlock()
	// Publish after deleting links so the next tick cannot consume the flag before they are gone.
	c.waypointsForgot.Store(true)
}
