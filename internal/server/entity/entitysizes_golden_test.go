package entity

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

// Scaffolding: the hand tables agree with the generated EntityType data.
func TestEntitySizesMatchHandTables(t *testing.T) {
	same := func(a float64, b float32) bool { return float32(a) == b || math.Abs(a-float64(b)) < 1e-6 }
	for id := range registry.EntityType(registry.EntityTypeCount) {
		s := id.Size()
		name := id.Name()
		if k := lookupKind(id); k != nil {
			if !same(k.width, s.Width) || !same(k.height, s.Height) {
				t.Errorf("%s: kind box %v x %v, generated %v x %v", name, k.width, k.height, s.Width, s.Height)
			}
			if k.eyeHeight > 0 && !same(k.eyeHeight, s.EyeHeight) {
				t.Errorf("%s: kind eye %v, generated %v", name, k.eyeHeight, s.EyeHeight)
			}
			if k.eyeHeight == 0 && !same(k.height*0.85, s.EyeHeight) {
				t.Errorf("%s: no eye height, height*0.85 = %v, generated %v", name, k.height*0.85, s.EyeHeight)
			}
			if r := MobTrackingRange(id); r != s.TrackingRange {
				t.Errorf("%s: tracking range %d, generated %d", name, r, s.TrackingRange)
			}
			if u := MobUpdateInterval(id); u != s.UpdateInterval {
				t.Errorf("%s: update interval %d, generated %d", name, u, s.UpdateInterval)
			}
			if k.name != "" {
				if got := (protocol.Text{Translate: "entity.minecraft." + name[len("minecraft:"):]}).Plain(); got != k.name {
					t.Errorf("%s: name %q, language %q", name, k.name, got)
				}
			}
		}
	}
	for _, c := range []struct {
		id            registry.EntityType
		rng, interval int
		checkInterval bool
	}{
		{registry.EntityTypeTnt, TNTTrackingRange, TNTUpdateInterval, true},
		{registry.EntityTypeFireworkRocket, FireworkTrackingRange, FireworkUpdateInterval, true},
		{registry.EntityTypePlayer, PlayerTrackingRange, PlayerUpdateInterval, true},
		{registry.EntityTypeFallingBlock, FallingBlockTrackingRange, FallingBlockUpdateInterval, true},
		{registry.EntityTypeFallingBlock, FallingTrackingRange, FallingUpdateInterval, true},
		{registry.EntityTypeItem, ItemTrackingRange, ItemUpdateInterval, true},
		{registry.EntityTypePainting, PaintingTrackingRange, 0, false},
		{registry.EntityTypeItemFrame, ItemFrameTrackingRange, 0, false},
		{registry.EntityTypeGlowItemFrame, ItemFrameTrackingRange, 0, false},
		{registry.EntityTypeArmorStand, ArmorStandTrackingRange, ArmorStandInterval, true},
		{registry.EntityTypeOakBoat, BoatTrackingRange, BoatUpdateInterval, true},
		{registry.EntityTypeMinecart, MinecartTrackingRange, MinecartUpdateInterval, true},
		{registry.EntityTypeEndCrystal, EndCrystalTrackingRange, 0, false},
		{registry.EntityTypeEvokerFangs, FangsTracking, FangsUpdateInterval, true},
		{registry.EntityTypeEyeOfEnder, EyeTrackingRange, EyeInterval, true},
		{registry.EntityTypeMannequin, MannequinTrackingRange, MannequinInterval, true},
		{registry.EntityTypeLightningBolt, LightningTrackingRange, 0, false},
		{registry.EntityTypeExperienceOrb, OrbTracking, OrbInterval, true},
		{registry.EntityTypeFishingBobber, BobberTracking, BobberInterval, true},
		{registry.EntityTypeArrow, ArrowTracking, ArrowInterval, true},
		{registry.EntityTypeSnowball, ThrownTracking, ThrownInterval, true},
		{registry.EntityTypeShulkerBullet, ThrownShulkerBullet.TrackingRange(), ThrownShulkerBullet.UpdateInterval(), true},
		{registry.EntityTypeMarker, FixtureTrackingRange(FixtureMarker), 0, false},
		{registry.EntityTypeOminousItemSpawner, FixtureTrackingRange(FixtureOminousItemSpawner), 0, false},
		{registry.EntityTypeTextDisplay, FixtureTrackingRange(FixtureTextDisplay), 0, false},
	} {
		s := c.id.Size()
		if s.TrackingRange != c.rng || (c.checkInterval && s.UpdateInterval != c.interval) {
			t.Errorf("%s: hand %d/%d, generated %d/%d", c.id.Name(), c.rng, c.interval, s.TrackingRange, s.UpdateInterval)
		}
	}
	if !SpectatableType("minecraft:marker") == (registry.EntityTypeMarker.Size().TrackingRange != 0) {
		t.Error("marker spectatable disagrees with its tracking range")
	}
}
