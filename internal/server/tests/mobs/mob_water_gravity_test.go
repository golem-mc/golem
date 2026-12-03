package mobs

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestMobSinksInStillWaterWithReducedGravity(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	srv.RunLine("fill 0 64 0 12 70 4 glass")
	srv.RunLine("fill 1 65 1 11 69 3 water")

	for _, tc := range []struct {
		name   string
		summon string
		setup  string
		sinks  bool
	}{
		{"gravity attribute", `2.5 66.5 2.5 {Tags:["low_gravity"]}`, "attribute @e[tag=low_gravity,limit=1] minecraft:gravity base set 0.01", true},
		{"slow falling", `6.5 66.5 2.5 {Tags:["slow_falling"]}`, "effect give @e[tag=slow_falling,limit=1] minecraft:slow_falling 30", true},
		{"no gravity", `10.5 66.5 2.5 {NoGravity:1b}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv.RunLine("summon minecraft:iron_golem " + tc.summon)
			id := c.AwaitSpawn(protocol.EntityTypeIronGolem).EntityID
			if tc.setup != "" {
				srv.RunLine(tc.setup)
			}

			// vanilla: LivingEntity.travelInWater, getFluidFallingAdjustedMovement
			wantVelocities := [4]float64{}
			if tc.sinks {
				wantVelocities = [4]float64{-0.003, -0.003025, -0.003045, -0.003061}
			}
			wantY := 66.5
			for i, wantVY := range wantVelocities {
				servertest.RunTicks(t, srv, 1)
				_, vy, _, ok := srv.MobVelocity(id)
				if !ok {
					t.Fatal("iron golem disappeared")
				}
				if math.Abs(vy-wantVY) > 1e-9 {
					t.Errorf("tick %d: vertical velocity = %.12g, want %.12g", i+1, vy, wantVY)
				}
				_, y, _, _ := srv.MobPos(id)
				if math.Abs(y-wantY) > 1e-9 {
					t.Errorf("tick %d: Y = %.12g, want %.12g", i+1, y, wantY)
				}
				wantY += wantVY
			}
		})
	}
}
