package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	server "github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const ghastPlayer = "Ghastly"

func ghastWorld(t *testing.T, dist float64) (*server.Server, *servertest.Client, int32) {
	t.Helper()
	return ghastWorldAt(t, dist, 0)
}

func ghastWorldAt(t *testing.T, dist, rise float64) (*server.Server, *servertest.Client, int32) {
	t.Helper()
	srv, c, _ := servertest.JoinAs(t, servertest.HostileTestConfig(), ghastPlayer)
	c.Settle()
	srv.StopTick()
	srv.SetSpawning(false)
	srv.SetDifficulty(2)
	srv.SetGameRule("mob_griefing", false)
	pos := srv.PlayerPosition(ghastPlayer)
	id := srv.SpawnMob("minecraft:ghast", pos.X+dist, pos.Y+rise, pos.Z)
	srv.TickMobs(1)
	typeID, _ := registry.EntityTypeID("minecraft:ghast")
	if got := c.ExpectMobSpawn(typeID); got.EntityID != id {
		t.Fatalf("the spawn packet names entity %d, want %d", got.EntityID, id)
	}
	return srv, c, id
}

type ghastFlight struct {
	fireballs  []int32 // the entity ID of each large fireball, in order
	firedAt    []int   // the tick of each
	chargingAt int     // the first tick the charging flag was told, -1 for none
	clearedAt  int     // the tick it was told cleared after that, -1 for none
	meta       servertest.SpawnedMob
}

func (f *ghastFlight) run(t *testing.T, srv *server.Server, c *servertest.Client, id int32, limit int, stop func(tick int) bool) {
	t.Helper()
	typeID, _ := registry.EntityTypeID("minecraft:ghast")
	f.meta = servertest.SpawnedMob{EntityID: id, TypeID: typeID}
	f.chargingAt, f.clearedAt = -1, -1
	for tick := range limit {
		srv.TickMobs(1)
		servertest.DriveTargetTicks(srv, 1)
		c.SettleAndCollect(func(pid int32, data []byte) {
			switch pid {
			case protocol.IDPlaySpawnEntity:
				r := protocol.NewReader(data)
				eid := r.ReadVarInt()
				r.ReadUUID()
				if r.ReadVarInt() == int32(protocol.EntityTypeFireball) {
					f.fireballs = append(f.fireballs, eid)
					f.firedAt = append(f.firedAt, tick)
				}
			case protocol.IDPlayEntityMetadata:
				if protocol.NewReader(data).ReadVarInt() != id {
					return
				}
				c.ReadMobMetadataInto(&f.meta, data)
				if f.meta.GhastCharging && f.chargingAt < 0 {
					f.chargingAt = tick
				}
				if !f.meta.GhastCharging && f.chargingAt >= 0 && f.clearedAt < 0 {
					f.clearedAt = tick
				}
			}
		})
		if stop != nil && stop(tick) {
			return
		}
	}
}

func TestAGhastChargesThenShootsALargeFireballEverySixtyTicks(t *testing.T) {
	t.Parallel()
	srv, c, id := ghastWorld(t, 12)
	var f ghastFlight
	f.run(t, srv, c, id, 200, func(int) bool { return len(f.fireballs) >= 2 })
	if len(f.fireballs) < 2 {
		t.Fatalf("%d large fireballs in 200 ticks, want two", len(f.fireballs))
	}
	if gap := f.firedAt[1] - f.firedAt[0]; gap != 60 {
		t.Errorf("fireballs at ticks %v, want 60 apart", f.firedAt)
	}
	if f.chargingAt < 0 || f.firedAt[0]-f.chargingAt < 8 || f.firedAt[0]-f.chargingAt > 10 {
		t.Errorf("charging told at %d, first fireball at %d, want the flag 9 ticks ahead", f.chargingAt, f.firedAt[0])
	}
	if f.clearedAt != f.firedAt[0] {
		t.Errorf("charging cleared at %d, want the tick of the launch %d", f.clearedAt, f.firedAt[0])
	}
}

func TestAGhastFireballExplodesOnThePlayer(t *testing.T) {
	t.Parallel()
	srv, c, id := ghastWorld(t, 12)
	var f ghastFlight
	f.run(t, srv, c, id, 400, func(int) bool { return srv.PlayerHealth(ghastPlayer) < 20 })
	if srv.PlayerHealth(ghastPlayer) >= 20 {
		t.Fatalf("the player was never hurt in 400 ticks; %d fireballs", len(f.fireballs))
	}
}
