package explosions

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func collectBlast(srv *server.Server, c *servertest.Client, n int) ([]servertest.ItemDrop, servertest.Explosion, bool) {
	c.T.Helper()
	var col blastCollector
	c.ReadTicks(srv, n, func(id int32, data []byte) bool {
		return col.handle(c, id, data)
	})
	return col.drops, col.boom, col.exploded
}

type blastCollector struct {
	drops    []servertest.ItemDrop
	pending  *servertest.ItemDrop
	boom     servertest.Explosion
	exploded bool
}

func (b *blastCollector) handle(c *servertest.Client, id int32, data []byte) bool {
	switch id {
	case protocol.IDPlaySpawnEntity:
		if b.pending != nil {
			return false // the last drop's metadata is behind us already
		}
		if _, entityType := spawnEntityHead(data); entityType == protocol.EntityTypeItem {
			drop := servertest.ParseItemSpawn(data)
			if drop.EntityID != 0 {
				b.pending = &drop
			}
		}
	case protocol.IDPlayEntityMetadata:
		if b.pending == nil {
			return false
		}
		r := protocol.NewReader(data)
		if got := r.ReadVarInt(); got == b.pending.EntityID {
			if r.ReadU8() == protocol.MetadataIndexItemSlot && r.ReadVarInt() == protocol.MetadataSlot {
				b.pending.Stack, _ = r.ReadSlot()
				b.drops = append(b.drops, *b.pending)
				b.pending = nil
			}
		}
	case protocol.IDPlayExplosion:
		b.boom = servertest.ReadExplosion(c, data)
		b.exploded = true
		return true
	}
	return false
}

var stoneRing = [][3]int32{
	{1, 64, 0}, {3, 64, 0}, {2, 64, 1}, {2, 64, -1},
	{1, 64, 1}, {1, 64, -1}, {3, 64, 1}, {3, 64, -1},
}

type stoneCells map[[3]int32]struct{}

func stoneCellsAround(read func(x, y, z int32) uint16, x0, x1, y0, y1, z0, z1 int32) stoneCells {
	stone, _ := registry.FindState("minecraft:stone", nil)
	cells := stoneCells{}
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				if read(x, y, z) == stone {
					cells[[3]int32{x, y, z}] = struct{}{}
				}
			}
		}
	}
	return cells
}

func (cells stoneCells) destroyedNow(read func(x, y, z int32) uint16) int {
	gone := 0
	for pos := range cells {
		if read(pos[0], pos[1], pos[2]) == 0 {
			gone++
		}
	}
	return gone
}

func cobbleDropped(t *testing.T, drops []servertest.ItemDrop) int {
	t.Helper()
	cobble, ok := registry.ItemID("minecraft:cobblestone")
	if !ok {
		t.Fatal("the item registry has no cobblestone")
	}
	got := 0
	for _, d := range drops {
		if d.Stack.ItemID == cobble {
			got += int(d.Stack.Count)
		}
	}
	return got
}

func TestMobGriefingKeepsTheWorldFromTheCreeperBlast(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()

	srv, c := servertest.Join(t, cfg, "Bystander")
	servertest.HoldTicks(t, srv)

	srv.SetGameRule("mob_griefing", false)

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the block registry has no stone")
	}
	for _, pos := range stoneRing {
		srv.SetBlock(pos[0], pos[1], pos[2], stone)
	}
	tnt, ok := registry.FindState("minecraft:tnt", nil)
	if !ok {
		t.Fatal("the block registry has no tnt")
	}
	srv.SetBlock(3, 64, -1, tnt)

	creeperID := srv.SpawnMob("minecraft:creeper", 2.5, 64, 0.5)
	if creeperID == 0 {
		t.Fatal("the creeper never stood up")
	}
	boatID := srv.SpawnBoat(2.5, 64, 3.5, "minecraft:oak_boat")

	drops, boom, exploded := collectBlast(srv, c, servertest.HostileTicks)
	if !exploded {
		t.Fatal("the creeper never exploded")
	}
	if x, _, z, _, _, ok := srv.BoatState(boatID); !ok || x != 2.5 || z != 3.5 {
		t.Errorf("the boat is at (%v,%v) ok=%v after a creeper blast with mob_griefing off, want it untouched", x, z, ok)
	}
	if boom.Radius != 3.0 {
		t.Errorf("servertest.Explosion radius = %v, want the creeper's 3", boom.Radius)
	}
	for _, pos := range stoneRing {
		if srv.BlockAt(pos[0], pos[1], pos[2]) == 0 {
			t.Errorf("the blast took the block at (%d,%d,%d) with mob_griefing off, want the world kept",
				pos[0], pos[1], pos[2])
		}
	}
	if len(drops) != 0 {
		t.Errorf("a blast that keeps the world dropped %d stacks, want none", len(drops))
	}
	if boom.BlockCount <= 0 {
		t.Errorf("servertest.Explosion blockCount = %d, want the ray-cast's own count, which a kept blast still reports", boom.BlockCount)
	}
}

func TestTheTNTDecayRuleDropsWhole(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig() // creative, so the blast's drops stay behind

	srv, c := servertest.Join(t, cfg, "Watcher")
	servertest.HoldTicks(t, srv)

	srv.SetGameRule("tnt_explosion_drop_decay", false)

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the block registry has no stone")
	}
	ring := [][3]int32{
		{3, 64, 0}, {5, 64, 0}, {4, 64, 1}, {4, 64, -1},
		{3, 64, 1}, {3, 64, -1}, {5, 64, 1}, {5, 64, -1},
	}
	for _, pos := range ring {
		srv.SetBlock(pos[0], pos[1], pos[2], stone)
	}
	snapshot := stoneCellsAround(srv.BlockAt, 0, 9, 60, 68, -4, 5)

	if srv.SpawnTNT(4.5, 70, 0.5, 40) == 0 {
		t.Fatal("the primed body never stood up")
	}

	drops, boom, exploded := collectBlast(srv, c, servertest.HostileTicks)
	if !exploded {
		t.Fatal("the fuse never ran out")
	}
	if boom.Radius != 4.0 {
		t.Errorf("servertest.Explosion radius = %v, want the primed TNT's 4", boom.Radius)
	}
	destroyed := snapshot.destroyedNow(srv.BlockAt)
	if destroyed < 3 {
		t.Fatalf("the blast took %d stones, want at least the three the rays next door chew", destroyed)
	}
	if got := cobbleDropped(t, drops); got != destroyed {
		t.Errorf("the decayless blast dropped %d cobblestone for %d stones destroyed, want every stone's own stack",
			got, destroyed)
	}
}

func TestPrimedTNTObeysTNTExplodesAtFuseExpiry(t *testing.T) {
	t.Parallel()
	for _, disableAfterSummon := range []bool{false, true} {
		name := "disabled_before_summon"
		if disableAfterSummon {
			name = "disabled_while_burning"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Keeper", servertest.OpsListing(t, "Keeper"))
			servertest.HoldTicks(t, srv)
			dirt := registry.BlockStates["minecraft:dirt"]
			srv.SetBlock(7, 64, 6, dirt)
			if !disableAfterSummon {
				srv.SetGameRule("tnt_explodes", false)
			}
			c.ChatCommand("summon minecraft:tnt 6.5 64 6.5 {fuse:5}")
			tnt := c.AwaitSpawn(protocol.EntityTypeTnt)
			if disableAfterSummon {
				servertest.RunTicks(t, srv, 1)
				srv.SetGameRule("tnt_explodes", false)
			}

			removed, exploded := false, false
			c.ReadTicks(srv, 10, func(id int32, data []byte) bool {
				switch id {
				case protocol.IDPlayRemoveEntities:
					r := protocol.NewReader(data)
					for range r.ReadVarInt() {
						if r.ReadVarInt() == tnt.EntityID {
							removed = true
						}
					}
				case protocol.IDPlayExplosion:
					exploded = true
				}
				return false
			})
			if !removed {
				t.Error("TNT was not removed after its fuse expired")
			}
			if exploded {
				t.Error("received an Explosion packet with tnt_explodes false")
			}
			if got := srv.BlockAt(7, 64, 6); got != dirt {
				t.Errorf("block beside TNT = %d, want dirt (%d)", got, dirt)
			}
		})
	}
}
