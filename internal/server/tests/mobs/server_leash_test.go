package mobs

import (
	"fmt"
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

func giveLead(t *testing.T, srv *server.Server, name string, count int32) {
	t.Helper()
	lead := servertest.ItemIDOrDie(t, "minecraft:lead")
	srv.GiveSlot(name, player.HotbarSlot, protocol.ItemStack{ItemID: lead, Count: count})
}

func TestUseLeadOnACowTiesItToThePlayer(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	srv.StopTick()

	giveLead(t, srv, "Herder", 2)
	cowID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if cow.EntityID != cowID {
		t.Errorf("the cow's spawn = entity %d, want the one the server spawned (%d)", cow.EntityID, cowID)
	}

	c.UseOn(cowID)
	attached, holding, slot, stack := c.ExpectTieAnswer()
	if attached != cowID {
		t.Errorf("the link attaches entity %d, want the cow %d", attached, cowID)
	}
	if holding != c.PlayerEntityID {
		t.Errorf("the link holds entity %d, want the player's own %d", holding, c.PlayerEntityID)
	}
	if slot != int16(player.HotbarSlot) {
		t.Errorf("the spent lead was told to slot %d, want the held %d", slot, player.HotbarSlot)
	}
	if stack.ItemID != servertest.ItemIDOrDie(t, "minecraft:lead") || stack.Count != 1 {
		t.Errorf("the hand after the tie = %+v, want one of the two leads", stack)
	}
	if got := srv.InventorySlot("Herder", player.HotbarSlot); got.Count != 1 {
		t.Errorf("the server's slot holds %+v, want one lead", got)
	}
	if got := srv.MobCount(); got != 1 {
		t.Errorf("the mob count after the tie = %d, want the one cow", got)
	}
}

func TestTheLeashedMobIsPulledTowardItsHolder(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	srv.StopTick()

	giveLead(t, srv, "Herder", 1)
	cowID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the pre-walk link holds entity %d, want the holder", holding)
	}

	c.MoveToGround(-2.5, 64, 5.5, true)
	c.Settle()
	srv.TickMobs(15)

	x, _, z, ok := srv.MobPos(cowID)
	if !ok {
		t.Fatal("the cow is gone from the world")
	}
	me := srv.PlayerPosition("Herder")
	walked := servertest.Abs64(me.X-5.5) + servertest.Abs64(me.Z-5.5)
	arrived := servertest.Abs64(me.X-x) + servertest.Abs64(me.Z-z)
	if arrived >= walked {
		t.Errorf("the cow stands %f from its holder after fifteen ticks, want it dragged closer than the %f it started", arrived, walked)
	}
}

func TestALeashedCowComesAfterItsHolder(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	srv.StopTick()

	giveLead(t, srv, "Herder", 1)
	cowID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	c.ExpectLinkPacket()

	c.MoveToGround(1.5, 64, 5.5, true)
	c.Settle()
	srv.TickMobs(60)

	x, _, _, ok := srv.MobPos(cowID)
	if !ok {
		t.Fatal("the cow is gone from the world")
	}
	if x > 4.9 {
		t.Errorf("the cow stands at x %f, want it walked in from 5.5 to cell 4", x)
	}
	hx, hy, hz, r, set, _ := srv.MobHome(cowID)
	if hx != 1 || hy != 64 || hz != 5 || r != 5 || !set {
		t.Errorf("home = (%d, %d, %d) radius %d set %v, want (1, 64, 5) radius 5 set", hx, hy, hz, r, set)
	}
}

func TestLlamasUseSinglePointLeashes(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(8.5, 64, 10.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)

	still := nbt.Compound{
		"NoAI": nbt.Byte(1), "NoGravity": nbt.Byte(1),
		"Rotation": nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(0), nbt.Float(0)}},
	}
	ghast := srv.SpawnMobTagged("minecraft:happy_ghast", 8.5, 64, 5.5, still)
	llama := srv.SpawnMobTagged("minecraft:llama", 2.75, 64, 5.5, still)
	traderLlama := srv.SpawnMobTagged("minecraft:trader_llama", 14.25, 64, 5.5, still)
	srv.SetMobLeashHolder(llama, ghast)
	srv.SetMobLeashHolder(traderLlama, ghast)

	servertest.RunTicks(t, srv, 1)
	for _, id := range []int32{llama, traderLlama} {
		if holder, ok := srv.MobLeashHolder(id); !ok || ghast == 0 || holder != ghast {
			t.Fatalf("llama %d holder = %d (found %v), want happy ghast %d", id, holder, ok, ghast)
		}
		if vx, _, _, ok := srv.MobVelocity(id); !ok || vx != 0 {
			t.Errorf("llama %d x velocity = %g (found %v), want zero with a slack single leash point", id, vx, ok)
		}
	}
}

func TestHappyGhastLeashHolderMetadata(t *testing.T) {
	t.Parallel()
	const leashHolder = 18
	for _, cargo := range []string{"oak_boat", "horse"} {
		for _, tc := range []struct {
			name        string
			ghastFirst  bool
			attachDelay int
			detachDelay int
		}{
			{"ghast first", true, 1, 4},
			{"cargo first", false, 0, 3},
		} {
			t.Run(cargo+"/"+tc.name, func(t *testing.T) {
				cfg := servertest.MobTestConfig()
				cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
				srv, c := servertest.Join(t, cfg, "Herder")
				c.MoveToGround(2.5, 64, 5.5, true)
				c.Settle()
				servertest.HoldTicks(t, srv)
				var ghast int32
				if tc.ghastFirst {
					srv.RunLine(`summon happy_ghast 5.5 64 5.5 {UUID:[I;1,2,3,4],NoAI:1b,NoGravity:1b}`)
					ghast = c.ExpectMobSpawn(protocol.EntityTypeHappyGhast).EntityID
					srv.RunLine(`summon llama 10.5 64 5.5 {NoAI:1b,leash:{UUID:[I;1,2,3,4]}}`)
					if e, ok := c.MetaEntryWithinTicks(srv, 2, ghast, leashHolder); ok {
						t.Fatalf("single-point leash sent holder flag %v", e.FlagVal)
					}
					srv.RunLine("summon " + cargo + ` 5.5 64 10.5 {Tags:["cargo"],NoAI:1b,leash:{UUID:[I;1,2,3,4]}}`)
				} else {
					srv.RunLine("summon " + cargo + ` 5.5 64 10.5 {Tags:["cargo"],NoAI:1b,leash:{UUID:[I;1,2,3,4]}}`)
					if cargo == "horse" {
						c.ExpectMobSpawn(protocol.EntityTypeHorse)
					} else {
						c.ExpectMobPacket(protocol.IDPlaySpawnEntity)
					}
					srv.RunLine(`summon happy_ghast 5.5 64 5.5 {UUID:[I;1,2,3,4],NoAI:1b,NoGravity:1b}`)
					ghast = c.ExpectMobSpawn(protocol.EntityTypeHappyGhast).EntityID
				}
				if tc.attachDelay > 0 {
					if e, ok := c.MetaEntryWithinTicks(srv, tc.attachDelay, ghast, leashHolder); ok {
						t.Fatalf("holder flag changed to %v before attach tick %d for %s", e.FlagVal, tc.attachDelay+1, cargo)
					}
				}
				if e, ok := c.MetaEntryWithinTicks(srv, 1, ghast, leashHolder); !ok || e.Typ != protocol.MetadataBoolean || !e.FlagVal {
					t.Fatalf("on attach tick %d for %s, holder flag = %v (type %d, received %v), want true", tc.attachDelay+1, cargo, e.FlagVal, e.Typ, ok)
				}
				if e, ok := c.MetaEntryWithinTicks(srv, 6, ghast, leashHolder); ok {
					t.Fatalf("attached %s sent another holder flag %v", cargo, e.FlagVal)
				}
				if reply := srv.RunLine(`data remove entity @e[tag=cargo,limit=1] leash`); len(reply) != 1 || reply[0].Translate != "commands.data.entity.modified" {
					t.Fatalf("detaching %s: %v", cargo, reply)
				}
				if e, ok := c.MetaEntryWithinTicks(srv, tc.detachDelay, ghast, leashHolder); ok {
					t.Fatalf("holder flag changed to %v in the first %d ticks after detaching %s", e.FlagVal, tc.detachDelay, cargo)
				}
				if e, ok := c.MetaEntryWithinTicks(srv, 1, ghast, leashHolder); !ok || e.Typ != protocol.MetadataBoolean || e.FlagVal {
					t.Fatalf("on detach tick %d for %s, holder flag = %v (type %d, received %v), want false", tc.detachDelay+1, cargo, e.FlagVal, e.Typ, ok)
				}
			})
		}
	}
}

func TestALeadLetsGoOfItsMob(t *testing.T) {
	t.Parallel()
	type tied struct {
		cowID     int32
		x, y, z   float64
		knotID    int32
		dropLeash func(tol float64)
	}
	for _, tc := range []struct {
		name  string
		fence bool
		leads int32
		run   func(t *testing.T, srv *server.Server, c *servertest.Client, w tied)
	}{
		{"the holder takes the leash back", false, 2, func(t *testing.T, srv *server.Server, c *servertest.Client, w tied) {
			c.UseOn(w.cowID)
			w.dropLeash(1.5)
			if got := srv.InventorySlot("Herder", player.HotbarSlot); got.Count != 1 {
				t.Errorf("the hand after the untie = %+v, want the one lead the tie left", got)
			}
		}},
		{"the lead snaps twelve blocks out", false, 2, func(t *testing.T, srv *server.Server, c *servertest.Client, w tied) {
			c.MoveToGround(-7.5, 64, 5.5, true)
			c.Settle()
			srv.TickMobs(2)
			w.dropLeash(1.5)
			if got := srv.InventorySlot("Herder", player.HotbarSlot); got.Count != 1 {
				t.Errorf("the hand after the snap = %+v, want the one lead not spent on the tie", got)
			}
		}},
		{"a killed holder lets go", false, 1, func(t *testing.T, srv *server.Server, c *servertest.Client, w tied) {
			srv.Hurt("Herder", 1000)
			srv.TickMobs(2)
			w.dropLeash(1e-6)
		}},
		{"a killed leashed mob lets go", true, 1, func(t *testing.T, srv *server.Server, c *servertest.Client, w tied) {
			if !srv.KillMob(w.cowID) {
				t.Fatal("the kill found no cow to kill")
			}
			srv.TickMobs(2)
			w.dropLeash(1.5)
			if !c.AwaitKnotRemoval(w.knotID) {
				t.Error("the knot that held the killed cow stayed up")
			}
		}},
		{"a knot pops when its fence goes", true, 2, func(t *testing.T, srv *server.Server, c *servertest.Client, w tied) {
			c.ChatCommand("setblock 6 64 5 minecraft:air")
			c.Settle()
			for range 105 {
				srv.TickKnots(1)
				srv.TickMobs(1)
			}
			if !c.AwaitKnotRemoval(w.knotID) {
				t.Fatal("the knot of a lost fence stayed up")
			}
			w.dropLeash(1.5)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder", servertest.OpsListing(t, "Herder"))
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()
			if tc.fence {
				c.ChatCommand("setblock 6 64 5 minecraft:oak_fence")
				c.Settle()
			} else {
				srv.StopTick()
			}

			giveLead(t, srv, "Herder", tc.leads)
			var w tied
			w.cowID = srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
			c.ExpectMobSpawn(protocol.EntityTypeCow)
			c.UseOn(w.cowID)
			if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
				t.Fatalf("the tie holds entity %d, want the holder", holding)
			}
			if tc.fence {
				c.UseBlock(6, 64, 5)
				w.knotID = c.ExpectKnotSpawn().EntityID
				c.ExpectLinkPacket()
			}
			w.x, w.y, w.z, _ = srv.MobPos(w.cowID)
			if tc.fence {
				srv.StopTick()
			}
			w.dropLeash = func(tol float64) {
				t.Helper()
				drop := c.ExpectLeashDrop()
				if drop.Stack.ItemID != servertest.ItemIDOrDie(t, "minecraft:lead") || drop.Stack.Count != 1 {
					t.Errorf("the dropped lead = %+v, want one lead", drop.Stack)
				}
				if servertest.Abs64(drop.X-w.x) > tol || servertest.Abs64(drop.Z-w.z) > tol || servertest.Abs64(drop.Y-w.y) > tol {
					t.Errorf("the lead dropped at (%f, %f, %f), want the cow's feet (%f, %f, %f)",
						drop.X, drop.Y, drop.Z, w.x, w.y, w.z)
				}
				if attached, holding := c.ExpectLinkPacket(); attached != w.cowID || holding != 0 {
					t.Errorf("the detach links (%d, %d), want the cow %d held by none", attached, holding, w.cowID)
				}
			}
			tc.run(t, srv, c, w)
		})
	}
}

func TestALeadOnAFenceTiesTheMobToAKnot(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder", servertest.OpsListing(t, "Herder"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	c.ChatCommand("setblock 6 64 5 minecraft:oak_fence")
	c.Settle()

	giveLead(t, srv, "Herder", 2)
	cowID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}

	c.UseBlock(6, 64, 5)
	knot := c.ExpectKnotSpawn()
	if servertest.Abs64(knot.X-6.0) > 1e-6 || servertest.Abs64(knot.Y-64.0) > 1e-6 || servertest.Abs64(knot.Z-5.0) > 1e-6 {
		t.Errorf("the knot spawn sits at (%f, %f, %f), want the fence's corner (6, 64, 5)", knot.X, knot.Y, knot.Z)
	}
	if attached, holding := c.ExpectLinkPacket(); attached != cowID || holding != knot.EntityID {
		t.Errorf("the fence's link holds (%d, %d), want the cow %d on the knot %d",
			attached, holding, cowID, knot.EntityID)
	}
	c.Settle()
	if got := srv.InventorySlot("Herder", player.HotbarSlot); got.ItemID != servertest.ItemIDOrDie(t, "minecraft:lead") || got.Count != 1 {
		t.Errorf("the hand after the knot = %+v, want the one lead the fence did not spend", got)
	}

	srv.StopTick()
	c.UseOn(knot.EntityID)
	if attached, holding := c.ExpectLinkPacket(); attached != cowID || holding != c.PlayerEntityID {
		t.Errorf("the take-back links (%d, %d), want the cow %d on its holder", attached, holding, cowID)
	}
	if !c.AwaitKnotRemoval(knot.EntityID) {
		t.Error("the knot stayed up after the last of its mobs was taken back")
	}
	if _, _, _, ok := srv.MobPos(cowID); !ok {
		t.Error("the cow did not survive being handed back")
	}
}

func TestAHolderInAnotherDimensionKeepsItsLeash(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	c := connect().Join("Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	watcher := connect().Join("Watcher")
	watcher.Settle()
	c.Settle()
	srv.StopTick()

	giveLead(t, srv, "Herder", 1)
	cowID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}

	srv.MovePlayerToDimension("Herder", world.NetherName, 5, 64, 5)
	if got := srv.PlayerDimension("Herder"); got != world.NetherName {
		t.Fatalf("the holder's dimension = %q, want the nether", got)
	}
	srv.TickMobs(3)

	if holder, ok := srv.MobLeashHolder(cowID); !ok || holder != c.PlayerEntityID {
		t.Errorf("the cow's holder after the holder crossed = %d (%v), want the player %d still holding it",
			holder, ok, c.PlayerEntityID)
	}
}

func TestALeashedMobCrossingAPortalDropsItsLead(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	srv.StopTick()

	_, portalX, _, _ := servertest.PortalStates(t)
	if !srv.SetBlock(6, 64, 5, portalX) {
		t.Fatal("placing the portal block failed")
	}

	giveLead(t, srv, "Herder", 1)
	cowID := srv.SpawnMob("minecraft:cow", 6.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}

	srv.TickMobs(1)
	mobs := srv.MobsInDimension(world.NetherName)
	if len(mobs) != 1 || mobs[0].Kind != "minecraft:cow" {
		t.Fatalf("the nether holds %+v, want the one cow that crossed", mobs)
	}
	twinID := mobs[0].ID
	srv.ForceChunkInDimension(world.NetherName, int32(math.Floor(mobs[0].X))>>4, int32(math.Floor(mobs[0].Z))>>4)
	srv.SetMobNoAI(twinID)
	if holder, ok := srv.MobLeashHolderInDimension(world.NetherName, twinID); !ok || holder != c.PlayerEntityID {
		t.Fatalf("the twin's holder = %d (%v), want the player %d still holding it", holder, ok, c.PlayerEntityID)
	}

	srv.TickMobs(50)
	if holder, ok := srv.MobLeashHolderInDimension(world.NetherName, twinID); !ok || holder != c.PlayerEntityID {
		t.Errorf("the twin's holder after fifty ticks = %d (%v), want the player %d", holder, ok, c.PlayerEntityID)
	}
	srv.TickMobs(51)
	if holder, ok := srv.MobLeashHolderInDimension(world.NetherName, twinID); !ok || holder != 0 {
		t.Errorf("the twin's holder after the grace = %d (%v), want the lead let go", holder, ok)
	}
	found := false
	for _, dim := range []string{world.NetherName, world.DimensionName} {
		for _, it := range srv.ItemsInDimension(dim) {
			if it.Item == "minecraft:lead" && it.Count == 1 {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("neither dimension holds the dropped lead: nether %+v, overworld %+v",
			srv.ItemsInDimension(world.NetherName), srv.ItemsInDimension(world.DimensionName))
	}
}

func TestALeashedMobKeepsItsLeadWhenTheHolderFollows(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	srv.StopTick()

	_, portalX, _, _ := servertest.PortalStates(t)
	if !srv.SetBlock(6, 64, 5, portalX) {
		t.Fatal("placing the portal block failed")
	}

	giveLead(t, srv, "Herder", 1)
	cowID := srv.SpawnMob("minecraft:cow", 6.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}

	srv.TickMobs(1)
	mobs := srv.MobsInDimension(world.NetherName)
	if len(mobs) != 1 || mobs[0].Kind != "minecraft:cow" {
		t.Fatalf("the nether holds %+v, want the one cow that crossed", mobs)
	}
	twinID := mobs[0].ID

	srv.MovePlayerToDimension("Herder", world.NetherName, mobs[0].X, mobs[0].Y, mobs[0].Z)
	srv.TickMobs(1)
	if holder, ok := srv.MobLeashHolderInDimension(world.NetherName, twinID); !ok || holder != c.PlayerEntityID {
		t.Fatalf("the twin's holder after the holder followed = %d (%v), want the player %d", holder, ok, c.PlayerEntityID)
	}
	srv.TickMobs(101)
	if holder, ok := srv.MobLeashHolderInDimension(world.NetherName, twinID); !ok || holder != c.PlayerEntityID {
		t.Errorf("the twin's holder after the grace = %d (%v), want the player %d still holding it", holder, ok, c.PlayerEntityID)
	}
}

func leashedCowOnAKnot(t *testing.T, srv *server.Server, c *servertest.Client, x int32) (int32, servertest.SpawnedKnot) {
	t.Helper()
	c.ChatCommand(fmt.Sprintf("setblock %d 64 5 minecraft:oak_fence", x))
	c.Settle()
	giveLead(t, srv, "Herder", 2)
	cowID := srv.SpawnMob("minecraft:cow", float64(x)-0.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}
	c.UseBlock(x, 64, 5)
	knot := c.ExpectKnotSpawn()
	if attached, holding := c.ExpectLinkPacket(); attached != cowID || holding != knot.EntityID {
		t.Fatalf("the fence's link holds (%d, %d), want the cow %d on the knot %d",
			attached, holding, cowID, knot.EntityID)
	}
	return cowID, knot
}

func TestAKnotBroughtDownByAnAttack(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder", servertest.OpsListing(t, "Herder"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	_, knot := leashedCowOnAKnot(t, srv, c, 6)
	srv.StopTick()
	c.MoveTo(5.0, 64, 5.5, 0, 0)
	c.Settle()
	c.Attack(knot.EntityID)
	if !c.AwaitKnotRemoval(knot.EntityID) {
		t.Fatal("the knot stood after a blow in reach")
	}
	srv.TickMobs(1)
	drop := c.ExpectLeashDrop()
	if drop.Stack.ItemID != servertest.ItemIDOrDie(t, "minecraft:lead") {
		t.Errorf("the mob dropped %+v, want the lead the knot's fall let go", drop.Stack)
	}
}

func TestShearsCutALead(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	srv.StopTick()

	giveLead(t, srv, "Herder", 1)
	cowID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}

	srv.GiveSlot("Herder", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.ItemIDOrDie(t, "minecraft:shears"), Count: 1})
	c.UseOn(cowID)
	if drop := c.ExpectLeashDrop(); drop.Stack.ItemID != servertest.ItemIDOrDie(t, "minecraft:lead") {
		t.Errorf("the dropped item = %+v, want a lead", drop.Stack)
	}
	if attached, holding := c.ExpectLinkPacket(); attached != cowID || holding != 0 {
		t.Errorf("the cut links (%d, %d), want the cow %d held by none", attached, holding, cowID)
	}
	if holder, ok := srv.MobLeashHolder(cowID); !ok || holder != 0 {
		t.Errorf("the cow's holder after the shears = (%d, %v), want none", holder, ok)
	}
	if got := srv.InventorySlot("Herder", player.HotbarSlot); got.Damage != 1 {
		t.Errorf("the shears' wear = %d, want 1", got.Damage)
	}
}

func TestShearsOnAKnotedSheepCutTheLeadAndKeepTheWool(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Herder", servertest.OpsListing(t, "Herder"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)

	c.ChatCommand("setblock 6 64 5 minecraft:oak_fence")
	c.Settle()
	giveLead(t, srv, "Herder", 1)
	sheepID := srv.SpawnMob("minecraft:sheep", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeSheep)
	c.UseOn(sheepID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}
	c.UseBlock(6, 64, 5)
	knot := c.ExpectKnotSpawn()
	if attached, holding := c.ExpectLinkPacket(); attached != sheepID || holding != knot.EntityID {
		t.Fatalf("the fence's link holds (%d, %d), want the sheep %d on the knot %d",
			attached, holding, sheepID, knot.EntityID)
	}

	srv.GiveSlot("Herder", player.HotbarSlot, protocol.ItemStack{ItemID: servertest.ItemIDOrDie(t, "minecraft:shears"), Count: 1})
	c.UseOn(sheepID)
	if drop := c.ExpectLeashDrop(); drop.Stack.ItemID != servertest.ItemIDOrDie(t, "minecraft:lead") {
		t.Errorf("the dropped item = %+v, want a lead", drop.Stack)
	}
	if !c.AwaitKnotRemoval(knot.EntityID) {
		t.Error("the knot stood after its last lead was cut")
	}
	if holder, ok := srv.MobLeashHolder(sheepID); !ok || holder != 0 {
		t.Errorf("the sheep's holder after the shears = (%d, %v), want none", holder, ok)
	}
	if got := srv.InventorySlot("Herder", player.HotbarSlot); got.Damage != 1 {
		t.Errorf("the shears' wear = %d, want 1", got.Damage)
	}
	servertest.RunTicks(t, srv, 1)
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySpawnEntity:
			t.Errorf("an entity spawned after the cut: % X", data)
		case protocol.IDPlayEntityMetadata:
			if protocol.NewReader(data).ReadVarInt() == sheepID {
				t.Errorf("the sheep's metadata changed after the cut: % X", data)
			}
		}
	})
}

func TestADispenserCutsTheLeadOfACow(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder", servertest.OpsListing(t, "Herder"))
	c.MoveToGround(2.5, 64, 5.5, true)
	c.ChatCommand("setblock 5 64 4 minecraft:dispenser[facing=south]")
	c.Settle()
	servertest.HoldTicks(t, srv)

	giveLead(t, srv, "Herder", 1)
	cowID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(cowID)
	if _, holding := c.ExpectLinkPacket(); holding != c.PlayerEntityID {
		t.Fatalf("the tie holds entity %d, want the holder", holding)
	}

	if !srv.SetInventoryAt(5, 64, 4, 0, servertest.ItemStack(t, "minecraft:shears", 1)) {
		t.Fatal("the dispenser has no block entity to fill")
	}
	srv.Dispense(5, 64, 4, protocol.FaceSouth)
	if holder, ok := srv.MobLeashHolder(cowID); !ok || holder != 0 {
		t.Errorf("the cow's holder after the dispense = (%d, %v), want none", holder, ok)
	}
	if got := srv.InventoryAt(5, 64, 4)[0]; got.Empty() || got.Damage != 1 {
		t.Errorf("the dispenser's shears = %+v, want them worn one point", got)
	}
}

func tieCowToCow(t *testing.T) (*server.Server, *servertest.Client, int32, int32) {
	t.Helper()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	srv.StopTick()

	giveLead(t, srv, "Herder", 1)
	a := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	b := srv.SpawnMob("minecraft:cow", 3.5, 64, 7.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	c.UseOn(a)
	c.ExpectLinkPacket()
	c.UseOnSneaking(b)
	if attached, holding := c.ExpectLinkPacket(); attached != a || holding != b {
		t.Fatalf("the sneaking click links (%d, %d), want (%d, %d)", attached, holding, a, b)
	}
	return srv, c, a, b
}

func TestASneakingClickTiesTheLedMobOntoAnotherMob(t *testing.T) {
	t.Parallel()
	srv, _, a, b := tieCowToCow(t)
	if holder, _ := srv.MobLeashHolder(a); holder != b {
		t.Errorf("the led cow's holder = %d, want %d", holder, b)
	}
	if got := srv.InventorySlot("Herder", player.HotbarSlot); !got.Empty() {
		t.Errorf("the hand = %+v, want it empty", got)
	}
	srv.TickMobs(5)
	if holder, _ := srv.MobLeashHolder(a); holder != b {
		t.Errorf("after ticks the holder = %d, want %d", holder, b)
	}
}

func TestALeadOnAZombieHorseWithAMobRiderNeedsItTamed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		tame bool
	}{{"untamed", false}, {"tamed", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder")
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()
			srv.StopTick()

			giveLead(t, srv, "Herder", 1)
			tame := ""
			if tc.tame {
				tame = ",Tame:1b"
			}
			srv.RunLine(`summon minecraft:zombie_horse 5.5 64 5.5 {Passengers:[{id:"minecraft:zombie"}]` + tame + `}`)
			var id int32
			for _, m := range srv.Mobs() {
				if m.Kind == "minecraft:zombie_horse" {
					id = m.ID
				}
			}
			if id == 0 {
				t.Fatal("the zombie horse did not spawn")
			}
			c.UseOn(id)
			c.Settle()

			holder, _ := srv.MobLeashHolder(id)
			leashed := holder != 0
			if leashed != tc.tame {
				t.Errorf("leashed = %v, want %v", leashed, tc.tame)
			}
			if got := srv.InventorySlot("Herder", player.HotbarSlot).Count; (got == 0) != tc.tame {
				t.Errorf("leads left = %d, tamed = %v", got, tc.tame)
			}
		})
	}
}

func TestASneakingClickHandsALeadOnlyToASulfurCubeCarryingABlock(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, nbt string
		handed    bool
	}{
		{"empty", ``, false},
		{"filled", `,equipment:{body:{id:"minecraft:tnt",count:1}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Herder", servertest.OpsListing(t, "Herder"))
			c.MoveToGround(2.5, 64, 5.5, true)
			c.Settle()
			c.ChatCommand(`summon minecraft:sulfur_cube 3.5 64 7.5 {Age:0,Size:1,PersistenceRequired:1b` + tc.nbt + `}`)
			c.Settle()
			ids := srv.MobIDsOfKind("minecraft:sulfur_cube")
			if len(ids) != 1 {
				t.Fatalf("summoned cubes = %v, want one", ids)
			}
			srv.StopTick()
			giveLead(t, srv, "Herder", 1)
			cow := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
			c.ExpectMobSpawn(protocol.EntityTypeCow)
			c.UseOn(cow)
			c.ExpectLinkPacket()
			c.UseOnSneaking(ids[0])
			c.Settle()

			if holder, _ := srv.MobLeashHolder(cow); (holder == ids[0]) != tc.handed {
				t.Errorf("the cow's holder = %d, handed to the cube (%d) want %v", holder, ids[0], tc.handed)
			}
		})
	}
}
