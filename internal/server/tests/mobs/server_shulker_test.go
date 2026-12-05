package mobs

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func shulkerTests(t *testing.T) (*server.Server, *servertest.Client, float64) {
	t.Helper()
	srv, c := zombieTests(t, servertest.SpawningTestConfig())
	srv.SetDifficulty(2)
	c.Settle()
	return srv, c, srv.PlayerPosition("Watcher").Y
}

func shulkerType(t *testing.T) int32 {
	t.Helper()
	id, ok := registry.EntityTypeID("minecraft:shulker")
	if !ok {
		t.Fatal("no shulker entity type")
	}
	return id
}

func TestAShulkerNearAPlayerOpensItsShell(t *testing.T) {
	t.Parallel()
	srv, c, y := shulkerTests(t)
	at := srv.PlayerPosition("Watcher")
	id := srv.SpawnMob("minecraft:shulker", at.X+4, y, at.Z)
	srv.TickMobs(1)
	got := c.ExpectMobSpawn(shulkerType(t))
	if got.EntityID != id {
		t.Fatalf("the spawn names entity %d, want %d", got.EntityID, id)
	}
	if got.ShulkerFace != 0 || got.ShulkerPeek != 0 {
		t.Errorf("a fresh shulker told face %d peek %d, want down and shut", got.ShulkerFace, got.ShulkerPeek)
	}
	peek := uint8(0)
	for range 80 {
		srv.TickMobs(1)
		c.SettleAndCollect(func(pid int32, data []byte) {
			if pid == protocol.IDPlayEntityMetadata && protocol.NewReader(data).ReadVarInt() == id {
				c.ReadMobMetadataInto(&got, data)
				peek = max(peek, got.ShulkerPeek)
			}
		})
	}
	if peek != 100 {
		t.Errorf("the shell opened to %d for a player four blocks away, want 100", peek)
	}
}

func TestAShulkerWhoseBlockIsBrokenTeleports(t *testing.T) {
	t.Parallel()
	srv, c, y := shulkerTests(t)
	at := srv.PlayerPosition("Watcher")
	x, z := int32(math.Floor(at.X))+6, int32(math.Floor(at.Z))
	stone, _ := registry.FindState("minecraft:stone", nil)
	top := int32(y) + 2
	for yy := int32(y) - 1; yy < top; yy++ {
		srv.SetBlock(x, yy, z, stone)
	}
	id := srv.SpawnMob("minecraft:shulker", float64(x)+0.5, float64(top), float64(z)+0.5)
	srv.TickMobs(5)
	c.Settle()
	if _, py, _, ok := srv.MobPos(id); !ok || py != float64(top) {
		t.Fatalf("the shulker stands at y %v (alive %v), want %d on its pillar", py, ok, top)
	}
	srv.SetBlock(x, top-1, z, 0)
	moved := false
	for range 60 {
		srv.TickMobs(1)
		if mx, my, mz, ok := srv.MobPos(id); ok && (mx != float64(x)+0.5 || my != float64(top) || mz != float64(z)+0.5) {
			moved = true
			if math.Abs(mx-float64(x)-0.5) > 8 || math.Abs(my-float64(top)) > 8 || math.Abs(mz-float64(z)-0.5) > 8 {
				t.Errorf("the shulker landed at %v,%v,%v, more than eight blocks from its pillar", mx, my, mz)
			}
			break
		}
	}
	if !moved {
		t.Error("the shulker never left the cell whose block was broken")
	}
}
