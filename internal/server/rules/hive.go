package rules

import (
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func FullHiveAt(w BlockReader, x, y, z int32) (state uint16, full bool) {
	state = w.BlockAt(x, y, z)
	if !registry.BlockOf(state).InTag(registry.TagIDBeehives) {
		return 0, false
	}
	level, _ := registry.StateInt(state, registry.PropHoneyLevel)
	return state, level == hiveMaxHoneyLevel
}

func EmptiedHive(state uint16) uint16 {
	state, _ = registry.WithInt(state, registry.PropHoneyLevel, 0)
	return state
}

func HiveSedated(blockAt func(x, y, z int32) uint16, x, y, z int32) bool {
	return world.SmokeyColumn(blockAt, x, y, z)
}

func HiveFireNearby(w BlockReader, x, y, z int32) bool {
	for dx := int32(-1); dx <= 1; dx++ {
		for dy := int32(-1); dy <= 1; dy++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if registry.BlockOf(w.BlockAt(x+dx, y+dy, z+dz)) == registry.BlockFire {
					return true
				}
			}
		}
	}
	return false
}

func HiveReleaseSpot(x, y, z, dx, dz int32, frontBlocked bool, width, height float64) (float64, float64, float64) {
	delta := 0.0
	if !frontBlocked {
		delta = 0.55 + width/2
	}
	return float64(x) + 0.5 + delta*float64(dx), float64(y) + 0.5 - height/2, float64(z) + 0.5 + delta*float64(dz)
}

func HiveFacingStep(facing string) (dx, dz int32) {
	switch facing {
	case "north":
		return 0, -1
	case "south":
		return 0, 1
	case "west":
		return -1, 0
	case "east":
		return 1, 0
	}
	return 0, 0
}

const (
	HiveMaxOccupants        = 3
	HiveMinTicksNectar      = 2400
	HiveMinTicksNectarless  = 600
	hiveMaxHoneyLevel       = 5
	hiveStayOutAfterRelease = 400
)

const HiveStayOutTicks = hiveStayOutAfterRelease

func HiveOccupantDue(ticksInHive, minTicks int) (next int, due bool) {
	return ticksInHive + 1, ticksInHive > minTicks
}

func HoneyAfterDelivery(level, roll int) int {
	if level >= hiveMaxHoneyLevel {
		return level
	}
	add := 1
	if roll == 0 {
		add = 2
	}
	if level+add > hiveMaxHoneyLevel {
		add--
	}
	return level + add
}
