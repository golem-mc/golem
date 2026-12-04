package items

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestAnAppleWithOverflowingNutritionEmptiesHunger: the nutrition sum wraps
// before FoodData clamps it, so the meal reports 0 food.
// vanilla: FoodData.eat, FoodProperties.onConsume
func TestAnAppleWithOverflowingNutritionEmptiesHunger(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	srv, c := servertest.Join(t, cfg, "Eater", servertest.OpsListing(t, "Eater"))
	servertest.HoldTicks(t, srv)
	c.ChatCommand("give @s apple[consumable={},food={nutrition:2147483647,saturation:0,can_always_eat:true}]")
	c.Settle()
	c.DrainSurvivalTraffic()
	c.UseItemRightClicks(0)
	c.Settle()
	c.DrainSurvivalTraffic()
	data := c.ExpectWithinTicks(srv, 40, protocol.IDPlaySetHealth)
	if h := servertest.ExpectHealthReport(c, data); h.Food != 0 {
		t.Errorf("food after the meal = %d, want 0", h.Food)
	}
}
