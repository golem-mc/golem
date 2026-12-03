package server

import "github.com/golem-mc/golem/internal/server/world"

const pendingPacketsShrinkMin = 64

// syncPendingPackets pins the entire pending view, including chunks still
// waiting for a generation slot, before any batch can populate their caches.
// The sender owns these holds under chunkMu, like pendingSend.
func (c *client) syncPendingPackets() {
	mark := !c.pendingPacketsMark
	c.pendingPacketsMark = mark

	hadHolds := len(c.pendingPackets) > 0
	need := len(c.pendingSend) + len(c.pendingGeneration) + len(c.generating)
	shrink := c.pendingPacketsPeak > pendingPacketsShrinkMin && need <= c.pendingPacketsPeak/4
	if !hadHolds {
		if shrink {
			c.pendingPackets = nil
			c.pendingPacketsPeak = 0
		} else if c.pendingPackets != nil {
			clear(c.pendingPackets)
		}
	}

	for _, pos := range c.pendingSend {
		c.holdPendingPacket(pos, mark, need)
	}
	for _, pos := range c.pendingGeneration {
		c.holdPendingPacket(pos, mark, need)
	}
	for pos := range c.generating {
		if world.InSendView(pos, c.center, c.radius) {
			c.holdPendingPacket(pos, mark, need)
		}
	}
	if len(c.pendingPackets) > c.pendingPacketsPeak {
		c.pendingPacketsPeak = len(c.pendingPackets)
	}
	if !hadHolds {
		return
	}
	if shrink {
		var shrunk map[world.ChunkPos]bool
		if need > 0 {
			shrunk = make(map[world.ChunkPos]bool, need)
		}
		for pos, m := range c.pendingPackets {
			if m != mark {
				c.loadedWorld.ReleaseChunkPacket(pos)
			} else {
				shrunk[pos] = mark
			}
		}
		if len(shrunk) == 0 {
			c.pendingPackets = nil
			c.pendingPacketsPeak = 0
		} else {
			c.pendingPackets = shrunk
			c.pendingPacketsPeak = max(need, len(shrunk))
		}
		return
	}
	for pos, m := range c.pendingPackets {
		if m != mark {
			c.loadedWorld.ReleaseChunkPacket(pos)
			delete(c.pendingPackets, pos)
		}
	}
	if len(c.pendingPackets) == 0 && c.pendingPacketsPeak > pendingPacketsShrinkMin {
		c.pendingPackets = nil
		c.pendingPacketsPeak = 0
	}
}

func (c *client) holdPendingPacket(pos world.ChunkPos, mark bool, hint int) {
	if c.pendingPackets == nil {
		c.pendingPackets = make(map[world.ChunkPos]bool, hint)
		c.pendingPacketsPeak = hint
	}
	if prev, held := c.pendingPackets[pos]; !held {
		c.loadedWorld.HoldChunkPacket(pos)
		c.pendingPackets[pos] = mark
	} else if prev != mark {
		c.pendingPackets[pos] = mark
	}
}

func (c *client) releasePendingPacket(pos world.ChunkPos) {
	if _, held := c.pendingPackets[pos]; held {
		c.loadedWorld.ReleaseChunkPacket(pos)
		delete(c.pendingPackets, pos)
	}
}

func (c *client) releasePendingPackets() {
	for pos := range c.pendingPackets {
		c.loadedWorld.ReleaseChunkPacket(pos)
	}
	c.pendingPackets = nil
	c.pendingPacketsPeak = 0
}
