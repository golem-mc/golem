package entity

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/golem-mc/golem/registry"
)

const entitySizesGolden = "testdata/entitysizes.golden"

func TestEntitySizesGolden(t *testing.T) {
	var b strings.Builder
	f := func(v float64) string { return fmt.Sprintf("%v/%016x", v, math.Float64bits(v)) }
	for id := range MobType(registry.EntityTypeCount) {
		k := lookupKind(id)
		if k == nil {
			continue
		}
		name, _ := MobName(id)
		m := NewMob(id, 1, 0.5, 64, 0.5, 1)
		aw, ah, ae := m.BbWidth(), m.BbHeight(), m.EyeHeight()
		m.SetBaby(true)
		bw, bh, be := m.BbWidth(), m.BbHeight(), m.EyeHeight()
		x, z := clampedStand(id, 0, 15, ChunkPos{})
		fmt.Fprintf(&b, "%s %q adult %s %s %s baby %s %s %s edge %s %s fire=%t track=%d/%d\n",
			registry.EntityType(id).Name(), name, f(aw), f(ah), f(ae), f(bw), f(bh), f(be), f(x), f(z),
			k.fireImmune, MobTrackingRange(id), MobUpdateInterval(id))
	}
	for _, c := range []struct {
		id            registry.EntityType
		rng, interval int
	}{
		{registry.EntityTypeTnt, TNTTrackingRange, TNTUpdateInterval},
		{registry.EntityTypeFireworkRocket, FireworkTrackingRange, FireworkUpdateInterval},
		{registry.EntityTypePlayer, PlayerTrackingRange, PlayerUpdateInterval},
		{registry.EntityTypeFallingBlock, FallingBlockTrackingRange, FallingBlockUpdateInterval},
		{registry.EntityTypeFallingBlock, FallingTrackingRange, FallingUpdateInterval},
		{registry.EntityTypeItem, ItemTrackingRange, ItemUpdateInterval},
		{registry.EntityTypePainting, PaintingTrackingRange, -1},
		{registry.EntityTypeItemFrame, ItemFrameTrackingRange, -1},
		{registry.EntityTypeArmorStand, ArmorStandTrackingRange, ArmorStandInterval},
		{registry.EntityTypeOakBoat, BoatTrackingRange, BoatUpdateInterval},
		{registry.EntityTypeMinecart, MinecartTrackingRange, MinecartUpdateInterval},
		{registry.EntityTypeEndCrystal, EndCrystalTrackingRange, -1},
		{registry.EntityTypeEvokerFangs, FangsTracking, FangsUpdateInterval},
		{registry.EntityTypeEyeOfEnder, EyeTrackingRange, EyeInterval},
		{registry.EntityTypeMannequin, MannequinTrackingRange, MannequinInterval},
		{registry.EntityTypeLightningBolt, LightningTrackingRange, -1},
		{registry.EntityTypeExperienceOrb, OrbTracking, OrbInterval},
		{registry.EntityTypeFishingBobber, BobberTracking, BobberInterval},
		{registry.EntityTypeArrow, ArrowTracking, ArrowInterval},
	} {
		fmt.Fprintf(&b, "%s track=%d/%d\n", c.id.Name(), c.rng, c.interval)
	}
	for k := range ThrownLlamaSpit + 1 {
		fmt.Fprintf(&b, "thrown %d track=%d/%d\n", k, k.TrackingRange(), k.UpdateInterval())
	}
	for _, name := range []string{FixtureOminousItemSpawner, FixtureCushion, FixtureBlockDisplay, FixtureItemDisplay,
		FixtureTextDisplay, FixtureInteraction, FixtureMarker} {
		fmt.Fprintf(&b, "%s track=%d spectatable=%t\n", name, FixtureTrackingRange(name), SpectatableType(name))
	}
	got := b.String()
	if os.Getenv("GOLDEN_UPDATE") != "" {
		fmt.Print(got)
		return
	}
	want, err := os.ReadFile(entitySizesGolden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := range max(len(gl), len(wl)) {
			if i >= len(gl) || i >= len(wl) || gl[i] != wl[i] {
				t.Fatalf("line %d:\n got %q\nwant %q", i+1, gl[min(i, len(gl)-1)], wl[min(i, len(wl)-1)])
			}
		}
	}
}
