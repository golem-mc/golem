package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAMobsPowderSnowContactUsesTheFallBankedByItsMove(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, tpGroundConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	srv.RunLine(`fill 0 63 0 6 63 2 stone`)
	srv.RunLine(`fill 0 64 0 6 64 2 powder_snow`)
	srv.RunLine(`setblock 4 65 1 ladder[facing=south]`)
	srv.RunLine(`summon zombie 0.5 67.64456137750938 1.5 {Tags:[drop],attributes:[{id:"minecraft:movement_speed",base:0d}]}`)
	srv.RunLine(`summon zombie 4.5 66.15 1.5 {Tags:[ladder],fall_distance:3.0d,Motion:[0.0d,-1.2d,0.0d],attributes:[{id:"minecraft:movement_speed",base:0d}]}`)
	drop := srv.MobIDsOfKind("minecraft:zombie")[0]
	ladder := srv.MobIDsOfKind("minecraft:zombie")[1]
	if _, y, _, _ := srv.MobPos(ladder); y > 67 {
		drop, ladder = ladder, drop
	}

	servertest.RunTicks(t, srv, 9)
	if fall, _ := srv.MobFallDistance(drop); fall < 2.6 {
		t.Errorf("fall after crossing 2.5 = %v, want the drop banked", fall)
	}
	if fall, _ := srv.MobFallDistance(ladder); fall != 0 {
		t.Errorf("fall after the ladder = %v, want 0", fall)
	}
	servertest.RunTicks(t, srv, 1)
	if _, y, _, _ := srv.MobPos(drop); y < 64.89 || y > 64.91 {
		t.Errorf("landed at y=%v, want the falling shape's top 64.9", y)
	}
}
