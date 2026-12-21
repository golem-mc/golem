package entities

import (
	"slices"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestLateJoinKeepsMixedMobPassengers(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Summoner", servertest.OpsListing(t, "Summoner"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand(`summon cow ~3 ~ ~ {NoAI:1b,NoGravity:1b,Passengers:[{id:"minecraft:pig",NoAI:1b},{id:"minecraft:text_display",text:"Rider"}]}`)
	spawned := map[int32]int32{}
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlaySpawnEntity {
			r := protocol.NewReader(data)
			body := r.ReadVarInt()
			r.ReadUUID()
			spawned[r.ReadVarInt()] = body
		}
	})
	cow, pig, display := spawned[protocol.EntityTypeCow], spawned[protocol.EntityTypePig], spawned[protocol.EntityTypeTextDisplay]
	if cow == 0 || pig == 0 || display == 0 {
		t.Fatalf("summon spawned cow %d, pig %d, text display %d", cow, pig, display)
	}
	want := []int32{pig, display}
	servertest.RunTicks(t, srv, 2)
	if got := servertest.AwaitPassengersFor(c, cow); !slices.Equal(got, want) {
		t.Fatalf("settled passengers = %v, want %v", got, want)
	}

	servertest.FreezeUntilHeld(t, srv)
	servertest.ReleaseTicks(t, srv)
	late := servertest.DialServer(t, srv)
	late.WatchBundles = true
	late.JoinKeeping("Viewer")
	servertest.HoldTicks(t, srv)

	var pairing int32
	var pigPairing, last []int32
	late.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayBundleDelimiter:
			pairing = 0
		case protocol.IDPlaySpawnEntity:
			pairing = protocol.NewReader(data).ReadVarInt()
		case protocol.IDPlaySetPassengers:
			vehicle, riders := servertest.ReadPassengers(late, data)
			if vehicle == cow {
				last = riders
				if pairing == pig {
					pigPairing = riders
				}
			}
		}
	})
	if !slices.Equal(pigPairing, want) {
		t.Errorf("cow passengers in pig pairing = %v, want %v", pigPairing, want)
	}
	if !slices.Equal(last, want) {
		t.Errorf("cow passengers after join = %v, want %v", last, want)
	}
}

func TestFixturesRideAnyVehicle(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
	servertest.HoldTicks(t, srv)
	c.Settle()

	seats := map[int32][]int32{}
	spawned := map[int32]int32{}
	collect := func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			body := r.ReadVarInt()
			r.ReadUUID()
			spawned[r.ReadVarInt()] = body
		case protocol.IDPlaySetPassengers:
			vehicle, riders := servertest.ReadPassengers(c, data)
			seats[vehicle] = riders
		}
	}
	c.ChatCommand(`summon armor_stand 3.5 64 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:item_display",Tags:["p1"]}]}`)
	c.ChatCommand(`summon pig 5.5 64 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"minecraft:text_display",Tags:["p3"]}]}`)
	c.SettleAndCollect(collect)
	servertest.RunTicks(t, srv, 2)
	c.SettleAndCollect(collect)

	stand, pig := spawned[protocol.EntityTypeArmorStand], spawned[protocol.EntityTypePig]
	if got := seats[stand]; len(got) != 1 {
		t.Errorf("armor stand passengers on the wire = %v", got)
	}
	if got := seats[pig]; len(got) != 1 {
		t.Errorf("pig passengers on the wire = %v", got)
	}
	for _, tag := range []string{"p1", "p3"} {
		c.ChatCommand("execute if entity @e[tag=" + tag + "]")
		c.ExpectCommandFeedbackText("commands.execute.conditional.pass_count", protocol.Text{Number: new(int64(1))})
	}
	for selector, want := range map[string]string{
		"@e[type=armor_stand,limit=1]": "minecraft:item_display",
		"@e[type=pig,limit=1]":         "minecraft:text_display",
	} {
		if got := livingData(t, c, selector, "Passengers"); !strings.Contains(got, want) {
			t.Errorf("%s Passengers = %s, want %s", selector, got, want)
		}
	}
	if got := livingData(t, c, "@e[tag=p1,limit=1]", "Pos[1]"); got != "65.97500002384186d" {
		t.Errorf("item display y = %s, want 65.97500002384186d", got)
	}
	c.ChatCommand(`summon armor_stand 11.5 65 3.5 {NoGravity:1b,Passengers:[{id:"minecraft:text_display",Tags:["p4"]}]}`)
	c.SettleAndCollect(collect)
	servertest.RunTicks(t, srv, 2)
	c.SettleAndCollect(collect)
	if got := livingData(t, c, "@e[tag=p4,limit=1]", "Pos[1]"); got != "66.97500002384186d" {
		t.Errorf("text display y = %s, want 66.97500002384186d", got)
	}

	c.ChatCommand(`ride @e[tag=p3,limit=1] dismount`)
	servertest.AwaitSystemChatSaying(t, c, "commands.ride.dismount.success")
	c.ChatCommand(`summon husk 7.5 64 3.5 {NoAI:1b,NoGravity:1b,Tags:["husk"]}`)
	c.ChatCommand(`summon interaction 9.5 64 3.5 {width:1f,height:2f,Tags:["hit"]}`)
	c.SettleAndCollect(collect)
	c.ChatCommand(`ride @e[tag=husk,limit=1] mount @e[type=interaction,limit=1]`)
	servertest.AwaitSystemChatSaying(t, c, "commands.ride.mount.success")
	servertest.RunTicks(t, srv, 2)
	c.SettleAndCollect(collect)
	if got := seats[spawned[protocol.EntityTypeInteraction]]; len(got) != 1 {
		t.Errorf("interaction passengers on the wire = %v", got)
	}
	if got := livingData(t, c, "@e[tag=husk,limit=1]", "Pos[1]"); !strings.HasPrefix(got, "65.3") {
		t.Errorf("husk y = %s, want 65.3", got)
	}
}
