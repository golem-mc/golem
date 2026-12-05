package rules

type BlockReader interface {
	BlockAt(x, y, z int32) uint16
}

type FireWorld interface {
	BlockAt(x, y, z int32) uint16
	VoidY() int32
}
