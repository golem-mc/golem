package registry

func inBlockTag(name, tag string) bool {
	return NameInTag(name, BlockTagOf(tag))
}

// IsFence reports whether a block is in BlockTags.FENCES, whose north/south/east/west properties follow the four horizontal neighbours.
func (b Block) IsFence() bool {
	return b.InTag(TagIDFences)
}

// IsWoodenFence reports whether a fence is in BlockTags.WOODEN_FENCES; two fences connect only when they agree on it, which keeps wooden fences off the nether brick fence.
func (b Block) IsWoodenFence() bool {
	return b.InTag(TagIDWoodenFences)
}

// IsFenceGate reports whether a block is a fence gate, whose facing decides that fences connect to its two perpendicular sides.
func (b Block) IsFenceGate() bool {
	return b.InTag(TagIDFenceGates)
}

// IsWall reports whether a block is in BlockTags.WALLS; walls and fences connect to each other (see ConnectsToFence).
func (b Block) IsWall() bool {
	return b.InTag(TagIDWalls)
}

// IsWallPostOverride reports whether a block above a wall forces its post up (torches, signs, banners, pressure plates, tripwire, cactus flower).
func (b Block) IsWallPostOverride() bool {
	return b.InTag(TagIDWallPostOverride)
}

// IsBars reports whether a block is an IronBarsBlock subclass: iron, copper bars and every glass pane.
func (b Block) IsBars() bool {
	return b < BlockCount && barsBlocks[b]
}

// IsCrossCollision reports whether a block is a CrossCollisionBlock (fence or bars), with neighbour-driven north/south/east/west properties.
func (b Block) IsCrossCollision() bool {
	return b.Type() == BlockTypeFence || b.IsBars()
}

// IsLeaves reports whether a block is a leaf block, which is excluded from fence, wall and bars connections despite its full cube.
func (b Block) IsLeaves() bool {
	return b.InTag(TagIDLeaves)
}

// IsStairs reports whether a block is a stair, which a neighbour stair's corner shape reads.
func (b Block) IsStairs() bool {
	return b.InTag(TagIDStairs)
}

// IsDoublePlant reports whether a block is a DoublePlantBlock (tall flowers and grass, large fern, pitcher, small dripleaf, tall seagrass).
func (b Block) IsDoublePlant() bool {
	return b < BlockCount && doublePlantBlock[b]
}

var doublePlantBlock = BlocksWhere(isDoublePlantName)

func isDoublePlantName(name string) bool {
	states, ok := AllStates[name]
	if !ok {
		return false
	}
	props := ParseStateProps(states[0].Props)
	half := props["half"]
	_, hinged := props["hinge"]
	return (half == "lower" || half == "upper") && !hinged
}

// IsShulkerBox reports whether a block has the ShulkerBoxBlock definition type.
func (b Block) IsShulkerBox() bool {
	return b.Type() == BlockTypeShulkerBox
}

// IsReplaceable reports whether placing a block may overwrite this one, per minecraft:replaceable.
func (b Block) IsReplaceable() bool {
	return b.InTag(TagIDReplaceable)
}

// IsReplaceable is Block.IsReplaceable for a caller that only holds a registry name.
//
// Deprecated: resolve the name once with BlockByName and use Block.IsReplaceable.
func IsReplaceable(name string) bool {
	return NameInTag(name, TagIDReplaceable)
}

// IsPreventMobSpawningInside reports whether no mob may spawn standing in a block (the rails).
func (b Block) IsPreventMobSpawningInside() bool {
	return b.InTag(TagIDPreventMobSpawningInside)
}

// IsPreventMobSpawningInside is Block.IsPreventMobSpawningInside for a caller that only holds a registry name.
func IsPreventMobSpawningInside(name string) bool {
	return NameInTag(name, TagIDPreventMobSpawningInside)
}

// CanFallThrough reports whether a falling block falls through this block: air, fire, water, lava or replaceable blocks.
func (b Block) CanFallThrough() bool {
	return b == BlockAir || b == BlockWater || b == BlockLava || b.InTag(TagIDFire) || b.IsReplaceable()
}

// CanFallThrough is Block.CanFallThrough for a state, refusing invalid IDs.
func CanFallThrough(state uint16) bool {
	return int(state) < StateCount && BlockOf(state).CanFallThrough()
}

// IsBurningBlock reports whether a mob burns in this state: fire, lava, magma, a lava cauldron or a lit campfire.
func IsBurningBlock(state uint16) bool {
	b := BlockOf(state)
	return b.InTag(TagIDFire) || b == BlockLava || b == BlockMagmaBlock || b == BlockLavaCauldron ||
		IsLitCampfire(state)
}

// IsLitCampfire reports whether the state is a lit campfire or soul campfire.
func IsLitCampfire(state uint16) bool {
	return BlockOf(state).InTag(TagIDCampfires) && StateBool(state, PropLit)
}

// IsSoulFireBase reports whether fire on a block is soul fire (soul sand and soil).
func (b Block) IsSoulFireBase() bool {
	return b.InTag(TagIDSoulFireBase)
}

// IsInfiniburn reports whether fire on a block burns forever in the dimension: netherrack and magma everywhere, bedrock in the end too.
func (b Block) IsInfiniburn(dimension string) bool {
	switch dimension {
	case "minecraft:the_nether":
		return b.InTag(TagIDInfiniburnNether)
	case "minecraft:the_end":
		return b.InTag(TagIDInfiniburnEnd)
	default:
		return b.InTag(TagIDInfiniburnOverworld)
	}
}

// IsPreventsNearbyLeafDecay reports whether a block is distance zero to the leaves beside it (logs, wood, stems).
func (b Block) IsPreventsNearbyLeafDecay() bool {
	return b.InTag(TagIDPreventsNearbyLeafDecay)
}

// IsEnchantmentPowerProvider reports whether a block powers an enchanting table (the bookshelf).
func (b Block) IsEnchantmentPowerProvider() bool {
	return b.InTag(TagIDEnchantmentPowerProvider)
}

// IsEnchantmentPowerTransmitter reports whether a table's power passes through a block halfway to a bookshelf (air, short plants).
func (b Block) IsEnchantmentPowerTransmitter() bool {
	return b.InTag(TagIDEnchantmentPowerTransmitter)
}

// IsFallDamageResetting reports whether a block name is in BlockTags.FALL_DAMAGE_RESETTING, the blocks a step's fall sweep stops on.
func (b Block) IsFallDamageResetting() bool {
	return b.InTag(TagIDFallDamageResetting)
}

// BlockInTag reports whether a block name is in the block tag named, which is what a block predicate's tag form tests against.
func BlockInTag(name, tag string) bool {
	return inBlockTag(name, tag)
}

// BlockTagKnown reports whether the server holds and sends the named block tag; "logs" and "minecraft:logs" ask the same.
func BlockTagKnown(tag string) bool {
	return CurrentTagLookup().blockTagKnown(tag)
}

func (lookup *TagLookup) blockTagKnown(tag string) bool {
	_, ok := lookup.BlockTagMembers(Qualify(tag))
	return ok
}
