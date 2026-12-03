package terrain

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

func TestBeardifierVolumeMatchesSample(t *testing.T) {
	t.Parallel()
	box := levelgen.BoundingBox{MinX: -11, MinY: -32, MinZ: -5, MaxX: -3, MaxY: -24, MaxZ: 5}
	rigids := []levelgen.BeardRigid{
		{Box: box, Adjustment: levelgen.AdjustBury, GroundLevelDelta: 2},
		{Box: box, Adjustment: levelgen.AdjustBeardThin, GroundLevelDelta: -3},
		{Box: box, Adjustment: levelgen.AdjustBeardBox, GroundLevelDelta: 4},
		{Box: box, Adjustment: levelgen.AdjustBeardBox, GroundLevelDelta: 12},
		{Box: box, Adjustment: levelgen.AdjustEncapsulate, GroundLevelDelta: 4},
		{Box: box, Adjustment: levelgen.AdjustNone},
		// Its kernel extends beyond the global affected box.
		{Box: box, Adjustment: levelgen.AdjustBeardThin, GroundLevelDelta: -20},
		{Box: levelgen.BoundingBox{MinX: 45, MinY: -8, MinZ: 35, MaxX: 52, MaxY: -1, MaxZ: 42}, Adjustment: levelgen.AdjustBury},
	}
	junctions := []levelgen.BeardJunction{{X: -6, GroundY: -24, Z: 3}, {X: -8, GroundY: -34, Z: -1}, {X: 45, GroundY: -6, Z: 42}}
	b := NewBeardifier(rigids, junctions)
	for _, tc := range []struct {
		name string
		b    *Beardifier
		v    Volume
	}{
		{"unit", b, NewVolume(44, 64, 39, -28, -62, -18)},
		{"strided", b, Volume{SizeX: 25, SizeY: 16, SizeZ: 23, MinX: -27, MinY: -61, MinZ: -21, StepX: 4, StepY: 5, StepZ: 3}},
		{"between pieces", b, NewVolume(6, 8, 9, 17, -25, 16)},
		{"outside", b, NewVolume(3, 5, 7, -100, -30, -10)},
		{"empty", nil, NewVolume(3, 5, 7, -11, -32, -5)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := BeardifierSampler()
			c := NewContext(tc.b)
			v := tc.v
			out := make([]float32, v.Size())
			for i := range out {
				out[i] = float32(math.NaN())
			}
			s.SampleVolume(c, out, v)
			for z := range v.SizeZ {
				for x := range v.SizeX {
					for y := range v.SizeY {
						bx, by, bz := v.BlockX(x), v.BlockY(y), v.BlockZ(z)
						got := math.Float32bits(out[v.Index(x, y, z)])
						want := math.Float32bits(s.Sample(c, bx, by, bz))
						if got != want {
							t.Fatalf("sample at (%d, %d, %d): got %08x, want %08x", bx, by, bz, got, want)
						}
					}
				}
			}
		})
	}
}
