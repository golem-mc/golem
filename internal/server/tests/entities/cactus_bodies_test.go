package entities

import (
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// vanilla: CactusBlock.entityInside, VehicleEntity.hurtServer, ExperienceOrb.hurtServer,
// MinecartTNT.hurtServer, InsideBlockEffectApplier.applyAndClear
func TestCactusDestroysBodies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind, drop string
		sweep      string // above the cactus: the body falls through it and the cactus in one tick; "snowlava" is snow over lava
	}{
		{"experience_orb", "", ""},
		{"oak_boat", "oak_boat", ""},
		{"oak_chest_boat", "oak_chest_boat", ""},
		{"minecart", "minecart", ""},
		{"chest_minecart", "chest_minecart", ""},
		{"tnt_minecart", "tnt_minecart", ""},
		{"oak_boat", "", "lava"}, // the drop burns in the lava
		{"experience_orb", "", "lava"},
		{"experience_orb", "", "snow"},
		{"experience_orb", "", "snowlava"}, // no cactus: the snow melts in an earlier step than the lava kills
	}
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Prick", servertest.OpsListing(t, "Prick"))
	servertest.HoldTicks(t, srv)
	c.Settle()
	ids := make([]int32, len(tests))
	for i, tc := range tests {
		x := int32(4 + 4*i)
		srv.SetBlock(x, 63, 4, registry.MustState("minecraft:sand", nil))
		srv.SetBlock(x, 64, 4, registry.MustState("minecraft:cactus", nil))
		y, extra := "65.1", ""
		if tc.sweep != "" {
			srv.SetBlock(x, 65, 4, registry.MustState("minecraft:"+map[string]string{"lava": "lava", "snow": "powder_snow", "snowlava": "lava"}[tc.sweep], nil))
			y, extra = "66.0", ",Motion:[0.0,-3.0,0.0]"
			if tc.sweep == "snowlava" {
				srv.SetBlock(x, 64, 4, registry.MustState("minecraft:sand", nil))
				srv.SetBlock(x, 66, 4, registry.MustState("minecraft:powder_snow", nil))
				y = "67.0"
			}
			if tc.kind == "experience_orb" {
				extra += ",Health:1s" // /damage does not reach an orb
			}
			if tc.sweep == "snow" || tc.sweep == "snowlava" {
				extra += ",Fire:101s" // 100 would burn the orb to death on its first base tick
			}
		}
		pos := float64(x) + 0.5
		srv.RunRconLine("summon minecraft:" + tc.kind + " " + ftoa(pos) + " " + y + " 4.5 {Tags:[\"b" + itoa(i) + "\"]" + extra + "}")
		if tc.kind != "experience_orb" {
			typ, _ := registry.EntityTypeID("minecraft:" + tc.kind)
			ids[i] = c.AwaitSpawn(typ).EntityID
		}
		if tc.sweep != "" && tc.kind != "experience_orb" {
			srv.RunRconLine("damage @e[tag=b" + itoa(i) + "] 4 minecraft:generic")
		}
	}
	c.Settle()
	exists := func(i int) bool {
		got := srv.RunRconLine("execute if entity @e[tag=b" + itoa(i) + "]")
		return len(got) == 1 && !strings.Contains(got[0].Plain(), "Test failed")
	}
	burns := 0 // first-tick burn sounds; only the snow-over-lava orb burns
	wobbled := map[int32]int{}
	removed := map[int32]int{}
	for tick := 1; tick <= 10; tick++ {
		servertest.RunTicks(t, srv, 1)
		shaking := map[int32]bool{} // this tick: shake damage and a running shake timer
		c.SettleAndCollect(func(packetID int32, data []byte) {
			r := protocol.NewReader(data)
			switch packetID {
			case protocol.IDPlayRemoveEntities:
				for n := r.ReadVarInt(); n > 0; n-- {
					removed[r.ReadVarInt()] = tick
				}
			case protocol.IDPlaySoundEffect:
				name, _ := servertest.SoundEventName(r.ReadVarInt() - 1)
				if name == "minecraft:entity.generic.burn" && tick == 1 { // later burns are the drop in lava
					burns++
				}
			case protocol.IDPlayEntityMetadata:
				about := r.ReadVarInt()
				entries, ok := servertest.ReadMetadata(r)
				if !ok {
					return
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
			if burns != 1 {
				t.Errorf("first tick: %d burn sounds, want 1 (the orb through lava), removed=%v", burns, removed)
			}
			for i, tc := range tests {
				if tc.sweep != "" && exists(i) {
					t.Errorf("%s (sweep %s) still there after the first tick", tc.kind, tc.sweep)
				}
			}
			if got := srv.RunRconLine("execute if block " + itoa(4+4*8) + " 65 4 minecraft:powder_snow"); len(got) != 1 || strings.Contains(got[0].Plain(), "Test failed") {
				t.Errorf("a dead orb melted the powder snow: %v", got)
			}
			if got := srv.RunRconLine("execute if block " + itoa(4+4*9) + " 66 4 minecraft:powder_snow"); len(got) != 1 || !strings.Contains(got[0].Plain(), "Test failed") {
				t.Errorf("the powder snow a burning orb fell through before the lava survived: %v", got)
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
			x := itoa(4 + 4*i - 1)
			got := srv.RunRconLine("execute if entity @e[type=item,x=" + x + ",y=60,z=3,dx=2,dy=20,dz=2,nbt={Item:{id:\"minecraft:" + tc.drop + "\"}}]")
			if len(got) != 1 || strings.Contains(got[0].Plain(), "Test failed") {
				t.Errorf("no %s item dropped in column %d: %v", tc.drop, i, got)
			}
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
