package entities

import (
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestCactusDestroysBodies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind, drop string
		sweep      string
	}{
		{"experience_orb", "", ""},
		{"oak_boat", "oak_boat", ""},
		{"oak_chest_boat", "oak_chest_boat", ""},
		{"minecart", "minecart", ""},
		{"chest_minecart", "chest_minecart", ""},
		{"tnt_minecart", "tnt_minecart", ""},
		{"oak_boat", "", "lava"},
		{"experience_orb", "", "lava"},
		{"experience_orb", "", "snow"},
		{"experience_orb", "", "snowlava"},
	}
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Prick", servertest.OpsListing(t, "Prick"))
	servertest.HoldTicks(t, srv)
	c.Settle()
	ids := make([]int32, len(tests))
	var snowOrb int32
	columnX := func(i int) int { return 4 * (i - 4) }
	for i, tc := range tests {
		x := int32(columnX(i))
		srv.SetBlock(x, 63, 4, registry.MustState("minecraft:sand", nil))
		srv.SetBlock(x, 64, 4, registry.MustState("minecraft:cactus", nil))
		y, extra := "65.1", ""
		switch tc.sweep {
		case "lava":
			srv.SetBlock(x, 67, 4, registry.BlockLava.DefaultState())
			y, extra = "68.0", ",Motion:[0.0,-5.0,0.0]"
		case "snow":
			srv.SetBlock(x, 65, 4, registry.BlockPowderSnow.DefaultState())
			y, extra = "66.0", ",Motion:[0.0,-3.0,0.0]"
		case "snowlava":
			srv.SetBlock(x, 64, 4, registry.BlockSand.DefaultState())
			srv.SetBlock(x, 65, 4, registry.BlockLava.DefaultState())
			srv.SetBlock(x, 66, 4, registry.BlockPowderSnow.DefaultState())
			y, extra = "67.0", ",Motion:[0.0,-3.0,0.0]"
		}
		if tc.sweep != "" && tc.kind == "experience_orb" {
			extra += ",Health:1s"
		}
		if tc.sweep == "snow" || tc.sweep == "snowlava" {
			extra += ",Fire:101s" // 100 would burn the orb to death on its first base tick
		}
		pos := float64(x) + 0.5
		srv.RunRconLine("summon minecraft:" + tc.kind + " " + ftoa(pos) + " " + y + " 4.5 {Tags:[\"b" + itoa(i) + "\"]" + extra + "}")
		typ, _ := registry.EntityTypeID("minecraft:" + tc.kind)
		ids[i] = c.AwaitSpawn(typ).EntityID
		if tc.sweep == "snow" {
			snowOrb = ids[i]
		}
		if tc.sweep != "" && tc.kind != "experience_orb" {
			got := srv.RunRconLine("damage @e[tag=b" + itoa(i) + ",limit=1] 4 minecraft:generic")
			if len(got) != 1 || got[0].Translate != "commands.damage.success" {
				t.Fatalf("pre-damaging the sweep boat: %v", got)
			}
		}
	}
	c.Settle()
	exists := func(i int) bool {
		got := srv.RunRconLine("execute if entity @e[tag=b" + itoa(i) + "]")
		return len(got) == 1 && !strings.Contains(got[0].Plain(), "Test failed")
	}
	burns := map[int]int{}
	extinguishes := map[int]int{}
	wobbled := map[int32]int{}
	removed := map[int32]int{}
	for tick := 1; tick <= 10; tick++ {
		servertest.RunTicks(t, srv, 1)
		shaking := map[int32]bool{}
		c.SettleAndCollect(func(packetID int32, data []byte) {
			r := protocol.NewReader(data)
			switch packetID {
			case protocol.IDPlayRemoveEntities:
				for n := r.ReadVarInt(); n > 0; n-- {
					removed[r.ReadVarInt()] = tick
				}
			case protocol.IDPlaySoundEffect:
				if tick == 1 {
					var sound servertest.SoundSee
					sound.ReadSoundSee(t, data)
					if sound.Z/8 == 4 {
						x := int(sound.X >> 3)
						switch registry.Sound(sound.Sound) {
						case registry.SoundEntityGenericBurn:
							burns[x]++
						case registry.SoundEntityGenericExtinguishFire:
							extinguishes[x]++
						}
					}
				}
			case protocol.IDPlayEntityMetadata:
				about := r.ReadVarInt()
				entries, ok := servertest.ReadMetadata(r)
				if !ok {
					t.Fatalf("invalid metadata for entity %d", about)
				}
				if about == snowOrb && tick == 1 {
					frozen := servertest.MetaOf(entries, protocol.MetadataIndexTicksFrozen)
					if frozen != nil && frozen.VarintVal != 0 {
						t.Errorf("snow-to-cactus orb sent TicksFrozen=%d before removal", frozen.VarintVal)
					}
				}
				damage := servertest.MetaOf(entries, protocol.MetadataIndexVehicleShakeDamage)
				timer := servertest.MetaOf(entries, protocol.MetadataIndexVehicleShake)
				if damage != nil && damage.FloatVal > 0 && timer != nil && timer.VarintVal > 0 {
					shaking[about] = true
				}
			}
		})
		for id := range shaking {
			if wobbled[id] == 0 && removed[id] == 0 {
				wobbled[id] = tick
			}
		}
		if tick == 1 {
			for i, tc := range tests {
				if tc.sweep == "" {
					continue
				}
				x := columnX(i)
				if exists(i) || removed[ids[i]] != 1 {
					t.Errorf("%s (%s) at x=%d: missing first-tick removal", tc.kind, tc.sweep, x)
				}
				wantBurns := 0
				if tc.sweep == "snowlava" {
					wantBurns = 1
				}
				if burns[x] != wantBurns {
					t.Errorf("%s (%s) at x=%d: %d first-tick burn sounds, want %d", tc.kind, tc.sweep, x, burns[x], wantBurns)
				}
				if tc.sweep == "snow" {
					if extinguishes[x] != 0 {
						t.Errorf("snow-to-cactus orb at x=%d played %d extinguish sounds", x, extinguishes[x])
					}
					if got := srv.RunRconLine("execute if block " + itoa(x) + " 65 4 minecraft:powder_snow"); len(got) != 1 || strings.Contains(got[0].Plain(), "Test failed") {
						t.Errorf("a dead orb melted the powder snow: %v", got)
					}
				}
				if tc.sweep == "snowlava" {
					if got := srv.RunRconLine("execute if block " + itoa(x) + " 66 4 minecraft:powder_snow"); len(got) != 1 || !strings.Contains(got[0].Plain(), "Test failed") {
						t.Errorf("the powder snow a burning orb fell through before the lava survived: %v", got)
					}
				}
			}
		}
		if tick == 3 {
			for i, tc := range tests {
				if tc.sweep == "" && !exists(i) {
					t.Errorf("%s gone after 3 ticks", tc.kind)
				}
			}
		}
	}
	for i, tc := range tests {
		if exists(i) {
			t.Errorf("%s (sweep %q) still there after 10 ticks", tc.kind, tc.sweep)
			continue
		}
		if tc.kind != "experience_orb" && tc.sweep == "" && wobbled[ids[i]] == 0 {
			t.Errorf("%s: no wobble before it was removed on tick %d", tc.kind, removed[ids[i]])
		}
		if tc.drop != "" {
			x := itoa(columnX(i) - 1)
			got := srv.RunRconLine("execute if entity @e[type=item,x=" + x + ",y=60,z=3,dx=2,dy=20,dz=2,nbt={Item:{id:\"minecraft:" + tc.drop + "\"}}]")
			if len(got) != 1 || strings.Contains(got[0].Plain(), "Test failed") {
				t.Errorf("no %s item dropped in column %d: %v", tc.drop, i, got)
			}
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
