package commands

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestEnchantArmorStandAndMannequin(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, c := servertest.Join(t, cfg, "Tester")
	servertest.HoldTicks(t, srv)

	sharpness, ok := registry.EnchantmentID("minecraft:sharpness")
	if !ok {
		t.Fatal("sharpness is missing from the registry")
	}
	for _, tc := range []struct {
		kind, name string
		entityType int32
	}{
		{"armor_stand", "Armor Stand", protocol.EntityTypeArmorStand},
		{"mannequin", "Mannequin", protocol.EntityTypeMannequin},
	} {
		srv.RunRconLine("summon " + tc.kind + " 4.5 -60 4.5")
		id := c.AwaitSpawn(tc.entityType).EntityID
		if tc.entityType == protocol.EntityTypeArmorStand {
			c.ExpectEquipment(id)
		}

		target := "@e[type=" + tc.kind + ",limit=1]"
		enchant := "enchant " + target + " sharpness"
		if out, want := srv.RunRconLine(enchant), tc.name+" is not holding any item"; len(out) != 1 || out[0].Plain() != want {
			t.Errorf("%s answered %v, want %q", enchant, out, want)
		}

		replace := "item replace entity " + target + " weapon.mainhand with diamond_sword"
		if out := srv.RunRconLine(replace); len(out) != 1 || out[0].Translate != itemEntitySetSingleKey {
			t.Fatalf("%s answered %v", replace, out)
		}
		c.ExpectEquipment(id)
		if out, want := srv.RunRconLine(enchant), "Applied enchantment Sharpness I to "+tc.name+"'s item"; len(out) != 1 || out[0].Plain() != want {
			t.Errorf("%s answered %v, want %q", enchant, out, want)
			continue
		}
		stack := servertest.EquipEntry(c.ExpectEquipment(id), protocol.EquipMainHand)
		if stack.ItemID != int32(registry.ItemDiamondSword) || stack.Enchantments[sharpness] != 1 {
			t.Errorf("%s main-hand equipment = %+v, want a Sharpness I diamond sword", tc.name, stack)
		}
		query := "data get entity " + target + " equipment.mainhand.components"
		if got := plainQuery(t, srv, query, "commands.data.entity.query"); !strings.Contains(got, `"minecraft:sharpness": 1`) {
			t.Errorf("%s returned %s, want Sharpness I", query, got)
		}
	}
}
