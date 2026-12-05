package terrain

type noiseLayer struct {
	noise     Noise
	frequency float64
	amplitude float32
}

type NoiseStack struct{ layers []noiseLayer }

type NoiseStackBuilder struct{ layers []noiseLayer }

func (b *NoiseStackBuilder) Add(n Noise, frequency float64, amplitude float32) *NoiseStackBuilder {
	b.layers = append(b.layers, noiseLayer{n, frequency, amplitude})
	return b
}

func (b *NoiseStackBuilder) AddStack(s *NoiseStack, frequency float64, amplitude float32) *NoiseStackBuilder {
	for _, l := range s.layers {
		b.layers = append(b.layers, noiseLayer{l.noise, l.frequency * frequency, float32(l.amplitude * amplitude)})
	}
	return b
}

func (b *NoiseStackBuilder) Build() *NoiseStack { return &NoiseStack{layers: b.layers} }

func (s *NoiseStack) Layers() int { return len(s.layers) }

func (s *NoiseStack) Get3D(x, y, z float64) float32 {
	var value float32
	for _, l := range s.layers {
		value += float32(l.amplitude * l.noise.Get3D(x*l.frequency, y*l.frequency, z*l.frequency))
	}
	return value
}

func (s *NoiseStack) Get2D(x, y float64) float32 {
	var value float32
	for _, l := range s.layers {
		value += float32(l.amplitude * l.noise.Get2D(x*l.frequency, y*l.frequency))
	}
	return value
}

func (s *NoiseStack) AddToVolume(out []float32, v Volume, xzScale, yScale float64, amplitude float32) {
	for _, l := range s.layers {
		l.noise.AddToVolume(out, v, xzScale*l.frequency, yScale*l.frequency, float32(amplitude*l.amplitude))
	}
}
