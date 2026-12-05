package rules

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func tickOne(v *player.Vitals, difficulty uint8, belowVoid bool) (VitalsEvent, []Hurt, Douse) {
	event, hurts, douse, _ := TickVitals(v, nil, nil, difficulty, belowVoid, Habitat{}, nil, 0, true)
	return event, hurts, douse
}

func trackFall(v *player.Vitals, was, now player.Position, flying, sprinting bool, water Water) float64 {
	damage, _ := TrackMovement(v, false, was, now, flying, sprinting, water, false, false, false, 3.0, 1, Landing{})
	return damage
}

func trackClimbingFall(v *player.Vitals, was, now player.Position) float64 {
	damage, _ := TrackMovement(v, false, was, now, false, false, Dry, false, true, false, 3.0, 1, Landing{})
	return damage
}

func TestFallDamageByHeight(t *testing.T) {
	landFrom := func(v *player.Vitals, steps int, fall float64) float64 {

		perStep := fall / float64(steps)
		start := 100.0
		for i := 0; i < steps-1; i++ {
			was := player.Position{Y: start}
			start -= perStep
			now := player.Position{Y: start}
			if damage := trackFall(v, was, now, false, false, Dry); damage != 0 {
				t.Fatalf("a step through the air hurt for %v", damage)
			}
		}
		return trackFall(v, player.Position{Y: start},
			player.Position{Y: start - perStep, OnGround: true}, false, false, Dry)
	}

	cases := []struct {
		fall, want float64
	}{
		{1, 0},
		{3, 0},
		{3.25, 0},
		{3.5, 0},
		{4, 1},
		{4.5, 1},
		{10, 7},
		{25.5, 22},
	}
	for _, c := range cases {
		v := FreshVitals(protocol.GameModeSurvival)
		if got := landFrom(&v, 1, c.fall); got != c.want {
			t.Errorf("a %v-block fall hurt for %v, want %v", c.fall, got, c.want)
		}

		v = FreshVitals(protocol.GameModeSurvival)
		if got := landFrom(&v, 4, c.fall); got != c.want {
			t.Errorf("a %v-block fall in four steps hurt for %v, want %v", c.fall, got, c.want)
		}
	}

	v := FreshVitals(protocol.GameModeSurvival)
	if damage := trackFall(&v, player.Position{Y: 100}, player.Position{Y: 97}, false, false, Dry); damage != 0 {
		t.Fatalf("the fall's step through the air hurt for %v", damage)
	}
	if damage := trackFall(&v, player.Position{Y: 97}, player.Position{Y: 98, OnGround: true}, false, false, Dry); damage != 0 {
		t.Errorf("a rise after three fallen blocks hurt for %v", damage)
	}
	if v.FallDistance != 0 {
		t.Errorf("after rising the fall distance is %v, want it reset", v.FallDistance)
	}
	if damage := trackFall(&v, player.Position{Y: 98, OnGround: true}, player.Position{Y: 98, OnGround: true}, false, false, Dry); damage != 0 {
		t.Errorf("landing after a rise hurt for %v", damage)
	}

	v = FreshVitals(protocol.GameModeSurvival)
	trackFall(&v, player.Position{Y: 100}, player.Position{Y: 90}, false, false, Dry)
	if damage := trackFall(&v, player.Position{Y: 90}, player.Position{Y: 90, OnGround: true}, true, false, Dry); damage != 0 {
		t.Errorf("a flying landing hurt for %v", damage)
	}
	if v.FallDistance != 0 {
		t.Errorf("a flying landing left %v of fall distance", v.FallDistance)
	}
}

func TestFallIntoWaterLandsUnhurt(t *testing.T) {
	v := FreshVitals(protocol.GameModeSurvival)
	if damage := trackFall(&v, player.Position{Y: 100}, player.Position{Y: 96}, false, false, Dry); damage != 0 {
		t.Fatalf("the step through the air hurt for %v", damage)
	}
	if damage := trackFall(&v, player.Position{Y: 96}, player.Position{Y: 94, OnGround: true}, false, false, Wading); damage != 0 {
		t.Errorf("landing in water hurt for %v, want the water to have taken the fall back", damage)
	}
	if v.FallDistance != 0 {
		t.Errorf("the water left %v of fall distance, want it written off", v.FallDistance)
	}

	trackFall(&v, player.Position{Y: 94, OnGround: true}, player.Position{Y: 93, OnGround: true}, false, false, Wading)
	if v.FallDistance != 0 {
		t.Errorf("wading left %v of fall distance banked", v.FallDistance)
	}
}

func TestAClimbableCatchesAFallUnhurt(t *testing.T) {
	v := FreshVitals(protocol.GameModeSurvival)
	if damage := trackFall(&v, player.Position{Y: 100}, player.Position{Y: 96}, false, false, Dry); damage != 0 {
		t.Fatalf("the fall's step through the air hurt for %v", damage)
	}
	if v.FallDistance != 4 {
		t.Fatalf("the fall banked %v, want the four blocks it carried", v.FallDistance)
	}

	if damage := trackClimbingFall(&v, player.Position{Y: 96}, player.Position{Y: 95.85}); damage != 0 {
		t.Errorf("the catch itself hurt for %v, want the climb to have taken the fall back", damage)
	}
	if math.Abs(v.FallDistance-0.15) > 1e-9 {
		t.Errorf("the catch left %v of fall distance, want the step's own 0.15", v.FallDistance)
	}
	if damage := trackClimbingFall(&v, player.Position{Y: 95.85}, player.Position{Y: 95.85, OnGround: true}); damage != 0 {
		t.Errorf("the catch's landing hurt for %v", damage)
	}
}

func TestFallChargesExhaustionForItsOwn(t *testing.T) {

	v := FreshVitals(protocol.GameModeSurvival)
	trackFall(&v, player.Position{Y: 100, OnGround: true}, player.Position{Y: 101}, false, false, Dry)
	if v.Exhaustion != 0.05 {
		t.Errorf("a jump left %v exhaustion, want 0.05", v.Exhaustion)
	}

	v = FreshVitals(protocol.GameModeSurvival)
	trackFall(&v, player.Position{Y: 100, OnGround: true}, player.Position{Y: 101}, false, true, Dry)
	if v.Exhaustion != 0.2 {
		t.Errorf("a sprint jump left %v exhaustion, want 0.2", v.Exhaustion)
	}

	v = FreshVitals(protocol.GameModeSurvival)
	trackFall(&v, player.Position{X: 0, Y: 100, OnGround: true}, player.Position{X: 5, Y: 100, OnGround: true}, false, true, Dry)
	if v.Exhaustion != 0.5 {
		t.Errorf("sprinting five blocks left %v exhaustion, want 0.5", v.Exhaustion)
	}

	v = FreshVitals(protocol.GameModeSurvival)
	trackFall(&v, player.Position{X: 0, Y: 100, OnGround: true}, player.Position{X: 100, Y: 100, OnGround: true}, false, false, Dry)
	if v.Exhaustion != 0 {
		t.Errorf("walking left %v exhaustion, want none", v.Exhaustion)
	}
}

func TestDamageExhaustionMatchesTheVanillaTable(t *testing.T) {

	zero := []registry.DamageType{
		registry.DamageTypeCramming, registry.DamageTypeDragonBreath, DamageTypeDrown,
		DamageTypeEnderPearl, DamageTypeFall, registry.DamageTypeFlyIntoWall,
		DamageTypeFreeze, registry.DamageTypeGeneric, DamageTypeGenericKill,
		DamageTypeInWall, registry.DamageTypeIndirectMagic, DamageTypeMagic,
		DamageTypeOnFire, DamageTypeOutOfWorld, registry.DamageTypeOutsideBorder,
		registry.DamageTypeSonicBoom, registry.DamageTypeStalagmite, DamageTypeStarve,
		DamageTypeWither,
	}

	tenth := []registry.DamageType{
		registry.DamageTypeArrow, registry.DamageTypeBadRespawnPoint, registry.DamageTypeCactus,
		registry.DamageTypeCampfire, registry.DamageTypeDryOut, registry.DamageTypeExplosion,
		registry.DamageTypeFallingAnvil, registry.DamageTypeFallingBlock,
		registry.DamageTypeFallingStalactite, registry.DamageTypeFireball,
		registry.DamageTypeFireworks, registry.DamageTypeHotFloor, registry.DamageTypeInFire,
		registry.DamageTypeLava, registry.DamageTypeLightningBolt, registry.DamageTypeMaceSmash,
		registry.DamageTypeMobAttack, registry.DamageTypeMobAttackNoAggro,
		registry.DamageTypeMobProjectile, registry.DamageTypePlayerAttack,
		registry.DamageTypePlayerExplosion, registry.DamageTypeSpear, registry.DamageTypeSpit,
		registry.DamageTypeSting, registry.DamageTypeSulfurCubeHot,
		registry.DamageTypeSweetBerryBush, registry.DamageTypeThorns, registry.DamageTypeThrown,
		registry.DamageTypeTrident, registry.DamageTypeUnattributedFireball,
		registry.DamageTypeWindCharge, registry.DamageTypeWitherSkull,
	}
	for _, damageType := range zero {
		if got := DamageExhaustion(damageType); got != 0 {
			t.Errorf("%s costs %v exhaustion, want 0", damageType, got)
		}
	}
	for _, damageType := range tenth {
		if got := DamageExhaustion(damageType); got != 0.1 {
			t.Errorf("%s costs %v exhaustion, want 0.1", damageType, got)
		}
	}
}

func TestStarvationFloorPerDifficulty(t *testing.T) {

	starves := func(difficulty uint8, health float64) bool {
		v := FreshVitals(protocol.GameModeSurvival)
		v.Health = health
		v.Food = 0
		var event VitalsEvent
		for range vitalsStepTicks {
			event, _, _ = tickOne(&v, difficulty, false)
		}
		return event == VitalsStarved
	}

	for _, health := range []float64{20, 10, 0.5} {
		if starves(world.DifficultyPeaceful, health) {
			t.Errorf("peaceful starved a player at %v health", health)
		}
	}

	if starves(world.DifficultyEasy, 10) {
		t.Error("easy starved a player at its floor of ten")
	}
	if !starves(world.DifficultyEasy, 10.5) {
		t.Error("easy did not starve a player above its floor")
	}
	if starves(world.DifficultyNormal, 1) {
		t.Error("normal starved a player at its floor of one")
	}
	if !starves(world.DifficultyNormal, 1.5) {
		t.Error("normal did not starve a player above its floor")
	}

	if !starves(world.DifficultyHard, 0.5) {
		t.Error("hard did not starve a player at half a half-heart")
	}

	v := FreshVitals(protocol.GameModeSurvival)
	v.Health = 15
	v.Food = 0
	for range vitalsStepTicks {
		tickOne(&v, world.DifficultyHard, false)
	}
	if v.Health != 15 {
		t.Errorf("the starving tick changed the health to %v, want it left for hurt", v.Health)
	}
}

func TestRegenerationNeedsAFedPlayer(t *testing.T) {
	regen := func(food int32) (event VitalsEvent, v player.Vitals) {
		v = FreshVitals(protocol.GameModeSurvival)
		v.Health = 10
		v.Food = food
		for range vitalsStepTicks {
			event, _, _ = tickOne(&v, world.DifficultyNormal, false)
		}
		return event, v
	}

	if event, after := regen(regenFood); event != VitalsHealed {
		t.Errorf("a fed player's tick came to %v, want a heal", event)
	} else {
		if after.Health != 11 {
			t.Errorf("the heal took the health to %v, want eleven", after.Health)
		}
		if after.Food != regenFood {
			t.Errorf("the heal changed the food to %v, want it untouched", after.Food)
		}

		if after.Exhaustion != healExhaustion {
			t.Errorf("the heal left %v exhaustion, want the %v it cost", after.Exhaustion, healExhaustion)
		}
		tickOne(&after, world.DifficultyNormal, false)
		if after.Saturation != 4 {
			t.Errorf("the next tick left %v saturation, want the one the heal cost", after.Saturation)
		}
	}

	if event, after := regen(regenFood - 1); event != VitalsSteady {
		t.Errorf("a player below the threshold's tick came to %v, want steady", event)
	} else if after.Health != 10 || after.Saturation != 5 {
		t.Errorf("no heal should have changed nothing: health %v saturation %v", after.Health, after.Saturation)
	}

	v := FreshVitals(protocol.GameModeSurvival)
	for range vitalsStepTicks {
		if event, _, _ := tickOne(&v, world.DifficultyNormal, false); event != VitalsSteady {
			t.Fatalf("a full player's tick came to %v, want steady", event)
		}
	}
	if v.Health != MaxHealth || v.Saturation != 5 {
		t.Errorf("a full player changed: health %v saturation %v", v.Health, v.Saturation)
	}
}

func TestInvulnerabilityCountsDown(t *testing.T) {
	v := FreshVitals(protocol.GameModeSurvival)
	v.InvulnerableTicks = HurtInvulnerableTicks
	for i := HurtInvulnerableTicks; i > 0; i-- {
		if event, _, _ := tickOne(&v, world.DifficultyNormal, false); event != VitalsSteady {
			t.Fatalf("the tick under invulnerability came to %v, want steady", event)
		}
		if v.InvulnerableTicks != i-1 {
			t.Fatalf("the window counted down to %v, want %v", v.InvulnerableTicks, i-1)
		}
	}

	v = FreshVitals(protocol.GameModeCreative)
	v.InvulnerableTicks = 1
	tickOne(&v, world.DifficultyNormal, false)
	if v.InvulnerableTicks != 0 {
		t.Errorf("the window did not count down for a creative player: %v", v.InvulnerableTicks)
	}
}

func TestModeCannotBeHurt(t *testing.T) {
	for _, mode := range []int32{protocol.GameModeCreative, protocol.GameModeSpectator} {
		if !ModeInvulnerable(mode) {
			t.Errorf("ModeInvulnerable said no to mode %v", mode)
		}
	}
	for _, mode := range []int32{protocol.GameModeSurvival, protocol.GameModeAdventure} {
		if ModeInvulnerable(mode) {
			t.Errorf("ModeInvulnerable said yes to mode %v", mode)
		}
	}
}

func TestPeacefulHealsAndFeedsOnItsOwnClocks(t *testing.T) {
	v := FreshVitals(protocol.GameModeSurvival)
	v.Health = 10
	v.Food = 10
	v.Saturation = 0
	for range peacefulHealTicks {
		tickOne(&v, world.DifficultyPeaceful, false)
	}
	if v.Food != 12 {
		t.Errorf("twenty peaceful ticks fed the bar to %v, want 12, a shank every ten", v.Food)
	}
	if v.Health != 11 {
		t.Errorf("twenty peaceful ticks healed to %v, want 11", v.Health)
	}
	if v.Saturation != 1 {
		t.Errorf("twenty peaceful ticks left saturation %v, want 1", v.Saturation)
	}
}

func TestLandingScalesTheFall(t *testing.T) {
	slime := registry.MustState("minecraft:slime_block", nil)
	hay := registry.MustState("minecraft:hay_block", nil)
	bed := registry.MustState("minecraft:red_bed", nil)
	web := registry.MustState("minecraft:cobweb", nil)
	snow := registry.MustState("minecraft:powder_snow", nil)
	stone := registry.MustState("minecraft:stone", nil)
	land := func(landing Landing) float64 {
		v := FreshVitals(protocol.GameModeSurvival)
		damage, _ := TrackMovement(&v, false, player.Position{Y: 100}, player.Position{Y: 90, OnGround: true},
			false, false, Dry, false, false, false, 3.0, 1, landing)
		return damage
	}
	for _, tc := range []struct {
		name    string
		landing Landing
		want    float64
	}{
		{"default", Landing{Ground: stone}, 7},
		{"hay", Landing{Ground: hay}, 1},
		{"bed", Landing{Ground: bed}, 2},
		{"slime", Landing{Ground: slime}, 0},
		{"web at the feet", Landing{Ground: stone, Feet: web, Overlapped: []uint16{web}}, 0},
		{"web at a head cell", Landing{Ground: stone, Overlapped: []uint16{stone, web}}, 0},
		{"powder snow at the feet", Landing{Ground: stone, Feet: snow}, 0},
		{"powder snow in a head cell", Landing{Ground: stone, Overlapped: []uint16{stone, snow}}, 7},
	} {
		if got := land(tc.landing); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("a ten-block fall onto %s hurt for %v, want %v", tc.name, got, tc.want)
		}
	}
	v := FreshVitals(protocol.GameModeSurvival)
	SetImpulseImpact(&v, [3]float64{0, 89, 0})
	TrackMovement(&v, false, player.Position{Y: 100}, player.Position{Y: 90, OnGround: true},
		false, false, Dry, false, false, false, 3.0, 1, Landing{Ground: snow, Feet: snow})
	if v.ImpulseImpact == nil || v.ImpulseGraceTicks == 0 {
		t.Errorf("a powder snow landing cleared the impulse impact (%v) or its grace (%d)", v.ImpulseImpact, v.ImpulseGraceTicks)
	}
}
