package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/server/blocklogic"
)

type PaintingCandidate struct {
	Variant int32
	Width   int32
	Height  int32
}

func ChoosePainting(candidates []PaintingCandidate, survives func(PaintingCandidate) bool, pick func(n int) int) (PaintingCandidate, bool) {
	fitting := make([]PaintingCandidate, 0, len(candidates))
	for _, c := range candidates {
		if survives(c) {
			fitting = append(fitting, c)
		}
	}
	if len(fitting) == 0 {
		return PaintingCandidate{}, false
	}
	largest := 0
	for _, c := range fitting {
		largest = max(largest, int(c.Width)*int(c.Height))
	}
	largestFitting := fitting[:0]
	for _, c := range fitting {
		if int(c.Width)*int(c.Height) == largest {
			largestFitting = append(largestFitting, c)
		}
	}
	chosen := pick(len(largestFitting))
	if chosen < 0 || chosen >= len(largestFitting) {
		return PaintingCandidate{}, false
	}
	return largestFitting[chosen], true
}

func PaintingBox(x, y, z, dir, width, height int32) (minX, minY, minZ, maxX, maxY, maxZ float64) {

	step := dirDeltas[int(dir)]
	cx := float64(x) + 0.5 - float64(step[0])*0.46875
	cy := float64(y) + 0.5 - float64(step[1])*0.46875
	cz := float64(z) + 0.5 - float64(step[2])*0.46875

	left := dirDeltas[blocklogic.CounterClockwise(int(dir))]
	if width%2 == 0 {
		cx += float64(left[0]) * 0.5
		cz += float64(left[2]) * 0.5
	}
	if height%2 == 0 {
		cy += 0.5
	}

	xSize, zSize := float64(width), float64(width)
	if step[0] != 0 {
		xSize = 0.0625
	}
	if step[2] != 0 {
		zSize = 0.0625
	}
	return cx - xSize/2, cy - float64(height)/2, cz - zSize/2,
		cx + xSize/2, cy + float64(height)/2, cz + zSize/2
}

const cellShave = 1e-7

func paintingCells(minX, minY, minZ, maxX, maxY, maxZ float64) [][3]int32 {
	var cells [][3]int32
	for y := int32(math.Floor(minY + cellShave)); y <= int32(math.Floor(maxY-cellShave)); y++ {
		for z := int32(math.Floor(minZ + cellShave)); z <= int32(math.Floor(maxZ-cellShave)); z++ {
			for x := int32(math.Floor(minX + cellShave)); x <= int32(math.Floor(maxX-cellShave)); x++ {
				cells = append(cells, [3]int32{x, y, z})
			}
		}
	}
	return cells
}

func PaintingFrontCells(x, y, z, dir, width, height int32) [][3]int32 {
	return paintingCells(PaintingBox(x, y, z, dir, width, height))
}

func PaintingSupportCells(x, y, z, dir, width, height int32) [][3]int32 {
	minX, minY, minZ, maxX, maxY, maxZ := PaintingBox(x, y, z, dir, width, height)

	step := dirDeltas[int(dir)]
	minX -= float64(step[0]) * 0.5
	maxX -= float64(step[0]) * 0.5
	minY -= float64(step[1]) * 0.5
	maxY -= float64(step[1]) * 0.5
	minZ -= float64(step[2]) * 0.5
	maxZ -= float64(step[2]) * 0.5
	return paintingCells(minX, minY, minZ, maxX, maxY, maxZ)
}

func BoxesIntersect(minA, maxA, minB, maxB [3]float64) bool {
	return minA[0] < maxB[0] && maxA[0] > minB[0] &&
		minA[1] < maxB[1] && maxA[1] > minB[1] &&
		minA[2] < maxB[2] && maxA[2] > minB[2]
}
