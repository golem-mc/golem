package world

import (
	"bytes"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
)

// chunkPacketCache is guarded by Chunk.packetMu. Its key uses the immutable
type chunkPacketCache struct {
	packet                               *protocol.CachedPacket
	encoded, heightmaps, light, entities []byte
	sky, block                           [lightSections]*[lightArrayLen]byte
	entityGen                            uint64
	ownGens                              []blockEntityUpdateGen
}

type blockEntityUpdateGen struct {
	key int64
	gen uint64
}

func sameForm(a, b []byte) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// in the chunk still has the useGen recorded in want. The caller holds w.mu
func (c *Chunk) ownUpdateGensMatch(want []blockEntityUpdateGen) bool {
	for _, entry := range want {
		be := c.entities[entry.key]
		if be == nil || be.useGen.Load() != entry.gen {
			return false
		}
	}
	return true
}

func (w *World) ChunkPacket(c *Chunk) []byte {
	return w.CachedChunkPacket(c).Data()
}

// built under the read lock are installed only if no write landed meanwhile;
func (w *World) CachedChunkPacket(c *Chunk) *protocol.CachedPacket {
	c.packetMu.Lock()
	defer func() {
		c.packetMu.Unlock()
		w.retainChunkPacket(c)
	}()
	for tried := false; ; {
		w.mu.RLock()
		if c.stale {
			writes := c.writes
			encoded, heightmaps := w.encodeChunkWired(c), w.encodeHeightmaps(c)
			w.mu.RUnlock()
			w.mu.Lock()
			switch {
			case c.stale && c.writes == writes:
				c.encoded, c.heightmaps = encoded, heightmaps
				c.stale = false
			case c.stale && tried:
				// Written during both tries: rebuild under the write lock
				w.encodeChunk(c)
				c.stale = false
			}
			tried = true
			w.mu.Unlock()
			continue
		}
		heightmaps, encoded := c.heightmaps, c.encoded
		entityGen := c.entityGen
		next := chunkPacketCache{
			encoded:    encoded,
			heightmaps: heightmaps,
			sky:        c.skyLight,
			block:      c.blockLight,
			entityGen:  entityGen,
		}
		sameTerrain := c.packet.packet != nil && sameForm(encoded, c.packet.encoded) &&
			sameForm(heightmaps, c.packet.heightmaps)
		unchanged := sameTerrain && next.sky == c.packet.sky && next.block == c.packet.block
		reuseEntities := sameTerrain && entityGen == c.packet.entityGen && c.ownUpdateGensMatch(c.packet.ownGens)
		if unchanged && reuseEntities {
			w.mu.RUnlock()
			return c.packet.packet
		}
		next.light = c.packet.light
		if !unchanged {
			c.lightFormsMu.Lock()
			c.lightFormsRetained = true
			c.lightFormsMu.Unlock()
			next.light = w.chunkLightWired(c)
		}
		if reuseEntities {
			w.mu.RUnlock()
			next.entities, next.ownGens = c.packet.entities, c.packet.ownGens
			return c.storeChunkPacket(&next)
		}
		var ownBuf [16]*BlockEntity
		var own []*BlockEntity
		if len(c.entityOrder) <= len(ownBuf) {
			own = c.appendBlockEntities(ownBuf[:0])
		} else {
			own = c.appendBlockEntities(nil)
		}
		rides := c.snapshotPistonRides()
		// Snapshot the carried compounds under the lock: a command setting one
		carried := c.carriedEntries()
		if len(c.hiveTicks) == 0 {
			carried = slices.Clone(carried)
		}
		active := c.activeTrialSpawners(carried)
		w.mu.RUnlock()
		sortPistonRides(rides)

		ownGens := c.packet.ownGens[:0]
		for _, be := range own {
			if kindHasUpdateTag(be.Kind) {
				ownGens = append(ownGens, blockEntityUpdateGen{
					key: entityKey(be.X, be.Y, be.Z),
					gen: be.useGen.Load(),
				})
			}
		}
		if len(ownGens) == 0 {
			ownGens = nil
		}

		entities := scratchBuffer()
		if len(own)+len(rides)+len(carried) == 0 {
			entities.PutU8(0)
		} else {
			putBlockEntities(entities, own, rides, carried, active)
		}
		if unchanged && bytes.Equal(entities.Bytes(), c.packet.entities) {
			scratchBuffers.Put(entities)
			c.packet.entityGen = entityGen
			c.packet.ownGens = ownGens
			return c.packet.packet
		}
		next.entities, next.ownGens = slices.Clone(entities.Bytes()), ownGens
		scratchBuffers.Put(entities)
		return c.storeChunkPacket(&next)
	}
}

func (c *Chunk) storeChunkPacket(next *chunkPacketCache) *protocol.CachedPacket {
	var b protocol.Buffer
	b.Grow(8 + len(next.heightmaps) + 5 + len(next.encoded) + len(next.entities) + len(next.light))
	b.PutI32(c.x)
	b.PutI32(c.z)
	b.PutRaw(next.heightmaps)
	b.PutBytes(next.encoded)
	b.PutRaw(next.entities)
	b.PutRaw(next.light)
	next.packet = protocol.NewCachedPacket(protocol.IDPlayChunkData, b.Bytes())
	c.packet = *next
	return next.packet
}
