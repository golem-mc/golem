package entity

import "testing"

func TestTrackingNumbersMatchVanilla(t *testing.T) {
	for _, kind := range []MobType{TypeCow, TypePig, TypeSheep, TypeChicken} {
		if got := MobTrackingRange(kind); got != 10 {
			t.Errorf("%s tracking range = %d chunks, want the vanilla 10", kind, got)
		}
		if got := MobUpdateInterval(kind); got != 3 {
			t.Errorf("%s update interval = %d ticks, want the vanilla 3", kind, got)
		}
	}
	for kind, want := range map[MobType]int{TypeWolf: 10, TypeIronGolem: 10, TypeGlowSquid: 10, TypeSquid: 8, TypeSnowGolem: 8} {
		if got := MobTrackingRange(kind); got != want {
			t.Errorf("%s tracking range = %d chunks, want the vanilla %d", kind, got, want)
		}
		if got := MobUpdateInterval(kind); got != 3 {
			t.Errorf("%s update interval = %d ticks, want the vanilla 3", kind, got)
		}
	}
	if got := MobTrackingRange(TypeZombie); got != 8 {
		t.Errorf("zombie tracking range = %d chunks, want the vanilla 8", got)
	}
	if got := MobUpdateInterval(TypeZombie); got != 3 {
		t.Errorf("zombie update interval = %d ticks, want the vanilla 3", got)
	}
	if got := ItemTrackingRange; got != 6 {
		t.Errorf("item tracking range = %d chunks, want the vanilla 6", got)
	}
	if got := ItemUpdateInterval; got != 20 {
		t.Errorf("item update interval = %d ticks, want the vanilla 20", got)
	}
	if got := PlayerTrackingRange; got != 32 {
		t.Errorf("player tracking range = %d chunks, want the vanilla 32", got)
	}
	if got := PlayerUpdateInterval; got != 2 {
		t.Errorf("player update interval = %d ticks, want the vanilla 2", got)
	}
	if got := MobTrackingRange(NoMobType); got != 5 {
		t.Errorf("unknown kind's tracking range = %d chunks, want the builder default 5", got)
	}
	if got := MobUpdateInterval(NoMobType); got != 3 {
		t.Errorf("unknown kind's update interval = %d ticks, want the builder default 3", got)
	}
}
