package rules

import "math"

func MinecartRailSpot(x, y, z int32, shape string) (float64, float64, float64) {
	offset := 0.0
	if isAscendingShape(shape) {
		offset = 0.5
	}
	return float64(x) + 0.5, float64(y) + 0.0625 + offset, float64(z) + 0.5
}

func isAscendingShape(shape string) bool {
	switch shape {
	case "ascending_east", "ascending_west", "ascending_north", "ascending_south":
		return true
	}
	return false
}

func MinecartDismountSpot(w BoatWorld, x, y, z float64, dx, dz int32, poses []DismountPose) (px, py, pz float64) {
	cx, cy, cz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	offsets := dismountOffsets(dx, dz)
	for _, p := range poses {
		halfW := p.Dims.Width / 2

		heights := []int32{0, 1, -1}
		if p.Dims.Height <= 1 {
			heights = heights[:2]
		}
		for _, height := range heights {
			for _, off := range offsets {
				tx, ty, tz := cx+off[0], cy+height, cz+off[1]
				floor := DismountHeightAt(w, tx, ty, tz)
				if !CanDismountInBlock(floor) {
					continue
				}
				loc := [3]float64{float64(tx) + 0.5, float64(ty) + floor, float64(tz) + 0.5}
				if !w.BoxCollides(loc[0]-halfW, loc[1], loc[2]-halfW,
					loc[0]+halfW, loc[1]+p.Dims.Height, loc[2]+halfW) {
					return loc[0], loc[1], loc[2]
				}
			}
		}
	}

	return x, y + 0.7, z
}

func dismountOffsets(dx, dz int32) [8][2]int32 {
	var right [2]int32
	switch {
	case dx == 0 && dz > 0:
		right = [2]int32{-1, 0}
	case dx == 0 && dz < 0:
		right = [2]int32{1, 0}
	case dz == 0 && dx > 0:
		right = [2]int32{0, 1}
	default:
		right = [2]int32{0, -1}
	}
	back := [2]int32{-dx, -dz}
	ahead := [2]int32{dx, dz}
	return [8][2]int32{
		{right[0], right[1]},
		{-right[0], -right[1]},
		{back[0] + right[0], back[1] + right[1]},
		{back[0] - right[0], back[1] - right[1]},
		{ahead[0] + right[0], ahead[1] + right[1]},
		{ahead[0] - right[0], ahead[1] - right[1]},
		{back[0], back[1]},
		{ahead[0], ahead[1]},
	}
}

func AnimalDismountSpot(w BoatWorld, x, y, z float64, dx, dz int32, poses []DismountPose) (px, py, pz float64, ok bool) {
	cx, cy, cz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	offsets := dismountOffsets(dx, dz)
	for _, p := range poses {
		halfW := p.Dims.Width / 2
		for _, off := range offsets {
			tx, tz := cx+off[0], cz+off[1]
			floor := DismountHeightAt(w, tx, cy, tz)
			if !CanDismountInBlock(floor) {
				continue
			}
			lx, ly, lz := float64(tx)+0.5, float64(cy)+floor, float64(tz)+0.5
			if !w.BoxCollides(lx-halfW, ly, lz-halfW, lx+halfW, ly+p.Dims.Height, lz+halfW) {
				return lx, ly, lz, true
			}
		}
	}
	return 0, 0, 0, false
}
