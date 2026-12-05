package rules

const ItemFrameDepth = 0.0625

const ItemFrameWidth = 0.75

const ItemFrameMapWidth = 1.0

func ItemFrameBox(x, y, z, dir int32, framedMap bool) (minX, minY, minZ, maxX, maxY, maxZ float64) {

	step := dirDeltas[int(dir)]
	cx := float64(x) + 0.5 - float64(step[0])*0.46875
	cy := float64(y) + 0.5 - float64(step[1])*0.46875
	cz := float64(z) + 0.5 - float64(step[2])*0.46875
	width := ItemFrameWidth
	if framedMap {
		width = ItemFrameMapWidth
	}
	xSize, ySize, zSize := width, width, width
	switch {
	case step[0] != 0:
		xSize = ItemFrameDepth
	case step[1] != 0:
		ySize = ItemFrameDepth
	default:
		zSize = ItemFrameDepth
	}
	return cx - xSize/2, cy - ySize/2, cz - zSize/2,
		cx + xSize/2, cy + ySize/2, cz + zSize/2
}

func ItemFrameSupportCell(x, y, z, dir int32) [3]int32 {
	step := dirDeltas[int(dir)]
	return [3]int32{x - step[0], y - step[1], z - step[2]}
}
