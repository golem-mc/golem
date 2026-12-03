package rules

import (
	"math/rand"
	"sync"
	"testing"

	"github.com/golem-mc/golem/registry"
)

type scatterBlocks struct{ seed int64 }

func (s scatterBlocks) BlockAt(x, y, z int32) uint16 {
	h := rand.New(rand.NewSource(s.seed + int64(x)*73856093 ^ int64(y)*19349663 ^ int64(z)*83492791)).Intn(5)
	if h == 0 {
		return registry.BlockStone.DefaultState()
	}
	return 0
}

// TestCachedBlocksKeepExposure checks the cache changes no exposure.
func TestCachedBlocksKeepExposure(t *testing.T) {
	raw := scatterBlocks{seed: 7}
	c := NewCachedBlocks(raw, 0.5, 64, 0.5, 9)
	defer c.Release()
	rng := rand.New(rand.NewSource(1))
	for range 300 {
		x, y, z := rng.Float64()*30-15, 64+rng.Float64()*20-10, rng.Float64()*30-15
		want := ExplosionExposure(raw, x, y, z, x+0.98, y+0.98, z+0.98, 0.5, 64, 0.5)
		if got := ExplosionExposure(c, x, y, z, x+0.98, y+0.98, z+0.98, 0.5, 64, 0.5); got != want {
			t.Fatalf("box at %v,%v,%v: cached %v, raw %v", x, y, z, got, want)
		}
	}
}

// TestPrefilledBlocksKeepExposure checks concurrent reads from a prefilled box
// match the underlying reader.
func TestExplosionExposureConcurrentPrefilledReads(t *testing.T) {
	raw := scatterBlocks{seed: 7}
	p := NewPrefilledBlocks(raw, -12, 52, -12, 13, 77, 13)
	defer p.Release()

	type sample struct{ x, y, z, want float64 }
	rng := rand.New(rand.NewSource(1))
	samples := make([]sample, 200)
	for i := range samples {
		x, y, z := rng.Float64()*20-10, 64+rng.Float64()*16-8, rng.Float64()*20-10
		samples[i] = sample{x, y, z, ExplosionExposure(raw, x, y, z, x+0.98, y+0.98, z+0.98, 0.5, 64.5, 0.5)}
	}

	got := make([]float64, len(samples))
	var wg sync.WaitGroup
	for w := range 4 {
		start, end := w*50, (w+1)*50
		wg.Go(func() {
			for i := start; i < end; i++ {
				s := samples[i]
				got[i] = ExplosionExposure(p, s.x, s.y, s.z, s.x+0.98, s.y+0.98, s.z+0.98, 0.5, 64.5, 0.5)
			}
		})
	}
	wg.Wait()
	for i, s := range samples {
		if got[i] != s.want {
			t.Fatalf("sample %d at %v,%v,%v: prefilled %v, raw %v", i, s.x, s.y, s.z, got[i], s.want)
		}
	}
}

// vanilla: ServerExplosion.getSeenPercent, AABB.clipPoint
func TestExplosionExposureEndpoint(t *testing.T) {
	raw := testWorld{{0, 0, 0}: registry.BlockStone.DefaultState()}
	prefilled := NewPrefilledBlocks(raw, -11, 0, 0, 3, 1, 1)
	defer prefilled.Release()

	for _, tt := range []struct {
		name     string
		from, to [3]float64
		want     float64
	}{
		{"corner at endpoint", [3]float64{2.25, 1.5, 0.5}, [3]float64{1, 1, 1}, 1},
		{"west face at endpoint", [3]float64{-1.25, 0.5, 0.5}, [3]float64{0, 0.5, 0.5}, 1},
		{"west face after many cells", [3]float64{-10.25, 0.5, 0.5}, [3]float64{0, 0.5, 0.5}, 1},
		{"end inside stone", [3]float64{2.25, 1.5, 0.5}, [3]float64{0.5, 0.5, 0.75}, 0},
		{"through stone", [3]float64{2.25, 0.5, 0.5}, [3]float64{-0.5, 0.5, 0.5}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x, y, z := tt.from[0], tt.from[1], tt.from[2]
			for _, reader := range []BlockReader{raw, prefilled} {
				if got := ExplosionExposure(reader, x, y, z, x, y, z, tt.to[0], tt.to[1], tt.to[2]); got != tt.want {
					t.Errorf("%T exposure from %v to %v = %v, want %v", reader, tt.from, tt.to, got, tt.want)
				}
			}
		})
	}
}

func TestExplosionExposurePrefilledLayers(t *testing.T) {
	stone := registry.BlockStone.DefaultState()
	water := registry.BlockWater.DefaultState()
	blocks := stubBlocks{{0, -30, 0}: stone, {1, 49, 0}: stone, {1, 50, 0}: water}
	p := NewPrefilledBlocks(blocks, 0, -30, 0, 3, 50, 1)
	if p.colliderCount != 2 || !p.hasColliderInY(-40, -30) || !p.hasColliderInY(49, 60) ||
		p.hasColliderInY(-40, -31) || p.hasColliderInY(-29, 48) || p.hasColliderInY(50, 60) {
		t.Errorf("unexpected collision layer summary (collider count %d)", p.colliderCount)
	}
	p.Release()

	p = NewPrefilledBlocks(stubBlocks{{1, 50, 0}: stone}, 0, -30, 0, 3, 50, 1)
	defer p.Release()
	if p.colliderCount != 1 || p.hasColliderInY(-30, 49) || !p.hasColliderInY(50, 50) {
		t.Errorf("unexpected collision layer summary after refill (collider count %d)", p.colliderCount)
	}
}

func TestExplosionExposurePrefilled(t *testing.T) {
	stone := registry.BlockStone.DefaultState()
	for _, tc := range []struct {
		name   string
		cell   [3]int32
		center [3]float64
		want   float64
	}{
		{"clear Y band", [3]int32{0, -1, 0}, [3]float64{1.25, 1.25, 1.25}, 1},
		{"solid centre", [3]int32{1, 1, 1}, [3]float64{1.25, 1.25, 1.25}, 0},
		{"edge tie misses centre cell", [3]int32{1, 1, 1}, [3]float64{1, 1, 1}, 1},
		{"edge tie misses cell below Y band", [3]int32{0, 0, 0}, [3]float64{1, 1, 1}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewPrefilledBlocks(stubBlocks{tc.cell: stone}, 0, -1, 0, 2, 1, 1)
			defer p.Release()
			x, y, z := tc.center[0], tc.center[1], tc.center[2]
			if got := ExplosionExposure(p, 2.25, 1.5, 0.5, 2.25, 1.5, 0.5, x, y, z); got != tc.want {
				t.Errorf("exposure = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSightBlockedPrefilledEndpoints(t *testing.T) {
	stone := registry.BlockStone.DefaultState()
	blocks := stubBlocks{{-1, 0, 1}: stone, {2, 0, 0}: stone}
	p := NewPrefilledBlocks(blocks, -1, 0, -1, 1, 0, 1)
	defer p.Release()

	for _, tc := range []struct {
		name  string
		start [2]float64
		end   [2]float64
		want  bool
	}{
		{"inside clear", [2]float64{-0.75, -0.75}, [2]float64{1.25, 1.25}, false},
		{"inside blocked", [2]float64{-0.75, -0.75}, [2]float64{-0.75, 1.25}, true},
		{"end outside", [2]float64{-0.75, 1.25}, [2]float64{-2.25, 1.25}, true},
		{"start outside", [2]float64{-2.25, 1.25}, [2]float64{1.25, 1.25}, true},
		{"outside stone counts as air", [2]float64{-0.75, 0.25}, [2]float64{2.25, 0.25}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sightBlocked(p, tc.start[0], 0.5, tc.start[1], tc.end[0], 0.5, tc.end[1]); got != tc.want {
				t.Errorf("blocked = %v, want %v", got, tc.want)
			}
		})
	}
}
