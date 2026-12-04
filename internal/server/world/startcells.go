package world

import (
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
)

// startCells memoises the structure start drawn in each placement cell; a draw
// depends only on the seed and the cell, so the cache never changes a result.
type startCells[S any] struct {
	mu                        sync.Mutex
	starts                    map[[2]int32]startCell[S]
	spacing, separation, salt int32
	draw                      func(cx, cz int32) *S
	live                      bool
}

type startCell[S any] struct {
	s      *S
	cx, cz int32
}

func newStartCells[S any](spacing, separation, salt int32, draw func(cx, cz int32) *S) startCells[S] {
	return startCells[S]{starts: map[[2]int32]startCell[S]{}, spacing: spacing, separation: separation, salt: salt, draw: draw}
}

// at returns the start of cell (gx, gz), nil for none or when structures are off.
// vanilla: ChunkGenerator.createStructures
func (c *startCells[S]) at(g *NetherGenerator, gx, gz int32) *S {
	if g.noStructures {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cell(g, gx, gz).s
}

func (c *startCells[S]) cell(g *NetherGenerator, gx, gz int32) startCell[S] {
	key := [2]int32{gx, gz}
	if e, ok := c.starts[key]; ok {
		return e
	}
	cx, cz := levelgen.RandomSpreadChunk(g.seed, gx*c.spacing, gz*c.spacing, c.spacing, c.separation, c.salt)
	e := startCell[S]{s: c.draw(cx, cz), cx: cx, cz: cz}
	c.starts[key] = e
	return e
}

// each calls fn, in cell order, for every start whose chunk lies within reach
// chunks of (cx, cz).
func (c *startCells[S]) each(g *NetherGenerator, cx, cz, reach int32, fn func(*S)) {
	c.eachCell(g, cx, cz, reach, func(s *S, _, _ int32) { fn(s) })
}

func (c *startCells[S]) eachCell(g *NetherGenerator, cx, cz, reach int32, fn func(s *S, sx, sz int32)) {
	if g.noStructures {
		return
	}
	for gz := floorDiv(cz-reach, c.spacing); gz <= floorDiv(cz+reach, c.spacing); gz++ {
		for gx := floorDiv(cx-reach, c.spacing); gx <= floorDiv(cx+reach, c.spacing); gx++ {
			c.mu.Lock()
			e := c.cell(g, gx, gz)
			c.mu.Unlock()
			if e.s != nil && absInt32(e.cx-cx) <= reach && absInt32(e.cz-cz) <= reach {
				fn(e.s, e.cx, e.cz)
			}
		}
	}
}

// save records the start that begins in the chunk, and the references to the
// starts that reach into it, in the chunk's structures tag.
// vanilla: ChunkStatus.STRUCTURE_STARTS, STRUCTURE_REFERENCES
func (c *startCells[S]) save(g *NetherGenerator, ch *Chunk, id string, reach int32, tag func(*S) nbt.Compound, referenced func(*S) bool) {
	var refs []int64
	c.eachCell(g, ch.x, ch.z, reach, func(s *S, sx, sz int32) {
		if !referenced(s) {
			return
		}
		if sx == ch.x && sz == ch.z {
			if c.live {
				ch.setLiveStructureStart(id, func() nbt.Compound { return tag(s) })
			} else {
				ch.setStructureStart(id, tag(s))
			}
		}
		refs = append(refs, packChunk(sx, sz))
	})
	if len(refs) > 0 {
		ch.setStructureReferences(id, refs)
	}
}
