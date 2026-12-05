package blocklogic

import "github.com/golem-mc/golem/registry"

func Opposite(d int) int { return d ^ 1 }

func Clockwise(d int) int {
	switch d {
	case 2:
		return 5
	case 5:
		return 3
	case 3:
		return 4
	default:
		return 2
	}
}

func CounterClockwise(d int) int { return Opposite(Clockwise(d)) }

func FaceName(d int) string {
	switch d {
	case 0:
		return "down"
	case 1:
		return "up"
	case 2:
		return "north"
	case 3:
		return "south"
	case 4:
		return "west"
	default:
		return "east"
	}
}

func SideProp(d int) registry.Prop {
	switch d {
	case 2:
		return registry.PropNorth
	case 3:
		return registry.PropSouth
	case 4:
		return registry.PropWest
	default:
		return registry.PropEast
	}
}

func FaceProp(d int) registry.Prop {
	switch d {
	case 0:
		return registry.PropDown
	case 1:
		return registry.PropUp
	case 2:
		return registry.PropNorth
	case 3:
		return registry.PropSouth
	case 4:
		return registry.PropWest
	default:
		return registry.PropEast
	}
}

func WireSideIndex(d int) int {
	return [6]int{3, 3, 0, 1, 3, 2}[d]
}
