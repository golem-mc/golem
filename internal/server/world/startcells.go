package world

import (
	"iter"
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
)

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

func (c *startCells[S]) near(g *NetherGenerator, cx, cz, reach int32) iter.Seq[startCell[S]] {
	return func(yield func(startCell[S]) bool) {
		if g.noStructures {
			return
		}
		for gz := floorDiv(cz-reach, c.spacing); gz <= floorDiv(cz+reach, c.spacing); gz++ {
			for gx := floorDiv(cx-reach, c.spacing); gx <= floorDiv(cx+reach, c.spacing); gx++ {
				c.mu.Lock()
				e := c.cell(g, gx, gz)
				c.mu.Unlock()
				if e.s != nil && absInt32(e.cx-cx) <= reach && absInt32(e.cz-cz) <= reach && !yield(e) {
					return
				}
			}
		}
	}
}

func (c *startCells[S]) save(g *NetherGenerator, ch *Chunk, id string, reach int32, tag func(*S) nbt.Compound, valid, referenced func(*S) bool) {
	var refs []int64
	for e := range c.near(g, ch.x, ch.z, reach) {
		owns := e.cx == ch.x && e.cz == ch.z
		ref := referenced(e.s)
		if !owns && !ref || valid != nil && !valid(e.s) {
			continue
		}
		if owns {
			if c.live {
				ch.setLiveStructureStart(id, func() nbt.Compound { return tag(e.s) })
			} else {
				ch.setStructureStart(id, tag(e.s))
			}
		}
		if ref {
			refs = append(refs, packChunk(e.cx, e.cz))
		}
	}
	if len(refs) > 0 {
		ch.setStructureReferences(id, refs)
	}
}
