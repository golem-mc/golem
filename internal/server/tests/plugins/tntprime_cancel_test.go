package plugins_test

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

func TestPluginCancelledTNTPrimeKeepsTNT(t *testing.T) {
	t.Parallel()
	for _, size := range []int32{1, 4} {
		var primes int
		srv, _ := physicsScene(t, func(s plugin.Server) {
			plugin.Listen(s, func(e *plugin.TNTPrimeEvent) {
				primes++
				e.SetCancelled(true)
			})
		})
		tnt := servertest.BlockState(t, "minecraft:tnt")
		for x := range size {
			for y := range size {
				for z := range size {
					srv.SetBlockAndTell(4+x, 64+y, 0+z, tnt)
				}
			}
		}
		primes = 0
		srv.SetBlockAndTell(3, 64, 0, servertest.BlockState(t, "minecraft:redstone_block"))
		srv.TickPhysics(5)
		if primes == 0 || primes > int(size*size*size) {
			t.Errorf("size %d: %d prime events, want one per powered TNT at most", size, primes)
		}
		for x := range size {
			for y := range size {
				for z := range size {
					if srv.BlockAt(4+x, 64+y, z) != tnt {
						t.Fatalf("size %d: TNT at %d,%d,%d is gone", size, x, y, z)
					}
				}
			}
		}
		if n := len(srv.TNTsInDimension(world.DimensionName)); n != 0 {
			t.Errorf("size %d: %d primed TNT entities", size, n)
		}
	}

	t.Run("projectile", func(t *testing.T) {
		t.Parallel()
		var primes int
		var seen plugin.BlockState
		srv := servertest.NewTestServerWithPlugins(t, servertest.BlockTestConfig(), []plugin.Registration{{Name: "tntprime", Plugin: &testPlugin{enable: func(s plugin.Server) error {
			plugin.Listen(s, func(e *plugin.TNTPrimeEvent) {
				primes++
				seen = e.Block.State()
				e.SetCancelled(true)
			})
			return nil
		}}}})
		c := servertest.DialServer(t, srv)
		c.Join("Thrower")
		c.Settle()
		servertest.HoldTicks(t, srv)
		tnt := stateOf(t, "minecraft:tnt", map[string]string{"unstable": "true"})
		srv.SetBlockAndTell(4, 64, 8, tnt)
		srv.RunLine("summon minecraft:snowball 4.5 64.2 5.5 {Motion:[0d,0d,1.0d],Fire:200s}")
		servertest.RunTicks(t, srv, 10)
		if primes != 1 {
			t.Fatalf("got %d prime events, want 1", primes)
		}
		if seen.Block() != registry.BlockTnt {
			t.Errorf("event saw %v, want tnt", seen.Block())
		}
		if got := srv.BlockAt(4, 64, 8); got != tnt {
			t.Errorf("TNT state = %d, want %d", got, tnt)
		}
		if n := len(srv.TNTsInDimension(world.DimensionName)); n != 0 {
			t.Errorf("got %d primed TNT entities, want 0", n)
		}
	})

	t.Run("dispenser", func(t *testing.T) {
		t.Parallel()
		var primes int
		var seen plugin.BlockState
		srv, _ := physicsScene(t, func(s plugin.Server) {
			plugin.Listen(s, func(e *plugin.TNTPrimeEvent) {
				primes++
				seen = e.Block.State()
				e.SetCancelled(true)
			})
		})
		srv.RunLine("setblock 4 64 0 minecraft:dispenser[facing=south]")
		if !srv.SetInventoryAt(4, 64, 0, 0, servertest.ItemStack(t, "minecraft:flint_and_steel", 1)) {
			t.Fatal("dispenser has no block entity")
		}
		tnt := servertest.BlockState(t, "minecraft:tnt")
		srv.SetBlockAndTell(4, 64, 1, tnt)
		srv.Dispense(4, 64, 0, protocol.FaceSouth)
		if primes != 1 {
			t.Fatalf("got %d prime events, want 1", primes)
		}
		if seen.Block() != registry.BlockTnt {
			t.Errorf("event saw %v, want tnt", seen.Block())
		}
		if got := srv.BlockAt(4, 64, 1); got != tnt {
			t.Errorf("TNT state = %d, want %d", got, tnt)
		}
		if n := len(srv.TNTsInDimension(world.DimensionName)); n != 0 {
			t.Errorf("got %d primed TNT entities, want 0", n)
		}
		got := srv.InventoryAt(4, 64, 0)
		if servertest.NothingIn(got) || got[0].Damage != 0 {
			t.Errorf("dispenser holds %+v, want undamaged flint and steel", got)
		}
	})
}

func TestPluginCancelledTNTPrimeByPlayerKeepsTNTAndIgniter(t *testing.T) {
	t.Parallel()
	var primes int
	srv, _, c := blockScene(t, "minecraft:fire_charge", false, func(s plugin.Server) {
		plugin.Listen(s, func(e *plugin.TNTPrimeEvent) {
			primes++
			e.SetCancelled(true)
		})
	})

	d := servertest.DigTarget
	tnt := servertest.BlockState(t, "minecraft:tnt")

	for _, tc := range []struct {
		name string
		item registry.Item
	}{
		{"fire_charge", registry.ItemFireCharge},
		{"flint_and_steel", registry.ItemFlintAndSteel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primes = 0
			srv.SetBlockAndTell(d[0], d[1], d[2], tnt)
			srv.SetBlockAndTell(d[0], d[1]+1, d[2], 0)
			srv.GiveSlot("Miner", player.HotbarSlot, protocol.ItemStack{ItemID: int32(tc.item), Count: 1})

			c.UseBlockWithHand(protocol.HandMain, d[0], d[1], d[2])
			fired(t, srv, c, "TNTPrimeEvent", &primes, 1)

			if got := srv.BlockAt(d[0], d[1], d[2]); got != tnt {
				t.Errorf("TNT block = %d, want %d", got, tnt)
			}
			if got := registry.BlockOf(srv.BlockAt(d[0], d[1]+1, d[2])); got != registry.BlockAir {
				t.Errorf("block above TNT = %v, want air", got)
			}
			if n := len(srv.TNTsInDimension(world.DimensionName)); n != 0 {
				t.Errorf("primed TNT entities = %d, want 0", n)
			}
			got := srv.InventorySlot("Miner", player.HotbarSlot)
			if got.ItemID != int32(tc.item) || got.Count != 1 || got.Damage != 0 {
				t.Errorf("held = %+v, want item %d count 1 damage 0", got, tc.item)
			}
		})
	}
}
