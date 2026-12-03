package registry

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func stackWithMaxDamage(item Item, damage, maxDamage int32) protocol.ItemStack {
	var b protocol.Buffer
	b.PutVarInt(maxDamage)
	s := protocol.ItemStack{ItemID: int32(item), Count: 1, Damage: damage}
	s.SetRaw(protocol.RawComponent{Type: protocol.DataComponentMaxDamage, Data: b.Bytes()})
	return s
}

func TestRepairClampsDamageWithCustomMaximums(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		firstDamage, firstMax   int32
		secondDamage, secondMax int32
		wantDamage, wantMax     int32
	}{
		{"input maximum", 50, 10, 98, 100, 93, 100},
		{"input minimum", -10, 10, 98, 100, 83, 100},
		// The 32-bit bonus calculation wraps, so the setter's upper bound matters.
		{"result maximum", 500_000_000, 500_000_000, 58, 58, 500_000_000, 500_000_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cells := []protocol.ItemStack{
				stackWithMaxDamage(ItemWoodenPickaxe, tc.firstDamage, tc.firstMax),
				stackWithMaxDamage(ItemWoodenPickaxe, tc.secondDamage, tc.secondMax),
				{}, {},
			}
			want := stackWithMaxDamage(ItemWoodenPickaxe, tc.wantDamage, tc.wantMax)
			if got := CraftResult(cells, 2); !got.Equal(want) {
				t.Errorf("crafted item %d, count %d, damage %d/%d, want wooden pickaxe with damage %d/%d", got.ItemID, got.Count, got.Damage, StackMaxDamage(got), tc.wantDamage, tc.wantMax)
			}
		})
	}
}
