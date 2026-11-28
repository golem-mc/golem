package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

// TestATeleportedMobStackCrossesWhole: /tp into another dimension takes a
// ridden mob's whole rider stack along, in order, and leaves none behind.
// vanilla: Entity.teleportCrossDimension
func TestATeleportedMobStackCrossesWhole(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.HostileTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, 64, 0.5, true)
	srv.RunLine(`summon cow 4.5 64 4.5 {NoAI:1b,Passengers:[{id:"pig",NoAI:1b,Passengers:[{id:"chicken",NoAI:1b}]}]}`)
	c.ChatCommand("execute as @e[type=cow] in minecraft:the_nether run tp @s 0 100 0")
	servertest.UntilTicks(t, srv, 40, "the stack in the nether", func() bool { return len(srv.MobsInDimension(world.NetherName)) == 3 })
	if left := srv.MobsInDimension(world.DimensionName); len(left) != 0 {
		t.Errorf("mobs left in the overworld = %v, want none", left)
	}
	byKind := map[string]int32{}
	vehicle := map[string]int32{}
	for _, m := range srv.MobsInDimension(world.NetherName) {
		byKind[m.Kind] = m.ID
		vehicle[m.Kind] = m.Vehicle
	}
	if vehicle["minecraft:pig"] != byKind["minecraft:cow"] || vehicle["minecraft:chicken"] != byKind["minecraft:pig"] || vehicle["minecraft:cow"] != 0 {
		t.Errorf("stack in the nether = %v (ids %v), want chicken on pig on cow", vehicle, byKind)
	}
}

// TestATeleportedMountCarriesItsPlayerRider: a player on a horse or in a
// boat arrives in the other dimension still riding.
// vanilla: Entity.teleportCrossDimension
func TestATeleportedMountCarriesItsPlayerRider(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, summon, sel string }{
		{"horse", `summon horse 0.5 64 4.5 {Tame:1b,SaddleItem:{id:"saddle",count:1}}`, "horse"},
		{"boat", `summon oak_boat 0.5 64 4.5`, "oak_boat"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.HostileTestConfig(), "Rider", servertest.OpsListing(t, "Rider"))
			servertest.HoldTicks(t, srv)
			c.MoveToGround(0.5, 64, 0.5, true)
			srv.RunLine(tc.summon)
			srv.RunLine("ride Rider mount @e[type=" + tc.sel + ",limit=1]")
			srv.RunLine("execute as @e[type=" + tc.sel + "] in minecraft:the_nether run tp @s 8.5 100 0.5")
			servertest.UntilTicks(t, srv, 40, "the rider riding in the nether", func() bool {
				return srv.PlayerDimension("Rider") == world.NetherName && srv.PlayerRides("Rider")
			})
		})
	}
}
