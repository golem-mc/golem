package blockchanges

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestFillBeforeTickFreezeSendsLight(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	edge := servertest.JoinAtViewEdge(t, srv, connect, "Edge")
	servertest.HoldTicks(t, srv)
	edge.Settle()
	age, _ := srv.Time()
	stone := servertest.BlockState(t, "minecraft:stone")
	released, release := srv.HoldRelightsForStep()
	defer release()
	srv.RunRconLine("fill 1 100 1 3 100 3 minecraft:stone")
	srv.RunRconLine("tick freeze")
	srv.RunRconLine("tick step 1")

	var frozen bool
	var steps int32
	var sky, below uint8
	var light bool
	var order []string
	cells := map[[3]int32]uint16{}
	see := func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayTickingState:
			r := protocol.NewReader(data)
			r.ReadF32()
			frozen = r.ReadBool()
		case protocol.IDPlayTickingStep:
			steps = protocol.NewReader(data).ReadVarInt()
		case protocol.IDPlayUpdateLight:
			if u := servertest.ReadLightUpdate(t, data); u.X == 0 && u.Z == 0 {
				light = true
				order = append(order, "light")
				sky, _ = u.At(1, 101, 1)
				below, _ = u.At(1, 99, 1)
			}
		case protocol.IDPlayBlockUpdate, protocol.IDPlaySectionBlocks:
			if id == protocol.IDPlaySectionBlocks {
				order = append(order, "blocks")
			}
			for _, c := range servertest.BlockChangesIn(t, id, data) {
				cells[[3]int32{c.X, c.Y, c.Z}] = c.State
			}
		}
		return false
	}
	edge.ReadTicks(srv, 0, see)
	if light {
		t.Fatal("the fill's Update Light arrived before the stepped flush")
	}
	for c := range cells {
		if c[1] == 100 && c[0] >= 1 && c[0] <= 3 && c[2] >= 1 && c[2] <= 3 {
			t.Fatalf("the fill's cell %v arrived before the stepped flush", c)
		}
	}
	edge.ReadTicks(srv, 1, see)
	if !released() {
		t.Fatal("the step did not wait for the fill's relight")
	}
	if !frozen || steps != 1 {
		t.Fatalf("frozen = %v, steps = %d, want true and 1", frozen, steps)
	}
	if after, _ := srv.Time(); after != age+1 {
		t.Fatalf("world age advanced %d, want 1", after-age)
	}
	if !light {
		t.Fatal("no Update Light for the fill's section")
	}
	if len(order) == 0 || order[0] != "light" {
		t.Fatalf("packets of the first flush = %v, want the light first", order)
	}
	if sky != 15 {
		t.Fatalf("skylight above the fill = %d, want 15", sky)
	}
	if below >= 15 {
		t.Fatalf("skylight below the fill = %d, want under 15", below)
	}
	for x := int32(1); x <= 3; x++ {
		for z := int32(1); z <= 3; z++ {
			if got, ok := cells[[3]int32{x, 100, z}]; !ok || got != stone {
				t.Fatalf("cell (%d, 100, %d) = %d (sent %v), want stone %d", x, z, got, ok, stone)
			}
		}
	}
}
