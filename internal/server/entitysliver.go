package server

// Copy a target under its kind lock for the sweep and deferred hurt.
type entitySliver struct {
	id                                 int32
	typ                                int32
	fixed                              bool
	minX, minY, minZ, maxX, maxY, maxZ float64
}
