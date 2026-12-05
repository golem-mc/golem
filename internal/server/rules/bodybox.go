package rules

type BodyBox struct {
	X, Y, Z       float64
	Width, Height float64
}

func BodyBoxesReach(bodies []BodyBox, x, y, z int32) bool {
	for _, b := range bodies {
		if b.X+b.Width/2 > float64(x) && b.X-b.Width/2 < float64(x)+1 &&
			b.Y+b.Height > float64(y) && b.Y < float64(y)+1 &&
			b.Z+b.Width/2 > float64(z) && b.Z-b.Width/2 < float64(z)+1 {
			return true
		}
	}
	return false
}

func BodyBoxOfBox(minX, minY, minZ, maxX, maxY, maxZ float64) BodyBox {
	return BodyBox{
		X: (minX + maxX) / 2, Y: minY, Z: (minZ + maxZ) / 2,
		Width: maxX - minX, Height: maxY - minY,
	}
}
