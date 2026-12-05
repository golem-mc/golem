package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"testing"
)

func TestABuriedMobSuffocates(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())
	srv.StopTick()
	t.Cleanup(srv.HoldChunk(10, 60))

	c := connect().Join("Waller")

	chickenID := srv.SpawnMob("minecraft:chicken", 10.5, 64, 60.5)
	srv.SetMobNoAI(chickenID)
	c.Settle()

	stone := servertest.BlockState(t, "minecraft:stone")
	ring := [][3]int32{
		{10, 64, 60}, {9, 64, 60}, {11, 64, 60}, {10, 64, 59}, {10, 64, 61},
	}
	for _, pos := range ring {
		if !srv.SetBlock(pos[0], pos[1], pos[2], stone) {
			t.Fatalf("the wall's chunk was not loaded for (%d, %d, %d)", pos[0], pos[1], pos[2])
		}
	}

	srv.TickMobs(1)
	c.ExpectBodyDamage(chickenID, "minecraft:in_wall")

	srv.TickMobs(9)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived inside the hurt cooldown, want none", n)
	}

	srv.TickMobs(1)
	c.ExpectBodyDamage(chickenID, "minecraft:in_wall")

	for _, pos := range ring {
		if !srv.SetBlock(pos[0], pos[1], pos[2], 0) {
			t.Fatalf("the wall's chunk was not loaded for (%d, %d, %d)", pos[0], pos[1], pos[2])
		}
	}
	srv.TickMobs(20)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d damage events arrived with the wall gone, want none", n)
	}
}

func TestABuriedMobSuffocatesInARetractedPiston(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.SurvivalTestConfig())
	srv.StopTick()
	t.Cleanup(srv.HoldChunk(13, 60))

	c := connect().Join("Pistonne")

	retracted := srv.SpawnMob("minecraft:chicken", 10.5, 64, 60.5)
	srv.SpawnMob("minecraft:chicken", 13.5, 64, 60.5)
	c.Settle()

	stone := servertest.BlockState(t, "minecraft:stone")
	for _, pos := range [][3]int32{
		{9, 64, 60}, {11, 64, 60}, {10, 64, 59}, {10, 64, 61},
		{12, 64, 60}, {14, 64, 60}, {13, 64, 59}, {13, 64, 61},
	} {
		if !srv.SetBlock(pos[0], pos[1], pos[2], stone) {
			t.Fatalf("the seal's ring at (%d, %d, %d) met no loaded chunk", pos[0], pos[1], pos[2])
		}
	}
	if !srv.SetBlock(10, 64, 60, servertest.BlockStateWith(t, "minecraft:piston", "extended=false,facing=up")) {
		t.Fatal("the retracted piston's cell met no loaded chunk")
	}
	if !srv.SetBlock(13, 64, 60, servertest.BlockStateWith(t, "minecraft:piston", "extended=true,facing=up")) {
		t.Fatal("the extended piston's cell met no loaded chunk")
	}

	srv.TickMobs(1)
	c.ExpectBodyDamage(retracted, "minecraft:in_wall")
	if !srv.SetBlock(10, 64, 60, 0) {
		t.Fatal("the retracted piston's cell met no loaded chunk")
	}
	srv.TickMobs(24)
	if n := servertest.DrainDamage(c); n != 0 {
		t.Errorf("%d in_wall bites arrived, want none from the extended piston over 24 ticks", n)
	}
}
