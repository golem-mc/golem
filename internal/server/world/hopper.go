package world

import "github.com/golem-mc/golem/registry"

const HopperMoveInterval = 8

func (b *BlockEntity) HopperReady(gameTime int64) bool {
	b.hopperSlept = false
	b.Cooldown--
	b.TickedGameTime = gameTime
	if b.Cooldown > 0 {
		return false
	}
	b.Cooldown = 0
	return true
}

func (b *BlockEntity) HopperReceived(src *BlockEntity) {
	if b.Kind != KindHopper || b.Cooldown > HopperMoveInterval {
		return
	}
	b.Wake()
	if b.hopperSlept && src != nil && src.Kind == KindHopper {
		b.hopperSlept = false
		b.TickedGameTime = src.TickedGameTime - 1
		if b.tickOrder < src.tickOrder {
			b.TickedGameTime = src.TickedGameTime
		}
	}
	k := int32(0)
	if src != nil && src.Kind == KindHopper && b.TickedGameTime >= src.TickedGameTime {
		k = 1
	}
	b.Cooldown = HopperMoveInterval - k
}

func (b *BlockEntity) HopperSuckBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return float64(b.X), float64(b.Y) + 11.0/16.0, float64(b.Z),
		float64(b.X) + 1, float64(b.Y) + 2, float64(b.Z) + 1
}

var doesNotBlockHoppers = blocksNamed("minecraft:bee_nest", "minecraft:beehive")

func HopperBlockedBy(state uint16, fullCell bool) bool {
	return fullCell && !doesNotBlockHoppers[registry.BlockOf(state)]
}

var containerMouthBlocks = registry.BlocksOf(func(b registry.Block) bool {
	switch b.Type() {
	case registry.BlockTypeDecoratedPot, registry.BlockTypeShelf,
		registry.BlockTypeCopperChest, registry.BlockTypeWeatheringCopperChest:
		return true
	}
	return false
})

func ContainerMouthBlock(state uint16) bool {
	return containerMouthBlocks[registry.BlockOf(state)]
}
