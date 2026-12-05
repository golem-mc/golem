package world

import "math"

func InSendView(pos, center ChunkPos, radius int32) bool {
	return inBufferedView(pos, center, radius, 2)
}

func InViewOf(pos, center ChunkPos, radius int32) bool {
	dx, dz := pos.X-center.X, pos.Z-center.Z
	return Abs32(dx) <= radius && Abs32(dz) <= radius
}

func InChunkTrackingView(pos, center ChunkPos, radius int32) bool {
	return inBufferedView(pos, center, radius, 1)
}

func inBufferedView(pos, center ChunkPos, radius, buffer int32) bool {
	dx := int64(max(0, Abs32(pos.X-center.X)-buffer))
	dz := int64(max(0, Abs32(pos.Z-center.Z)-buffer))
	r := int64(radius)
	return dx*dx+dz*dz < r*r
}

func DistanceTo(pos, center ChunkPos) int {
	dx, dz := int(pos.X-center.X), int(pos.Z-center.Z)
	return dx*dx + dz*dz
}

func ChunkOf(coordinate float64) int32 {
	return int32(math.Floor(coordinate)) >> 4
}

func PackSectionPos(x, y, z int32) int64 {
	return int64(uint64(x&0x3FFFFF)<<42 | uint64(z&0x3FFFFF)<<20 | uint64(y&0xFFFFF))
}

func Abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func SectionOf(x, y, z float64) int64 {
	return PackSectionPos(ChunkOf(x), ChunkOf(y), ChunkOf(z))
}
