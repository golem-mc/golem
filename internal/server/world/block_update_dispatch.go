package world

import (
	"sync/atomic"

	"github.com/golem-mc/golem/registry"
)

type blockUpdateDispatch struct {
	tags     *registry.BlockTagLookup
	shape    [registry.BlockCount]bool
	neighbor [registry.BlockCount]bool
}

var blockUpdateCache atomic.Pointer[blockUpdateDispatch]

// currentBlockUpdateDispatch uses the immutable tag snapshot as the generation
// key so a rebuild reads all tag memberships from the same reload.
func currentBlockUpdateDispatch() *blockUpdateDispatch {
	tags := registry.CurrentBlockTags()
	t := blockUpdateCache.Load()
	if t == nil || t.tags != tags {
		t = buildBlockUpdateDispatch(tags)
		blockUpdateCache.Store(t)
	}
	return t
}

func buildBlockUpdateDispatch(tags *registry.BlockTagLookup) *blockUpdateDispatch {
	t := &blockUpdateDispatch{tags: tags}
	for b := range registry.Block(registry.BlockCount) {
		t.shape[b] = hasShapeUpdate(b, tags)
		t.neighbor[b] = hasNeighborUpdate(b, tags)
	}
	// A block can have states with different support rules. Only a rule
	// that watches its neighbours can affect either update.
	for state, s := range survivalOf[:registry.StateCount] {
		if s.watch != 0 {
			b := registry.BlockOf(uint16(state))
			t.shape[b] = true
			t.neighbor[b] = true
		}
	}
	return t
}

// hasShapeUpdate covers shapeUpdateBody after its air and fluid exits.
func hasShapeUpdate(b registry.Block, tags *registry.BlockTagLookup) bool {
	switch b {
	case registry.BlockBambooSapling, registry.BlockCreakingHeart, registry.BlockPotentSulfur,
		registry.BlockRepeater, registry.BlockPistonHead, registry.BlockNoteBlock, registry.BlockBell,
		registry.BlockChorusPlant, registry.BlockPaleHangingMoss, registry.BlockAttachedMelonStem,
		registry.BlockAttachedPumpkinStem, registry.BlockChest, registry.BlockTrappedChest,
		registry.BlockFarmland, registry.BlockDirtPath:
		return true
	}
	return b.IsCrossCollision() || tags.InTag(b, registry.TagIDWalls) || plantBodyBlocks[b] ||
		isSpeleothem[b] || isWire[b] || tags.InTag(b, registry.TagIDCampfires) || isObserver[b] ||
		tags.InTag(b, registry.TagIDLeaves) || isTripwire[b] || b.IsDoublePlant() || isDoorLike[b] ||
		isBed[b] || tags.InTag(b, registry.TagIDCopperChests)
}

// hasNeighborUpdate covers updateAsNeighborBody for blocks that hold no fluid.
func hasNeighborUpdate(b registry.Block, tags *registry.BlockTagLookup) bool {
	switch b {
	case registry.BlockFrogspawn, registry.BlockSnifferEgg, registry.BlockSponge, registry.BlockWetSponge,
		registry.BlockFire, registry.BlockSoulFire, registry.BlockBigDripleaf, registry.BlockScaffolding,
		registry.BlockSugarCane, registry.BlockCactus, registry.BlockAttachedMelonStem,
		registry.BlockAttachedPumpkinStem, registry.BlockFarmland, registry.BlockDirtPath, registry.BlockFrostedIce:
		return true
	}
	return b.IsDoublePlant() || hugeMushroomBlocks[b] || tags.InTag(b, registry.TagIDLeaves) ||
		isLivingCoralIn(b, tags) || gravityBlock[b] || snowyDirtTable[b] || railBlocks[b] ||
		reactKinds[b] != reactNone
}
