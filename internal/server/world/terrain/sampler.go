package terrain

import (
	"math"
	"sync"
)

type Sampler interface {
	Sample(c *Context, x, y, z int32) float32
	SampleVolume(c *Context, out []float32, v Volume)
}

func sampleVolumeNaive(c *Context, out []float32, v Volume, s Sampler) {
	index := 0
	for z := range v.SizeZ {
		bz := v.BlockZ(z)
		for x := range v.SizeX {
			bx := v.BlockX(x)
			for y := range v.SizeY {
				out[index] = s.Sample(c, bx, v.BlockY(y), bz)
				index++
			}
		}
	}
}

type cacheCell struct {
	vol    Volume
	buf    []float32
	hasBuf bool
	key    int64
	value  float32
}

type Context struct {
	Beardifier *Beardifier
	caches     []cacheCell
	scratch    [][]float32
	pool       int
}

func NewContext(b *Beardifier) *Context { return newContext(b, 0) }

func newContext(b *Beardifier, pool int) *Context {
	c := &Context{Beardifier: b, caches: []cacheCell{}, pool: pool}
	if s, ok := scratchPools[pool].Get().(*[][]float32); ok {
		c.scratch = *s
	}
	return c
}

var scratchPools [2]sync.Pool

func (c *Context) recycle() {
	for i := range c.caches {
		if b := c.caches[i].buf; b != nil {
			c.scratch = append(c.scratch, b[:cap(b)])
		}
	}
	c.caches = nil
	s := c.scratch
	c.scratch = nil
	scratchPools[c.pool].Put(&s)
}

func NewUncachedContext() *Context { return &Context{} }

func (c *Context) acquire(n int) []float32 {
	best := -1
	for i, b := range c.scratch {
		if cap(b) >= n && (best < 0 || cap(b) < cap(c.scratch[best])) {
			best = i
		}
	}
	if best < 0 {
		return make([]float32, n)
	}
	b := c.scratch[best]
	last := len(c.scratch) - 1
	c.scratch[best] = c.scratch[last]
	c.scratch = c.scratch[:last]
	return b[:n]
}

func (c *Context) release(b []float32) { c.scratch = append(c.scratch, b) }

func (c *Context) cell(id int) *cacheCell {
	if c.caches == nil {
		return nil
	}
	for len(c.caches) <= id {
		c.caches = append(c.caches, cacheCell{value: float32(math.NaN())})
	}
	return &c.caches[id]
}

func blockPosKey(x, y, z int32) int64 {
	return int64(x&0x3FFFFFF)<<38 | int64(z&0x3FFFFFF)<<12 | int64(y&0xFFF)
}

type cacheSampler struct {
	id    int
	input Sampler
}

func (s *cacheSampler) SampleVolume(c *Context, out []float32, v Volume) {
	cell := c.cell(s.id)
	if cell == nil {
		s.input.SampleVolume(c, out, v)
		return
	}
	if !cell.hasBuf || cell.vol != v {
		cell.vol = v
		if cap(cell.buf) >= v.Size() {
			cell.buf = cell.buf[:v.Size()]
		} else {
			if cell.buf != nil {
				c.release(cell.buf)
			}
			cell.buf = c.acquire(v.Size())
		}
		cell.hasBuf = true
		s.input.SampleVolume(c, cell.buf, v)
	}
	copy(out, cell.buf)
}

func (s *cacheSampler) Sample(c *Context, x, y, z int32) float32 {
	cell := c.cell(s.id)
	if cell == nil {
		return s.input.Sample(c, x, y, z)
	}
	key := blockPosKey(x, y, z)
	if cell.key == key && !math.IsNaN(float64(cell.value)) {
		return cell.value
	}
	if cell.hasBuf {
		if i := cell.vol.IndexOfBlock(x, y, z); i != -1 {
			return cell.buf[i]
		}
	}
	value := s.input.Sample(c, x, y, z)
	cell.key = key
	cell.value = value
	return value
}

type graph struct {
	next  int
	cache map[Sampler]*cacheSampler
}

func newGraph() *graph { return &graph{cache: map[Sampler]*cacheSampler{}} }

func (g *graph) Cache(in Sampler) Sampler {
	if s, ok := g.cache[in]; ok {
		return s
	}
	s := &cacheSampler{g.next, in}
	g.next++
	g.cache[in] = s
	return s
}
