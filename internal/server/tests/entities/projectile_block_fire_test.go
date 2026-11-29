package entities

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// A thrown projectile and a firework rocket flying through one block take
// its burn effect: fire lights eight seconds, water puts out, lava lights
// fifteen (a rocket only; the thrown kinds already did).
// vanilla: Entity.applyEffectsFromBlocks, BaseFireBlock.entityInside,
// LavaFluid.entityInside, WaterFluid.entityInside
func TestProjectileBlockBurnEffects(t *testing.T) {
	blocks := []struct {
		name  string
		state uint16
		fire  string // the summon's Fire tag, "" for none
		want  string
	}{
		{"fire", registry.BlockFire.DefaultState(), "", "159s"},
		{"water", registry.BlockWater.DefaultState(), "Fire:100s,", "0s"},
		{"lava", registry.BlockLava.DefaultState(), "", "299s"},
	}
	bodies := []struct {
		kind, at, extra string
		skipLava        bool
	}{
		{"snowball", "4.5 64.5 2.5", "", true},
		{"firework_rocket", "4.5 64.1 3.0", "LifeTime:200,", false},
	}
	for _, b := range blocks {
		for _, e := range bodies {
			if b.name == "lava" && e.skipLava {
				continue
			}
			t.Run(b.name+"/"+e.kind, func(t *testing.T) {
				t.Parallel()
				srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Burner", servertest.OpsListing(t, "Burner"))
				servertest.HoldTicks(t, srv)
				srv.SetBlock(4, 64, 4, b.state)
				c.ChatCommand(fmt.Sprintf("summon minecraft:%s %s {%s%sMotion:[0d,0d,0.3d],NoGravity:1b}", e.kind, e.at, e.extra, b.fire))
				typ, _ := registry.EntityTypeID("minecraft:" + e.kind)
				c.AwaitSpawn(typ)
				c.Settle()
				servertest.RunTicks(t, srv, 6)
				target := fmt.Sprintf("@e[type=minecraft:%s,limit=1]", e.kind)
				if got := awaitEntityDataCompound(t, srv, c, target, "Fire"); got != b.want {
					t.Errorf("Fire = %s, want %s", got, b.want)
				}
			})
		}
	}
}
