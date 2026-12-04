package blockchanges

import (
	"math/bits"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestFillBeforeTickFreezeSendsLight(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	edge := servertest.JoinAtViewEdge(t, srv, connect, "Edge")
	servertest.HoldTicks(t, srv)
	readPackets(t, srv, edge)
	age, _ := srv.Time()
	srv.RunRconLine("fill 1 100 1 3 100 3 minecraft:stone")
	srv.RunRconLine("tick freeze")
	srv.RunRconLine("tick step 1")
	srv.WaitRelights()

	// Light section 0 is the one below the world, so y=101 is bit 11.
	const bit = 11
	lightAt, stoneAt, sky := -1, -1, byte(0)
	n := 0
	edge.ReadTicks(srv, 1, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayUpdateLight:
			r := protocol.NewReader(data)
			x, z := r.ReadVarInt(), r.ReadVarInt()
			skyMask := r.ReadBitSet()
			r.ReadBitSet()
			r.ReadBitSet()
			r.ReadBitSet()
			if x != 0 || z != 0 || skyMask>>bit&1 == 0 {
				break
			}
			lightAt = n
			for i := range int(r.ReadVarInt()) {
				arr := r.ReadBytes(2048)
				if i == bits.OnesCount64(skyMask&(1<<bit-1)) {
					const idx = 5<<8 | 1<<4 | 1
					sky = arr[idx>>1] >> (idx & 1 * 4) & 15
				}
			}
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			for _, c := range servertest.BlockChangesIn(t, id, data) {
				if c.Y == 100 && stoneAt < 0 {
					stoneAt = n
				}
			}
		}
		n++
		return false
	})
	if after, _ := srv.Time(); after != age+1 {
		t.Fatalf("world age advanced %d, want 1", after-age)
	}
	if lightAt < 0 || stoneAt < 0 {
		t.Fatalf("light at packet %d, fill's blocks at %d, want both", lightAt, stoneAt)
	}
	if sky != 15 {
		t.Fatalf("skylight above the fill = %d, want 15", sky)
	}
}
