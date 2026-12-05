package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// The enderman's carried block over the wire, in the world and in its save.

// carriedWatch records the carried-block metadata an enderman's packets say.
type carriedWatch struct {
	id    int32
	state int32
	seen  bool
}

func (w *carriedWatch) consume(c *servertest.Client) func(int32, []byte) bool {
	return func(packetID int32, data []byte) bool {
		if packetID != protocol.IDPlayEntityMetadata {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != w.id {
			return false
		}
		seen := servertest.VariantSeen{Meta: map[uint8][]int32{}}
		c.ReadVariantMetadata(r, &seen)
		if v, ok := seen.Meta[protocol.MetadataIndexEndermanCarried]; ok {
			w.state, w.seen = v[0], true
			return true
		}
		return false
	}
}

func TestAnEndermanTakesADirtBlockFromTheWorld(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.HostileTestConfig(), "Watcher")
	srv.SetPaused(true)

	dirt := servertest.BlockState(t, "minecraft:dirt")
	const from, to = 5, 11
	for x := int32(from); x <= to; x++ {
		for z := int32(-3); z <= 3; z++ {
			srv.SetBlock(x, 64, z, dirt)
		}
	}
	srv.SetBlock(8, 64, 0, 0)
	id := srv.SpawnMobSeeded("minecraft:enderman", 8.5, 64, 0.5, 3)
	c.ExpectMobSpawn(protocol.EntityTypeEnderman)

	watch := &carriedWatch{id: id}
	pumpTicks(c, srv, 2000, servertest.HostileSkip, watch.consume(c))
	if !watch.seen || watch.state != int32(dirt) {
		t.Fatalf("carried-block metadata = %d (seen %v), want the dirt state %d", watch.state, watch.seen, dirt)
	}
	taken := 0
	for x := int32(from); x <= to; x++ {
		for z := int32(-3); z <= 3; z++ {
			if srv.BlockAt(x, 64, z) == 0 {
				taken++
			}
		}
	}
	// The cell the enderman stood in was already empty, and may have been
	// walked out of since; exactly one more cell is now air.
	if taken != 2 {
		t.Errorf("%d empty cells in the dirt field, want the enderman's own cell and the one block it took", taken)
	}
}
