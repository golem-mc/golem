package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestShulkerSnapsToBlockCentre(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.HostileTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	ids := map[string]int32{}
	summon := func(tag, pos string) {
		known := map[int32]bool{}
		for _, id := range srv.MobIDsOfKind("minecraft:shulker") {
			known[id] = true
		}
		srv.RunLine(`summon shulker ` + pos + ` {Tags:[` + tag + `],NoAI:1b}`)
		for _, id := range srv.MobIDsOfKind("minecraft:shulker") {
			if !known[id] {
				ids[tag] = id
			}
		}
	}
	summon("s1", "0.25 100 4.75")
	summon("s2", "2.5 100 4.5")
	summon("s3", "4.5 100 4.5")
	summon("s4", "6.5 101 4.5")
	servertest.RunTicks(t, srv, 2)
	srv.RunLine(`tp @e[tag=s2] 2.3 100.2 4.9`)
	srv.RunLine(`execute as @e[tag=s3] at @s run tp ~0.1 ~ ~`)
	srv.RunLine(`data merge entity @e[tag=s4] {Pos:[6.25d,101.0d,4.75d],Motion:[0.2d,0.1d,0.0d]}`)
	servertest.RunTicks(t, srv, 2)
	for _, tc := range []struct {
		tag     string
		x, y, z float64
	}{
		{"s1", 0.5, 100, 4.5},
		{"s2", 2.5, 100, 4.5},
		{"s3", 4.5, 100, 4.5},
		{"s4", 6.5, 101, 4.5},
	} {
		id := ids[tc.tag]
		x, y, z, _ := srv.MobPos(id)
		if x != tc.x || y != tc.y || z != tc.z {
			t.Errorf("%s: pos = %v,%v,%v, want %v,%v,%v", tc.tag, x, y, z, tc.x, tc.y, tc.z)
		}
		if vx, vy, vz, _ := srv.MobVelocity(id); vx != 0 || vy != 0 || vz != 0 {
			t.Errorf("%s: velocity = %v,%v,%v, want 0", tc.tag, vx, vy, vz)
		}
	}
}
