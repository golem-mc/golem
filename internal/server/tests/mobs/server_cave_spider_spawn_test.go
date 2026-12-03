package mobs

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestCaveSpiderSkipsSpawnBonusAndHandedness(t *testing.T) {
	t.Parallel()
	const operator = "Observer"
	cfg := servertest.HostileTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, operator, servertest.OpsListing(t, operator),
		func(s *server.Server) { servertest.FreezeUntilHeld(t, s) })
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()

	for _, kind := range []struct {
		name string
		id   int32
	}{
		{"cave_spider", protocol.EntityTypeCaveSpider},
		{"spider", protocol.EntityTypeSpider},
	} {
		bonuses, leftHanded := 0, 0
		for range 40 {
			// A summon with explicit NBT skips spawn finalization.
			c.ChatCommand("summon " + kind.name + " 4.5 64 0.5")
			spawn := c.AwaitSpawn(kind.id)
			tag := entityCompound(t, c, spawn.Uuid.String())
			if strings.Contains(nbt.Stringify(tag["attributes"]), "minecraft:random_spawn_bonus") {
				bonuses++
			}
			if tag["LeftHanded"] == nbt.Byte(1) {
				leftHanded++
			}
		}
		switch kind.id {
		case protocol.EntityTypeCaveSpider:
			if bonuses != 0 || leftHanded != 0 {
				t.Errorf("of 40 cave spiders, %d had a spawn bonus and %d were left-handed, want zero for both", bonuses, leftHanded)
			}
		case protocol.EntityTypeSpider:
			if bonuses == 0 {
				t.Error("none of the 40 ordinary spiders had a spawn bonus")
			}
		}
	}
}
