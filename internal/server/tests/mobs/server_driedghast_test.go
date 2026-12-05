package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const driedGhastSeed = int64(23)

const (
	driedGhastTickets = 4096

	driedGhastPasses = 12
	driedGhastHops   = 10

	driedGhastDelay = 5000
)

func driedGhastHop(srv *server.Server) {
	srv.TickRandomTicks(driedGhastPasses)
	srv.TickPhysics(driedGhastDelay + driedGhastPasses)
}

func driedGhastState(t *testing.T, srv *server.Server, x, y, z int32) map[string]string {
	t.Helper()
	name, props, ok := registry.BlockStateName(srv.BlockAt(x, y, z))
	if !ok || name != "minecraft:dried_ghast" {
		t.Fatalf("the block at %d, %d, %d is not a dried ghast", x, y, z)
	}
	return registry.ParseStateProps(props)
}

func awaitDriedGhastHydration(t *testing.T, srv *server.Server, x, y, z int32, want int) map[string]string {
	t.Helper()
	for range driedGhastHops {
		driedGhastHop(srv)
		props := driedGhastState(t, srv, x, y, z)
		if hydration, err := strconv.Atoi(props["hydration"]); err == nil && hydration == want {
			return props
		}
	}
	t.Fatalf("the dried ghast never reached hydration %d in %d hops", want, driedGhastHops)
	return nil
}

func TestADriedGhastHydratesAndHatchesAGhastling(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()
	servertest.SeedPhysics(t, srv, driedGhastSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), driedGhastTickets)

	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:dried_ghast",
		map[string]string{"facing": "north", "hydration": "0", "waterlogged": "true"})

	for want := 1; want <= 3; want++ {
		props := awaitDriedGhastHydration(t, srv, 5, 64, 0, want)
		if props["waterlogged"] != "true" || props["facing"] != "north" {
			t.Errorf("the hydrated block = %v, want the north-facing waterlogged one it climbed from", props)
		}
		if pitch := servertest.AwaitSoundPitch(t, c, "minecraft:block.dried_ghast.transition"); pitch != 1.0 {
			t.Errorf("the hydration step played at pitch %v, want vanilla's 1.0", pitch)
		}
	}

	water := servertest.CropsStateOf(t, "minecraft:water", map[string]string{"level": "0"})
	for range driedGhastHops {
		if got := srv.BlockAt(5, 64, 0); got == water {
			break
		}
		driedGhastHop(srv)
	}
	if got := srv.BlockAt(5, 64, 0); got != water {
		t.Fatalf("the fully hydrated block never spent itself in %d hops", driedGhastHops)
	}
	ghastling := c.ExpectMobSpawn(protocol.EntityTypeHappyGhast)
	if !ghastling.HasBaby {
		t.Error("the hatched happy ghast is not a ghastling (its baby flag is unset)")
	}
	if ghastling.X != 5.5 || ghastling.Y != 64 || ghastling.Z != 0.5 {
		t.Errorf("the ghastling arrived at (%v, %v, %v), want the spent cell's bottom centre (5.5, 64, 0.5)",
			ghastling.X, ghastling.Y, ghastling.Z)
	}
	id, pitch := awaitEntitySound(t, c, "minecraft:entity.ghastling.spawn")
	if id != ghastling.EntityID {
		t.Errorf("the arrival sound names entity %d, want the ghastling %d", id, ghastling.EntityID)
	}
	if pitch != 1.0 {
		t.Errorf("the ghastling's arrival played at pitch %v, want vanilla's 1.0", pitch)
	}
	mobs := srv.Mobs()
	if len(mobs) != 1 {
		t.Fatalf("mobs in the world = %d, want the one ghastling", len(mobs))
	}
	m := mobs[0]
	if m.Kind != "minecraft:happy_ghast" || !m.Baby || m.Age != entity.BabyAgeStart {
		t.Errorf("the hatch = kind %s, baby %t, age %d, want a newborn happy ghast", m.Kind, m.Baby, m.Age)
	}
	if m.X != 5.5 || m.Y != 64 || m.Z != 0.5 {
		t.Errorf("the ghastling stands at (%v, %v, %v), want (5.5, 64, 0.5)", m.X, m.Y, m.Z)
	}
	if m.Yaw != 180 || m.HeadYaw != 180 {
		t.Errorf("the ghastling faces yaw %v, head %v, want the north the block carried (180)", m.Yaw, m.HeadYaw)
	}
}

func TestADriedGhastDriesWithoutWater(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Camper", servertest.OpsListing(t, "Camper"))

	srv.StopTick()
	servertest.SeedPhysics(t, srv, driedGhastSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), driedGhastTickets)

	servertest.SetFarmBlock(t, c, srv, 5, 64, 0, "minecraft:dried_ghast",
		map[string]string{"facing": "east", "hydration": "3", "waterlogged": "false"})
	servertest.SetFarmBlock(t, c, srv, 6, 64, 0, "minecraft:dried_ghast",
		map[string]string{"facing": "west", "hydration": "0", "waterlogged": "false"})

	props := awaitDriedGhastHydration(t, srv, 5, 64, 0, 2)
	if props["waterlogged"] != "false" || props["facing"] != "east" {
		t.Errorf("the dried block = %v, want the east-facing dry one it dried from", props)
	}
	for _, want := range []int{1, 0} {
		props := awaitDriedGhastHydration(t, srv, 5, 64, 0, want)
		if props["waterlogged"] != "false" || props["facing"] != "east" {
			t.Errorf("the block dried to hydration %d = %v, want the east-facing dry one", want, props)
		}
	}
	bottom := driedGhastState(t, srv, 6, 64, 0)
	if bottom["hydration"] != "0" || bottom["waterlogged"] != "false" || bottom["facing"] != "west" {
		t.Errorf("the dry unhydrated block = %v, want the west-facing newborn left standing", bottom)
	}
}

func awaitEntitySound(t *testing.T, c *servertest.Client, want string) (int32, float32) {
	t.Helper()
	for id, data := range c.Stream() {
		if id != protocol.IDPlayEntitySoundEffect {
			continue
		}
		r := protocol.NewReader(data)
		wire := r.ReadVarInt()
		name := ""
		if wire > 0 && int(wire) <= len(registry.SoundEvents) {
			name = registry.SoundEvents[wire-1]
		}
		r.ReadVarInt() // category
		entityID := r.ReadVarInt()
		r.ReadF32() // volume
		pitch := r.ReadF32()
		if r.Err() != nil {
			t.Fatalf("the %s entity sound did not read back: %v", want, r.Err())
		}
		if name == want {
			return entityID, pitch
		}
	}
	t.Fatalf("no %s entity sound", want)
	return 0, 0
}
