package entities

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestHurtingProjectileTurnsTowardMotion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, kind, motion string
		ticks              int
		yaw, pitch         float64
	}{
		{"fireball", "fireball", "0.1d,0.2d,0.1d", 1, 51, -2.947},
		{"wind charge", "wind_charge", "0.1d,0.2d,0.1d", 1, 51, -2.947},
		{"zero motion", "fireball", "0d,0d,0d", 3, 30, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
			servertest.HoldTicks(t, srv)
			srv.RunLine("tick freeze")
			c.ChatCommand("summon minecraft:" + tc.kind + " 5.5 100 5.5 {NoAI:1b,NoGravity:1b,Tags:[\"spin\"],Rotation:[30f,10f],Motion:[" + tc.motion + "]}")
			c.Settle()
			for range tc.ticks {
				srv.RunLine("tick step 1")
				c.ReadTicks(srv, 2, func(int32, []byte) bool { return false })
			}
			text := standCommandText(t, c, "data get entity @e[tag=spin,limit=1] Rotation", "commands.data.entity.query").With[1].Plain()
			tag, err := nbt.ParseSNBT("{R:" + text + "}")
			if err != nil {
				t.Fatal(err)
			}
			list, ok := tag["R"].(nbt.List)
			got := list.Items
			if !ok || len(got) != 2 {
				t.Fatalf("Rotation = %q, want two floats", text)
			}
			for i, want := range []float64{tc.yaw, tc.pitch} {
				if v, ok := got[i].(nbt.Float); !ok || math.Abs(float64(v)-want) > 0.01 {
					t.Fatalf("Rotation = %s, want [%v, %v]", text, tc.yaw, tc.pitch)
				}
			}
		})
	}
}
