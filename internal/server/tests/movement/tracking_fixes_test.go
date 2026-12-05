package movement

import (
	"maps"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
)

func awaitShownIds(t *testing.T, c *servertest.Client, srv *server.Server, ticks int, want map[int32]int32) {
	t.Helper()
	missing := maps.Clone(want)
	c.ReadTicks(srv, ticks, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySpawnEntity {
			return false
		}
		r := protocol.NewReader(data)
		entityID := r.ReadVarInt()
		r.ReadUUID()
		kind := r.ReadVarInt()
		if err := r.Err(); err != nil {
			t.Fatalf("spawn entity: %v", err)
		}
		if expect, wait := missing[entityID]; wait {
			if kind != expect {
				t.Fatalf("spawn for entity %d is of type %d, want %d", entityID, kind, expect)
			}
			delete(missing, entityID)
		}
		return len(missing) == 0
	})
	if len(missing) > 0 {
		t.Fatalf("no spawn for %v arrived within %d ticks", missing, ticks)
	}
}

func TestABodyLeavingOnePlayersRangeIsRemovedForThatPlayerAlone(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = 4

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Leaver"))
	leaver := connect().Join("Leaver")
	keeper := connect().Join("Keeper")

	orbID := srv.SpawnOrb(4.5, 64, 30.5, 1)
	tntID := srv.SpawnTNT(6.5, 64, 4.5, 400)
	arrowID := srv.SpawnStuckArrow("disallowed", 2.5, 64.5, 6.5)
	leaver.Settle()
	keeper.Settle()

	leaver.ChatCommand("setblock 5 319 3 sand")
	fallingID := leaver.AwaitFallingSpawn().EntityID
	keeper.AwaitFallingSpawn()

	leaver.MoveToGround(120.5, 64, 0.5, true)

	servertest.AwaitRemovalsOfTicks(t, leaver, srv, 40, orbID, tntID, arrowID, fallingID)
	servertest.ExpectNoRemovalOfTicks(t, keeper, srv, 10, orbID, tntID, arrowID, fallingID)
}

func TestADimensionChangeForgetsEveryBodyTheClientSaw(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = 4

	srv, connect := servertest.Start(t, cfg)
	connect().Join("Holder")
	crosser := connect().Join("Crosser")
	crosser.Settle()
	servertest.HoldTicks(t, srv)

	orbID := srv.SpawnOrb(10.5, 64, 4.5, 27)
	arrowID := srv.SpawnStuckArrow("disallowed", 3.5, 64.5, 6.5)
	eggID := srv.ThrowThrown(entity.ThrownEgg, 20.5, 310, 0.5, 0, -90, 0, 1)
	bodies := map[int32]int32{
		orbID:   protocol.EntityTypeExperienceOrb,
		arrowID: protocol.EntityTypeArrow,
		eggID:   protocol.EntityTypeEgg,
	}
	awaitShownIds(t, crosser, srv, 20, bodies)

	srv.MovePlayerToDimension("Crosser", world.NetherName, 88, 40, 88)
	srv.MovePlayerToDimension("Crosser", world.DimensionName, 0.5, 64, 0.5)

	awaitShownIds(t, crosser, srv, 20, bodies)
}

func TestAnArrowThatHitsAMobIsRemoved(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher")

	cowID := srv.SpawnMob("minecraft:cow", 10.5, 64, 0.5)
	c.Settle()
	srv.MoveMob(cowID, 10.5, 0.5)
	arrowID := srv.ShootArrow(6.5, 64.5, 0.5, 2, 0, 0)

	var hurt, removed bool
	if c.ReadTicks(srv, 200, func(id int32, data []byte) bool {
		switch id {
		case protocol.IDPlayDamageEvent:
			hurt = hurt || protocol.NewReader(data).ReadVarInt() == cowID
		case protocol.IDPlayRemoveEntities:
			removed = removed || slices.Contains(servertest.RemovedIDs(t, data), arrowID)
		}
		return hurt && removed
	}) {
		return
	}
	t.Fatalf("cow hurt: %v, arrow removed: %v; want both", hurt, removed)
}

func awaitFallingStart(t *testing.T, srv *server.Server, c *servertest.Client, id int32) (x, y, z int32) {
	t.Helper()
	if !c.ReadTicks(srv, 200, func(packetID int32, data []byte) bool {
		t.Helper()
		if packetID != protocol.IDPlayEntityMetadata {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			return false
		}
		index, kind := r.ReadU8(), r.ReadVarInt()
		if index != protocol.MetadataIndexFallingBlockStartPos || kind != protocol.MetadataBlockPos {
			t.Fatalf("falling block metadata starts with field %d of type %d, want the start position", index, kind)
		}
		x, y, z = r.ReadPosition()
		if err := r.Err(); err != nil {
			t.Fatalf("falling block metadata: %v", err)
		}
		return true
	}) {
		t.Fatalf("no metadata for falling block %d arrived", id)
	}
	return x, y, z
}

func countSpawnsOf(srv *server.Server, c *servertest.Client, id int32, n int) int {
	c.T.Helper()
	count := 0
	c.ReadTicks(srv, n, func(packetID int32, data []byte) bool {
		c.T.Helper()
		if packetID != protocol.IDPlaySpawnEntity {
			return false
		}
		if protocol.NewReader(data).ReadVarInt() == id {
			count++
		}
		return false
	})
	return count
}

func TestARespawnedPlayerSeesThePlayerNearItAgain(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance = 4 // the sixty-four blocks of sight the range binds to
	srv, connect := servertest.Start(t, cfg)

	dier := connect()
	dierID := dier.JoinAs("Dier")

	watcher := connect()
	watcherID := watcher.JoinAs("Watcher")
	if got := dier.ExpectPlayerAdded("Watcher"); got != watcherID {
		t.Fatalf("entity ID disagreement: dier saw %d, watcher is %d", got, watcherID)
	}
	dier.ExpectAnnouncement("multiplayer.player.joined", "Watcher")

	watcher.MoveToGround(8.5, 64, 0.5, true)
	dier.Settle()
	watcher.Settle()

	if !srv.Hurt("Dier", 1000) {
		t.Fatal("the blow did not kill the dier")
	}
	dier.Settle()
	watcher.Settle()

	dier.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.ClientCommandPerformRespawn)
	})

	if _, ok := awaitSpawnAt(t, dier, watcherID); !ok {
		t.Fatal("the respawned player was never shown the watcher's body again")
	}
	if n := countSpawnsOf(srv, watcher, dierID, 40); n != 1 {
		t.Errorf("the watcher was sent the dier's body %d times after the respawn, want one", n)
	}
}

func TestARespawnedPlayerForgetsTheMobFarFromTheSpawn(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.ViewDistance = 4
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Dier"))

	dier := connect()
	dier.JoinAs("Dier")

	watcher := connect()
	watcherID := watcher.JoinAs("Watcher")
	if got := dier.ExpectPlayerAdded("Watcher"); got != watcherID {
		t.Fatalf("entity ID disagreement: dier saw %d, watcher is %d", got, watcherID)
	}
	dier.ExpectAnnouncement("multiplayer.player.joined", "Watcher")

	mobID := srv.SpawnMob("minecraft:cow", 3.5, 64, 3.5)
	if got := dier.ExpectMobSpawn(protocol.EntityTypeCow).EntityID; got != mobID {
		t.Fatalf("the cow spawned as entity %d, want %d", got, mobID)
	}
	if got := watcher.ExpectMobSpawn(protocol.EntityTypeCow).EntityID; got != mobID {
		t.Fatalf("the cow spawned as entity %d for the watcher, want %d", got, mobID)
	}
	dier.Settle()
	watcher.Settle()

	dier.ChatCommand("spawnpoint Dier 600 64 600")
	dier.Settle()

	if !srv.Hurt("Dier", 1000) {
		t.Fatal("the blow did not kill the dier")
	}
	dier.Settle()
	watcher.Settle()

	dier.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.ClientCommandPerformRespawn)
	})

	servertest.AwaitRemovalsOfTicks(t, dier, srv, 40, mobID)
	if _, _, _, ok := srv.MobPos(mobID); !ok {
		t.Fatal("the cow was removed from the world, so the remove did not come from the respawn")
	}
}

func TestAFallingBlockCarriesWhereItsFallBegan(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = 4

	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Dropper"))
	dropper := connect().Join("Dropper")
	walker := connect().Join("Walker")
	walker.MoveToGround(120.5, 64, 0.5, true)
	walker.Settle()

	dropper.ChatCommand("setblock 5 319 3 sand")
	id := dropper.AwaitFallingSpawn().EntityID
	if x, y, z := awaitFallingStart(t, srv, dropper, id); x != 5 || y != 319 || z != 3 {
		t.Fatalf("start position on first sight = (%d, %d, %d), want (5, 319, 3)", x, y, z)
	}

	if !dropper.Pump(servertest.ExpectTimeout, nil, func(packetID int32, data []byte) bool {
		return packetID == protocol.IDPlayEntityPosition && protocol.NewReader(data).ReadVarInt() == id
	}) {
		t.Fatal("the falling block never moved")
	}
	walker.MoveToGround(4.5, 64, 4.5, true)
	if spawn := walker.AwaitFallingSpawn(); spawn.EntityID != id || spawn.Y >= 319 {
		t.Fatalf("walker's spawn is entity %d at y %.1f, want %d below 319", spawn.EntityID, spawn.Y, id)
	}
	if x, y, z := awaitFallingStart(t, srv, walker, id); x != 5 || y != 319 || z != 3 {
		t.Fatalf("start position on entry = (%d, %d, %d), want (5, 319, 3)", x, y, z)
	}
}

func awaitSpawnAt(t *testing.T, c *servertest.Client, id int32) (float64, bool) {
	t.Helper()
	for packetID, data := range c.Packets(servertest.ExpectTimeout) {
		t.Helper()
		if packetID != protocol.IDPlaySpawnEntity {
			continue
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() != id {
			continue
		}
		r.ReadUUID()
		r.ReadVarInt()
		return r.ReadF64(), true
	}
	return 0, false
}
