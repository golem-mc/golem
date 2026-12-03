package protocol

import (
	"slices"
	"testing"
)

func encodeBlockStateRaw(entries ...[2]string) RawComponent {
	var buf Buffer
	buf.PutVarInt(int32(len(entries)))
	for _, entry := range entries {
		buf.PutString(entry[0])
		buf.PutString(entry[1])
	}
	return RawComponent{Type: DataComponentBlockState, Data: buf.Bytes()}
}

func TestSameRawAndSamePtr(t *testing.T) {
	t.Run("empty slices", func(t *testing.T) {
		if !sameRaw(nil, nil) {
			t.Fatal("expected nil slices to match")
		}
		if !sameRaw([]RawComponent{}, nil) {
			t.Fatal("expected empty and nil slices to match")
		}
	})

	t.Run("identical shared, separate, and reversed", func(t *testing.T) {
		base := buildDecoratedRawStack()
		shared := base
		separate := buildDecoratedRawStack()
		reversed := buildDecoratedRawStack()
		slices.Reverse(reversed.Raw)

		if !base.SamePtr(&shared) {
			t.Fatal("expected shallow copy to match")
		}
		if !base.SamePtr(&separate) {
			t.Fatal("expected separately built stack to match")
		}
		if !base.SamePtr(&reversed) {
			t.Fatal("expected reversed Raw stack to match")
		}
	})

	t.Run("unequal lengths", func(t *testing.T) {
		a := buildDecoratedRawStack()
		b := buildDecoratedRawStack()
		b.Raw = b.Raw[:len(b.Raw)-1]

		if a.SamePtr(&b) || b.SamePtr(&a) {
			t.Fatal("expected stacks with unequal Raw lengths to differ")
		}
	})

	t.Run("one differing payload", func(t *testing.T) {
		a := buildDecoratedRawStack()
		b := buildDecoratedRawStack()
		b.SetMapID(99)

		if a.SamePtr(&b) || b.SamePtr(&a) {
			t.Fatal("expected stacks with one differing Raw payload to differ")
		}
	})

	t.Run("equivalent block-state property maps in different wire orders", func(t *testing.T) {
		a := ItemStack{ItemID: 1, Count: 1}
		a.SetMapID(7)
		a.Raw = append(a.Raw, encodeBlockStateRaw([2]string{"facing", "north"}, [2]string{"lit", "true"}))

		b := ItemStack{ItemID: 1, Count: 1}
		b.SetMapID(7)
		b.Raw = append(b.Raw, encodeBlockStateRaw([2]string{"lit", "true"}, [2]string{"facing", "north"}))

		if !a.SamePtr(&b) || !b.SamePtr(&a) {
			t.Fatal("expected equivalent block-state property maps in different orders to match")
		}

		c := ItemStack{ItemID: 1, Count: 1}
		c.SetMapID(7)
		c.Raw = append(c.Raw, encodeBlockStateRaw([2]string{"lit", "false"}, [2]string{"facing", "north"}))

		if a.SamePtr(&c) || c.SamePtr(&a) {
			t.Fatal("expected differing block-state property maps to differ")
		}
	})

	t.Run("differing non-Raw components sharing Raw slice", func(t *testing.T) {
		base := buildDecoratedRawStack()

		diffDamage := base
		diffDamage.Damage = 5

		diffName := base
		diffName.CustomName = &Text{Text: "Other"}

		diffEnchant := base
		diffEnchant.Enchantments = map[int32]int32{1: 3}

		diffStoredEnchant := base
		diffStoredEnchant.StoredEnchantments = map[int32]int32{2: 1}

		diffRemoved := base
		diffRemoved.Removed[0] = 1

		diffUnbreakable := base
		diffUnbreakable.Unbreakable = true

		diffContainer := base
		diffContainer.Container = []ItemStack{{ItemID: 2, Count: 1}}

		cases := []struct {
			name  string
			other ItemStack
		}{
			{"damage", diffDamage},
			{"custom_name", diffName},
			{"enchantments", diffEnchant},
			{"stored_enchantments", diffStoredEnchant},
			{"removed", diffRemoved},
			{"unbreakable", diffUnbreakable},
			{"container", diffContainer},
		}

		for _, tc := range cases {
			if &base.Raw[0] != &tc.other.Raw[0] {
				t.Fatalf("%s: expected shared Raw backing slice", tc.name)
			}
			if base.SamePtr(&tc.other) || tc.other.SamePtr(&base) {
				t.Errorf("%s: expected stacks sharing Raw to differ on non-Raw field", tc.name)
			}
		}
	})
}
