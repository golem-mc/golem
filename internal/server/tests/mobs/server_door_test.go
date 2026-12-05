package mobs

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func doorSiege(t *testing.T, difficulty uint8, door string, breaksDoors bool, ticks uint64, observe func(id int32, data []byte) bool) (lowerGone bool) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig())
	srv.SetDifficulty(difficulty)
	c := connect()
	c.JoinAs("Besieged")
	srv.SetDayTime(18000)
	srv.SetSpawning(false)

	pos := srv.PlayerPosition("Besieged")
	px, py, pz := int32(math.Floor(pos.X)), int32(math.Floor(pos.Y)), int32(math.Floor(pos.Z))
	stone := registry.BlockStates["minecraft:stone"]
	for dx := int32(-2); dx <= 2; dx++ {
		for dz := int32(-2); dz <= 2; dz++ {
			if max(dx, -dx, dz, -dz) != 2 {
				continue
			}
			srv.SetBlock(px+dx, py, pz+dz, stone)
			srv.SetBlock(px+dx, py+1, pz+dz, stone)
		}
	}
	for half, y := range map[string]int32{"lower": py, "upper": py + 1} {
		srv.SetBlock(px+2, y, pz, servertest.BlockStateWith(t, door,
			"facing=west,half="+half+",hinge=left,open=false,powered=false"))
	}

	id := srv.SpawnMobSeeded("minecraft:zombie", pos.X+3.5, pos.Y, pos.Z, 4)
	c.ExpectMobSpawn(protocol.EntityTypeZombie)
	if breaksDoors {
		srv.MakeMobLeader(id)
	}
	servertest.HoldTicks(t, srv)
	c.Attack(id)
	c.PumpTicks(srv, ticks, func(id int32, data []byte) bool {
		if observe != nil {
			return observe(id, data)
		}
		return srv.BlockAt(px+2, py, pz) == 0
	})
	return srv.BlockAt(px+2, py, pz) == 0
}

func TestAZombieBreaksDownADoorOnHard(t *testing.T) {
	t.Parallel()
	if !doorSiege(t, 3, "minecraft:oak_door", true, 900, nil) {
		t.Error("the zombie left the wooden door standing on hard")
	}
}
