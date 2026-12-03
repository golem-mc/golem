package server

import "github.com/golem-mc/golem/internal/server/world"

// syncPendingPackets pins the entire pending view, including chunks still
// waiting for a generation slot, before any batch can populate their caches.
// The sender owns these holds under chunkMu, like pendingSend.
func (c *client) syncPendingPackets() {
	mark := !c.pendingPacketsMark
	c.pendingPacketsMark = mark

	for _, pos := range c.pendingSend {
		c.holdPendingPacket(pos, mark)
	}
	for _, pos := range c.pendingGeneration {
		c.holdPendingPacket(pos, mark)
	}
	for pos := range c.generating {
		if world.InSendView(pos, c.center, c.radius) {
			c.holdPendingPacket(pos, mark)
		}
	}
	for pos, m := range c.pendingPackets {
		if m != mark {
			c.loadedWorld.ReleaseChunkPacket(pos)
			delete(c.pendingPackets, pos)
		}
	}
}

func (c *client) holdPendingPacket(pos world.ChunkPos, mark bool) {
	if c.pendingPackets == nil {
		c.pendingPackets = make(map[world.ChunkPos]bool, len(c.pendingSend)+len(c.pendingGeneration)+len(c.generating))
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
}
