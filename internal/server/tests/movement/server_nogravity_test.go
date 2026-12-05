package movement

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

const noGravityIndex = 5

func TestASummonedNoGravityItemHangsInPlace(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()

	srv, c := servertest.Join(t, cfg, "Summoner", servertest.OpsListing(t, "Summoner"))

	c.ChatCommand(`summon minecraft:item 5.5 70 5.5 {Item:{id:"minecraft:stick"},NoGravity:1b}`)

	spawned := c.AwaitSpawn(protocol.EntityTypeItem)
	if spawned.Y < 69.5 || spawned.Y > 70.5 {
		t.Fatalf("the summoned item spawned at y=%v, want the 70 the summon named", spawned.Y)
	}
	if e := servertest.MetaOf(c.AwaitMetadataFor(spawned.EntityID), noGravityIndex); e == nil || !e.FlagVal {
		t.Errorf("the item's metadata at index %d = %v, want the no-gravity flag", noGravityIndex, e)
	}

	srv.StopTick()
	before := servertest.SoleItemY(t, srv)
	srv.TickEntities(40)
	if after := servertest.SoleItemY(t, srv); math.Abs(after-before) > 0.01 {
		t.Errorf("the no-gravity item fell from y=%v to y=%v over forty ticks, want it hanging in place", before, after)
	}
}

func TestASummonedNoGravityMobDoesNotFall(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()

	srv, c := servertest.Join(t, cfg, "Summoner", servertest.OpsListing(t, "Summoner"))

	c.ChatCommand("summon minecraft:cow 5.5 70 5.5 {NoGravity:1b}")

	spawned := c.AwaitSpawn(protocol.EntityTypeCow)
	if e := servertest.MetaOf(c.AwaitMetadataFor(spawned.EntityID), noGravityIndex); e == nil || !e.FlagVal {
		t.Errorf("the mob's metadata at index %d = %v, want the no-gravity flag", noGravityIndex, e)
	}

	srv.StopTick()
	_, before, _, ok := srv.MobPos(spawned.EntityID)
	if !ok {
		t.Fatal("the summoned cow is not in the herd")
	}
	srv.TickMobs(40)
	_, after, _, ok := srv.MobPos(spawned.EntityID)
	if !ok {
		t.Fatal("the cow left the herd before the forty ticks were over")
	}
	if math.Abs(after-before) > 0.01 {
		t.Errorf("the no-gravity cow fell from y=%v to y=%v over forty ticks, want it hanging", before, after)
	}
}

func TestANoGravityItemSurvivesASaveAndReload(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()

	servertest.PlantChunkEntities(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, nbt.Compound{
		"id":   nbt.String("minecraft:item"),
		"UUID": servertest.UuidWords(servertest.FixtureUUID(4, 2, 0, 7)),
		"Pos": nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{
			nbt.Double(5.5), nbt.Double(70), nbt.Double(5.5),
		}},
		"Motion":    nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(0), nbt.Double(0), nbt.Double(0)}},
		"NoGravity": nbt.Byte(1),
		"Item": nbt.Compound{
			"id":    nbt.String("minecraft:stick"),
			"count": nbt.Int(1),
		},
	})

	srv, _ := servertest.Join(t, cfg, "Keeper")

	servertest.WaitFor(t, srv, 200, func() bool { return srv.ItemCount() == 1 })
	srv.StopTick()

	before := servertest.SoleItemY(t, srv)
	srv.TickEntities(40)
	if after := servertest.SoleItemY(t, srv); math.Abs(after-before) > 0.01 {
		t.Errorf("the reloaded no-gravity item fell from y=%v to y=%v over forty ticks, want it hanging", before, after)
	}

	srv.FlushMobs()
	servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, "minecraft:item", func(compound nbt.Compound) {
		flag, ok := nbt.Get[nbt.Byte](compound, "NoGravity")
		if !ok || flag != 1 {
			t.Errorf("the reloaded item saved NoGravity = %v (present %v), want 1", flag, ok)
		}
	})
}

func soleArrowY(t *testing.T, srv *server.Server) float64 {
	t.Helper()
	arrows := srv.ArrowsInDimension(world.DimensionName)
	if len(arrows) != 1 {
		t.Fatalf("arrows in the overworld = %d, want the one under test", len(arrows))
	}
	return arrows[0].Y
}

const drownTicks = 600 + 300 + 5
