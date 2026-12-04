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
		sweep      bool // lava above the cactus, prior damage 4, falling through both in one tick
	}{
		{"experience_orb", "", false},
		{"oak_boat", "oak_boat", false},
		{"oak_chest_boat", "oak_chest_boat", false},
		{"minecart", "minecart", false},
		{"chest_minecart", "chest_minecart", false},
		{"tnt_minecart", "tnt_minecart", false},
		{"oak_boat", "oak_boat", true},
		{"experience_orb", "", true},
	}
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Prick", servertest.OpsListing(t, "Prick"))
	servertest.HoldTicks(t, srv)
	c.Settle()
	ids := make([]int32, len(tests))
	for i, tc := range tests {
		x := int32(4 + 4*i)
		srv.SetBlock(x, 63, 4, registry.MustState("minecraft:sand", nil))
		srv.SetBlock(x, 64, 4, registry.MustState("minecraft:cactus", nil))
		y, motion, health := "65.1", "", ""
		if tc.sweep {
			srv.SetBlock(x, 65, 4, registry.MustState("minecraft:lava", nil))
			y, motion = "66.0", ",Motion:[0.0,-3.0,0.0]"
			if tc.kind == "experience_orb" {
				health = ",Health:1s" // /damage does not reach an orb
			}
		}
		pos := float64(x) + 0.5
		srv.RunRconLine("summon minecraft:" + tc.kind + " " + ftoa(pos) + " " + y + " 4.5 {Tags:[\"b" + itoa(i) + "\"]" + motion + health + "}")
		if tc.kind != "experience_orb" {
			typ, _ := registry.EntityTypeID("minecraft:" + tc.kind)
			ids[i] = c.AwaitSpawn(typ).EntityID
		}
		if tc.sweep && tc.kind != "experience_orb" {
			srv.RunRconLine("damage @e[tag=b" + itoa(i) + "] 4 minecraft:generic")
		}
	}
	c.Settle()
	exists := func(i int) bool {
		got := srv.RunRconLine("execute if entity @e[tag=b" + itoa(i) + "]")
		return len(got) == 1 && !strings.Contains(got[0].Plain(), "Test failed")
	}
	wobbled := map[int32]int{}
	removed := map[int32]int{}
	for tick := 1; tick <= 10; tick++ {
		servertest.RunTicks(t, srv, 1)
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
					t.Errorf("tick %d: burn sound removed=%v", tick, removed)
				}
			case protocol.IDPlayEntityMetadata:
				about := r.ReadVarInt()
				for r.Err() == nil {
					index := r.ReadU8()
					if index == protocol.MetadataEnd {
						break
					}
					fieldType := r.ReadVarInt()
					if index == protocol.MetadataIndexVehicleShakeDamage {
						if r.ReadF32() > 0 && wobbled[about] == 0 {
							wobbled[about] = tick
						}
					} else {
						servertest.StepOverMetadataValue(r, fieldType)
					}
				}
			}
		})
		if tick == 3 {
			for i, tc := range tests {
				if !tc.sweep && !exists(i) {
					t.Errorf("%s gone after 3 ticks", tc.kind)
				}
			}
		}
	}
	for i, tc := range tests {
		if exists(i) {
			t.Errorf("%s (sweep=%v) still there after 10 ticks", tc.kind, tc.sweep)
			continue
		}
		if tc.kind != "experience_orb" && !(wobbled[ids[i]] > 0 && wobbled[ids[i]] < removed[ids[i]]) && !tc.sweep {
			t.Errorf("%s: wobble tick %d, removed tick %d, want wobble first", tc.kind, wobbled[ids[i]], removed[ids[i]])
		}
		if tc.drop != "" {
			got := srv.RunRconLine("execute if entity @e[type=item,nbt={Item:{id:\"minecraft:" + tc.drop + "\"}}]")
			if len(got) != 1 || strings.Contains(got[0].Plain(), "Test failed") {
				t.Errorf("no %s item dropped: %v", tc.drop, got)
			}
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
