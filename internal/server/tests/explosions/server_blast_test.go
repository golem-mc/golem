package explosions

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type blastWatch struct {
	removed  map[int32]bool
	motions  map[int32][3]float64
	boomSeen bool
	boom     servertest.Explosion
}

func newBlastWatch() *blastWatch {
	return &blastWatch{removed: map[int32]bool{}, motions: map[int32][3]float64{}}
}

func (w *blastWatch) readBlastPacket(c *servertest.Client, id int32, data []byte) {
	switch id {
	case protocol.IDPlayRemoveEntities:
		r := protocol.NewReader(data)
		for range r.ReadVarInt() {
			w.removed[r.ReadVarInt()] = true
		}
	case protocol.IDPlaySetEntityMotion:
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		vx, vy, vz := r.ReadLpVec3()
		w.motions[entityID] = [3]float64{vx, vy, vz}
	case protocol.IDPlayExplosion:
		w.boom = servertest.ReadExplosion(c, data)
		w.boomSeen = true
	}
}

func TestAnItemBesideABlastIsDestroyedWhileANetherStarSurvivesPushed(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig() // creative, so nothing else is keeping drops

	srv, c := servertest.Join(t, cfg, "Watcher", servertest.OpsListing(t, "Watcher"))

	servertest.HoldTicks(t, srv)
	c.ChatCommand(`summon minecraft:item 6.5 64 0.5 {Item:{id:"minecraft:stone",count:1}}`)
	c.ChatCommand(`summon minecraft:item -5.5 64 0.5 {Item:{id:"minecraft:nether_star",count:1}}`)
	c.ChatCommand("summon minecraft:experience_orb 6.5 64 1.5 {Value:1}")

	srv.SpawnTNT(0.5, 64, 0.5, 20)

	stoneID, starID, orbID := int32(0), int32(0), int32(0)
	pendingItem := int32(0)
	w := newBlastWatch()
	c.ReadTicks(srv, 300, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlaySpawnEntity:
			entityID, kind := spawnEntityHead(data)
			if kind == protocol.EntityTypeItem {
				pendingItem = entityID
			}
			if kind == protocol.EntityTypeExperienceOrb {
				orbID = entityID
			}
		case protocol.IDPlayEntityMetadata:
			if pendingItem != 0 && metadataEntityID(data) == pendingItem {
				stack := itemStackMetadata(data)
				if !stack.Empty() && stack.ItemID == mustItemID(t, "minecraft:stone") {
					stoneID = pendingItem
				}
				if !stack.Empty() && stack.ItemID == mustItemID(t, "minecraft:nether_star") {
					starID = pendingItem
				}
				pendingItem = 0
			}
		}
		w.readBlastPacket(c, gotID, data)
		return stoneID != 0 && starID != 0 && orbID != 0 && w.boomSeen &&
			w.removed[stoneID] && w.removed[orbID] && w.motions[starID] != [3]float64{}
	})
	if stoneID == 0 || starID == 0 || orbID == 0 {
		t.Fatalf("the summoned bodies never arrived (stone %d star %d orb %d)", stoneID, starID, orbID)
	}
	if !w.boomSeen {
		t.Fatal("the body's fuse ran out without an Explosion packet")
	}
	if w.boom.Radius != 4.0 {
		t.Errorf("servertest.Explosion radius = %v, want the primed TNT's 4", w.boom.Radius)
	}
	if !w.removed[stoneID] {
		t.Error("the stone beside the blast was never destroyed")
	}
	if !w.removed[orbID] {
		t.Error("the experience orb beside the blast was never destroyed")
	}
	if w.removed[starID] {
		t.Error("the nether star was destroyed, its damage_resistant naming the servertest.Explosion types")
	}
	push, ok := w.motions[starID]
	if !ok {
		t.Fatal("the surviving nether star was never pushed")
	}
	if push[0] > -0.1 {
		t.Errorf("the nether star's push = (%v %v %v), want the westward shove away from the blast", push[0], push[1], push[2])
	}
	if n := srv.OrbCount(); n != 0 {
		t.Errorf("orbs left in the world = %d, want none", n)
	}
}

func mustItemID(t *testing.T, name string) int32 {
	t.Helper()
	id, ok := registry.ItemID(name)
	if !ok {
		t.Fatalf("the item registry has no %s", name)
	}
	return id
}

func metadataEntityID(data []byte) int32 {
	return protocol.NewReader(data).ReadVarInt()
}

func itemStackMetadata(data []byte) protocol.ItemStack {
	r := protocol.NewReader(data)
	r.ReadVarInt() // the entity, which the stack's own arrival names
	m, _ := servertest.ReadMetadata(r)
	if e := servertest.MetaOf(m, protocol.MetadataIndexItemSlot); e != nil && e.Typ == protocol.MetadataSlot {
		return e.SlotVal
	}
	return protocol.ItemStack{}
}

func TestABlastInWaterBreaksNoBlocksAndHurtsThePlayerBeside(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig() // survival, the mode that can be hurt

	srv, c, _ := servertest.JoinAs(t, cfg, "Bystander")

	water, ok := registry.FindState("minecraft:water", nil)
	if !ok {
		t.Fatal("the block registry has no water")
	}
	if !srv.SetBlock(0, 63, 0, water) {
		t.Fatal("the pool's chunk is not loaded")
	}
	c.MoveTo(3.5, 64, 0.5, 0, 0)
	c.Settle()
	servertest.HoldTicks(t, srv)
	orbID := srv.SpawnOrb(0.5, 63.5, 0.5, 1)
	tntID := srv.SpawnTNT(0.5, 63.5, 0.5, 20)
	if orbID == 0 || tntID == 0 {
		t.Fatal("the pool's tenants never stood up")
	}

	blockUpdates := 0
	exploded := false
	var boom servertest.Explosion
	hurt := false
	var health float32
	orbRemoved := false
	c.ReadTicks(srv, 300, func(gotID int32, data []byte) bool {
		switch gotID {
		case protocol.IDPlayBlockUpdate:
			blockUpdates++
		case protocol.IDPlayExplosion:
			boom = servertest.ReadExplosion(c, data)
			exploded = true
		case protocol.IDPlaySetHealth:
			h := servertest.ExpectHealthReport(c, data)
			if h.Health < 20 {
				hurt = true
				health = h.Health
			}
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			for range r.ReadVarInt() {
				if r.ReadVarInt() == orbID {
					orbRemoved = true
				}
			}
		}
		return exploded && hurt && orbRemoved
	})
	if !exploded {
		t.Fatal("the body's fuse ran out without an Explosion packet")
	}
	if boom.BlockCount != 0 {
		t.Errorf("the blast in water reported %d blocks destroyed, want none", boom.BlockCount)
	}
	if blockUpdates != 0 {
		t.Errorf("the blast in water moved %d blocks on the wire, want none", blockUpdates)
	}
	if !hurt {
		t.Fatal("the blast in water never hurt the player beside the pool")
	}
	if health != 19 {
		t.Errorf("the player's health after the blast = %v, want the falloff's own 19", health)
	}
	if !orbRemoved {
		t.Error("the orb floating in the pool was never destroyed")
	}
	if got := srv.BlockAt(0, 63, 0); got != water {
		t.Errorf("the pool's block = %d, want the water still standing", got)
	}
	if got := srv.BlockAt(1, 63, 0); got == 0 {
		t.Error("the pool's rim was broken, want the water's resistance to have stopped every ray")
	}
}

func blastLeftItem(items []server.TestItem, name string) bool {
	for _, it := range items {
		if it.Item == name {
			return true
		}
	}
	return false
}

func TestATNTBlastDestroysABoatAndLeavesItsItem(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")

	boatID := srv.SpawnBoat(10.5, 64, 10.5, "minecraft:oak_boat")
	if boatID == 0 {
		t.Fatal("SpawnBoat came to nothing")
	}
	if srv.SpawnTNT(11.5, 64, 10.5, 1) == 0 {
		t.Fatal("the primed body never stood up")
	}

	servertest.WaitFor(t, srv, 200, func() bool {
		return srv.BoatCount() == 0 &&
			blastLeftItem(srv.ItemsInDimension(world.DimensionName), "minecraft:oak_boat")
	})
	if got := srv.BoatCount(); got != 0 {
		t.Fatalf("boats standing after the blast = %d, want none", got)
	}
	if !blastLeftItem(srv.ItemsInDimension(world.DimensionName), "minecraft:oak_boat") {
		t.Error("the wreck left no boat item behind")
	}
}

func TestABlastSpillsAChestBoatsCargo(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")

	boatID := srv.SpawnBoat(10.5, 64, 10.5, "minecraft:oak_chest_boat")
	if boatID == 0 {
		t.Fatal("SpawnBoat came to nothing")
	}
	srv.StowBoatCargo(boatID, 0, protocol.ItemStack{ItemID: mustItemID(t, "minecraft:diamond"), Count: 3})
	if srv.SpawnTNT(11.5, 64, 10.5, 1) == 0 {
		t.Fatal("the primed body never stood up")
	}

	servertest.WaitFor(t, srv, 200, func() bool {
		return srv.BoatCount() == 0 &&
			blastLeftItem(srv.ItemsInDimension(world.DimensionName), "minecraft:oak_chest_boat")
	})
	items := srv.ItemsInDimension(world.DimensionName)
	if !blastLeftItem(items, "minecraft:oak_chest_boat") {
		t.Error("the wreck left no chest boat item behind")
	}
	diamonds := 0
	for _, it := range items {
		if it.Item == "minecraft:diamond" {
			diamonds += int(it.Count)
		}
	}
	if diamonds != 3 {
		t.Errorf("diamonds dropped from the cargo = %d, want the three it carried", diamonds)
	}
}

func TestAWeakBlastShovesABoatAndRocksIt(t *testing.T) {
	t.Parallel()
	srv, watcher := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	watcher.Settle()

	boatID := srv.SpawnBoat(3.5, 64, 0.5, "minecraft:oak_boat")
	if boatID == 0 {
		t.Fatal("SpawnBoat came to nothing")
	}
	if srv.SpawnTNT(11, 64, 0.5, 1) == 0 {
		t.Fatal("the primed body never stood up")
	}

	servertest.WaitFor(t, srv, 200, func() bool {
		x, _, _, _, _, ok := srv.BoatState(boatID)
		return ok && x < 3.49
	})
	x, _, _, _, _, ok := srv.BoatState(boatID)
	if !ok {
		t.Fatal("the shoved hull left the world")
	}
	if x >= 3.49 {
		t.Errorf("the hull stands at x=%v, want it shoved west of where it stood", x)
	}
	if got := srv.BoatCount(); got != 1 {
		t.Errorf("boats standing after the weak blast = %d, want the one it spared", got)
	}
	told := false
	watcher.ReadTicks(srv, 100, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot, protocol.IDPlayTeleportEntity:
			if protocol.NewReader(data).ReadVarInt() == boatID {
				told = true
				return true
			}
		}
		return false
	})
	if !told {
		t.Error("no movement packet about the shoved hull reached the watcher")
	}
	fields := servertest.AwaitBoatMetadata(watcher, boatID)
	if h, _ := fields[protocol.MetadataIndexVehicleShake].(int32); h <= 0 {
		t.Errorf("the hull's rocking = %v ticks, want the blow's own", fields[protocol.MetadataIndexVehicleShake])
	}
	if d, _ := fields[protocol.MetadataIndexVehicleShakeDamage].(float32); d <= 0 {
		t.Errorf("the hull's accumulated damage = %v, want the blow's own", fields[protocol.MetadataIndexVehicleShakeDamage])
	}
}

func TestAnOwnerlessFireballHurtsAndPushesVehiclesWithMobGriefingOff(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	srv.SetGameRule("mob_griefing", false)

	boatID := srv.SpawnBoat(3.5, 64, 2.5, "minecraft:oak_boat")
	cartID := srv.SpawnMinecart(5.5, 64, 0.5)
	if boatID == 0 || cartID == 0 {
		t.Fatal("the vehicles never stood up")
	}
	srv.RunLine("summon minecraft:fireball 4.5 66 1.5 {ExplosionPower:1b,Motion:[0.0d,-1.0d,0.0d]}")

	servertest.WaitFor(t, srv, 200, func() bool {
		bx, _, bz, _, _, ok := srv.BoatState(boatID)
		return !ok || bx != 3.5 || bz != 2.5
	})
	servertest.WaitFor(t, srv, 200, func() bool {
		cx, _, cz, _, ok := srv.MinecartState(cartID)
		return !ok || cx != 5.5 || cz != 0.5
	})
}
