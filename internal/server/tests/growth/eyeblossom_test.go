package growth

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const eyeblossomTickSpeed = 50

func eyeblossomState(t *testing.T, name string) uint16 {
	t.Helper()
	state, ok := registry.FindState(name, nil)
	if !ok {
		t.Fatalf("the registry has no %s", name)
	}
	return state
}

func TestAnEyeblossomOpensAtNightAndClosesByDay(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	srv.StopTick()
	servertest.SeedPhysics(t, srv, servertest.SaplingSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), eyeblossomTickSpeed)

	servertest.SetFarmBlock(t, c, srv, 5, 63, 0, "minecraft:grass_block", nil)
	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:closed_eyeblossom", nil)

	srv.SetDayTime(14000)
	srv.TickRandomTicks(20000)
	servertest.ExpectBlockNamed(t, srv, 5, 64, 0, "minecraft:open_eyeblossom", nil)
	servertest.AwaitBlockUpdate(t, c, 5, 64, 0, eyeblossomState(t, "minecraft:open_eyeblossom"))

	srv.SetDayTime(2000)
	srv.TickRandomTicks(20000)
	servertest.ExpectBlockNamed(t, srv, 5, 64, 0, "minecraft:closed_eyeblossom", nil)
}
