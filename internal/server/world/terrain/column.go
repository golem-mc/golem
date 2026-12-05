package terrain

type NoiseColumn struct {
	MinY   int32
	Blocks []Material
}

func (rs *RandomState) BaseColumn(x, z, minY, height int32) *NoiseColumn {
	bottom, top := max(rs.MinY, minY), min(rs.MinY+rs.Height, minY+height)
	if top <= bottom {
		return nil
	}
	col := &NoiseColumn{MinY: bottom, Blocks: make([]Material, top-bottom)}
	rs.iterateNoiseColumn(x, z, bottom, top-bottom, func(y int32, m Material) bool {
		col.Blocks[y-bottom] = m
		return false
	})
	return col
}

func (rs *RandomState) BaseHeight(x, z, minY, height int32, opaque func(Material) bool) int32 {
	bottom, top := max(rs.MinY, minY), min(rs.MinY+rs.Height, minY+height)
	if top <= bottom {
		return minY
	}
	y, ok := rs.iterateNoiseColumn(x, z, bottom, top-bottom, func(_ int32, m Material) bool { return opaque(m) })
	if !ok {
		return minY
	}
	return y + 1
}

func (rs *RandomState) iterateNoiseColumn(x, z, minY, height int32, visit func(int32, Material) bool) (int32, bool) {
	n := NewNoiseChunk(rs, nil, NewVolume(1, height, 1, x, minY, z))
	defer n.Recycle()
	density := n.SampleDensity()
	defer n.ReleaseDensity(density)
	for i := height - 1; i >= 0; i-- {
		y := minY + i
		m, ok := substanceMaterial(n.aquifer.ComputeSubstance(x, y, z, float64(density[i])))
		if !ok {
			m = rs.Materials.defaultMat
		}
		if visit(y, m) {
			return y, true
		}
	}
	return 0, false
}

func (rs *RandomState) TopDefaultY(x, z int32) int32 {
	n := NewNoiseChunk(rs, nil, NewVolume(1, rs.Height, 1, x, rs.MinY, z))
	defer n.Recycle()
	density := n.SampleDensity()
	defer n.ReleaseDensity(density)
	for i := rs.Height - 1; i >= 0; i-- {
		y := rs.MinY + i
		if n.aquifer.ComputeSubstance(x, y, z, float64(density[i])) == SubstanceDefault {
			return y
		}
	}
	return rs.MinY
}
