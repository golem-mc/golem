package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

func BenchmarkClipFall(b *testing.B) {
	w := world.NewDimensionWorld(b.TempDir(), true, world.NewFlatGenerator())
	defer w.Close()
	pos := world.ChunkPos{}
	w.Acquire(pos)
	defer w.Release(pos)

	const dy = -0.08
	for _, tc := range []struct {
		name    string
		feetY   float64
		wantY   float64
		blocked bool
	}{
		{"floor", 64, 64, true},
		{"air", 68, 68 + dy, false},
		{"landing", 64.04, 64, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			landY, blocked := clipFall(w, collideCtx{}, 8.5, 8.5, 0.45, tc.feetY, dy)
			if landY != tc.wantY || blocked != tc.blocked {
				b.Fatalf("clipFall at %g = (%g, %t), want (%g, %t)", tc.feetY, landY, blocked, tc.wantY, tc.blocked)
			}
			b.ReportAllocs()
			for b.Loop() {
				clipFall(w, collideCtx{}, 8.5, 8.5, 0.45, tc.feetY, dy)
			}
		})
	}
}

// BenchmarkClipMoveFlatGround includes the cell gather shared by a walking
// mob's vertical and horizontal clips, including its step-up window.
func BenchmarkClipMoveFlatGround(b *testing.B) {
	w := world.NewDimensionWorld(b.TempDir(), true, world.NewFlatGenerator())
	defer w.Close()
	for _, pos := range []world.ChunkPos{{}, {-1, 0}, {0, -1}, {-1, -1}} {
		w.Acquire(pos)
		defer w.Release(pos)
	}
	for _, tc := range []struct {
		name string
		x, z float64
	}{
		{"section-centre", 8.5, 8.5},
		{"section-corner", 0.5, 0.5},
	} {
		b.Run(tc.name, func(b *testing.B) {
			box := AABB{tc.x - 0.45, 64, tc.z - 0.45, tc.x + 0.45, 65.4, tc.z + 0.45}
			b.ReportAllocs()
			for b.Loop() {
				cells := gatherMoveCells(w, box, 0.1, -0.08, 0.07, 0.6)
				ctx := collideCtx{noBorder: true, moveCells: &cells}
				moved, _, _ := clipMove(w, ctx, box, axisY, -0.08)
				moved, _, _ = clipMove(w, ctx, moved, axisX, 0.1)
				clipMove(w, ctx, moved, axisZ, 0.07)
				cells.release()
			}
		})
	}
}

// BenchmarkClipMoveMixedHulls clips a walking box against a tall far hull and
// a low near one, in both orders, so the obstacle top resets on each.
func BenchmarkClipMoveMixedHulls(b *testing.B) {
	pig := AABB{0, 63.6, 0, 0.6, 64.4, 0.6}
	near := AABB{0.7, 63, 0, 1.7, 64, 1}
	far := AABB{1.1, 63, 0, 2.1, 66, 1}
	for _, tc := range []struct {
		name  string
		hulls []AABB
	}{
		{"far-first", []AABB{far, near}},
		{"near-first", []AABB{near, far}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			w := hullWorld{testWorld: newTestWorld(), hulls: tc.hulls}
			b.ReportAllocs()
			for b.Loop() {
				clipMove(w, collideCtx{}, pig, axisX, 1)
			}
		})
	}
}

func BenchmarkOverlapsSolid(b *testing.B) {
	w := world.NewDimensionWorld(b.TempDir(), true, world.NewFlatGenerator())
	defer w.Close()
	pos := world.ChunkPos{}
	w.Acquire(pos)
	defer w.Release(pos)
	w.SetBlock(5, 64, 5, defaultState(b, "minecraft:stone"))
	w.SetBlock(6, 64, 5, defaultState(b, "minecraft:oak_fence"))

	for _, tc := range []struct {
		name string
		x    float64
	}{
		{"resting_on_stone", 5.5},
		{"beside_fence", 6.75},
	} {
		b.Run(tc.name, func(b *testing.B) {
			item := Item{X: tc.x, Y: 65 + halfSize, Z: 5.5}
			box := item.itemBox()
			box.deflate(physicsEpsilon)
			if overlapsSolid(w, noCtx, box) {
				b.Fatal("item overlaps a block")
			}
			b.ReportAllocs()
			for b.Loop() {
				overlapsSolid(w, noCtx, box)
			}
		})
	}
}
