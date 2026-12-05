package rules

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func TestWearBreaksItemAtMaxDamage(t *testing.T) {
	sword := protocol.ItemStack{ItemID: itemID(t, "minecraft:iron_sword"), Count: 1}
	max := registry.MaxDamage(sword.ItemID)
	if max <= 0 {
		t.Fatalf("the iron sword takes no wear (max damage %v)", max)
	}

	sword.Damage = max - 2
	worn, broke := Wear(sword, 1)
	if broke || worn.Damage != max-1 {
		t.Errorf("one wear short of the end is %+v (broke %v), want the damage one below the max",
			worn, broke)
	}

	if worn, broke := Wear(worn, 1); !broke || !worn.Empty() {
		t.Errorf("the wear that reached the max left %+v (broke %v), want it gone", worn, broke)
	}

	fresh, broke := Wear(protocol.ItemStack{ItemID: sword.ItemID, Count: 1, Damage: max - 1}, 5)
	if !broke || !fresh.Empty() {
		t.Errorf("a wear past the max left %+v (broke %v), want it gone", fresh, broke)
	}
}
