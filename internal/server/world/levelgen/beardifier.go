package levelgen

import "math"

const beardKernelRadius = 12

type BeardRigid struct {
	Box              BoundingBox
	Adjustment       TerrainAdjustment
	GroundLevelDelta int
}

type BeardJunction struct{ X, GroundY, Z int }

type BeardPiece struct {
	Box              BoundingBox
	Adjustment       TerrainAdjustment
	Rigid            bool
	GroundLevelDelta int
	Junctions        []BeardJunction
}

func BeardNear(cx, cz int32) BoundingBox {
	minX, minZ := int(cx)*16, int(cz)*16
	return BoundingBox{minX - beardKernelRadius, math.MinInt32, minZ - beardKernelRadius,
		minX + 15 + beardKernelRadius, math.MaxInt32, minZ + 15 + beardKernelRadius}
}

func (b BoundingBox) Intersects(o BoundingBox) bool { return b.intersects(o) }

func SelectBeards(near BoundingBox, pieces []BeardPiece) ([]BeardRigid, []BeardJunction) {
	var rigids []BeardRigid
	var junctions []BeardJunction
	for _, p := range pieces {
		if p.Rigid {
			rigids = append(rigids, BeardRigid{p.Box, p.Adjustment, p.GroundLevelDelta})
		}
		for _, j := range p.Junctions {
			if j.X > near.MinX && j.Z > near.MinZ && j.X < near.MaxX && j.Z < near.MaxZ {
				junctions = append(junctions, j)
			}
		}
	}
	return rigids, junctions
}
