package server

import (
	"bytes"
	"math"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func debugSubBit(id int32) uint32 {
	if id < 0 || id >= protocol.DebugSubscriptionCount {
		return 0
	}
	return 1 << uint(id)
}

type debugBlockKey struct {
	w       *world.World
	x, y, z int32
	sub     int32
}

type debugChunkKey struct {
	w   *world.World
	pos world.ChunkPos
	sub int32
}

type debugEntityKey struct {
	w   *world.World
	id  int32
	sub int32
}

type debugSyncState struct {
	mu           sync.Mutex
	blocks       map[debugBlockKey][]byte
	chunks       map[debugChunkKey][]byte
	entities     map[debugEntityKey][]byte
	physicsHooks bool
}

func (s *Server) ensureDebugSync() *debugSyncState {
	if s.debugSync == nil {
		s.debugSync = &debugSyncState{
			blocks:   make(map[debugBlockKey][]byte),
			chunks:   make(map[debugChunkKey][]byte),
			entities: make(map[debugEntityKey][]byte),
		}
	}
	return s.debugSync
}

func (s *Server) hasDebugSub(id int32) bool {
	return s.debugSubsMask.Load()&debugSubBit(id) != 0
}

func (s *Server) activeDebugSubs(c *client) uint32 {
	mask := c.debugSubs.Load()
	if mask == 0 || !s.ops.listed(c.profile.UUID) {
		return 0
	}
	return mask
}

func (s *Server) refreshDebugSubsMask() uint32 {
	var combined uint32
	s.mu.RLock()
	for _, c := range s.clients {
		if mask := c.debugSubs.Load(); mask != 0 && s.ops.listed(c.profile.UUID) {
			combined |= mask
		}
	}
	s.mu.RUnlock()
	s.debugSubsMask.Store(combined)
	s.syncDebugPhysicsListeners(combined)
	return combined
}

func (s *Server) syncDebugPhysicsListeners(combined uint32) {
	wantNeighbor := combined&debugSubBit(protocol.DebugSubscriptionNeighborUpdates) != 0
	wantWire := combined&debugSubBit(protocol.DebugSubscriptionRedstoneWireOrientations) != 0
	wantAny := wantNeighbor || wantWire
	if !wantAny && (s.debugSync == nil || !s.debugSync.physicsHooks) {
		return
	}
	st := s.ensureDebugSync()
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, dim := range s.allDims() {
		w := dim.w
		p := dim.physics
		if p == nil {
			continue
		}
		if wantNeighbor {
			p.SetDebugNeighborListener(func(x, y, z int32) {
				s.broadcastDebugNeighborUpdate(w, x, y, z)
			})
		} else {
			p.SetDebugNeighborListener(nil)
		}
		if wantWire {
			p.SetDebugWireListener(func(x, y, z int32, orientation int32) {
				s.broadcastDebugWireOrientation(w, x, y, z, orientation)
			})
		} else {
			p.SetDebugWireListener(nil)
		}
	}
	st.physicsHooks = wantAny
}

func (s *Server) debugClientsFor(subID int32) []*client {
	bit := debugSubBit(subID)
	if s.debugSubsMask.Load()&bit == 0 {
		return nil
	}
	var to []*client
	s.mu.RLock()
	for _, c := range s.clients {
		if c.debugSubs.Load()&bit != 0 {
			to = append(to, c)
		}
	}
	s.mu.RUnlock()
	return to
}

func (s *Server) broadcastDebugEvent(w *world.World, x, y, z int32, subID int32, payload []byte) {
	to := s.debugClientsFor(subID)
	if len(to) == 0 {
		return
	}
	pos := world.ChunkPos{X: x >> 4, Z: z >> 4}
	for _, c := range to {
		if s.ops.listed(c.profile.UUID) && c.tracks(w, pos) {
			c.send(protocol.IDPlayDebugEvent, payload)
		}
	}
}

func (s *Server) broadcastDebugBlockValue(w *world.World, x, y, z int32, subID int32, payload []byte) {
	to := s.debugClientsFor(subID)
	if len(to) == 0 {
		return
	}
	pos := world.ChunkPos{X: x >> 4, Z: z >> 4}
	for _, c := range to {
		if s.ops.listed(c.profile.UUID) && c.tracks(w, pos) {
			c.send(protocol.IDPlayDebugBlockValue, payload)
		}
	}
}

func (s *Server) broadcastDebugChunkValue(w *world.World, pos world.ChunkPos, subID int32, payload []byte) {
	to := s.debugClientsFor(subID)
	if len(to) == 0 {
		return
	}
	for _, c := range to {
		if s.ops.listed(c.profile.UUID) && c.tracks(w, pos) {
			c.send(protocol.IDPlayDebugChunkValue, payload)
		}
	}
}

func (s *Server) broadcastDebugEntityValue(w *world.World, cx, cz int32, subID int32, payload []byte) {
	to := s.debugClientsFor(subID)
	if len(to) == 0 {
		return
	}
	pos := world.ChunkPos{X: cx, Z: cz}
	for _, c := range to {
		if s.ops.listed(c.profile.UUID) && c.tracks(w, pos) {
			c.send(protocol.IDPlayDebugEntityValue, payload)
		}
	}
}

func (s *Server) broadcastDebugGameEvent(w *world.World, ev rules.GameEvent, x, y, z float64) {
	if ev == registry.GameEventNone || !s.hasDebugSub(protocol.DebugSubscriptionGameEvents) {
		return
	}
	payload := encodeDebugEvent(protocol.DebugSubscriptionGameEvents, func(b *protocol.Buffer) {
		b.PutVarInt(int32(ev) - 1)
		b.PutF64(x)
		b.PutF64(y)
		b.PutF64(z)
	})
	s.broadcastDebugEvent(w, int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z)),
		protocol.DebugSubscriptionGameEvents, payload)
}

func (s *Server) broadcastDebugNeighborUpdate(w *world.World, x, y, z int32) {
	if !s.hasDebugSub(protocol.DebugSubscriptionNeighborUpdates) {
		return
	}
	payload := encodeDebugEvent(protocol.DebugSubscriptionNeighborUpdates, func(b *protocol.Buffer) {
		b.PutPosition(x, y, z)
	})
	s.broadcastDebugEvent(w, x, y, z, protocol.DebugSubscriptionNeighborUpdates, payload)
}

func (s *Server) broadcastDebugWireOrientation(w *world.World, x, y, z int32, orientation int32) {
	if !s.hasDebugSub(protocol.DebugSubscriptionRedstoneWireOrientations) {
		return
	}
	payload := encodeDebugBlockValue(x, y, z, protocol.DebugSubscriptionRedstoneWireOrientations, func(b *protocol.Buffer) {
		b.PutVarInt(orientation)
	})
	s.broadcastDebugBlockValue(w, x, y, z, protocol.DebugSubscriptionRedstoneWireOrientations, payload)
}

func (c *client) sentChunksSnapshot() (*world.World, []world.ChunkPos) {
	c.sentViewMu.RLock()
	defer c.sentViewMu.RUnlock()
	if c.sentView == nil || c.sentViewWorld == nil {
		return nil, nil
	}
	chunks := make([]world.ChunkPos, 0, c.sentView.len())
	for p := range c.sentView.all() {
		chunks = append(chunks, p)
	}
	return c.sentViewWorld, chunks
}

func (s *Server) sendDebugChunkInitial(c *client, w *world.World, chunks []world.ChunkPos) {
	mask := s.activeDebugSubs(c)
	if mask == 0 || len(chunks) == 0 {
		return
	}
	dim := s.dimensionOfWorld(w)
	s.sendClientChunkDebug(c, dim, chunks, mask)
}

func (s *Server) tickDebugSubscriptions() {
	var clients []*client
	var combined uint32
	s.mu.RLock()
	for _, c := range s.clients {
		if mask := c.debugSubs.Load(); mask != 0 && s.ops.listed(c.profile.UUID) {
			combined |= mask
			clients = append(clients, c)
		} else if c.debugActive != 0 {
			c.debugActive = 0
		}
	}
	s.mu.RUnlock()

	s.debugSubsMask.Store(combined)
	s.syncDebugPhysicsListeners(combined)

	if combined == 0 {
		if s.debugSync != nil {
			clear(s.debugSync.blocks)
			clear(s.debugSync.chunks)
			clear(s.debugSync.entities)
		}
		return
	}

	st := s.ensureDebugSync()

	trackedByWorld := make(map[*world.World]map[world.ChunkPos]struct{})
	for _, c := range clients {
		active := s.activeDebugSubs(c)
		added := active &^ c.debugActive
		c.debugActive = active
		w, chunks := c.sentChunksSnapshot()
		if w == nil || len(chunks) == 0 {
			continue
		}
		set := trackedByWorld[w]
		if set == nil {
			set = make(map[world.ChunkPos]struct{}, len(chunks))
			trackedByWorld[w] = set
		}
		for _, pos := range chunks {
			set[pos] = struct{}{}
		}
		if added != 0 {
			dim := s.dimensionOfWorld(w)
			s.sendClientChunkDebug(c, dim, chunks, added)
			s.sendClientEntityDebug(c, w, set, added)
		}
	}

	for w, chunkSet := range trackedByWorld {
		dim := s.dimensionOfWorld(w)
		chunks := make([]world.ChunkPos, 0, len(chunkSet))
		for pos := range chunkSet {
			chunks = append(chunks, pos)
		}
		s.pollDebugChunks(st, dim, chunks, combined)
		s.pollDebugEntities(st, w, chunkSet, combined)
	}
	if combined&debugSubBit(protocol.DebugSubscriptionEntityBlockIntersections) != 0 {
		s.emitDebugEntityBlockIntersections(clients)
	}
}

func (s *Server) sendClientChunkDebug(c *client, dim *dimension, chunks []world.ChunkPos, mask uint32) {
	w := dim.w
	if mask&debugSubBit(protocol.DebugSubscriptionStructures) != 0 {
		for _, pos := range chunks {
			if structs := w.ChunkDebugStructures(pos); len(structs) > 0 {
				c.send(protocol.IDPlayDebugChunkValue, encodeDebugChunkValue(pos, protocol.DebugSubscriptionStructures, func(b *protocol.Buffer) {
					putDebugStructures(b, structs)
				}))
			}
		}
	}
	if mask&debugSubBit(protocol.DebugSubscriptionRaids) != 0 {
		byChunk := s.raidCentersByChunk(dim)
		for _, pos := range chunks {
			if centers := byChunk[pos]; len(centers) > 0 {
				c.send(protocol.IDPlayDebugChunkValue, encodeDebugChunkValue(pos, protocol.DebugSubscriptionRaids, func(b *protocol.Buffer) {
					putBlockPosList(b, centers)
				}))
			}
		}
	}
	if mask&(debugSubBit(protocol.DebugSubscriptionPOIs)|debugSubBit(protocol.DebugSubscriptionVillageSections)) != 0 {
		wantPOIs := mask&debugSubBit(protocol.DebugSubscriptionPOIs) != 0
		wantVillages := mask&debugSubBit(protocol.DebugSubscriptionVillageSections) != 0
		var sentSec map[[3]int32]struct{}
		if wantVillages {
			sentSec = make(map[[3]int32]struct{})
		}
		for _, pos := range chunks {
			for _, poi := range w.ChunkPOIs(pos) {
				if wantPOIs {
					if payload, ok := encodeDebugPOIPacket(dim, poi); ok {
						c.send(protocol.IDPlayDebugBlockValue, payload)
					}
				}
				if wantVillages {
					sx, sy, sz := poi.X>>4, poi.Y>>4, poi.Z>>4
					for dz := int32(-1); dz <= 1; dz++ {
						for dx := int32(-1); dx <= 1; dx++ {
							for dy := int32(-1); dy <= 1; dy++ {
								key := [3]int32{sx + dx, sy + dy, sz + dz}
								if _, done := sentSec[key]; done {
									continue
								}
								sentSec[key] = struct{}{}
								cx, cy, cz := key[0]*16+8, key[1]*16+8, key[2]*16+8
								if dim.isVillage(int(cx), int(cy), int(cz)) {
									c.send(protocol.IDPlayDebugBlockValue, encodeDebugBlockValue(cx, cy, cz, protocol.DebugSubscriptionVillageSections, nil))
								}
							}
						}
					}
				}
			}
		}
	}
	if mask&debugSubBit(protocol.DebugSubscriptionBeeHives) != 0 {
		for _, pos := range chunks {
			for _, poi := range w.ChunkPOIs(pos) {
				if poi.Type == "minecraft:beehive" || poi.Type == "minecraft:bee_nest" {
					c.send(protocol.IDPlayDebugBlockValue, encodeDebugHivePacket(w, poi.X, poi.Y, poi.Z))
				}
			}
		}
	}
	if mask&debugSubBit(protocol.DebugSubscriptionGameEventListeners) != 0 {
		var bes []*world.BlockEntity
		for _, pos := range chunks {
			bes = w.AppendChunkBlockEntities(bes[:0], pos,
				world.KindSculkSensor, world.KindCalibratedSculkSensor,
				world.KindSculkShrieker, world.KindSculkCatalyst)
			for _, be := range bes {
				r := int32(8)
				if be.Kind == world.KindCalibratedSculkSensor {
					r = 16
				}
				c.send(protocol.IDPlayDebugBlockValue, encodeDebugBlockValue(be.X, be.Y, be.Z, protocol.DebugSubscriptionGameEventListeners, func(b *protocol.Buffer) {
					b.PutVarInt(r)
				}))
			}
		}
	}
}

func (s *Server) sendClientEntityDebug(c *client, w *world.World, tracked map[world.ChunkPos]struct{}, mask uint32) {
	entityMask := debugSubBit(protocol.DebugSubscriptionBees) |
		debugSubBit(protocol.DebugSubscriptionBrains) |
		debugSubBit(protocol.DebugSubscriptionBreezes) |
		debugSubBit(protocol.DebugSubscriptionGoalSelectors) |
		debugSubBit(protocol.DebugSubscriptionEntityPaths) |
		debugSubBit(protocol.DebugSubscriptionGameEventListeners)
	if mask&entityMask == 0 {
		return
	}
	h := s.herdOf(w)
	s.mobsMu.Lock()
	var packets [][]byte
	for _, rec := range h.records {
		if rec == nil || rec.mob == nil || rec.mob.Dead {
			continue
		}
		m := rec.mob
		pos := world.ChunkPos{X: int32(math.Floor(m.X)) >> 4, Z: int32(math.Floor(m.Z)) >> 4}
		if _, ok := tracked[pos]; !ok {
			continue
		}
		if mask&debugSubBit(protocol.DebugSubscriptionBees) != 0 {
			if bee, ok := m.DebugBee(); ok {
				packets = append(packets, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionBees, func(b *protocol.Buffer) {
					putDebugBee(b, bee)
				}))
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionBrains) != 0 {
			if brain, ok := m.DebugBrain(); ok {
				packets = append(packets, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionBrains, func(b *protocol.Buffer) {
					putDebugBrain(b, brain)
				}))
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionBreezes) != 0 {
			if breeze, ok := m.DebugBreeze(); ok {
				packets = append(packets, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionBreezes, func(b *protocol.Buffer) {
					putDebugBreeze(b, breeze)
				}))
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionGoalSelectors) != 0 {
			goals := m.DebugGoals()
			packets = append(packets, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionGoalSelectors, func(b *protocol.Buffer) {
				putDebugGoals(b, goals)
			}))
		}
		if mask&debugSubBit(protocol.DebugSubscriptionEntityPaths) != 0 {
			if path, ok := m.DebugPath(); ok {
				packets = append(packets, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionEntityPaths, func(b *protocol.Buffer) {
					putDebugPath(b, path)
				}))
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionGameEventListeners) != 0 {
			if m.Type == entity.TypeWarden || m.Type == entity.TypeAllay {
				packets = append(packets, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionGameEventListeners, func(b *protocol.Buffer) {
					b.PutVarInt(16)
				}))
			}
		}
	}
	s.mobsMu.Unlock()
	for _, p := range packets {
		c.send(protocol.IDPlayDebugEntityValue, p)
	}
}

func (s *Server) pollDebugChunks(st *debugSyncState, dim *dimension, chunks []world.ChunkPos, mask uint32) {
	w := dim.w
	if mask&debugSubBit(protocol.DebugSubscriptionStructures) != 0 {
		for _, pos := range chunks {
			key := debugChunkKey{w: w, pos: pos, sub: protocol.DebugSubscriptionStructures}
			structs := w.ChunkDebugStructures(pos)
			if len(structs) == 0 {
				if _, had := st.chunks[key]; had {
					delete(st.chunks, key)
					s.broadcastDebugChunkValue(w, pos, protocol.DebugSubscriptionStructures, encodeDebugChunkEmpty(pos, protocol.DebugSubscriptionStructures))
				}
				continue
			}
			payload := encodeDebugChunkValue(pos, protocol.DebugSubscriptionStructures, func(b *protocol.Buffer) {
				putDebugStructures(b, structs)
			})
			if !bytes.Equal(st.chunks[key], payload) {
				st.chunks[key] = payload
				s.broadcastDebugChunkValue(w, pos, protocol.DebugSubscriptionStructures, payload)
			}
		}
	}
	if mask&debugSubBit(protocol.DebugSubscriptionRaids) != 0 {
		byChunk := s.raidCentersByChunk(dim)
		for _, pos := range chunks {
			key := debugChunkKey{w: w, pos: pos, sub: protocol.DebugSubscriptionRaids}
			centers := byChunk[pos]
			if len(centers) == 0 {
				if _, had := st.chunks[key]; had {
					delete(st.chunks, key)
					s.broadcastDebugChunkValue(w, pos, protocol.DebugSubscriptionRaids, encodeDebugChunkEmpty(pos, protocol.DebugSubscriptionRaids))
				}
				continue
			}
			payload := encodeDebugChunkValue(pos, protocol.DebugSubscriptionRaids, func(b *protocol.Buffer) {
				putBlockPosList(b, centers)
			})
			if !bytes.Equal(st.chunks[key], payload) {
				st.chunks[key] = payload
				s.broadcastDebugChunkValue(w, pos, protocol.DebugSubscriptionRaids, payload)
			}
		}
	}
	if mask&debugSubBit(protocol.DebugSubscriptionPOIs) != 0 {
		seen := make(map[debugBlockKey]struct{})
		for _, pos := range chunks {
			for _, poi := range w.ChunkPOIs(pos) {
				payload, ok := encodeDebugPOIPacket(dim, poi)
				if !ok {
					continue
				}
				key := debugBlockKey{w: w, x: poi.X, y: poi.Y, z: poi.Z, sub: protocol.DebugSubscriptionPOIs}
				seen[key] = struct{}{}
				if !bytes.Equal(st.blocks[key], payload) {
					st.blocks[key] = payload
					s.broadcastDebugBlockValue(w, poi.X, poi.Y, poi.Z, protocol.DebugSubscriptionPOIs, payload)
				}
			}
		}
		for key := range st.blocks {
			if key.w == w && key.sub == protocol.DebugSubscriptionPOIs {
				if _, ok := seen[key]; !ok {
					delete(st.blocks, key)
					s.broadcastDebugBlockValue(w, key.x, key.y, key.z, protocol.DebugSubscriptionPOIs,
						encodeDebugBlockEmpty(key.x, key.y, key.z, protocol.DebugSubscriptionPOIs))
				}
			}
		}
	}
	if mask&debugSubBit(protocol.DebugSubscriptionVillageSections) != 0 {
		seen := make(map[debugBlockKey]struct{})
		for _, pos := range chunks {
			for _, poi := range w.ChunkPOIs(pos) {
				sx, sy, sz := poi.X>>4, poi.Y>>4, poi.Z>>4
				for dz := int32(-1); dz <= 1; dz++ {
					for dx := int32(-1); dx <= 1; dx++ {
						for dy := int32(-1); dy <= 1; dy++ {
							cx, cy, cz := (sx+dx)*16+8, (sy+dy)*16+8, (sz+dz)*16+8
							if !dim.isVillage(int(cx), int(cy), int(cz)) {
								continue
							}
							key := debugBlockKey{w: w, x: cx, y: cy, z: cz, sub: protocol.DebugSubscriptionVillageSections}
							seen[key] = struct{}{}
							if _, had := st.blocks[key]; !had {
								payload := encodeDebugBlockValue(cx, cy, cz, protocol.DebugSubscriptionVillageSections, nil)
								st.blocks[key] = payload
								s.broadcastDebugBlockValue(w, cx, cy, cz, protocol.DebugSubscriptionVillageSections, payload)
							}
						}
					}
				}
			}
		}
		for key := range st.blocks {
			if key.w == w && key.sub == protocol.DebugSubscriptionVillageSections {
				if _, ok := seen[key]; !ok {
					delete(st.blocks, key)
					s.broadcastDebugBlockValue(w, key.x, key.y, key.z, protocol.DebugSubscriptionVillageSections,
						encodeDebugBlockEmpty(key.x, key.y, key.z, protocol.DebugSubscriptionVillageSections))
				}
			}
		}
	}
	if mask&debugSubBit(protocol.DebugSubscriptionBeeHives) != 0 {
		seen := make(map[debugBlockKey]struct{})
		for _, pos := range chunks {
			for _, poi := range w.ChunkPOIs(pos) {
				if poi.Type != "minecraft:beehive" && poi.Type != "minecraft:bee_nest" {
					continue
				}
				key := debugBlockKey{w: w, x: poi.X, y: poi.Y, z: poi.Z, sub: protocol.DebugSubscriptionBeeHives}
				seen[key] = struct{}{}
				payload := encodeDebugHivePacket(w, poi.X, poi.Y, poi.Z)
				if !bytes.Equal(st.blocks[key], payload) {
					st.blocks[key] = payload
					s.broadcastDebugBlockValue(w, poi.X, poi.Y, poi.Z, protocol.DebugSubscriptionBeeHives, payload)
				}
			}
		}
		for key := range st.blocks {
			if key.w == w && key.sub == protocol.DebugSubscriptionBeeHives {
				if _, ok := seen[key]; !ok {
					delete(st.blocks, key)
					s.broadcastDebugBlockValue(w, key.x, key.y, key.z, protocol.DebugSubscriptionBeeHives,
						encodeDebugBlockEmpty(key.x, key.y, key.z, protocol.DebugSubscriptionBeeHives))
				}
			}
		}
	}
	if mask&debugSubBit(protocol.DebugSubscriptionGameEventListeners) != 0 {
		seen := make(map[debugBlockKey]struct{})
		var bes []*world.BlockEntity
		for _, pos := range chunks {
			bes = w.AppendChunkBlockEntities(bes[:0], pos,
				world.KindSculkSensor, world.KindCalibratedSculkSensor,
				world.KindSculkShrieker, world.KindSculkCatalyst)
			for _, be := range bes {
				r := int32(8)
				if be.Kind == world.KindCalibratedSculkSensor {
					r = 16
				}
				key := debugBlockKey{w: w, x: be.X, y: be.Y, z: be.Z, sub: protocol.DebugSubscriptionGameEventListeners}
				seen[key] = struct{}{}
				payload := encodeDebugBlockValue(be.X, be.Y, be.Z, protocol.DebugSubscriptionGameEventListeners, func(b *protocol.Buffer) {
					b.PutVarInt(r)
				})
				if !bytes.Equal(st.blocks[key], payload) {
					st.blocks[key] = payload
					s.broadcastDebugBlockValue(w, be.X, be.Y, be.Z, protocol.DebugSubscriptionGameEventListeners, payload)
				}
			}
		}
		for key := range st.blocks {
			if key.w == w && key.sub == protocol.DebugSubscriptionGameEventListeners {
				if _, ok := seen[key]; !ok {
					delete(st.blocks, key)
					s.broadcastDebugBlockValue(w, key.x, key.y, key.z, protocol.DebugSubscriptionGameEventListeners,
						encodeDebugBlockEmpty(key.x, key.y, key.z, protocol.DebugSubscriptionGameEventListeners))
				}
			}
		}
	}
}

func (s *Server) pollDebugEntities(st *debugSyncState, w *world.World, tracked map[world.ChunkPos]struct{}, mask uint32) {
	entityMask := debugSubBit(protocol.DebugSubscriptionBees) |
		debugSubBit(protocol.DebugSubscriptionBrains) |
		debugSubBit(protocol.DebugSubscriptionBreezes) |
		debugSubBit(protocol.DebugSubscriptionGoalSelectors) |
		debugSubBit(protocol.DebugSubscriptionEntityPaths) |
		debugSubBit(protocol.DebugSubscriptionGameEventListeners)
	if mask&entityMask == 0 {
		return
	}
	type pending struct {
		cx, cz  int32
		sub     int32
		payload []byte
	}
	var toSend []pending
	seen := make(map[debugEntityKey]struct{})

	h := s.herdOf(w)
	s.mobsMu.Lock()
	for _, rec := range h.records {
		if rec == nil || rec.mob == nil || rec.mob.Dead {
			continue
		}
		m := rec.mob
		cx, cz := int32(math.Floor(m.X))>>4, int32(math.Floor(m.Z))>>4
		if _, ok := tracked[world.ChunkPos{X: cx, Z: cz}]; !ok {
			continue
		}
		update := func(sub int32, payload []byte) {
			key := debugEntityKey{w: w, id: m.ID, sub: sub}
			seen[key] = struct{}{}
			if !bytes.Equal(st.entities[key], payload) {
				st.entities[key] = payload
				toSend = append(toSend, pending{cx: cx, cz: cz, sub: sub, payload: payload})
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionBees) != 0 {
			if bee, ok := m.DebugBee(); ok {
				update(protocol.DebugSubscriptionBees, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionBees, func(b *protocol.Buffer) {
					putDebugBee(b, bee)
				}))
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionBrains) != 0 {
			if brain, ok := m.DebugBrain(); ok {
				update(protocol.DebugSubscriptionBrains, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionBrains, func(b *protocol.Buffer) {
					putDebugBrain(b, brain)
				}))
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionBreezes) != 0 {
			if breeze, ok := m.DebugBreeze(); ok {
				update(protocol.DebugSubscriptionBreezes, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionBreezes, func(b *protocol.Buffer) {
					putDebugBreeze(b, breeze)
				}))
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionGoalSelectors) != 0 {
			goals := m.DebugGoals()
			update(protocol.DebugSubscriptionGoalSelectors, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionGoalSelectors, func(b *protocol.Buffer) {
				putDebugGoals(b, goals)
			}))
		}
		if mask&debugSubBit(protocol.DebugSubscriptionEntityPaths) != 0 {
			if path, ok := m.DebugPath(); ok {
				update(protocol.DebugSubscriptionEntityPaths, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionEntityPaths, func(b *protocol.Buffer) {
					putDebugPath(b, path)
				}))
			}
		}
		if mask&debugSubBit(protocol.DebugSubscriptionGameEventListeners) != 0 {
			if m.Type == entity.TypeWarden || m.Type == entity.TypeAllay {
				update(protocol.DebugSubscriptionGameEventListeners, encodeDebugEntityValue(m.ID, protocol.DebugSubscriptionGameEventListeners, func(b *protocol.Buffer) {
					b.PutVarInt(16)
				}))
			}
		}
	}
	s.mobsMu.Unlock()

	for key := range st.entities {
		if key.w == w {
			if _, ok := seen[key]; !ok {
				delete(st.entities, key)
			}
		}
	}
	for _, p := range toSend {
		s.broadcastDebugEntityValue(w, p.cx, p.cz, p.sub, p.payload)
	}
}

func (s *Server) emitDebugEntityBlockIntersections(clients []*client) {
	for _, c := range clients {
		w := c.theWorld()
		pos := c.player.Position()
		dims := c.dims(c.player.Appearance().Pose)
		halfW := dims.Width / 2
		minX := int32(math.Floor(pos.X - halfW))
		maxX := int32(math.Floor(pos.X + halfW))
		minY := int32(math.Floor(pos.Y))
		maxY := int32(math.Floor(pos.Y + dims.Height))
		minZ := int32(math.Floor(pos.Z - halfW))
		maxZ := int32(math.Floor(pos.Z + halfW))
		for x := minX; x <= maxX; x++ {
			for y := minY; y <= maxY; y++ {
				for z := minZ; z <= maxZ; z++ {
					state := w.BlockAt(x, y, z)
					kind := int32(protocol.DebugBlockIntersectionInAir)
					if state != 0 {
						blk := registry.BlockOf(state)
						if blk == registry.BlockWater || blk == registry.BlockLava {
							kind = protocol.DebugBlockIntersectionInFluid
						} else if blk != registry.BlockAir && blk != registry.BlockCaveAir && blk != registry.BlockVoidAir {
							kind = protocol.DebugBlockIntersectionInBlock
						}
					}
					payload := encodeDebugBlockValue(x, y, z, protocol.DebugSubscriptionEntityBlockIntersections, func(b *protocol.Buffer) {
						b.PutVarInt(kind)
					})
					s.broadcastDebugBlockValue(w, x, y, z, protocol.DebugSubscriptionEntityBlockIntersections, payload)
				}
			}
		}
	}
}

func (s *Server) raidCentersByChunk(dim *dimension) map[world.ChunkPos][][3]int32 {
	if dim.raids == nil {
		return nil
	}
	s.raidsMu.Lock()
	defer s.raidsMu.Unlock()
	all := dim.raids.All()
	if len(all) == 0 {
		return nil
	}
	out := make(map[world.ChunkPos][][3]int32)
	for _, r := range all {
		if !r.Active() {
			continue
		}
		center := r.Center()
		pos := world.ChunkPos{X: int32(center.X) >> 4, Z: int32(center.Z) >> 4}
		out[pos] = append(out[pos], [3]int32{int32(center.X), int32(center.Y), int32(center.Z)})
	}
	return out
}

func encodeDebugBlockValue(x, y, z, subID int32, put func(*protocol.Buffer)) []byte {
	var b protocol.Buffer
	b.PutPosition(x, y, z)
	b.PutVarInt(subID)
	b.PutBool(true)
	if put != nil {
		put(&b)
	}
	return b.Bytes()
}

func encodeDebugBlockEmpty(x, y, z, subID int32) []byte {
	var b protocol.Buffer
	b.PutPosition(x, y, z)
	b.PutVarInt(subID)
	b.PutBool(false)
	return b.Bytes()
}

func encodeDebugChunkValue(pos world.ChunkPos, subID int32, put func(*protocol.Buffer)) []byte {
	var b protocol.Buffer
	b.PutI64(int64(uint32(pos.X)) | (int64(pos.Z) << 32))
	b.PutVarInt(subID)
	b.PutBool(true)
	if put != nil {
		put(&b)
	}
	return b.Bytes()
}

func encodeDebugChunkEmpty(pos world.ChunkPos, subID int32) []byte {
	var b protocol.Buffer
	b.PutI64(int64(uint32(pos.X)) | (int64(pos.Z) << 32))
	b.PutVarInt(subID)
	b.PutBool(false)
	return b.Bytes()
}

func encodeDebugEntityValue(entityID, subID int32, put func(*protocol.Buffer)) []byte {
	var b protocol.Buffer
	b.PutVarInt(entityID)
	b.PutVarInt(subID)
	b.PutBool(true)
	if put != nil {
		put(&b)
	}
	return b.Bytes()
}

func encodeDebugEvent(subID int32, put func(*protocol.Buffer)) []byte {
	var b protocol.Buffer
	b.PutVarInt(subID)
	if put != nil {
		put(&b)
	}
	return b.Bytes()
}

func encodeDebugPOIPacket(dim *dimension, poi world.DebugPOI) ([]byte, bool) {
	typeID, ok := registry.PointOfInterestID(poi.Type)
	if !ok {
		return nil, false
	}
	freeTickets := int32(1)
	if poi.Type == "minecraft:meeting" {
		freeTickets = 32
	}
	if dim.villages != nil && dim.villages.Claimed(int(poi.X), int(poi.Y), int(poi.Z)) {
		if freeTickets > 0 {
			freeTickets--
		}
	}
	return encodeDebugBlockValue(poi.X, poi.Y, poi.Z, protocol.DebugSubscriptionPOIs, func(b *protocol.Buffer) {
		b.PutPosition(poi.X, poi.Y, poi.Z)
		b.PutVarInt(typeID)
		b.PutVarInt(freeTickets)
	}), true
}

func encodeDebugHivePacket(w *world.World, x, y, z int32) []byte {
	state := w.BlockAt(x, y, z)
	blk := registry.BlockOf(state)
	occ, _ := w.BeehiveOccupants(x, y, z)
	honey, _ := registry.StateInt(state, registry.PropHoneyLevel)
	sedated := rules.HiveSedated(w.BlockAt, x, y, z)
	return encodeDebugBlockValue(x, y, z, protocol.DebugSubscriptionBeeHives, func(b *protocol.Buffer) {
		b.PutVarInt(int32(blk))
		b.PutVarInt(int32(occ))
		b.PutVarInt(int32(honey))
		b.PutBool(sedated)
	})
}

func putBlockPosList(b *protocol.Buffer, list [][3]int32) {
	b.PutVarInt(int32(len(list)))
	for _, p := range list {
		b.PutPosition(p[0], p[1], p[2])
	}
}

func putStringList(b *protocol.Buffer, list []string) {
	b.PutVarInt(int32(len(list)))
	for _, s := range list {
		b.PutString(s)
	}
}

func putDebugBox(b *protocol.Buffer, box world.DebugBox) {
	b.PutPosition(box.MinX, box.MinY, box.MinZ)
	b.PutPosition(box.MaxX, box.MaxY, box.MaxZ)
}

func putDebugStructures(b *protocol.Buffer, structs []world.DebugStructure) {
	b.PutVarInt(int32(len(structs)))
	for _, st := range structs {
		putDebugBox(b, st.Box)
		b.PutVarInt(int32(len(st.Pieces)))
		for _, piece := range st.Pieces {
			putDebugBox(b, piece.Box)
			b.PutBool(piece.IsStart)
		}
	}
}

func putDebugBee(b *protocol.Buffer, bee entity.DebugBee) {
	b.PutBool(bee.Hive != nil)
	if bee.Hive != nil {
		b.PutPosition(bee.Hive[0], bee.Hive[1], bee.Hive[2])
	}
	b.PutBool(bee.Flower != nil)
	if bee.Flower != nil {
		b.PutPosition(bee.Flower[0], bee.Flower[1], bee.Flower[2])
	}
	b.PutVarInt(bee.TravelTicks)
	putBlockPosList(b, bee.BlacklistedHives)
}

func putDebugBreeze(b *protocol.Buffer, breeze entity.DebugBreeze) {
	b.PutBool(breeze.AttackTarget != nil)
	if breeze.AttackTarget != nil {
		b.PutVarInt(*breeze.AttackTarget)
	}
	b.PutBool(breeze.JumpTarget != nil)
	if breeze.JumpTarget != nil {
		b.PutPosition(breeze.JumpTarget[0], breeze.JumpTarget[1], breeze.JumpTarget[2])
	}
}

func putDebugGoals(b *protocol.Buffer, goals []entity.DebugGoal) {
	b.PutVarInt(int32(len(goals)))
	for _, g := range goals {
		b.PutVarInt(g.Priority)
		b.PutBool(g.Running)
		b.PutString(g.Name)
	}
}

const pathTypeWalkable = 2

func putDebugNode(b *protocol.Buffer, wp entity.Waypoint) {
	b.PutI32(wp.X)
	b.PutI32(wp.Y)
	b.PutI32(wp.Z)
	b.PutF32(0)
	b.PutF32(0)
	b.PutBool(false)
	b.PutVarInt(pathTypeWalkable)
	b.PutF32(0)
}

func putDebugPath(b *protocol.Buffer, p entity.DebugPath) {
	b.PutBool(p.Reached)
	b.PutI32(p.NextNodeIndex)
	b.PutPosition(p.Target.X, p.Target.Y, p.Target.Z)
	b.PutVarInt(int32(len(p.Nodes)))
	for _, n := range p.Nodes {
		putDebugNode(b, n)
	}
	b.PutVarInt(0)
	b.PutVarInt(0)
	b.PutVarInt(1)
	putDebugNode(b, p.Target)
	b.PutF32(p.MaxNodeDistance)
}

func putDebugBrain(b *protocol.Buffer, br entity.DebugBrain) {
	b.PutString(br.Name)
	b.PutString(br.Profession)
	b.PutI32(br.XP)
	b.PutF32(br.Health)
	b.PutF32(br.MaxHealth)
	b.PutString(br.Inventory)
	b.PutBool(br.WantsGolem)
	b.PutI32(br.AngerLevel)
	putStringList(b, br.Activities)
	putStringList(b, br.Behaviors)
	putStringList(b, br.Memories)
	putStringList(b, br.Gossips)
	putBlockPosList(b, br.POIs)
	putBlockPosList(b, br.PotentialPOIs)
}
