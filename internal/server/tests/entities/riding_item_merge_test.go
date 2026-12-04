package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestRidingItemsMerge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		setup        []string
		ticks        int
		stillSplitAt int
		wantItems    string
	}{
		{
			name: "level pair merges on the 40th tick",
			setup: []string{
				`summon pig 2.5 69 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",Item:{id:"stone",count:1},PickupDelay:60s}]}`,
				`summon pig 3.0 69 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",Item:{id:"stone",count:1},PickupDelay:60s}]}`,
			},
			ticks: 40, stillSplitAt: 39, wantItems: "1",
		},
		{
			name: "staggered pair, upper item first, merges on the second tick",
			setup: []string{
				`summon pig 2.5 69.14 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",Item:{id:"stone",count:1},PickupDelay:60s}]}`,
				`summon pig 3.0 68.87 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",Item:{id:"stone",count:1},PickupDelay:60s}]}`,
			},
			ticks: 2, wantItems: "1",
		},
		{
			name: "staggered pair, lower item first, merges on the second tick",
			setup: []string{
				`summon pig 3.0 68.87 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",Item:{id:"stone",count:1},PickupDelay:60s}]}`,
				`summon pig 2.5 69.14 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",Item:{id:"stone",count:1},PickupDelay:60s}]}`,
			},
			ticks: 2, stillSplitAt: 1, wantItems: "1",
		},
		{
			name: "raft passenger merges on the second tick",
			setup: []string{
				`summon bamboo_raft 2.75 68.51 3.5 {NoGravity:1b,Passengers:[{id:"item",Item:{id:"stone",count:1},PickupDelay:60s}]}`,
				`summon item 2.05 69.08 3.5 {NoGravity:1b,Motion:[0.0d,0.0d,0.0d],Item:{id:"stone",count:1},PickupDelay:60s}`,
			},
			ticks: 2, stillSplitAt: 1, wantItems: "1",
		},
		{
			name: "grounded rider outside the movement gate stays split",
			setup: []string{
				`summon pig 2.5 69.14 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",OnGround:1b,Item:{id:"stone",count:1},PickupDelay:60s}]}`,
				`summon pig 6.5 69.14 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",OnGround:1b,Item:{id:"stone",count:1},PickupDelay:60s}]}`,
				`summon item 3.0 69.74 3.5 {NoGravity:1b,Motion:[0.0d,0.0d,0.0d],Item:{id:"stone",count:1},PickupDelay:60s}`,
				`summon item 7.0 69.74 3.5 {NoGravity:1b,Motion:[0.0d,0.0d,0.0d],Item:{id:"stone",count:1},PickupDelay:60s}`,
			},
			ticks: 2, wantItems: "3",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, _ := servertest.Join(t, livingSavedConfig(), "Observer")
			servertest.HoldTicks(t, srv)

			for _, command := range tc.setup {
				got := srv.RunRconLine(command)
				if len(got) != 1 || got[0].Translate != "commands.summon.success" {
					t.Fatalf("%s = %v, want summon success", command, plainFeedback(got))
				}
			}
			count := func(selector, want string) {
				t.Helper()
				got := srv.RunRconLine("execute if entity " + selector)
				if len(got) != 1 || got[0].Translate != "commands.execute.conditional.pass_count" || got[0].With[0].Plain() != want {
					t.Fatalf("%s = %v, want %s", selector, plainFeedback(got), want)
				}
			}
			if tc.stillSplitAt > 0 {
				servertest.RunTicks(t, srv, tc.stillSplitAt)
				count("@e[type=item]", "2")
			}
			servertest.RunTicks(t, srv, tc.ticks-tc.stillSplitAt)
			count("@e[type=item]", tc.wantItems)
			count(`@e[type=item,nbt={Item:{id:"minecraft:stone",count:2}}]`, "1")
		})
	}
}

func TestRidingItemSendsNoMotion(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, livingSavedConfig(), "Observer")
	servertest.HoldTicks(t, srv)
	c.Settle()

	const summon = `summon pig 2.5 69 3.5 {NoAI:1b,NoGravity:1b,Passengers:[{id:"item",Item:{id:"diamond",count:1},PickupDelay:32767s}]}`
	if got := srv.RunRconLine(summon); len(got) != 1 || got[0].Translate != "commands.summon.success" {
		t.Fatalf("summon = %v, want summon success", plainFeedback(got))
	}
	var itemID int32
	c.ExpectNoneWithinTicks(srv, 21, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlaySpawnEntity:
			kind, body, _, _ := servertest.ReadSpawnEntity(t, data)
			if kind == protocol.EntityTypeItem {
				itemID = body.EntityID
			}
		case protocol.IDPlaySetEntityMotion:
			return itemID != 0 && protocol.NewReader(data).ReadVarInt() == itemID
		}
		return false
	})
	if itemID == 0 {
		t.Fatal("the mounted diamond was never tracked")
	}
}
