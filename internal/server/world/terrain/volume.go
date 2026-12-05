package terrain

type Volume struct {
	SizeX, SizeY, SizeZ int32
	MinX, MinY, MinZ    int32
	StepX, StepY, StepZ int32
}

func NewVolume(sizeX, sizeY, sizeZ, minX, minY, minZ int32) Volume {
	return Volume{sizeX, sizeY, sizeZ, minX, minY, minZ, 1, 1, 1}
}

func (v Volume) Index(x, y, z int32) int32 { return y + (x+z*v.SizeX)*v.SizeY }

func (v Volume) BlockX(x int32) int32 { return v.MinX + x*v.StepX }

func (v Volume) BlockY(y int32) int32 { return v.MinY + y*v.StepY }

func (v Volume) BlockZ(z int32) int32 { return v.MinZ + z*v.StepZ }

func (v Volume) Size() int { return int(v.SizeX) * int(v.SizeY) * int(v.SizeZ) }

func (v Volume) IndexOfBlock(x, y, z int32) int32 {
	rx, ry, rz := x-v.MinX, y-v.MinY, z-v.MinZ
	if v.StepX == 1 && v.StepY == 1 && v.StepZ == 1 {
		if rx >= 0 && ry >= 0 && rz >= 0 && rx < v.SizeX && ry < v.SizeY && rz < v.SizeZ {
			return v.Index(rx, ry, rz)
		}
		return -1
	}
	if rx >= 0 && ry >= 0 && rz >= 0 && rx < v.SizeX*v.StepX && ry < v.SizeY*v.StepY && rz < v.SizeZ*v.StepZ &&
		rx%v.StepX == 0 && ry%v.StepY == 0 && rz%v.StepZ == 0 {
		return v.Index(rx/v.StepX, ry/v.StepY, rz/v.StepZ)
	}
	return -1
}
