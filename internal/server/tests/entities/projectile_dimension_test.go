package entities_test

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

// TestProjectilesKeepTheirFieldsAcrossDimensions moves a fireball, a wither
// skull and a shulker bullet to the nether with /tp and reads every saved
// field back there; the bullet keeps flying instead of stopping the tick.
func TestProjectilesKeepTheirFieldsAcrossDimensions(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Carter", servertest.OpsListing(t, "Carter"))
	c.Settle()
	servertest.HoldTicks(t, srv)
	cases := []struct {
		kind, nbt string
		ints      map[string]int
		doubles   map[string]float64
	}{
		{"fireball", "{ExplosionPower:3b,acceleration_power:0.05d,Silent:1b,NoGravity:1b}",
			map[string]int{"ExplosionPower": 3, "Silent": 1, "NoGravity": 1},
			map[string]float64{"acceleration_power": 0.05}},
		{"wither_skull", "{dangerous:1b,acceleration_power:0.2d}",
			map[string]int{"dangerous": 1}, map[string]float64{"acceleration_power": 0.2}},
		{"shulker_bullet", "{Steps:4,TXD:0.3d,TYD:0.1d,TZD:-0.2d,Dir:2,NoGravity:1b}",
			map[string]int{"Steps": 4, "Dir": 2},
			map[string]float64{"TXD": 0.3, "TYD": 0.1, "TZD": -0.2}},
	}
	for _, tc := range cases {
		srv.RunLine("summon minecraft:" + tc.kind + " 5.5 100 5.5 " + tc.nbt)
		srv.RunLine("execute as @e[type=minecraft:" + tc.kind + ",limit=1] in minecraft:the_nether run tp @s 8.5 70 8.5")
		var id int32
		for _, b := range srv.ThrownInDimension(world.NetherName) {
			if b.Kind == "minecraft:"+tc.kind {
				id = b.ID
			}
		}
		tag, _, _, _, _, ok := srv.ThrownTagOf(id)
		if !ok {
			t.Fatalf("%s: no saved tag", tc.kind)
		}
		for key, want := range tc.ints {
			if got, ok := nbt.IntField(tag, key); !ok || got != int32(want) {
				t.Errorf("%s %s = %d, want %d", tc.kind, key, got, want)
			}
		}
		for key, want := range tc.doubles {
			if got := nbt.DoubleFieldOr(tag, key, -9); got != want {
				t.Errorf("%s %s = %v, want %v", tc.kind, key, got, want)
			}
		}
	}
	// The bullet flies on in the nether: a tick must not panic.
	srv.RunLine("summon minecraft:shulker_bullet 5.5 100 5.5 {NoGravity:1b}")
	srv.RunLine("execute as @e[type=minecraft:shulker_bullet,limit=1] in minecraft:the_nether run tp @s 8.5 70 8.5")
	servertest.RunTicks(t, srv, 5)
}

// TestDataMergeSetsAShulkerBulletsFlight merges a bullet's flight fields and
// reads them back.
func TestDataMergeSetsAShulkerBulletsFlight(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Carter", servertest.OpsListing(t, "Carter"))
	c.Settle()
	servertest.HoldTicks(t, srv)
	srv.RunLine("summon minecraft:shulker_bullet 5.5 100 5.5 {NoGravity:1b}")
	sel := "@e[type=minecraft:shulker_bullet,limit=1]"
	srv.RunLine("data merge entity " + sel + " {Steps:4,TXD:0.3d,TYD:0.1d,TZD:-0.2d,Dir:2}")
	for path, want := range map[string]string{"Steps": "4", "TXD": "0.3d", "TYD": "0.1d", "TZD": "-0.2d", "Dir": "2b"} {
		var got string
		for _, text := range srv.RunLine("data get entity " + sel + " " + path) {
			if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
				got = text.With[1].Plain()
			}
		}
		if got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
}
