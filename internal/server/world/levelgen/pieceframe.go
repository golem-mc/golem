package levelgen

// PieceFrame is the bounding box and orientation a structure piece places its
// blocks through. Dir is 0..3 for north, east, south, west.
type PieceFrame struct {
	BB  BoundingBox
	Dir int
}

const PieceUnoriented = -1

// MapDir turns a piece-local direction into a world one: mirrored front to
// back when the piece faces south or west, then turned clockwise when it faces
// west or east. vanilla: StructurePiece.setOrientation
func (f PieceFrame) MapDir(d int) int {
	fd, dir := fdir(d), fdir(f.Dir)
	if (dir == dS || dir == dW) && (fd == dN || fd == dS) {
		fd = fd.opposite()
	}
	if dir == dW || dir == dE {
		fd = fd.clockwise()
	}
	return int(fd)
}

// WorldPos is vanilla: StructurePiece.getWorldX, getWorldY, getWorldZ.
func (f PieceFrame) WorldPos(x, y, z int) (int, int, int) {
	if f.Dir == PieceUnoriented {
		return x, y, z
	}
	var wx, wz int
	switch fdir(f.Dir) {
	case dN:
		wx, wz = f.BB.MinX+x, f.BB.MaxZ-z
	case dS:
		wx, wz = f.BB.MinX+x, f.BB.MinZ+z
	case dW:
		wx, wz = f.BB.MaxX-z, f.BB.MinZ+x
	default:
		wx, wz = f.BB.MinX+z, f.BB.MinZ+x
	}
	return wx, y + f.BB.MinY, wz
}
