package terrain

func (n *NoiseChunk) SampleDensity() []float32 {
	buf := n.ctx.acquire(n.volume.Size())
	n.state.Router.FinalDensity.SampleVolume(n.ctx, buf, n.volume)
	return buf
}

func (n *NoiseChunk) Recycle() {
	n.aquifer.recycle()
	n.ctx.recycle()
}

func (n *NoiseChunk) ReleaseDensity(buf []float32) { n.ctx.release(buf) }

func (n *NoiseChunk) DoFill(density []float32, set func(x, y, z int32, s Substance)) {
	v := n.volume
	for z := range v.SizeZ {
		bz := v.BlockZ(z)
		for x := range v.SizeX {
			bx := v.BlockX(x)
			for y := v.SizeY - 1; y >= 0; y-- {
				by := v.BlockY(y)
				set(bx, by, bz, n.aquifer.ComputeSubstance(bx, by, bz, float64(density[v.Index(x, y, z)])))
			}
		}
	}
}
