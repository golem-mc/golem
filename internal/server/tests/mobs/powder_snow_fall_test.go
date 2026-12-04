package mobs

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAMobsPowderSnowContactUsesTheFallBankedByItsMove(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, tpGroundConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	srv.RunLine(`fill 0 63 0 8 63 2 stone`)
	srv.RunLine(`fill 0 64 0 8 64 2 powder_snow`)
	srv.RunLine(`setblock 4 65 1 ladder[facing=south]`)
	srv.RunLine(`setblock 6 65 1 ladder[facing=south]`)
	srv.RunLine(`setblock 11 64 5 powder_snow`)
	still := `attributes:[{id:"minecraft:movement_speed",base:0d}]`
	srv.RunLine(`summon zombie 0.5 67.64456137750938 1.5 {` + still + `}`)
	srv.RunLine(`summon zombie 4.5 66.15 1.5 {fall_distance:3.0d,Motion:[0.0d,-1.2d,0.0d],` + still + `}`)
	srv.RunLine(`summon zombie 2.5 64.8 1.5 {fall_distance:3.0d,Motion:[0.0d,0.16d,0.0d],` + still + `}`)
	srv.RunLine(`summon zombie 10.5 64.8 5.5 {fall_distance:3.0d,Motion:[0.6d,0.16d,0.0d],` + still + `}`)
	srv.RunLine(`summon squid 6.5 66.15 1.65 {fall_distance:3.0d,Motion:[0.0d,-1.2d,0.0d]}`)
	at := func(kind string, x float64) int32 {
		for _, id := range srv.MobIDsOfKind(kind) {
			if mx, _, _, _ := srv.MobPos(id); mx > x-0.5 && mx < x+0.5 {
				return id
			}
		}
		t.Fatalf("no %s at x=%v", kind, x)
		return 0
	}
	drop, ladder, rising, squid := at("minecraft:zombie", 0.5), at("minecraft:zombie", 4.5), at("minecraft:zombie", 2.5), at("minecraft:squid", 6.5)
	sideways := at("minecraft:zombie", 10.5)

	servertest.RunTicks(t, srv, 1)
	for name, id := range map[string]int32{"ladder zombie": ladder, "rising zombie": rising, "squid": squid} {
		if fall, _ := srv.MobFallDistance(id); fall != 0 {
			t.Errorf("%s fall after one tick = %v, want 0", name, fall)
		}
	}
	for name, id := range map[string]int32{"ladder zombie": ladder, "squid": squid} {
		if _, y, _, _ := srv.MobPos(id); y < 64.94 || y > 64.96 {
			t.Errorf("%s at y=%v, want 64.95", name, y)
		}
	}
	if x, _, _, _ := srv.MobPos(sideways); x < 11 {
		t.Errorf("sideways zombie at x=%v, want it over the snow cell", x)
	}
	if fall, _ := srv.MobFallDistance(sideways); fall != 3 {
		t.Errorf("sideways zombie fall = %v, want 3: it rose above the shape before crossing into the snow", fall)
	}

	servertest.RunTicks(t, srv, 8)
	if fall, _ := srv.MobFallDistance(drop); fall < 2.6 {
		t.Errorf("fall after crossing 2.5 = %v, want the drop banked", fall)
	}
	servertest.RunTicks(t, srv, 1)
	if _, y, _, _ := srv.MobPos(drop); y < 64.89 || y > 64.91 {
		t.Errorf("landed at y=%v, want the falling shape's top 64.9", y)
	}
}
