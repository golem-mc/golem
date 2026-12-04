package mobs

import (
	"fmt"
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAMobCollidingOnEnteringOrLeavingALadderCellIsLiftedOnlyOnEntering(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)

	for _, line := range []string{
		"forceload add 8 8",
		"fill 6 -61 6 12 -61 12 minecraft:stone",
		"fill 6 -60 6 12 -55 12 minecraft:air",
		"fill 10 -60 8 10 -59 8 minecraft:stone",
		"setblock 9 -60 8 minecraft:ladder[facing=west]",
		"fill 10 -60 11 10 -59 11 minecraft:stone",
		"setblock 9 -60 11 minecraft:ladder[facing=west]",
		"fill 8 -60 12 9 -59 12 minecraft:stone",
	} {
		if out := srv.RunRconLine(line); len(out) != 1 {
			t.Fatalf("%s: %v", line, out)
		}
	}
	for _, c := range []struct {
		x, z, vx, vz float64
	}{{8.95, 8.5, 1, 0}, {9.1, 11.75, -1, 1}} {
		cmd := fmt.Sprintf(`summon minecraft:chicken %.2f -60 %.2f {PersistenceRequired:1b,Motion:[%.1fd,0d,%.1fd]}`, c.x, c.z, c.vx, c.vz)
		if out := srv.RunRconLine(cmd); len(out) != 1 || out[0].Translate != "commands.summon.success" {
			t.Fatalf("%s: %v", cmd, out)
		}
	}
	ids := map[string]int32{}
	for _, m := range srv.Mobs() {
		if m.Kind == "minecraft:chicken" {
			ids[fmt.Sprintf("%.2f", m.Z)] = m.ID
		}
	}
	enter, ok := ids["8.50"]
	if !ok {
		t.Fatal("the chicken entering the ladder was not summoned")
	}
	leave, ok := ids["11.75"]
	if !ok {
		t.Fatal("the chicken leaving the ladder was not summoned")
	}
	servertest.RunTicks(t, srv, 1)

	for _, m := range srv.Mobs() {
		if m.ID == leave {
			if math.Floor(m.X) != 8 {
				t.Errorf("the chicken leaving the ladder is at X %.3f, want cell 8", m.X)
			}
			_, _, vz, ok := srv.MobVelocity(leave)
			if !ok {
				t.Fatal("the chicken leaving the ladder is gone")
			}
			if math.Abs(vz) > 1e-9 {
				t.Errorf("the chicken leaving the ladder has Z velocity %.5f, want it clipped by the wall", vz)
			}
		}
	}

	for _, c := range []struct {
		name string
		id   int32
		want float64
	}{{"entering", enter, 0.1176}, {"leaving", leave, -0.04704}} {
		_, vy, _, ok := srv.MobVelocity(c.id)
		if !ok {
			t.Fatalf("the chicken %s the ladder is gone", c.name)
		}
		if math.Abs(vy-c.want) > 1e-4 {
			t.Errorf("the chicken %s the ladder has vertical velocity %.5f, want %.5f", c.name, vy, c.want)
		}
	}
}
