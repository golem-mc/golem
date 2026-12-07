package redstone

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const tripZ = 6

func buildTripwire(t *testing.T, srv *server.Server, c *servertest.Client, x0, x1 int32) {
	t.Helper()
	buildTripwireAt(t, srv, c, x0, x1, 64)
}

func buildTripwireAt(t *testing.T, srv *server.Server, c *servertest.Client, x0, x1, y int32) {
	t.Helper()
	if x1-x0 < 2 || x1-x0 > 42 {
		t.Fatalf("hook span %d has no room for string", x1-x0)
	}
	servertest.Setblock(t, c, x0-1, y, tripZ, "redstone_lamp")
	servertest.Setblock(t, c, x1+1, y, tripZ, "redstone_lamp")
	for x := x0 + 1; x < x1; x++ {
		servertest.Setblock(t, c, int32(x), y, tripZ, "tripwire")
	}
	servertest.PlaceFrom(c, "minecraft:tripwire_hook", x0-2, tripZ, 0, x0-1, y, tripZ, protocol.FaceEast)
	servertest.PlaceFrom(c, "minecraft:tripwire_hook", x1+2, tripZ, 0, x1+1, y, tripZ, protocol.FaceWest)
	servertest.ExpectBlockNamed(t, srv, x0, y, tripZ, "minecraft:tripwire_hook", map[string]string{"facing": "east"})
	servertest.ExpectBlockNamed(t, srv, x1, y, tripZ, "minecraft:tripwire_hook", map[string]string{"facing": "west"})
}

func tripwireServer(t *testing.T) (*server.Server, *servertest.Client, *servertest.Client) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.OpsListing(t, "Actor"))
	actor := connect().Join("Actor")
	watcher := connect().Join("Watcher")
	servertest.HoldTicks(t, srv)
	return srv, actor, watcher
}

func expectPropsSettle(t *testing.T, srv *server.Server, x, y, z int32, name string, want map[string]string) {
	t.Helper()
	servertest.UntilTicks(t, srv, 200, "condition", func() bool {
		gotName, props := servertest.StateProps(srv.BlockAt(x, y, z))
		if gotName != name {
			return false
		}
		for k, v := range want {
			if props[k] != v {
				return false
			}
		}
		return true
	})
	servertest.ExpectBlockNamed(t, srv, x, y, z, name, want)
}

func TestTripwireHooksAttachThroughTheString(t *testing.T) {
	t.Parallel()
	srv, c, watcher := tripwireServer(t)
	const x0, x1 = 30, 71
	watcher.MoveToGround(float64(x0)+0.5, 64, tripZ+3.5, true)
	buildTripwire(t, srv, c, x0, x1)

	servertest.ExpectBlockNamed(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "true", "powered": "false",
	})
	servertest.ExpectBlockNamed(t, srv, x1, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "true", "powered": "false",
	})
	for _, x := range []int32{x0 + 1, x0 + 20, x1 - 1} {
		servertest.ExpectBlockNamed(t, srv, x, 64, tripZ, "minecraft:tripwire", map[string]string{
			"attached": "true", "powered": "false", "disarmed": "false",
		})
	}
	servertest.ExpectBlockNamed(t, srv, x0+1, 64, tripZ, "minecraft:tripwire", map[string]string{
		"west": "true", "east": "true", "north": "false", "south": "false",
	})
	servertest.ExpectBlockNamed(t, srv, x1-1, 64, tripZ, "minecraft:tripwire", map[string]string{
		"west": "true", "east": "true",
	})
	servertest.ExpectSoundEvent(t, watcher, "minecraft:block.tripwire.attach")
	servertest.ExpectBlockNamed(t, srv, x0-1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
	servertest.ExpectBlockNamed(t, srv, x1+1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
}

func TestCuttingTheStringWithShearsDisarmsIt(t *testing.T) {
	t.Parallel()
	srv, c, watcher := tripwireServer(t)
	const x0, x1 = 40, 52
	watcher.MoveToGround(float64(x0+6)+0.5, 64, tripZ+3.5, true)
	buildTripwire(t, srv, c, x0, x1)

	shears, ok := registry.ItemID("minecraft:shears")
	if !ok {
		t.Fatal("no item minecraft:shears")
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: shears, Count: 1})
	c.MoveToGround(float64(x0+5)+0.5, 64, tripZ+1.5, true)
	c.BreakBlock(x0+6, 64, tripZ)
	c.Settle()

	servertest.ExpectBlockNamed(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "false", "powered": "false",
	})
	servertest.ExpectBlockNamed(t, srv, x1, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "false", "powered": "false",
	})
	for _, x := range []int32{x0 + 2, x0 + 8} {
		servertest.ExpectBlockNamed(t, srv, x, 64, tripZ, "minecraft:tripwire", map[string]string{
			"attached": "false", "powered": "false",
		})
	}
	servertest.ExpectBlockNamed(t, srv, x0-1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
	servertest.ExpectBlockNamed(t, srv, x1+1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
	servertest.ExpectSoundEvent(t, watcher, "minecraft:block.tripwire.detach")

	servertest.AwaitTicks(t, srv, 30)
	servertest.ExpectBlockNamed(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{"powered": "false"})
	servertest.ExpectBlockNamed(t, srv, x0-1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
}

func TestBreakingTheStringFiresTheHooks(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	const x0, x1 = 40, 52
	buildTripwire(t, srv, c, x0, x1)
	servertest.ExpectBlockNamed(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "true", "powered": "false",
	})

	servertest.Setblock(t, c, x0+6, 64, tripZ, "air")
	expectPropsSettle(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "true", "powered": "true",
	})
	expectPropsSettle(t, srv, x1, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "true", "powered": "true",
	})
	expectPropsSettle(t, srv, x0-1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "true"})
	expectPropsSettle(t, srv, x1+1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "true"})
	servertest.ExpectSoundEvent(t, c, "minecraft:block.tripwire.click_on")

	expectPropsSettle(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "false", "powered": "false",
	})
	expectPropsSettle(t, srv, x1, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "false", "powered": "false",
	})
	expectPropsSettle(t, srv, x0+3, 64, tripZ, "minecraft:tripwire", map[string]string{
		"attached": "false", "powered": "false",
	})
	expectPropsSettle(t, srv, x0-1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
	expectPropsSettle(t, srv, x1+1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
	servertest.ExpectSoundEvent(t, c, "minecraft:block.tripwire.click_off")
}

func TestAnOverlongTripwireDoesNotAttach(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	const x0, x1 = 30, 72 // 41 strings between: the span is one too wide
	buildTripwire(t, srv, c, x0, x1)

	for _, x := range []int32{x0 + 1, x0 + 20, x1 - 1} {
		servertest.ExpectBlockNamed(t, srv, x, 64, tripZ, "minecraft:tripwire", map[string]string{
			"attached": "false", "powered": "false",
		})
	}
	c.MoveToGround(float64(x0+20)+0.5, 64, tripZ+0.5, true)
	servertest.AwaitTicks(t, srv, 25)
	servertest.ExpectBlockNamed(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{"powered": "false"})
	servertest.ExpectBlockNamed(t, srv, x1, 64, tripZ, "minecraft:tripwire_hook", map[string]string{"powered": "false"})
	servertest.ExpectBlockNamed(t, srv, x0-1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
	servertest.ExpectBlockNamed(t, srv, x1+1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
}

func TestBreakingAHookDetachesThePartner(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	const x0, x1 = 40, 52
	buildTripwire(t, srv, c, x0, x1)
	servertest.ExpectBlockNamed(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "true", "powered": "false",
	})

	servertest.Setblock(t, c, x1, 64, tripZ, "air")
	expectPropsSettle(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
		"attached": "false", "powered": "false",
	})
	for _, x := range []int32{x0 + 1, x0 + 6, x1 - 1} {
		servertest.ExpectBlockNamed(t, srv, x, 64, tripZ, "minecraft:tripwire", map[string]string{
			"attached": "true", "powered": "false",
		})
	}
	servertest.ExpectBlockNamed(t, srv, x0-1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
	servertest.ExpectBlockNamed(t, srv, x1+1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "false"})
}

func TestAnAttachedLineFiresItsHooks(t *testing.T) {
	t.Parallel()
	const x0, x1 = 40, 52
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, srv *server.Server, c *servertest.Client)
	}{
		{"standing on the string powers both hooks and their lamps", func(t *testing.T, srv *server.Server, c *servertest.Client) {
			c.MoveToGround(float64(x0+6)+0.5, 64, tripZ+0.5, true)
			expectPropsSettle(t, srv, x0+6, 64, tripZ, "minecraft:tripwire", map[string]string{"powered": "true"})
			expectPropsSettle(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{"powered": "true"})
			expectPropsSettle(t, srv, x1, 64, tripZ, "minecraft:tripwire_hook", map[string]string{"powered": "true"})
			expectPropsSettle(t, srv, x0-1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "true"})
			expectPropsSettle(t, srv, x1+1, 64, tripZ, "minecraft:redstone_lamp", map[string]string{"lit": "true"})
			servertest.ExpectSoundEvent(t, c, "minecraft:block.tripwire.click_on")
		}},
		{"a piston destroying the string fires the hooks", func(t *testing.T, srv *server.Server, c *servertest.Client) {
			servertest.Setblock(t, c, x0+6, 64, tripZ+1, "piston[facing=north]")
			servertest.Setblock(t, c, x0+6, 64, tripZ+2, "redstone_block")

			expectPropsSettle(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
				"attached": "true", "powered": "true",
			})
			expectPropsSettle(t, srv, x1, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
				"attached": "true", "powered": "true",
			})
			servertest.ExpectSoundEvent(t, c, "minecraft:block.tripwire.click_on")

			expectPropsSettle(t, srv, x0, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
				"attached": "false", "powered": "false",
			})
			expectPropsSettle(t, srv, x1, 64, tripZ, "minecraft:tripwire_hook", map[string]string{
				"attached": "false", "powered": "false",
			})
			servertest.ExpectSoundEvent(t, c, "minecraft:block.tripwire.click_off")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.AttachActor(t)
			buildTripwire(t, srv, c, x0, x1)
			tc.run(t, srv, c)
		})
	}
}

func TestSetblockTripwireConnectsAlongZ(t *testing.T) {
	srv, _, _ := tripwireServer(t)
	for _, line := range []struct {
		command, reply string
	}{
		{"setblock 10 64 3 minecraft:tripwire_hook[facing=south]", "commands.setblock.success"},
		{"setblock 10 64 4 minecraft:tripwire", "commands.setblock.success"},
		{"setblock 4 64 3 minecraft:tripwire", "commands.setblock.success"},
		{"setblock 4 64 3 minecraft:tripwire", "commands.setblock.failed"},
	} {
		out := srv.RunRconLine(line.command)
		if len(out) != 1 || (out[0].Translate != line.reply && (len(out[0].Extra) != 1 || out[0].Extra[0].Translate != line.reply)) {
			t.Fatalf("%s: %v, want %s", line.command, out, line.reply)
		}
	}
	servertest.ExpectBlockNamed(t, srv, 10, 64, 4, "minecraft:tripwire", map[string]string{"north": "true"})
	servertest.ExpectBlockNamed(t, srv, 4, 64, 3, "minecraft:tripwire", map[string]string{"north": "false", "south": "false", "east": "false", "west": "false"})
}
