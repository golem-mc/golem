package blocks

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func creakingHeartState(t *testing.T, stateName string) uint16 {
	t.Helper()
	state, ok := registry.FindState("minecraft:creaking_heart",
		map[string]string{"axis": "y", "creaking_heart_state": stateName})
	if !ok {
		t.Fatalf("the registry has no creaking heart %s", stateName)
	}
	return state
}

func creakingHeartStateAt(srv *server.Server, x, y, z int32) string {
	_, props := servertest.StateProps(srv.BlockAt(x, y, z))
	return props["creaking_heart_state"]
}

func TestACreakingHeartTurnsDormantByDayAndAwakeAtNight(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)

	servertest.Setblock(t, c, 6, 64, 6, "pale_oak_log")
	servertest.Setblock(t, c, 6, 66, 6, "pale_oak_log")
	servertest.Setblock(t, c, 6, 65, 6, "minecraft:creaking_heart[axis=y,creaking_heart_state=awake]")

	servertest.WaitForTicks(t, srv, 40, func() bool { return creakingHeartStateAt(srv, 6, 65, 6) == "dormant" },
		"the awake heart never went dormant by day")
	servertest.AwaitBlockUpdate(t, c, 6, 65, 6, creakingHeartState(t, "dormant"))
	servertest.ExpectBlockNamed(t, srv, 6, 65, 6, "minecraft:creaking_heart",
		map[string]string{"axis": "y", "creaking_heart_state": "dormant"})

	srv.SetDayTime(18000)
	servertest.WaitForTicks(t, srv, 40, func() bool { return creakingHeartStateAt(srv, 6, 65, 6) == "awake" },
		"the dormant heart never woke at midnight")
	servertest.ExpectBlockNamed(t, srv, 6, 65, 6, "minecraft:creaking_heart",
		map[string]string{"axis": "y", "creaking_heart_state": "awake"})
}

func TestACreakingHeartGoesUprootedOnceItsLogsAreGone(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	srv.SetGameRule(world.RuleSpawnMonsters.String(), false)

	srv.SetDayTime(18000)
	servertest.Setblock(t, c, 7, 64, 6, "pale_oak_log")
	servertest.Setblock(t, c, 7, 66, 6, "pale_oak_log")
	servertest.Setblock(t, c, 7, 65, 6, "minecraft:creaking_heart[axis=y,creaking_heart_state=awake]")
	servertest.Setblock(t, c, 11, 64, 3, "pale_oak_log")
	servertest.Setblock(t, c, 11, 66, 3, "pale_oak_log[axis=z]")
	servertest.Setblock(t, c, 11, 65, 3, "minecraft:creaking_heart[axis=y,creaking_heart_state=awake]")

	c.MoveToGround(5.5, 64, 5.5, true)
	c.Settle()
	c.BreakBlock(7, 66, 6)
	servertest.WaitForTicks(t, srv, 40, func() bool { return creakingHeartStateAt(srv, 7, 65, 6) == "uprooted" },
		"the heart never went uprooted once the log above it was broken")

	servertest.WaitForTicks(t, srv, 40, func() bool { return creakingHeartStateAt(srv, 11, 65, 3) == "uprooted" },
		"the heart never went uprooted beside a log crosswise to its axis")

	srv.SetDayTime(6000)
	servertest.AwaitTicks(t, srv, 60)
	servertest.ExpectBlockNamed(t, srv, 7, 65, 6, "minecraft:creaking_heart",
		map[string]string{"creaking_heart_state": "uprooted"})
	servertest.ExpectBlockNamed(t, srv, 11, 65, 3, "minecraft:creaking_heart",
		map[string]string{"creaking_heart_state": "uprooted"})
}

func TestACreakingHeartTakesRootAgainOnceItsLogsComeBack(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	srv.SetDayTime(6000)

	servertest.Setblock(t, c, 6, 65, 6, "minecraft:creaking_heart[axis=y,creaking_heart_state=uprooted]")
	servertest.Setblock(t, c, 10, 65, 6, "minecraft:creaking_heart[axis=x,creaking_heart_state=uprooted]")
	servertest.Setblock(t, c, 14, 65, 6, "minecraft:creaking_heart[axis=z,creaking_heart_state=uprooted]")

	servertest.Setblock(t, c, 6, 64, 6, "pale_oak_log")
	servertest.Setblock(t, c, 6, 66, 6, "pale_oak_log")
	servertest.Setblock(t, c, 9, 65, 6, "pale_oak_log[axis=x]")
	servertest.Setblock(t, c, 11, 65, 6, "pale_oak_log[axis=x]")
	servertest.Setblock(t, c, 14, 65, 5, "pale_oak_log[axis=z]")
	servertest.Setblock(t, c, 14, 65, 7, "pale_oak_log[axis=z]")

	for _, p := range [][3]int32{{6, 65, 6}, {10, 65, 6}, {14, 65, 6}} {
		x, y, z := p[0], p[1], p[2]
		servertest.WaitForTicks(t, srv, 40, func() bool { return creakingHeartStateAt(srv, x, y, z) == "dormant" },
			"the uprooted heart never took root once both its logs were back")
		servertest.ExpectBlockNamed(t, srv, x, y, z, "minecraft:creaking_heart",
			map[string]string{"creaking_heart_state": "dormant"})
	}

	servertest.Setblock(t, c, 6, 66, 6, "air")
	servertest.WaitForTicks(t, srv, 40, func() bool { return creakingHeartStateAt(srv, 6, 65, 6) == "uprooted" },
		"the heart never uprooted once its log was taken away")
	servertest.Setblock(t, c, 6, 66, 6, "pale_oak_log")
	servertest.WaitForTicks(t, srv, 40, func() bool { return creakingHeartStateAt(srv, 6, 65, 6) == "dormant" },
		"the heart never took root again once its log was replaced")
}
