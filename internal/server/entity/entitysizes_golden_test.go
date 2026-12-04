package entity

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestEntitySizesGolden(t *testing.T) {
	var got strings.Builder
	for id, k := range kinds {
		if k == nil {
			continue
		}
		typ := MobType(id)
		m := NewMob(typ, 1, 0, 64, 0, 1)
		size := typ.Size()
		name := protocol.Text{Translate: "entity." + strings.Replace(typ.Name(), ":", ".", 1)}.Plain()
		x, z := clampedStand(typ, 0, 15, ChunkPos{})
		fmt.Fprintf(&got, "%s %q %x %x %x %x %x %x %x %x %t %t %d %d",
			typ.Name(), name,
			math.Float64bits(k.width), math.Float64bits(k.height), math.Float64bits(k.eyeHeight),
			math.Float64bits(m.BbWidth()), math.Float64bits(m.BbHeight()), math.Float64bits(m.EyeHeight()),
			math.Float64bits(x), math.Float64bits(z), k.babyable, k.fireImmune, size.TrackingRange, m.UpdateInterval())
		m.SetBaby(true)
		m.cacheBoxDimensions()
		fmt.Fprintf(&got, " %x %x %x\n",
			math.Float64bits(m.BbWidth()), math.Float64bits(m.BbHeight()), math.Float64bits(m.EyeHeight()))
	}
	const path = "testdata/entitysizes.golden"
	golden, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(got.String(), "\n")
	for i, want := range strings.Split(string(golden), "\n") {
		if i >= len(lines) || lines[i] != want {
			t.Fatalf("entity row %d differs from golden data: %q", i, want)
		}
	}
	if got.String() != string(golden) {
		t.Fatal("extra entity rows")
	}
}
