package rules

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const ticksPerSecond = 20

func Eat(v *player.Vitals, food registry.Food) {

	v.Food = min(max(v.Food+food.Nutrition, 0), MaxFood)
	sum := float32(v.Saturation) + food.Saturation
	v.Saturation = float64(max(0, min(sum, float32(v.Food))))
}

func EatTicks(food registry.Food) int32 {
	return ConsumeTicks(food.ConsumeSeconds)
}

func ConsumeTicks(seconds float32) int32 {
	return int32(seconds * float32(ticksPerSecond))
}

func ConsumableSound(rng *rand.Rand, drink bool) (volume, pitch float32) {
	volume = 1
	if rng.Int31n(2) == 0 {
		volume = 0.5
	}
	pitch = 1 + (rng.Float32()-rng.Float32())*0.2

	drinkPitch := rng.Float32()*(float32(1)-float32(0.9)) + 0.9
	if drink {
		return 0.5, drinkPitch
	}
	return volume, pitch
}

func EatBiteTicks(consumeTicks, remaining int32) bool {
	interval := int32(float32(consumeTicks) * 0.21875)
	return consumeTicks-remaining > interval && remaining%4 == 0
}

func SlotOfHand(inv *player.Inventory, hand int32) int {
	if hand == protocol.HandOff {
		return player.OffHandSlot
	}
	return player.HotbarSlot + int(inv.Selected)
}

func BlockOf(coordinate float64) int32 {
	return int32(math.Floor(coordinate))
}
