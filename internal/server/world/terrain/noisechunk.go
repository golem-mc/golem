package terrain

type NoiseChunk struct {
	state   *RandomState
	volume  Volume
	ctx     *Context
	aquifer *Aquifer
}

func NewNoiseChunk(rs *RandomState, b *Beardifier, v Volume) *NoiseChunk {
	pool := 0
	if v.Size() >= 1<<12 {
		pool = 1
	}
	n := &NoiseChunk{state: rs, volume: v, ctx: newContext(b, pool)}
	global := NewFluidPicker(rs.SeaLevel, rs.defaultFluid)
	if rs.Router.Aquifer != nil {
		n.aquifer = NewAquifer(n.ctx, rs.Router.Aquifer, rs.RandomFactory("minecraft:aquifer"), v, global)
	} else {
		n.aquifer = NewDisabledAquifer(global)
	}
	return n
}

func (rs *RandomState) ChunkVolume(chunkX, chunkZ int32) Volume {
	return NewVolume(16, rs.Height, 16, chunkX*16, rs.MinY, chunkZ*16)
}

func (n *NoiseChunk) Volume() Volume { return n.volume }

func (n *NoiseChunk) Aquifer() *Aquifer { return n.aquifer }

func (n *NoiseChunk) Context() *Context { return n.ctx }
