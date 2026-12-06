package mobs

import (
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestASwimmingDrownedIsNotPushedByACurrent(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.HostileTestConfig())
	srv.SetDayTime(18000)
	c := connect().Join("Prey")
	c.MoveToGround(0.5, 64, -10.5, true)
	c.Settle()

	stone := servertest.MustState(t, "minecraft:stone", nil)
	for x := int32(-2); x <= 2; x++ {
		for z := int32(-14); z <= 4; z++ {
			srv.SetBlock(x, 63, z, stone)
		}
	}
	for z := int32(-9); z <= 4; z++ {
		level := min(z+9, 7)
		for y := int32(64); y <= 65; y++ {
			srv.SetBlock(0, y, z, servertest.MustState(t, "minecraft:water", map[string]string{"level": strconv.Itoa(int(level))}))
		}
		srv.SetBlock(0, 66, z, servertest.MustState(t, "minecraft:water", map[string]string{"level": "0"}))
	}
	for x := int32(-1); x <= 1; x++ {
		for z := int32(-12); z <= -10; z++ {
			for y := int32(64); y <= 65; y++ {
				srv.SetBlock(x, y, z, servertest.MustState(t, "minecraft:water", map[string]string{"level": "0"}))
			}
		}
	}

	id := srv.SpawnMobTagged("minecraft:drowned", 0.5, 64, -3.5, nbt.Compound{"IsBaby": nbt.Byte(0)})
	c.ExpectMobSpawn(protocol.EntityTypeDrowned)
	servertest.HoldTicks(t, srv)
	servertest.RunTicks(t, srv, 12)
	_, _, z, _ := srv.MobPos(id)
	if z > -3.5 {
		t.Fatalf("the swimming drowned drifted downstream with the current to z=%.2f", z)
	}
}
