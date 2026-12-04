package entity

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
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
		name := protocol.Text{Translate: "entity.minecraft." + strings.TrimPrefix(id.Name(), "minecraft:")}.Plain()
		m := NewMob(id, 1, 0.5, 64, 0.5, 1)
		aw, ah, ae := m.BbWidth(), m.BbHeight(), m.EyeHeight()
		m.SetBaby(true)
		bw, bh, be := m.BbWidth(), m.BbHeight(), m.EyeHeight()
		x, z := clampedStand(id, 0, 15, ChunkPos{})
		fmt.Fprintf(&b, "%s %q adult %s %s %s baby %s %s %s edge %s %s fire=%t track=%d/%d\n",
			registry.EntityType(id).Name(), name, f(aw), f(ah), f(ae), f(bw), f(bh), f(be), f(x), f(z),
			k.fireImmune, id.Size().TrackingRange, id.Size().UpdateInterval)
	}
	for _, c := range []struct {
		id         registry.EntityType
		noInterval bool
	}{
		{registry.EntityTypeTnt, false},
		{registry.EntityTypeFireworkRocket, false},
		{registry.EntityTypePlayer, false},
		{registry.EntityTypeFallingBlock, false},
		{registry.EntityTypeFallingBlock, false},
		{registry.EntityTypeItem, false},
		{registry.EntityTypePainting, true},
		{registry.EntityTypeItemFrame, true},
		{registry.EntityTypeArmorStand, false},
		{registry.EntityTypeOakBoat, false},
		{registry.EntityTypeMinecart, false},
		{registry.EntityTypeEndCrystal, true},
		{registry.EntityTypeEvokerFangs, false},
		{registry.EntityTypeEyeOfEnder, false},
		{registry.EntityTypeMannequin, false},
		{registry.EntityTypeLightningBolt, true},
		{registry.EntityTypeExperienceOrb, false},
		{registry.EntityTypeFishingBobber, false},
		{registry.EntityTypeArrow, false},
	} {
		interval := c.id.Size().UpdateInterval
		if c.noInterval {
			interval = -1
		}
		fmt.Fprintf(&b, "%s track=%d/%d\n", c.id.Name(), c.id.Size().TrackingRange, interval)
	}
	for k := range ThrownLlamaSpit + 1 {
		fmt.Fprintf(&b, "thrown %d track=%d/%d\n", k, k.Size().TrackingRange, k.Size().UpdateInterval)
	}
	for _, name := range []string{FixtureOminousItemSpawner, FixtureCushion, FixtureBlockDisplay, FixtureItemDisplay,
		FixtureTextDisplay, FixtureInteraction, FixtureMarker} {
		id, _ := registry.EntityTypeByName(name)
		fmt.Fprintf(&b, "%s track=%d spectatable=%t\n", name, id.Size().TrackingRange, id.Size().TrackingRange != 0)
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
