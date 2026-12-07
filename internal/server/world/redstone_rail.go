package world

import "github.com/golem-mc/golem/registry"

var poweredRailBlocks = func() *[registry.BlockCount]bool {
	t := new([registry.BlockCount]bool)
	t[registry.BlockPoweredRail] = true
	t[registry.BlockActivatorRail] = true
	return t
}()

const railPropagateLimit = 8

func (p *Physics) railSignalWalk(x, y, z int32, shape string, family registry.Block, forward bool, distance int) bool {
	if distance >= railPropagateLimit {
		return false
	}
	from := shape
	i, j, k := x, y, z
	flat := true
	switch shape {
	case "north_south":
		if forward {
			k++
		} else {
			k--
		}
	case "east_west":
		if forward {
			i--
		} else {
			i++
		}
	case "ascending_east":
		from = "east_west"
		if forward {
			i--
		} else {
			i++
			j++
			flat = false
		}
	case "ascending_west":
		from = "east_west"
		if forward {
			i--
			j++
			flat = false
		} else {
			i++
		}
	case "ascending_north":
		from = "north_south"
		if forward {
			k++
		} else {
			k--
			j++
			flat = false
		}
	case "ascending_south":
		from = "north_south"
		if forward {
			k++
			j++
			flat = false
		} else {
			k--
		}
	default:
		return false
	}
	if p.railSameFamilyPowered(i, j, k, from, family, forward, distance) {
		return true
	}
	return flat && p.railSameFamilyPowered(i, j-1, k, from, family, forward, distance)
}

func (p *Physics) railSameFamilyPowered(x, y, z int32, from string, family registry.Block, forward bool, distance int) bool {
	id := p.w.BlockAt(x, y, z)
	if registry.BlockOf(id) != family || !registry.StatePowered(id) {
		return false
	}
	shape := registry.StateValue(id, registry.PropShape)
	if !railSameAxis(from, shape) {
		return false
	}
	if p.hasNeighborSignal(x, y, z) {
		return true
	}
	return p.railSignalWalk(x, y, z, shape, family, forward, distance+1)
}

func railSameAxis(from, to string) bool {
	if from == "east_west" && (to == "north_south" || to == "ascending_north" || to == "ascending_south") {
		return false
	}
	if from == "north_south" && (to == "east_west" || to == "ascending_east" || to == "ascending_west") {
		return false
	}
	return true
}

func (p *Physics) railUpdatePowered(x, y, z int32, state uint16, changes *[]BlockChange) {
	family := registry.BlockOf(state)
	if !poweredRailBlocks[family] {
		return
	}
	shape := registry.StateValue(state, registry.PropShape)
	powered := p.hasNeighborSignal(x, y, z) ||
		p.railSignalWalk(x, y, z, shape, family, true, 0) ||
		p.railSignalWalk(x, y, z, shape, family, false, 0)
	if registry.StatePowered(state) == powered {
		return
	}
	next, ok := registry.WithBool(state, registry.PropPowered, powered)
	if !ok || !p.railWrite(x, y, z, next, changes) {
		return
	}
	p.wireWakeNeighbors(x, y-1, z, changes)
	if _, slope := ascendingTo[shape]; slope {
		p.wireWakeNeighbors(x, y+1, z, changes)
	}
}

func (p *Physics) railWrite(x, y, z int32, id uint16, changes *[]BlockChange) bool {
	old, changed := p.setClient(x, y, z, id, changes)
	if !changed {
		return false
	}
	p.redstoneAfterRemoval(x, y, z, old, false, false, changes)
	p.wakeNeighborsInOrder(x, y, z, old, id, changes, wakeWithShapePass, updateNeighborOrder)
	p.shapeUpdateNeighbors(x, y, z, changes)
	return true
}

func (p *Physics) detectorRailCheckPressed(x, y, z int32, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockDetectorRail {
		return
	}
	if !canSurvive(p.w, x, y, z, state) {
		return
	}
	pressed := p.railCarts != nil && p.railCarts.CartCrossing(detectorRailSearchBox(x, y, z))
	if registry.StatePowered(state) == pressed {
		p.analogOutputChanged(x, y, z, p.now)
		if pressed {
			p.scheduleBooked(p.redstoneBooked, x, y, z, p.now+plateTickDelay, redstoneTickEvent)
		}
		return
	}
	next, ok := registry.WithBool(state, registry.PropPowered, pressed)
	if !ok || !p.railWrite(x, y, z, next, changes) {
		return
	}
	if r, ok := p.railAround(x, y, z, state); ok {
		for _, c := range r.conns {
			nb := p.w.BlockAt(c[0], c[1], c[2])
			p.redstoneNeighborChanged(c[0], c[1], c[2], nb, changes, false, true)
		}
	}
	p.wireWakeNeighbors(x, y, z, changes)
	p.wireWakeNeighbors(x, y-1, z, changes)
	p.analogOutputChanged(x, y, z, p.now)
	p.scheduleBooked(p.redstoneBooked, x, y, z, p.now+plateTickDelay, redstoneTickEvent)
}

func (p *Physics) detectorRailTick(x, y, z int32, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockDetectorRail || registry.StateValue(state, registry.PropPowered) == "false" {
		return
	}
	p.detectorRailCheckPressed(x, y, z, changes)
}

func detectorRailSearchBox(x, y, z int32) Box {
	const inset = 0.2
	return Box{
		MinX: float64(x) + inset, MinY: float64(y), MinZ: float64(z) + inset,
		MaxX: float64(x+1) - inset, MaxY: float64(y+1) - inset, MaxZ: float64(z+1) - inset,
	}
}

type RailCartSource interface {
	CartCrossing(box Box) bool
	CartContainerSignal(box Box) (signal int, ok bool)
}

func (p *Physics) SetRailCartSource(c RailCartSource) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.railCarts = c
}

func (p *Physics) RailCartsMissing() bool { return p.railCarts == nil }
