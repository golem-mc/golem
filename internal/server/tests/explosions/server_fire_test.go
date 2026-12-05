package explosions

import (
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

const fireSeed = 20260226

func fireConfig() *config.Config {
	cfg := servertest.BlockTestConfig()
	cfg.LevelSeed = "-12345"
	return cfg
}

func driveFire(t *testing.T, srv *server.Server, ticks int) {
	t.Helper()
	srv.StopTick()
	servertest.SeedPhysics(t, srv, fireSeed)
	srv.TickPhysics(ticks)
}

func setBlockCmd(t *testing.T, c *servertest.Client, x, y, z int32, block string) uint16 {
	t.Helper()
	c.ChatCommand("setblock " + strconv.FormatInt(int64(x), 10) + " " +
		strconv.FormatInt(int64(y), 10) + " " + strconv.FormatInt(int64(z), 10) + " " + block)
	state, ok := registry.FindState("minecraft:"+block, nil)
	if !ok {
		t.Fatalf("the registry has no minecraft:%s", block)
	}
	servertest.AwaitCommandFeedback(t, c, "commands.setblock.success",
		strconv.FormatInt(int64(x), 10), strconv.FormatInt(int64(y), 10), strconv.FormatInt(int64(z), 10))
	servertest.AwaitBlockUpdateSoon(t, c, x, y, z, state)
	return state
}

func fireAge(state uint16) int {
	name, props, ok := registry.BlockStateName(state)
	if !ok || name != "minecraft:fire" {
		return -1
	}
	age, err := strconv.Atoi(registry.ParseStateProps(props)["age"])
	if err != nil {
		return -1
	}
	return age
}

func giveFlint(t *testing.T, c *servertest.Client) {
	t.Helper()
	flintID, ok := registry.ItemID("minecraft:flint_and_steel")
	if !ok {
		t.Fatal("the item registry has no flint and steel")
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: flintID, Count: 1})
}

func TestFireBurnsOnTheServer(t *testing.T) {
	type cell struct {
		x, y, z int32
		block   string
	}
	for _, tc := range []struct {
		name  string
		cells []cell
		rain  bool
		ticks int
		check func(t *testing.T, srv *server.Server, c *servertest.Client, laid []uint16)
	}{
		{"planks burn away on the wire", []cell{{6, 64, 3, "oak_planks"}, {5, 64, 3, "fire"}}, false, 1600,
			func(t *testing.T, srv *server.Server, c *servertest.Client, laid []uint16) {
				if srv.BlockAt(6, 64, 3) == laid[0] {
					t.Fatal("the planks stood 1600 ticks of fire beside them and were not burnt away")
				}
				awaitBlockOtherThan(t, srv, c, 6, 64, 3, laid[0])
			}},
		{"fire on netherrack never burns out", []cell{{6, 63, 3, "netherrack"}, {6, 64, 3, "fire"}}, true, 2400,
			func(t *testing.T, srv *server.Server, c *servertest.Client, laid []uint16) {
				state := srv.BlockAt(6, 64, 3)
				if fireAge(state) != 15 {
					t.Fatalf("fire on netherrack after the run = %d, want fire aged to 15", fireAge(state))
				}
			}},
		{"rain puts fire out in the open", []cell{{6, 64, 3, "fire"}}, true, 1000,
			func(t *testing.T, srv *server.Server, c *servertest.Client, laid []uint16) {
				if got := srv.BlockAt(6, 64, 3); got != 0 {
					t.Fatalf("fire in the open rain = %d, want air", got)
				}
				awaitBlockOtherThan(t, srv, c, 6, 64, 3, laid[0])
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Arsonist", servertest.OpsListing(t, "Arsonist"))
			var laid []uint16
			for _, cl := range tc.cells {
				laid = append(laid, setBlockCmd(t, c, cl.x, cl.y, cl.z, cl.block))
			}
			if tc.rain {
				c.ChatCommand("weather rain 4000")
			}
			driveFire(t, srv, tc.ticks)
			tc.check(t, srv, c, laid)
		})
	}
}

func awaitBlockOtherThan(t *testing.T, srv *server.Server, c *servertest.Client, x, y, z int32, not uint16) {
	t.Helper()
	if c.ReadTicks(srv, 200, func(packetID int32, data []byte) bool {
		if packetID != protocol.IDPlayBlockUpdate {
			return false
		}
		r := protocol.NewReader(data)
		gx, gy, gz := r.ReadPosition()
		return gx == x && gy == y && gz == z && uint16(r.ReadVarInt()) != not
	}) {
		return
	}
	t.Fatalf("no block update for (%d, %d, %d) arrived carrying anything but %d",
		x, y, z, not)
}

func TestFlintAndSteelLightsSoulFire(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Necromancer", servertest.OpsListing(t, "Necromancer"))

	setBlockCmd(t, c, 3, 63, 3, "soul_sand")
	giveFlint(t, c)
	c.PlaceBlock(3, 63, 3, protocol.FaceTop)
	c.Settle()

	soul, ok := registry.FindState("minecraft:soul_fire", nil)
	if !ok {
		t.Fatal("the block registry has no soul fire")
	}
	if got := srv.BlockAt(3, 64, 3); got != soul {
		t.Errorf("the steel above soul sand lit %d, want the soul fire %d", got, soul)
	}
}

func TestFireSetDownInsideAFrameLightsThePortal(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Kindler", servertest.OpsListing(t, "Kindler"))

	_, portalX, _, _ := servertest.PortalStates(t)
	servertest.BuildFrame(t, srv)

	x, y, z := int32(servertest.PortalInnerX0), int32(servertest.PortalFloorY), int32(servertest.PortalInnerZ)
	xs, ys, zs := strconv.Itoa(int(x)), strconv.Itoa(int(y)), strconv.Itoa(int(z))
	c.ChatCommand("setblock " + xs + " " + ys + " " + zs + " fire")
	servertest.AwaitCommandFeedback(t, c, "commands.setblock.success", xs, ys, zs)
	servertest.AwaitBlockUpdateSoon(t, c, x, y, z, portalX)
	c.Settle()
	for _, cell := range servertest.FrameInterior() {
		if got := srv.BlockAt(cell[0], cell[1], cell[2]); got != portalX {
			t.Errorf("interior block at (%d, %d, %d) = %d, want the portal's %d",
				cell[0], cell[1], cell[2], got, portalX)
		}
	}
}

func TestFireLitBesidePlanksSpreadsOnTheLoop(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, fireConfig(), "Watchman", servertest.OpsListing(t, "Watchman"))

	planks := setBlockCmd(t, c, -3, 64, 3, "oak_planks")
	setBlockCmd(t, c, -1, 64, 3, "oak_planks")
	setBlockCmd(t, c, -2, 65, 3, "oak_planks")
	giveFlint(t, c)
	c.PlaceBlock(-2, 63, 3, protocol.FaceTop)
	c.Settle()

	if got := srv.BlockAt(-2, 64, 3); fireAge(got) < 0 {
		t.Fatalf("the steel lit %d, want fire", got)
	}

	servertest.HoldTicks(t, srv)
	servertest.UntilTicks(t, srv, 900, "the planks stood the whole wait and were not burnt away", func() bool {
		return srv.BlockAt(-3, 64, 3) != planks || srv.BlockAt(-1, 64, 3) != planks ||
			srv.BlockAt(-2, 65, 3) != planks
	})
}
