package server

import (
	"math"
	"slices"
	"sync"
)

const bodyGridSide = 2

type bodyCell struct{ x, z int }

func bodyCellOf(x, z float64) bodyCell {
	return bodyCell{int(math.Floor(x / bodyGridSide)), int(math.Floor(z / bodyGridSide))}
}

type bodyGrid struct {
	cells map[bodyCell][]int

	at []bodySlot

	spare [][]int
}

type bodySlot struct {
	cell bodyCell
	slot int
}

var bodyGrids sync.Pool

func takeBodyGrid() *bodyGrid {
	g, _ := bodyGrids.Get().(*bodyGrid)
	if g == nil {
		g = &bodyGrid{cells: make(map[bodyCell][]int)}
	}
	return g
}

func (g *bodyGrid) release() {
	for _, c := range g.cells {
		g.spare = append(g.spare, c[:0])
	}
	clear(g.cells)
	g.at = g.at[:0]
	bodyGrids.Put(g)
}

func (g *bodyGrid) file(i int, cell bodyCell) {
	c, ok := g.cells[cell]
	if !ok && len(g.spare) > 0 {
		c = g.spare[len(g.spare)-1]
		g.spare = g.spare[:len(g.spare)-1]
	}
	g.at[i] = bodySlot{cell, len(c)}
	g.cells[cell] = append(c, i)
}

// Add indices in consecutive order starting at zero.
func (g *bodyGrid) add(i int, x, z float64) {
	g.at = append(g.at, bodySlot{})
	g.file(i, bodyCellOf(x, z))
}

func (g *bodyGrid) moved(i int, x, z float64) {
	cell, from := bodyCellOf(x, z), g.at[i]
	if cell == from.cell {
		return
	}
	c := g.cells[from.cell]
	last := len(c) - 1
	c[from.slot] = c[last]
	g.at[c[from.slot]].slot = from.slot
	g.cells[from.cell] = c[:last]
	g.file(i, cell)
}

// Return indices in tick order even when the query spans cells.
func (g *bodyGrid) near(minX, minZ, maxX, maxZ float64, buf []int) []int {
	lo, hi := bodyCellOf(minX, minZ), bodyCellOf(maxX, maxZ)
	start := len(buf)
	for x := lo.x; x <= hi.x; x++ {
		for z := lo.z; z <= hi.z; z++ {
			buf = append(buf, g.cells[bodyCell{x, z}]...)
		}
	}
	slices.Sort(buf[start:])
	return buf
}

type bodyNear[T any] struct {
	grid   *bodyGrid // nil until the first query
	bodies []T
	pos    func(T) (x, z float64)
	reach  float64
	idx    []int
	out    []T

	query func(T) []T
}

func newBodyNear[T any](reach float64, pos func(T) (x, z float64)) *bodyNear[T] {
	n := &bodyNear[T]{pos: pos, reach: reach}
	n.query = n.near
	return n
}

func (n *bodyNear[T]) add(b T) int {
	n.bodies = append(n.bodies, b)
	return len(n.bodies) - 1
}

func (n *bodyNear[T]) moved(i int) {
	if n.grid == nil {
		return
	}
	x, z := n.pos(n.bodies[i])
	n.grid.moved(i, x, z)
}

func (n *bodyNear[T]) near(b T) []T {
	if n.grid == nil {
		n.grid = takeBodyGrid()
		for i, o := range n.bodies {
			x, z := n.pos(o)
			n.grid.add(i, x, z)
		}
	}
	x, z := n.pos(b)
	r := n.reach + 1e-6
	n.idx = n.grid.near(x-r, z-r, x+r, z+r, n.idx[:0])
	n.out = n.out[:0]
	for _, i := range n.idx {
		n.out = append(n.out, n.bodies[i])
	}
	return n.out
}

func (n *bodyNear[T]) release() {
	if n.grid != nil {
		n.grid.release()
		n.grid = nil
	}
}

func (n *bodyNear[T]) reset() {
	n.release()
	clear(n.bodies)
	clear(n.out[:cap(n.out)])
	n.bodies = n.bodies[:0]
	n.idx = n.idx[:0]
	n.out = n.out[:0]
}
