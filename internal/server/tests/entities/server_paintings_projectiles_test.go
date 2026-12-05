package entities

import (
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const (
	shotPaintingX  = 4.5
	shotPaintingY  = 64.5
	shotPaintingZ  = 4.96875
	shotPaintingZ8 = 39
)

func hangShotPainting(t *testing.T, srv *server.Server, actor, watcher *servertest.Client) servertest.PaintingSpawn {
	t.Helper()
	actor.SetCreativeSlot(player.HotbarSlot, servertest.PaintingStack(t, servertest.PaintingVariantID(t, "minecraft:kebab")))
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	got := watcher.ExpectPaintingSpawn(t, protocol.FaceNorth, 4, 64, 4)
	if kebab := servertest.PaintingVariantID(t, "minecraft:kebab"); got.Variant != kebab {
		t.Fatalf("the hung painting's variant = %d, want the stack's own kebab %d", got.Variant, kebab)
	}
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.place", shotPaintingX, shotPaintingY, shotPaintingZ)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)
	if n := srv.PaintingCount(); n != 1 {
		t.Fatalf("the server holds %d paintings, want the hung one", n)
	}
	return got
}

func TestAnArrowBreaksAPainting(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)
	hung := hangShotPainting(t, srv, actor, watcher)

	actor.MoveToGround(2.5, 64, 3.5, true)
	actor.Settle()

	if id := srv.ShootArrow(shotPaintingX, shotPaintingY, 1.5, 0, 0, 10); id == 0 {
		t.Fatal("the arrow never flew")
	}
	watcher.ExpectPaintingRemoval(t, hung.EntityID)
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.break", shotPaintingX, shotPaintingY, shotPaintingZ)
	if dropped := servertest.ExpectDroppedStack(t, watcher); dropped.ItemID != servertest.PaintingItem(t) || dropped.Count != 1 {
		t.Fatalf("the shot laid %+v, want the painting item", dropped)
	}
	servertest.ExpectSoundEvent(t, watcher, "minecraft:entity.arrow.hit")
	if n := srv.PaintingCount(); n != 0 {
		t.Errorf("the server holds %d paintings after the shot, want none", n)
	}
	if n := srv.ArrowCount(); n != 0 {
		t.Errorf("the server holds %d arrows after the shot, want the spent shaft gone", n)
	}
}

func TestASkeletonsArrowCannotBreakAPaintingWithMobGriefingOff(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig())
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)
	hung := hangShotPainting(t, srv, actor, watcher)
	srv.SetGameRule("mob_griefing", false)

	actor.MoveToGround(2.5, 64, 3.5, true)
	actor.Settle()

	skeleton := srv.SpawnMob("minecraft:skeleton", 0.5, 64, 0.5)
	if skeleton == 0 {
		t.Fatal("the skeleton never stood up")
	}

	shaft := srv.ShootMobArrowFrom(skeleton, shotPaintingX, shotPaintingY, 1.5, 0, 0, 10)
	if shaft == 0 {
		t.Fatal("the skeleton's arrow never flew")
	}
	breaking, hasBreaking := registry.SoundEventID("minecraft:entity.painting.break")
	if !hasBreaking {
		t.Fatal("the sound registry carries no painting break sound")
	}
	removed, sounded, dropped := false, false, false
	watcher.ReadTicks(srv, 40, func(packetID int32, data []byte) bool {
		switch packetID {
		case protocol.IDPlayRemoveEntities:
			r := protocol.NewReader(data)
			for i, n := int32(0), r.ReadVarInt(); i < n; i++ {
				if r.ReadVarInt() == hung.EntityID {
					removed = true
				}
			}
		case protocol.IDPlaySoundEffect:
			if protocol.NewReader(data).ReadVarInt() == breaking+1 {
				sounded = true
			}
		case protocol.IDPlaySpawnEntity:
			r := protocol.NewReader(data)
			r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeItem {
				dropped = true
			}
		}
		return false
	})
	if removed || sounded || dropped {
		t.Errorf("the refused hurt removed = %v sounded = %v dropped = %v, want no telling at all",
			removed, sounded, dropped)
	}
	if n := srv.PaintingCount(); n != 1 {
		t.Fatalf("the skeleton's arrow broke the painting with mob_griefing off: %d left", n)
	}
	if !srv.ArrowAlive(shaft) {
		t.Error("the refused hurt spent the shaft, want it deflected and still in the world")
	}

	srv.SetGameRule("mob_griefing", true)
	if id := srv.ShootMobArrowFrom(skeleton, shotPaintingX, shotPaintingY, 1.5, 0, 0, 10); id == 0 {
		t.Fatal("the skeleton's second arrow never flew")
	}
	watcher.ExpectPaintingRemoval(t, hung.EntityID)
	watcher.ExpectPaintingSound(t, "minecraft:entity.painting.break", shotPaintingX, shotPaintingY, shotPaintingZ)
	if dropped := servertest.ExpectDroppedStack(t, watcher); dropped.ItemID != servertest.PaintingItem(t) || dropped.Count != 1 {
		t.Fatalf("the breaking shot laid %+v, want the painting item", dropped)
	}
	if n := srv.PaintingCount(); n != 0 {
		t.Errorf("the skeleton's arrow left %d paintings with mob_griefing on, want none", n)
	}
}

func thrownRolls(seed int64) (chicks int) {
	rng := rand.New(rand.NewSource(seed))
	for range 6 {
		rng.Float64()
	}
	if rng.Intn(8) != 0 {
		return 0
	}
	n := 1
	if rng.Intn(32) == 0 {
		n = 4
	}
	return n
}
