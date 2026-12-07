package world

import (
	"cmp"
	"slices"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

// NotifyTemplatePlaced runs the hooks of each flag-2 write while later
// template cells are still absent.
// vanilla: StructureTemplate.placeInWorld, Level.setBlock
func (p *Physics) NotifyTemplatePlaced(x, y, z int32, oldState uint16) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	if oldState == state {
		return nil, nil, nil
	}
	var changes []BlockChange
	p.physicsAsked = nil
	p.containerRemoved(x, y, z, oldState, state)
	if !isWire[registry.BlockOf(state)] || !isWire[registry.BlockOf(oldState)] {
		p.redstoneOnPlace(x, y, z, oldState, &changes)
	}
	if block := registry.BlockOf(state); gravityBlock[block] {
		// vanilla: FallingBlock.onPlace books a visit even over solid support.
		p.schedule(x, y, z, p.now+fallDelay(block))
	}
	p.updateAsNeighbor(x, y, z, &changes, true, oldState, state, [3]int32{})
	if p.w.BlockAt(x, y, z) == state {
		p.shapePass(x, y, z, oldState, state, &changes)
	}
	effects, primes := p.takeWake()
	return changes, effects, primes
}

// NotifyTemplateEdges updates the two sides of each face exposed by the
// placement. Sparse positions avoid allocating the template's bounding volume.
// vanilla: StructureTemplate.updateShapeAtEdge, DiscreteVoxelShape.forAllFaces
func (p *Physics) NotifyTemplateEdges(cells []BlockChange) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var changes []BlockChange
	positions := make([][3]int32, 0, len(cells))
	for _, cell := range cells {
		positions = append(positions, [3]int32{cell.X, cell.Y, cell.Z})
	}
	for _, axes := range [3][3]int{{0, 1, 2}, {2, 0, 1}, {1, 2, 0}} {
		a, b, c := axes[0], axes[1], axes[2]
		slices.SortFunc(positions, func(i, j [3]int32) int {
			return cmp.Or(cmp.Compare(i[a], j[a]), cmp.Compare(i[b], j[b]), cmp.Compare(i[c], j[c]))
		})
		positions = slices.Compact(positions)
		adjacent := func(i, j [3]int32) bool {
			return i[a] == j[a] && i[b] == j[b] && j[c]-i[c] == 1
		}
		for i, pos := range positions {
			if i == 0 || !adjacent(positions[i-1], pos) {
				p.templateFaceUpdate(pos, dirOfAxis(c, -1), &changes)
			}
			if i+1 == len(positions) || !adjacent(pos, positions[i+1]) {
				p.templateFaceUpdate(pos, dirOfAxis(c, 1), &changes)
			}
		}
	}
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) templateFaceUpdate(pos [3]int32, dir int, changes *[]BlockChange) {
	d := dirDelta[dir]
	p.physicsAsked = nil
	p.templateShapeUpdate(pos[0], pos[1], pos[2], dirDelta[blocklogic.Opposite(dir)], false, changes)
	p.templateShapeUpdate(pos[0]+d[0], pos[1]+d[1], pos[2]+d[2], d, false, changes)
}

func (p *Physics) templateShapeUpdate(x, y, z int32, d [3]int32, final bool, changes *[]BlockChange) {
	p.templateShapes = true
	p.templateShapePos = blockKey{x, y, z}
	p.templateShapeFinal = final
	p.shapeUpdate(x, y, z, d, changes)
	p.templateShapes = false
}

// NotifyTemplateCell applies updateFromNeighbourShapes and then
// updateNeighborsAt for one successful placement.
// vanilla: StructureTemplate.placeInWorld
func (p *Physics) NotifyTemplateCell(x, y, z int32) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var changes []BlockChange
	p.physicsAsked = nil
	for _, d := range updateShapeOrder {
		p.templateShapeUpdate(x, y, z, [3]int32{-d[0], -d[1], -d[2]}, true, &changes)
	}

	state := p.w.BlockAt(x, y, z)
	p.wakeNeighborsInOrder(x, y, z, state, state, &changes, combinedUpdate, updateNeighborOrder)
	effects, primes := p.takeWake()
	return changes, effects, primes
}
