package movement

import (
	"fmt"
	"math"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func TestSandFallsAsAnEntityAndLands(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))

	sand, ok := registry.FindState("minecraft:sand", nil)
	if !ok {
		t.Fatal("the registry has no sand")
	}

	c.ChatCommand("setblock 5 70 3 sand")

	c.AwaitBlockState(5, 70, 3, sand)
	c.AwaitBlockState(5, 70, 3, 0)

	spawn := c.AwaitFallingSpawn()
	if spawn.X != 5.5 || spawn.Y != 70 || spawn.Z != 3.5 {
		t.Errorf("spawn at (%g, %g, %g), want (5.5, 70, 3.5)", spawn.X, spawn.Y, spawn.Z)
	}
	if spawn.Data != int32(sand) {
		t.Errorf("spawn data = %d, want %d (the sand block state)", spawn.Data, sand)
	}
	if spawn.Uuid == uuid.Nil {
		t.Error("spawn UUID is the zero UUID, want a real identity")
	}

	waitForBlock(t, srv, 5, 64, 3, func(s uint16) bool { return s == sand })
	if got := srv.BlockAt(5, 70, 3); got != 0 {
		t.Errorf("block the sand fell from = %d, want 0 (air)", got)
	}
	r := protocol.NewReader(c.ExpectWithinTicks(srv, 40, protocol.IDPlayAddTransientBlock))
	x, y, z := r.ReadPosition()
	state := r.ReadVarInt()
	if err := r.Err(); err != nil {
		t.Fatalf("add transient block: %v", err)
	}
	if x != 5 || y != 64 || z != 3 || state != int32(sand) {
		t.Errorf("add transient block = (%d, %d, %d) state %d, want (5, 64, 3) state %d", x, y, z, state, sand)
	}
	c.AwaitFallingRemoval(spawn.EntityID)
}

func TestFallingSandLandsOnATorchDropsAsAnItem(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))

	torch, ok := registry.FindState("minecraft:torch", nil)
	if !ok {
		t.Fatal("the registry has no torch")
	}

	c.ChatCommand("setblock 8 64 3 torch")
	c.AwaitBlockState(8, 64, 3, torch)
	c.ChatCommand("setblock 8 66 3 sand")
	c.AwaitBlockState(8, 66, 3, 0)

	item := c.AwaitSpawn(protocol.EntityTypeItem)
	if item.X != 8.5 || item.Z != 3.5 {
		t.Errorf("item at (%g, %g), want (8.5, 3.5)", item.X, item.Z)
	}
	waitForBlock(t, srv, 8, 64, 3, func(s uint16) bool { return s == torch })
	if got := srv.BlockAt(8, 65, 3); got != 0 {
		t.Errorf("block above the torch = %d, want 0 (air)", got)
	}
	if got := srv.BlockAt(8, 66, 3); got != 0 {
		t.Errorf("block the sand fell from = %d, want 0 (air)", got)
	}
}

func TestFallingBlockSurvivesARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	srv, c := servertest.Join(t, cfg, "Builder", servertest.OpsListing(t, "Builder"))

	c.ChatCommand("setblock 5 200 3 sand")
	c.AwaitFallingSpawn()

	srv.Shutdown()

	restarted := *cfg
	restartedSrv, reconnect := servertest.Start(t, &restarted)
	again := reconnect()
	again.Login("Builder")
	again.Configure()
	awake := again.JoinCaptureFalling("Builder")
	if awake.EntityID == 0 {
		awake = again.AwaitFallingSpawn()
	}
	if awake.X != 5.5 || awake.Z != 3.5 {
		t.Errorf("woken body at (%g, %g), want (5.5, 3.5)", awake.X, awake.Z)
	}

	again.AwaitFallingRemoval(awake.EntityID)
	sand, ok := registry.FindState("minecraft:sand", nil)
	if !ok {
		t.Fatal("the registry has no sand")
	}
	waitForBlock(t, restartedSrv, 5, 64, 3, func(s uint16) bool { return s == sand })
}

func TestTiedFallsDispatchInBookingOrderAfterARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, "Builder", servertest.OpsListing(t, "Builder"))
	servertest.FreezeUntilHeld(t, srv)

	for _, b := range []struct {
		x, y, z int
		block   string
	}{
		{9, 70, 3, "sand"}, {7, 64, 5, "scaffolding"}, {3, 70, 3, "sand"}, {5, 64, 5, "scaffolding"},
	} {
		c.ChatCommand(fmt.Sprintf("setblock %d %d %d %s", b.x, b.y, b.z, b.block))
		c.Settle()
	}
	srv.Shutdown()

	restarted := *cfg
	freeze := func(s *server.Server) { servertest.FreezeUntilHeld(t, s) }
	restartedSrv, again := servertest.Join(t, &restarted, "Builder", freeze)
	assertTiedFallOrder(t, restartedSrv, again)
}

func TestTiedFallsKeepBookingOrderWhenResavedBeforeTicking(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	freeze := func(s *server.Server) { servertest.FreezeUntilHeld(t, s) }
	ops := servertest.OpsListing(t, "Builder")
	srv, c := servertest.Join(t, cfg, "Builder", ops, freeze)
	c.ChatCommand("setblock 9 70 3 sand")
	c.Settle()
	srv.Shutdown()

	resaving := *cfg
	middle, c := servertest.Join(t, &resaving, "Builder", ops, freeze)
	c.ChatCommand("setblock 3 70 3 sand")
	c.Settle()
	middle.Shutdown()

	restarted := *cfg
	restartedSrv, again := servertest.Join(t, &restarted, "Builder", freeze)
	assertTiedFallOrder(t, restartedSrv, again)
}

func assertTiedFallOrder(t *testing.T, srv *server.Server, c *servertest.Client) {
	t.Helper()
	servertest.HoldTicks(t, srv)
	var xs []float64
	c.ReadTicks(srv, 3, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySpawnEntity {
			return false
		}
		if kind, e, _, _ := servertest.ReadSpawnEntity(t, data); kind == protocol.EntityTypeFallingBlock {
			xs = append(xs, e.X)
		}
		return len(xs) == 2
	})
	if len(xs) != 2 || xs[0] != 9.5 || xs[1] != 3.5 {
		t.Errorf("falls spawned at x = %v, want [9.5 3.5]", xs)
	}
}

func TestAFallingAnvilHurtsThePlayerUnderIt(t *testing.T) {
	t.Parallel()
	for _, block := range []string{"minecraft:anvil", "minecraft:chipped_anvil", "minecraft:damaged_anvil"} {
		t.Run(block, func(t *testing.T) {
			t.Parallel()

			srv, c, playerID := servertest.JoinAs(t, servertest.SurvivalTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))
			c.MoveToGround(0.5, 64, 0.5, true)
			c.Settle()
			servertest.HoldTicks(t, srv)

			c.ChatCommand("setblock 0 70 0 " + block)
			c.Settle()
			servertest.RunTicks(t, srv, 3)
			spawn := c.AwaitFallingSpawn()

			var (
				health   servertest.HealthReport
				hurtType int32
				cause    int32
				hurt     bool
				motion   []float64
			)
			found := c.ReadTicks(srv, 1200, func(id int32, data []byte) bool {
				c.T.Helper()
				switch id {
				case protocol.IDPlaySetHealth:
					health = servertest.ExpectHealthReport(c, data)
				case protocol.IDPlayDamageEvent:
					r := protocol.NewReader(data)
					if got := r.ReadVarInt(); got != playerID {
						c.T.Errorf("damage landed on entity %d, want the player's %d", got, playerID)
					}
					hurtType = r.ReadVarInt()
					cause = r.ReadVarInt()
					r.ReadVarInt() // the direct source, the falling body too
					r.ReadBool()   // the position, which only /damage sets
					hurt = true
				case protocol.IDPlaySetEntityMotion:
					r := protocol.NewReader(data)
					if r.ReadVarInt() != playerID {
						return false
					}
					vx, vy, vz := r.ReadLpVec3()
					motion = []float64{vx, vy, vz}
				}
				return hurt && motion != nil
			})
			if !found {
				t.Fatalf("no damage event and shove from the anvil's fall within %s", servertest.ExpectTimeout)
			}

			if want := registry.MustID("minecraft:damage_type", "minecraft:falling_anvil"); hurtType != want {
				t.Errorf("damage type = %d, want %d (falling_anvil)", hurtType, want)
			}
			if want := spawn.EntityID + 1; cause != want {
				t.Errorf("damage cause = %d, want the falling anvil's %d", cause, want)
			}
			if health.Health != 10 {
				t.Errorf("health after the anvil's fall = %v, want 10", health.Health)
			}
			if len(motion) != 3 || math.Abs(motion[1]-0.2752) > 0.01 ||
				math.Abs(math.Hypot(motion[0], motion[2])-0.2184) > 0.01 {
				t.Errorf("the shove = %v, want a random horizontal 0.2184 and upward 0.2752 after travel", motion)
			}
		})
	}
}

func TestAStalactiteFallsAndHurtsThePlayerUnderIt(t *testing.T) {
	t.Parallel()
	srv, c, playerID := servertest.JoinAs(t, servertest.SurvivalTestConfig(), "Builder", servertest.OpsListing(t, "Builder"))

	frustum, ok := registry.FindState("minecraft:pointed_dripstone", map[string]string{
		"vertical_direction": "down", "thickness": "frustum", "waterlogged": "false",
	})
	if !ok {
		t.Fatal("no pointed dripstone stalactite frustum")
	}
	tip, ok := registry.FindState("minecraft:pointed_dripstone", map[string]string{
		"vertical_direction": "down", "thickness": "tip", "waterlogged": "false",
	})
	if !ok {
		t.Fatal("no pointed dripstone stalactite tip")
	}

	c.ChatCommand("setblock 0 68 0 minecraft:stone")
	c.ChatCommand("setblock 0 67 0 minecraft:pointed_dripstone[vertical_direction=down,thickness=frustum]")
	c.ChatCommand("setblock 0 66 0 minecraft:pointed_dripstone[vertical_direction=down,thickness=tip]")

	c.ChatCommand("setblock 0 68 0 minecraft:air")

	popped := 0
	countItems := func(entityType int32) {
		if entityType == protocol.EntityTypeItem {
			popped++
		}
	}
	upper := c.AwaitFallingSpawnSeeing(countItems)
	lower := c.AwaitFallingSpawnSeeing(countItems)
	if upper.Data != int32(frustum) {
		t.Errorf("the upper body carries %d, want %d (the stalactite block)", upper.Data, frustum)
	}
	if lower.Data != int32(tip) {
		t.Errorf("the lower body carries %d, want %d (the stalactite tip)", lower.Data, tip)
	}
	if upper.Y != 67 || lower.Y != 66 {
		t.Errorf("the bodies hang at y %g and %g, want 67 and 66", upper.Y, lower.Y)
	}
	if popped != 0 {
		t.Errorf("%d items popped where the stalactite stood, want none", popped)
	}

	var (
		health   servertest.HealthReport
		hurtType int32
		cause    int32
		hurt     bool
		landed   bool
		itemSeen bool
	)
	spawnedItem := func(data []byte) bool {
		r := protocol.NewReader(data)
		r.ReadVarInt() // entity ID
		r.ReadUUID()
		return r.ReadVarInt() == protocol.EntityTypeItem
	}
	found := c.ReadTicks(srv, 1200, func(id int32, data []byte) bool {
		c.T.Helper()
		switch id {
		case protocol.IDPlaySetHealth:
			health = servertest.ExpectHealthReport(c, data)
		case protocol.IDPlayWorldEvent:
			if protocol.NewReader(data).ReadI32() == protocol.WorldEventDripstoneLand {
				landed = true
			}
		case protocol.IDPlaySpawnEntity:
			itemSeen = itemSeen || spawnedItem(data)
		case protocol.IDPlayDamageEvent:
			r := protocol.NewReader(data)
			if got := r.ReadVarInt(); got != playerID {
				c.T.Errorf("damage landed on entity %d, want the player's %d", got, playerID)
			}
			hurtType = r.ReadVarInt()
			cause = r.ReadVarInt()
			r.ReadVarInt() // the direct source, the falling body too
			r.ReadBool()   // the position, which only /damage sets
			hurt = true
		}
		return hurt && landed
	})
	if !found {
		t.Fatalf("no damage event and landing sound from the stalactite's fall within %s", servertest.ExpectTimeout)
	}

	if want := registry.MustID("minecraft:damage_type", "minecraft:falling_stalactite"); hurtType != want {
		t.Errorf("damage type = %d, want %d (falling_stalactite)", hurtType, want)
	}
	if want := lower.EntityID + 1; cause != want {
		t.Errorf("damage cause = %d, want the falling tip's %d", cause, want)
	}
	if health.Health != 14 {
		t.Errorf("health after the stalactite's fall = %v, want 14", health.Health)
	}

	if !itemSeen && !c.ReadTicks(srv, 1200, func(id int32, data []byte) bool {
		return id == protocol.IDPlaySpawnEntity && spawnedItem(data)
	}) {
		t.Errorf("no item came of the broken stalactite within %s", servertest.ExpectTimeout)
	}
}

func itoa(n int32) string { return strconv.Itoa(int(n)) }
