package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

// vanilla: Entity.saveAsPassenger, EntityType.loadPassengersRecursive, ServerLevel.tick
func TestNestedRidersSurviveFrozenChunkReload(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, livingSavedConfig(), "Rider")
	servertest.HoldTicks(t, srv)
	c.Settle()

	run := func(command, key string) {
		t.Helper()
		got := srv.RunRconLine(command)
		if len(got) != 1 || got[0].Translate != key {
			t.Fatalf("%s = %v, want %s", command, plainFeedback(got), key)
		}
	}
	selector := func(tag string) string { return "@e[tag=" + tag + ",limit=1]" }
	chains := []struct{ tag, middle, middleData, top string }{
		{tag: "stands", middle: "armor_stand", top: "armor_stand"},
		{tag: "item", middle: "item", middleData: `Item:{id:"minecraft:stone",count:1},PickupDelay:32767s,`, top: "mannequin"},
	}
	run("tick freeze", "commands.tick.status.frozen")
	for i, chain := range chains {
		z := 3.5 + float64(i)*6
		run(fmt.Sprintf(`summon pig 3.5 68 %g {NoAI:1b,NoGravity:1b,Tags:["%s"]}`, z, chain.tag), "commands.summon.success")
		run(fmt.Sprintf(`summon %s 5.5 68 %g {%sTags:["%s_middle"]}`, chain.middle, z, chain.middleData, chain.tag), "commands.summon.success")
		run(fmt.Sprintf(`summon %s 7.5 68 %g {Tags:["%s_top"]}`, chain.top, z, chain.tag), "commands.summon.success")
		run("ride "+selector(chain.tag+"_middle")+" mount "+selector(chain.tag), "commands.ride.mount.success")
		run("ride "+selector(chain.tag+"_top")+" mount "+selector(chain.tag+"_middle"), "commands.ride.mount.success")
	}
	run("tick step 2", "commands.tick.step.success")
	servertest.RunTicks(t, srv, 2)

	checkChains := func(phase string) {
		t.Helper()
		for _, chain := range chains {
			command := "data get entity " + selector(chain.tag) + " Passengers[0].Passengers[0].id"
			got := srv.RunRconLine(command)
			if len(got) != 1 || got[0].Translate != "commands.data.entity.query" || len(got[0].With) != 2 || got[0].With[1].Plain() != `"minecraft:`+chain.top+`"` {
				t.Errorf("%s: %s = %v, want minecraft:%s", phase, command, plainFeedback(got), chain.top)
			}
		}
	}
	checkChains("before unload")
	if t.Failed() {
		return
	}
	run("tp Rider 400 100 400", "commands.teleport.success.location.single")
	waitChunkPacket(t, c, protocol.IDPlayUnloadChunk)
	srv.FlushSaves()
	servertest.RunTicks(t, srv, 200)
	if srv.ChunkLoadedInDimension(world.DimensionName, 0, 0) {
		t.Fatal("the pigs' chunk did not unload")
	}
	run("tp Rider 3.5 70 3.5", "commands.teleport.success.location.single")
	waitChunkPacket(t, c, protocol.IDPlayChunkData)
	servertest.RunTicks(t, srv, 20)
	checkChains("after reload")
}

func waitChunkPacket(t *testing.T, c *servertest.Client, packet int32) {
	t.Helper()
	for id, data := range c.Packets(servertest.ExpectTimeout) {
		if id == packet {
			r := protocol.NewReader(data)
			if r.ReadI32() == 0 && r.ReadI32() == 0 && r.Err() == nil {
				return
			}
		}
	}
	t.Fatalf("no packet %#x for chunk (0, 0)", packet)
}
