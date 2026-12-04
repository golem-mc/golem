package protocol

func PackPosDiff(x, y, z, tx, ty, tz, rx, ry, rz int32) int32 {
	return (tx-x+rx)&0xFF<<16 | (ty-y+ry)&0xFF<<8 | (tz-z+rz)&0xFF
}

func ClampedPackPosDiff(x, y, z, tx, ty, tz int32) int32 {
	c := func(d int32) int32 { return max(-127, min(127, d)) }
	return PackPosDiff(0, 0, 0, c(tx-x), c(ty-y), c(tz-z), 127, 127, 127)
}
