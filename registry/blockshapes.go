package registry

var blockShapes = func() []uint16 {
	shapes := make([]uint16, len(stateByID))
	for _, e := range blockShapeEntries {
		shapes[e.state] = e.shape + 1
	}
	return shapes
}()

// BlockShapeBoxes gives a block state's collision boxes in 32nds of a block, as the vanilla server's own getCollisionShape read them, and false when the state's family is not one the generated table carries.
func BlockShapeBoxes(state uint16) ([][6]int8, bool) {
	if int(state) >= len(blockShapes) {
		return nil, false
	}
	shape := blockShapes[state]
	if shape == 0 {
		return nil, false
	}
	return blockShapeBoxes[shape-1], true
}
