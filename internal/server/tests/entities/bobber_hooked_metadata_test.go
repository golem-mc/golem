package entities

import (
	"encoding/hex"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func hookedField(t *testing.T, payload string) (value int32, told bool) {
	t.Helper()
	raw, err := hex.DecodeString(payload)
	if err != nil {
		t.Fatalf("payload %q: %v", payload, err)
	}
	m, ok := servertest.ReadMetadata(protocol.NewReader(raw))
	if !ok {
		t.Fatalf("payload %q did not decode", payload)
	}
	e := servertest.MetaOf(m, protocol.MetadataIndexHookedEntity)
	if e == nil {
		return 0, false
	}
	return e.VarintVal, e.Typ == protocol.MetadataVarInt
}

func TestAFreeHookTellsNoHookedBody(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BowTestConfig(), servertest.OpsListing(t, "Angler"))
	c := connect().Join("Angler")
	srv.GiveSlot("Angler", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:fishing_rod"), Count: 1})
	c.ChatCommand("gamerule spawn_mobs false")
	c.ChatCommand("weather clear")
	c.Settle()
	servertest.HoldTicks(t, srv)
	r := servertest.NewMetadataRecorder(t, srv, c)

	cowID := srv.SpawnMob("minecraft:cow", 3.5, 64, 0.5)
	if !srv.SetMobNoAI(cowID) {
		t.Fatal("the cow never stood still")
	}
	c.MoveTo(0.5, 64, 0.5, -90, 10)
	r.Read(1)
	hookID := castHook(t, r, -90, 10)
	awaitBobberMetadata(t, r, "take", hookID, 40)
	if v, told := hookedField(t, r.Got["take"][0]); !told || v != cowID+1 {
		t.Fatalf("the take told hooked %d (told %v), want the cow's ID plus one, %d", v, told, cowID+1)
	}
	c.ChatCommand("kill @e[type=minecraft:cow]")
	awaitBobberMetadata(t, r, "let-go", hookID, 40)
	if v, told := hookedField(t, r.Got["let-go"][0]); !told || v != 0 {
		t.Errorf("the let-go told hooked %d (told %v), want 0 for none", v, told)
	}
	servertest.UseHeld(c, -90, 10)
	r.Read(2)

	for x := int32(1); x <= 3; x++ {
		for z := int32(2); z <= 4; z++ {
			srv.SetBlock(x, 63, z, servertest.MustState(t, "minecraft:water", nil))
		}
	}
	c.MoveTo(2.5, 64, 1.5, 0, 40)
	r.Read(1)
	hookID = castHook(t, r, 0, 40)
	r.Read(20)
	if !srv.WindBobberBite("Angler") {
		t.Fatal("no hook was out to wind")
	}
	awaitBobberMetadata(t, r, "bite", hookID, 40)
	latecomerMetadata(r, connect, "Gazer", 0, map[string]int32{"latecomer": hookID})
	if len(r.Got["latecomer"]) == 0 {
		t.Fatal("the joiner was shown no metadata of the biting hook")
	}
	for _, payload := range r.Got["latecomer"] {
		if v, told := hookedField(t, payload); told {
			t.Errorf("the joiner was told the free hook's hooked field %d, want it left at its default", v)
		}
	}
	c.Disconnect()
}

func castHook(t *testing.T, r *servertest.MetadataRecorder, yaw, pitch float32) int32 {
	t.Helper()
	servertest.UseHeld(r.C, yaw, pitch)
	packets := r.Read(1)
	hookID := servertest.SpawnedID(packets, protocol.EntityTypeFishingBobber)
	if hookID == 0 {
		t.Fatal("the cast spawned no fishing bobber")
	}
	return hookID
}

func awaitBobberMetadata(t *testing.T, r *servertest.MetadataRecorder, name string, hookID int32, n int) {
	t.Helper()
	for range n {
		before := len(r.Got[name])
		r.Record(name, hookID, r.Read(1))
		if len(r.Got[name]) > before {
			return
		}
	}
	t.Fatalf("%s: the hook was sent no metadata within %d ticks", name, n)
}

func latecomerMetadata(r *servertest.MetadataRecorder, connect func() *servertest.Client, player string, ticks int, cases map[string]int32) {
	r.T.Helper()
	late := connect()
	late.Login(player)
	late.Configure()
	var packets []servertest.PushedPacket
	keep := func(id int32, data []byte) {
		packets = append(packets, servertest.PushedPacket{Id: id, Data: append([]byte(nil), data...)})
	}
	late.ReadJoin(keep)
	late.MarkLoaded()
	late.ReadTicks(r.Srv, ticks, func(id int32, data []byte) bool {
		keep(id, data)
		return false
	})
	for name, id := range cases {
		r.Record(name, id, packets)
	}
	late.Disconnect()
}

func TestFishingHookBreaksAnEqualHitByEntityID(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), "Angler", servertest.OpsListing(t, "Angler"),
		func(srv *server.Server) { servertest.FreezeUntilHeld(t, srv) })
	srv.GiveSlot("Angler", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:fishing_rod"), Count: 1})
	servertest.HoldTicks(t, srv)
	r := servertest.NewMetadataRecorder(t, srv, c)
	c.MoveTo(13.9, 64, 0.5, -90, 0)
	r.Read(1)

	fall := r.Run("summon minecraft:falling_block 16.74 65.2 0.5 {BlockState:{Name:\"minecraft:sand\"},Time:1,NoGravity:1b}")
	fallID := servertest.SpawnedID(fall, protocol.EntityTypeFallingBlock)
	tnt := r.Run("summon minecraft:tnt 16.74 65.2 0.5 {fuse:1200s,NoGravity:1b}")
	tntID := servertest.SpawnedID(tnt, protocol.EntityTypeTnt)
	if fallID == 0 || tntID <= fallID {
		t.Fatalf("falling block and TNT had IDs %d and %d", fallID, tntID)
	}

	hookID := castHook(t, r, -90, 0)
	awaitBobberMetadata(t, r, "take", hookID, 10)
	if v, told := hookedField(t, r.Got["take"][0]); !told || v != fallID+1 {
		t.Fatalf("hook named %d (told %v), want the earlier body's ID plus one, %d", v, told, fallID+1)
	}
}

func TestFishingHookFollowsAnItemAcrossChunks(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.BowTestConfig(), "Angler", servertest.OpsListing(t, "Angler"),
		func(srv *server.Server) { servertest.FreezeUntilHeld(t, srv) })
	srv.GiveSlot("Angler", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:fishing_rod"), Count: 1})
	servertest.HoldTicks(t, srv)
	r := servertest.NewMetadataRecorder(t, srv, c)
	c.MoveTo(13.9, 64, 0.5, -90, 0)
	r.Read(1)

	drop := r.Run("summon minecraft:item 16.375 65.55 0.5 {Item:{id:\"minecraft:stick\",count:1},NoGravity:1b,PickupDelay:32767s}")
	itemID := servertest.SpawnedID(drop, protocol.EntityTypeItem)
	if itemID == 0 {
		t.Fatal("no loose item spawned")
	}

	hookID := castHook(t, r, -90, 0)
	awaitBobberMetadata(t, r, "take", hookID, 10)
	if v, told := hookedField(t, r.Got["take"][0]); !told || v != itemID+1 {
		t.Fatalf("hook named %d (told %v), want the item's ID plus one, %d", v, told, itemID+1)
	}

	c.ChatCommand("tp @e[type=minecraft:item,limit=1] 32.5 65.55 0.5")
	if !c.ReadTicks(srv, 12, func(id int32, payload []byte) bool {
		if id != protocol.IDPlayTeleportEntity {
			return false
		}
		p := servertest.ParseEntityPositionSync(payload)
		return p.ID == hookID && p.X == 32.5 && p.Z == 0.5
	}) {
		t.Fatal("hook did not follow the item to the new chunk")
	}

	servertest.UseHeld(c, -90, 0)
	r.Read(2)
	if damage := srv.InventorySlot("Angler", 36).Damage; damage != 3 {
		t.Errorf("rod wore %d durability, want three for reeling a loose item", damage)
	}
}

func TestFishingHookReelsTrackedEntities(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind  registry.EntityType
		pitch float32
		moves bool
		tag   string
	}{
		{registry.EntityTypeMinecart, 18, true, ""},
		{registry.EntityTypeMannequin, 18, true, ""},
		{registry.EntityTypeMannequin, 18, false, " {immovable:1b}"},
		{registry.EntityTypeEndCrystal, 18, false, ""},
		{registry.EntityTypeLeashKnot, 13, false, ""},
		{registry.EntityTypeCushion, 18, false, ""},
	} {
		t.Run(tc.kind.Name()+tc.tag, func(t *testing.T) {
			srv, c, _ := givenRod(t, "Angler")
			r := servertest.NewMetadataRecorder(t, srv, c)
			c.MoveTo(0.5, 64, 0.5, -90, tc.pitch)
			if tc.kind == registry.EntityTypeLeashKnot {
				srv.SetBlock(4, 64, 0, registry.BlockOakFence.DefaultState())
			}
			srv.RunLine("summon " + tc.kind.Name() + " 4.5 64 0.5" + tc.tag)
			id := servertest.SpawnedID(r.Read(1), int32(tc.kind))
			if id == 0 {
				t.Fatal("target did not spawn")
			}
			hook := castHook(t, r, -90, tc.pitch)
			awaitBobberMetadata(t, r, "take", hook, 10)
			if got, ok := hookedField(t, r.Got["take"][0]); !ok || got != id+1 {
				t.Fatalf("hooked entity field = %d, want %d", got, id+1)
			}
			r.Read(2)
			servertest.UseHeld(c, -90, tc.pitch)
			c.Settle()
			selector := "@e[type=" + tc.kind.Name() + ",limit=1]"
			if vx := rconData(t, srv, selector, "Motion[0]"); vx != -0.4 {
				t.Errorf("velocity after reeling = %g, want -0.4 on X", vx)
			}
			servertest.RunTicks(t, srv, 4)
			x := rconData(t, srv, selector, "Pos[0]")
			if tc.moves && x >= 4.5 || !tc.moves && x != 4.5 {
				t.Errorf("target at x=%g after reeling from x=4.5, want movement west: %v", x, tc.moves)
			}
		})
	}
}
