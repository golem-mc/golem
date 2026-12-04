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
	release := srv.HoldRelights()
	defer release()
	srv.RunRconLine("fill 1 100 1 3 100 3 minecraft:stone")
	srv.RunRconLine("setblock 8 110 8 minecraft:sand")
	srv.RunRconLine("tick freeze")
	srv.RunRconLine("tick step 3")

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
		return len(order) > 1
	}
	edge.ReadTicks(srv, 3, see)
	if light || len(order) != 0 {
		t.Fatalf("packets %v arrived before the fill's light was ready", order)
	}
	release()
	srv.WaitRelights()
	edge.ReadTicks(srv, 20, see)
	if !frozen || steps != 3 {
		t.Fatalf("frozen = %v, steps = %d, want true and 3", frozen, steps)
	}
	if after, _ := srv.Time(); after != age+3 {
		t.Fatalf("world age advanced %d, want 3", after-age)
	}
	if !light {
		t.Fatalf("no Update Light for the fill's section; packets %v", order)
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
