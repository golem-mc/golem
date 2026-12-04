package protocol

import (
	"encoding/hex"
	"testing"
)

func goldenStack() ItemStack {
	s := ItemStack{ItemID: 5, Count: 1}
	s.SetDamage(7)
	s.SetItemName(Text{Text: "n"})
	s.SetBannerPatterns([]BannerPatternLayer{{Pattern: 1, Dye: 2}, {Pattern: 3, Dye: 4}})
	s.SetDyedColor(0x123456)
	s.SetLore([]Text{{Text: "a"}, {Text: "b"}})
	s.SetMaxStackSize(16)
	s.SetCookingFuel(FuelComponent{Count: 20})
	s.SetTooltipDisplay(true, []int32{3, 4})
	s.SetHiddenTooltipComponents(5, 6)
	s.SetTropicalFishVariant(0x03020101)
	s.SetCustomModelData(CustomModelData{Floats: []float32{1}, Colors: []int32{9}})
	s.SetAttackRange(AttackRangeComponent{})
	s.SetEnum(DataComponentAxolotlVariant, 2)
	s.RemoveLastBannerPattern()
	return s
}

func wireOf(s ItemStack) string {
	var b Buffer
	b.PutSlot(s)
	return hex.EncodeToString(b.Bytes())
}

func TestRawSetterWireGolden(t *testing.T) {
	got := map[string]string{"all": wireOf(goldenStack())}

	var banner ItemStack
	banner.ItemID, banner.Count, banner.Damage = 5, 1, 3
	banner.Raw = []RawComponent{{Type: DataComponentBannerPatterns, Data: []byte{2, 1, 2, 3, 4}}}
	banner.RemoveLastBannerPattern()
	got["banner"] = wireOf(banner)

	want := map[string]string{
		"all":    "01050e000307090800016e4a0102022f001234560b0208000161080001620110550100000014010000000012000205065f81026002610311013f800000000001000000091e0000000000000000000000000000000000000000000000006f02",
		"banner": "0105020003034a010102",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s wire = %s, want %s", k, got[k], w)
		}
	}
}
