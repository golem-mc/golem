package entity

import "testing"

func TestAnEggBabyRollsLootPickupFromItsZombieParent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		parent  MobType
		special float32
		want    bool
	}{
		{TypeZombie, 0, false},
		{TypeHusk, 0, false},
		{TypeCow, 1000, false},
	} {
		parent := NewMob(tc.parent, 1, 0, 64, 0, 1)
		baby := NewMob(tc.parent, 2, 0, 64, 0, 2)
		parent.RollEggBabyLootPickup(baby, tc.special)
		if baby.CanPickUpLoot != tc.want {
			t.Errorf("%v special %v: CanPickUpLoot %v, want %v", tc.parent, tc.special, baby.CanPickUpLoot, tc.want)
		}
	}
	for _, kind := range []MobType{TypeZombie, TypeHusk, TypeDrowned, TypeZombieVillager, TypeZombifiedPiglin} {
		parent := NewMob(kind, 1, 0, 64, 0, 1)
		got := false
		for range 50 {
			baby := NewMob(kind, 2, 0, 64, 0, 2)
			parent.RollEggBabyLootPickup(baby, 1)
			got = got || baby.CanPickUpLoot
		}
		if !got {
			t.Errorf("%v: no baby of 50 rolled CanPickUpLoot at special 1", kind)
		}
	}
}
