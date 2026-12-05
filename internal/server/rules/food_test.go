package rules

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func foodOf(t *testing.T, name string) registry.Food {
	t.Helper()
	food, ok := registry.FoodOf(itemID(t, name))
	if !ok {
		t.Fatalf("the item registry has no meal %s", name)
	}
	return food
}

func TestEatAppliesNutritionAndSaturation(t *testing.T) {
	bread := foodOf(t, "minecraft:bread")
	if bread.Nutrition != 5 {
		t.Fatalf("bread's nutrition is %v, want the vanilla five", bread.Nutrition)
	}

	v := player.Vitals{Food: 10, Saturation: 1}
	Eat(&v, bread)
	if v.Food != 15 {
		t.Errorf("the meal left the food bar at %v, want fifteen", v.Food)
	}
	if v.Saturation != 7 {
		t.Errorf("the meal left the saturation at %v, want seven", v.Saturation)
	}

	v = player.Vitals{Food: 19, Saturation: 4}
	Eat(&v, bread)
	if v.Food != MaxFood {
		t.Errorf("the meal left the food bar at %v, want it capped", v.Food)
	}
	if v.Saturation != 10 {
		t.Errorf("the meal left the saturation at %v, want it capped by the food bar", v.Saturation)
	}

	v = player.Vitals{Food: MaxFood, Saturation: 0}
	Eat(&v, bread)
	if v.Food != MaxFood || v.Saturation != 6 {
		t.Errorf("a meal on a full bar left %+v, want the saturation alone", v)
	}
}

func TestEatNutritionWrapsAsInt32(t *testing.T) {
	v := player.Vitals{Food: MaxFood}
	Eat(&v, registry.Food{Nutrition: 2147483647})
	if v.Food != 0 {
		t.Errorf("overflowing meal left food at %v, want 0", v.Food)
	}
}
