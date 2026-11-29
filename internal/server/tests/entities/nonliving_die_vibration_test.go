package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

// A sculk sensor hears entity_die (frequency 15) when /kill removes a
// non-living entity, and entity_damage (7) when a mannequin is hurt.
// vanilla: Entity.kill, LivingEntity.actuallyHurt
func TestNonLivingKillPostsEntityDie(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.HostileTestConfig(), "Watcher")
	servertest.HoldTicks(t, srv)
	frequency := func() int32 {
		tag, ok := srv.BlockEntityTagAt(4, 70, 0)
		if !ok {
			t.Fatal("the sensor has no block entity")
		}
		got, _ := nbt.Get[nbt.Int](tag, "last_vibration_frequency")
		return int32(got)
	}
	reset := func() {
		srv.SetBlockEntityTagAt(4, 70, 0, "minecraft:sculk_sensor", nbt.Compound{"last_vibration_frequency": nbt.Int(0)})
	}
	srv.RunLine(`setblock 4 70 0 sculk_sensor`)
	for _, tc := range []struct{ kind, nbt string }{
		{"armor_stand", ""},
		{"oak_boat", ""},
		{"painting", ",variant:'minecraft:kebab'"},
		{"item_display", ""},
	} {
		reset()
		srv.RunLine(`summon ` + tc.kind + ` 0.5 70 0.5 {Tags:[v],NoGravity:1b` + tc.nbt + `}`)
		// The summon's own vibration must have passed and the sensor cooled.
		servertest.RunTicks(t, srv, 60)
		reset()
		srv.RunLine(`kill @e[tag=v]`)
		servertest.RunTicks(t, srv, 40)
		if got := frequency(); got != 15 {
			t.Errorf("%s: frequency %d after /kill, want 15", tc.kind, got)
		}
	}

	reset()
	srv.RunLine(`summon mannequin 0.5 70 0.5 {Tags:[m],NoGravity:1b}`)
	servertest.RunTicks(t, srv, 60)
	reset()
	srv.RunLine(`damage @e[tag=m,limit=1] 1 minecraft:generic`)
	servertest.RunTicks(t, srv, 40)
	if got := frequency(); got != 7 {
		t.Errorf("mannequin hurt: frequency %d, want 7", got)
	}
}
