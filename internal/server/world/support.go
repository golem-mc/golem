package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type survivalKind uint8

const (
	surviveAlways survivalKind = iota
	surviveSturdy
	surviveCenter
	surviveCenterFace
	surviveRigid
	survivePlate
	surviveWire
	surviveSolid
	surviveNotAir
	surviveMossyCarpet
	surviveSnow
	surviveCocoa
	surviveSoil
	surviveMushroom
	surviveCactusFlower
	surviveCrop
	surviveVine
	surviveMultiface
	surviveSpeleothem
	surviveGrowingPlant
	surviveBigDripleaf
	surviveBigDripleafStem
	surviveHangingMoss
	surviveSporeBlossom
	surviveChorusFlower
	surviveChorusPlant
	surviveOnWater
	surviveSturdyUnless
	surviveCollisionTop
)

type survival struct {
	kind  survivalKind
	dir   uint8
	arg   uint8
	watch uint8
	tick  uint8
}

const watchAll = 1<<dirCount - 1

const (
	tagVegetation = iota
	tagDryVegetation
	tagAzalea
	tagBamboo
	tagNetherSprouts
	tagCrimsonFungus
	tagWarpedFungus
	tagCrimsonRoots
	tagWarpedRoots
	tagWitherRose
	tagNetherWart
	tagBigDripleaf
	tagCocoa
	tagNoSnow
	tagSnowOverride
	tagMushroomLight
	tagCactusFlowerOverride
	tagUnstableBottomCenter
	tagSupportsMelonStem
	tagSupportsPumpkinStem
	tagSupportsLilyPad
	tagSupportsFrogspawn
	tagSupportsMangrovePropagule
	tagSupportsHangingMangrovePropagule
	tagCannotSupportKelp
	tagCannotSupportSeagrass
	isAirBit
	isHopperBit
	isFullSnowBit
	isMossyBaseBit
)

var neighbourTags = [...]struct {
	bit int
	tag string
}{
	{tagVegetation, "minecraft:supports_vegetation"},
	{tagDryVegetation, "minecraft:supports_dry_vegetation"},
	{tagAzalea, "minecraft:supports_azalea"},
	{tagBamboo, "minecraft:supports_bamboo"},
	{tagNetherSprouts, "minecraft:supports_nether_sprouts"},
	{tagCrimsonFungus, "minecraft:supports_crimson_fungus"},
	{tagWarpedFungus, "minecraft:supports_warped_fungus"},
	{tagCrimsonRoots, "minecraft:supports_crimson_roots"},
	{tagWarpedRoots, "minecraft:supports_warped_roots"},
	{tagWitherRose, "minecraft:supports_wither_rose"},
	{tagNetherWart, "minecraft:supports_nether_wart"},
	{tagBigDripleaf, "minecraft:supports_big_dripleaf"},
	{tagCocoa, "minecraft:supports_cocoa"},
	{tagNoSnow, "minecraft:cannot_support_snow_layer"},
	{tagSnowOverride, "minecraft:support_override_snow_layer"},
	{tagMushroomLight, "minecraft:overrides_mushroom_light_requirement"},
	{tagCactusFlowerOverride, "minecraft:support_override_cactus_flower"},
	{tagUnstableBottomCenter, "minecraft:unstable_bottom_center"},
	{tagSupportsMelonStem, "minecraft:supports_melon_stem"},
	{tagSupportsPumpkinStem, "minecraft:supports_pumpkin_stem"},
	{tagSupportsLilyPad, "minecraft:supports_lily_pad"},
	{tagSupportsFrogspawn, "minecraft:supports_frogspawn"},
	{tagSupportsMangrovePropagule, "minecraft:supports_mangrove_propagule"},
	{tagSupportsHangingMangrovePropagule, "minecraft:supports_hanging_mangrove_propagule"},
	{tagCannotSupportKelp, "minecraft:cannot_support_kelp"},
	{tagCannotSupportSeagrass, "minecraft:cannot_support_seagrass"},
}

var soilTags = map[registry.BlockType]int{
	registry.BlockTypeFlower:         tagVegetation,
	registry.BlockTypeTallFlower:     tagVegetation,
	registry.BlockTypeDoublePlant:    tagVegetation,
	registry.BlockTypeTallGrass:      tagVegetation,
	registry.BlockTypeFlowerBed:      tagVegetation,
	registry.BlockTypeSapling:        tagVegetation,
	registry.BlockTypeBush:           tagVegetation,
	registry.BlockTypeFireflyBush:    tagVegetation,
	registry.BlockTypeEyeblossom:     tagVegetation,
	registry.BlockTypeSweetBerryBush: tagVegetation,
	registry.BlockTypeAzalea:         tagAzalea,
	registry.BlockTypeDryVegetation:  tagDryVegetation,
	registry.BlockTypeShortDryGrass:  tagDryVegetation,
	registry.BlockTypeTallDryGrass:   tagDryVegetation,
	registry.BlockTypeNetherSprouts:  tagNetherSprouts,
	registry.BlockTypeWitherRose:     tagWitherRose,
	registry.BlockTypeNetherWart:     tagNetherWart,
	registry.BlockTypeBambooStalk:    tagBamboo,
	registry.BlockTypeBambooSapling:  tagBamboo,
}

var soilTagsByBlock = map[registry.Block]int{
	registry.BlockCrimsonFungus:       tagCrimsonFungus,
	registry.BlockWarpedFungus:        tagWarpedFungus,
	registry.BlockCrimsonRoots:        tagCrimsonRoots,
	registry.BlockWarpedRoots:         tagWarpedRoots,
	registry.BlockMelonStem:           tagSupportsMelonStem,
	registry.BlockAttachedMelonStem:   tagSupportsMelonStem,
	registry.BlockPumpkinStem:         tagSupportsPumpkinStem,
	registry.BlockAttachedPumpkinStem: tagSupportsPumpkinStem,
}

var growingPlants = map[registry.Block]struct {
	pair   uint8
	growth int
}{
	registry.BlockCaveVines:          {1, dirDown},
	registry.BlockCaveVinesPlant:     {1, dirDown},
	registry.BlockWeepingVines:       {2, dirDown},
	registry.BlockWeepingVinesPlant:  {2, dirDown},
	registry.BlockTwistingVines:      {3, dirUp},
	registry.BlockTwistingVinesPlant: {3, dirUp},
	registry.BlockKelp:               {kelpPair, dirUp},
	registry.BlockKelpPlant:          {kelpPair, dirUp},
}

const kelpPair = 4

var (
	survivalOf [65536]survival
	stateBits  [65536]uint32
	blockOf    [65536]uint16
	plantState [65536]bool
)

func init() {
	blocks := map[registry.Block]uint16{}
	for id := range survivalOf {
		if _, _, ok := registry.BlockStateName(uint16(id)); !ok {
			continue
		}
		block := registry.BlockOf(uint16(id))
		b, seen := blocks[block]
		if !seen {
			b = uint16(len(blocks) + 1)
			blocks[block] = b
		}
		blockOf[id] = b
		_, plantState[id] = growingPlants[block]
		props := registry.StateProps(uint16(id))
		var bits uint32
		if IsAirState(uint16(id)) {
			bits |= 1 << isAirBit
		}
		if block == registry.BlockHopper {
			bits |= 1 << isHopperBit
		}
		switch {
		case block == registry.BlockSnow && props["layers"] == "8":
			bits |= 1 << isFullSnowBit
		case block == registry.BlockPaleMossCarpet && props["bottom"] == "true":
			bits |= 1 << isMossyBaseBit
		}
		stateBits[id] = bits
		survivalOf[id] = survivalFor(block, props)
	}
}

var cropBlocks = registry.BlockTagOf("minecraft:crops")

func survivalFor(block registry.Block, props map[string]string) survival {
	typ := block.Type()
	facing := dirIndex(props["facing"])
	on := func(kind survivalKind, d int) survival {
		return survival{kind: kind, dir: uint8(d), watch: 1 << d}
	}
	anyChange := func(kind survivalKind, d int) survival {
		return survival{kind: kind, dir: uint8(d), watch: watchAll}
	}
	if isDoublePlantState(block, atoiOr(props["age"], 0)) {
		return survival{}
	}
	tag, soil := soilTags[typ]
	if t, ok := soilTagsByBlock[block]; ok {
		tag, soil = t, true
	}
	if soil {
		s := anyChange(surviveSoil, dirDown)
		s.arg = uint8(tag)
		if typ == registry.BlockTypeBambooStalk {
			s.tick = 1
		}
		return s
	}
	if block.InTag(cropBlocks) {
		return anyChange(surviveCrop, dirDown)
	}
	if p, ok := growingPlants[block]; ok {
		s := on(surviveGrowingPlant, blocklogic.Opposite(p.growth))
		s.arg, s.tick = p.pair, 1
		return s
	}
	switch block.Type() {
	case registry.BlockTypeTorch, registry.BlockTypeRedstoneTorch:
		return on(surviveCenter, dirDown)
	case registry.BlockTypeWallTorch, registry.BlockTypeRedstoneWallTorch, registry.BlockTypeLadder,
		registry.BlockTypeTripWireHook, registry.BlockTypeAmethystCluster, registry.BlockTypeShelfMushroom:
		return on(surviveSturdy, blocklogic.Opposite(facing))
	case registry.BlockTypeLantern, registry.BlockTypeWeatheringLantern:
		if props["hanging"] == "true" {
			return on(surviveCenter, dirUp)
		}
		return on(surviveCenter, dirDown)
	case registry.BlockTypeButton, registry.BlockTypeLever:
		switch props["face"] {
		case "floor":
			return on(surviveSturdy, dirDown)
		case "ceiling":
			return on(surviveSturdy, dirUp)
		}
		return on(surviveSturdy, blocklogic.Opposite(facing))
	case registry.BlockTypeBell:
		switch props["attachment"] {
		case "ceiling":
			return on(surviveCenter, dirUp)
		case "single_wall":
			return on(surviveSturdy, facing)
		case "double_wall":
			return survival{kind: surviveSturdy, dir: uint8(facing)}
		default:
			return on(surviveSturdy, dirDown)
		}
	case registry.BlockTypeStandingSign, registry.BlockTypeBanner:
		return on(surviveSolid, dirDown)
	case registry.BlockTypeWallSign, registry.BlockTypeWallBanner:
		return on(surviveSolid, blocklogic.Opposite(facing))
	case registry.BlockTypeCeilingHangingSign:
		return on(surviveCenterFace, dirUp)
	case registry.BlockTypeRail, registry.BlockTypePoweredRail, registry.BlockTypeDetectorRail:
		s := anyChange(surviveRigid, dirDown)
		if d, ok := ascendingTo[props["shape"]]; ok {
			s.arg = uint8(d + 1)
		}
		return s
	case registry.BlockTypeRedstoneWire:
		return anyChange(surviveWire, dirDown)
	case registry.BlockTypeRepeater, registry.BlockTypeComparator:
		return anyChange(surviveRigid, dirDown)
	case registry.BlockTypePressurePlate, registry.BlockTypeWeightedPressurePlate:
		return on(survivePlate, dirDown)
	case registry.BlockTypeCandle:
		return survival{kind: surviveCenter, dir: dirDown}
	case registry.BlockTypeSnowLayer:
		return anyChange(surviveSnow, dirDown)
	case registry.BlockTypeWoolCarpet, registry.BlockTypeCarpet:
		return anyChange(surviveNotAir, dirDown)
	case registry.BlockTypeMossyCarpet:
		return anyChange(surviveMossyCarpet, dirDown)
	case registry.BlockTypeCocoa:
		return on(surviveCocoa, facing)
	case registry.BlockTypeLeafLitter:
		return anyChange(surviveSturdy, dirDown)
	case registry.BlockTypeMushroom:
		return anyChange(surviveMushroom, dirDown)
	case registry.BlockTypeCactusFlower:
		return anyChange(surviveCactusFlower, dirDown)
	case registry.BlockTypeHangingRoots:
		return on(surviveSturdy, dirUp)
	case registry.BlockTypeSporeBlossom:
		return on(surviveSporeBlossom, dirUp)
	case registry.BlockTypeHangingMoss:
		s := anyChange(surviveHangingMoss, dirUp)
		s.tick = 1
		return s
	case registry.BlockTypeBigDripleaf:
		return on(surviveBigDripleaf, dirDown)
	case registry.BlockTypeBigDripleafStem:
		return survival{kind: surviveBigDripleafStem, dir: dirDown, watch: 1<<dirDown | 1<<dirUp, tick: 1}
	case registry.BlockTypeVine:
		return survival{kind: surviveVine, arg: faceMask(props), watch: watchAll &^ (1 << dirDown)}
	case registry.BlockTypeGlowLichen, registry.BlockTypeSculkVein, registry.BlockTypeMultiface:
		return survival{kind: surviveMultiface, arg: faceMask(props), watch: faceMask(props)}
	case registry.BlockTypePointedDripstone, registry.BlockTypeSulfurSpike:
		if props["vertical_direction"] == "down" {
			s := on(surviveSpeleothem, dirUp)
			s.tick = 2
			return s
		}
		s := on(surviveSpeleothem, dirDown)
		s.tick = 1
		return s
	case registry.BlockTypeDoor, registry.BlockTypeWeatheringCopperDoor:
		if props["half"] != "upper" {
			return survival{kind: surviveSturdy, dir: dirDown}
		}
		return survival{}
	case registry.BlockTypeChorusFlower:
		return survival{kind: surviveChorusFlower, dir: dirDown, watch: watchAll &^ (1 << dirUp), tick: 1}
	case registry.BlockTypeChorusPlant:
		s := anyChange(surviveChorusPlant, dirDown)
		s.tick = 1
		return s
	case registry.BlockTypeCake, registry.BlockTypeCandleCake:
		return on(surviveSolid, dirDown)
	case registry.BlockTypeSeaPickle:
		return anyChange(surviveCollisionTop, dirDown)
	case registry.BlockTypeSeagrass:
		s := anyChange(surviveSturdyUnless, dirDown)
		s.arg = tagCannotSupportSeagrass
		return s
	case registry.BlockTypeCoralPlant, registry.BlockTypeBaseCoralPlant, registry.BlockTypeCoralFan,
		registry.BlockTypeBaseCoralFan:
		return on(surviveSturdy, dirDown)
	case registry.BlockTypeCoralWallFan, registry.BlockTypeBaseCoralWallFan:
		return on(surviveSturdy, blocklogic.Opposite(facing))
	case registry.BlockTypeMangrovePropagule:
		if props["hanging"] == "true" {
			s := anyChange(surviveSoil, dirUp)
			s.arg = tagSupportsHangingMangrovePropagule
			return s
		}
		s := anyChange(surviveSoil, dirDown)
		s.arg = tagSupportsMangrovePropagule
		return s
	case registry.BlockTypeLilyPad:
		s := anyChange(surviveOnWater, dirDown)
		s.arg = tagSupportsLilyPad
		return s
	case registry.BlockTypeFrogspawn:
		s := anyChange(surviveOnWater, dirDown)
		s.arg = tagSupportsFrogspawn
		return s
	}
	return survival{}
}

var ascendingTo = map[string]int{
	"ascending_north": dirNorth, "ascending_south": dirSouth,
	"ascending_west": dirWest, "ascending_east": dirEast,
}

var faceProps = [dirCount]string{"down", "up", "north", "south", "west", "east"}

var facePropIDs = [dirCount]registry.Prop{
	registry.PropDown, registry.PropUp, registry.PropNorth, registry.PropSouth, registry.PropWest, registry.PropEast,
}

func faceMask(props map[string]string) uint8 {
	var m uint8
	for d, p := range faceProps {
		if props[p] == "true" {
			m |= 1 << d
		}
	}
	return m
}

func dirIndex(face string) int {
	for d, p := range faceProps {
		if p == face {
			return d
		}
	}
	return dirNorth
}

var neighbourTagIDs = func() (ids [isAirBit]registry.BlockTagID) {
	for _, t := range neighbourTags {
		ids[t.bit] = registry.BlockTagOf(t.tag)
	}
	return ids
}()

func hasBit(state uint16, bit int) bool {
	if bit < len(neighbourTagIDs) {
		return stateInTag(state, neighbourTagIDs[bit])
	}
	return stateBits[state]>>bit&1 != 0
}

func canSupportCenter(state uint16, d int) bool {
	if d == dirDown && hasBit(state, tagUnstableBottomCenter) {
		return false
	}
	return registry.FaceSturdy(state, d, registry.SupportCenter)
}

func supportingState(w BlockReader, x, y, z int32, state uint16) uint16 {
	if registry.BlockOf(state) != registry.BlockMovingPiston {
		return state
	}
	rides, ok := w.(interface {
		pistonRideAt(x, y, z int32) (pistonRide, bool)
	})
	if !ok {
		return state
	}
	r, ok := rides.pistonRideAt(x, y, z)
	if !ok || r.extending || !r.isSource || !pistonBlocks[registry.BlockOf(r.movedState)] {
		return state
	}
	base, _ := registry.WithBool(r.movedState, registry.PropExtended, true)
	return base
}

func (w *World) SupportState(x, y, z int32, state uint16) uint16 {
	return supportingState(w, x, y, z, state)
}

func canSurvive(w BlockReader, x, y, z int32, state uint16) bool {
	s := survivalOf[state]
	if s.kind == surviveAlways {
		return true
	}
	d := int(s.dir)
	nx, ny, nz := x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2]
	neighbour := w.BlockAt(nx, ny, nz)
	n := supportingState(w, nx, ny, nz, neighbour)
	face := blocklogic.Opposite(d)
	switch s.kind {
	case surviveSturdy:
		return registry.FaceSturdy(n, face, registry.SupportFull)
	case surviveCenter:
		return canSupportCenter(n, face)
	case surviveCenterFace:
		return registry.FaceSturdy(n, face, registry.SupportCenter)
	case surviveRigid:
		if !registry.FaceSturdy(n, dirUp, registry.SupportRigid) {
			return false
		}
		if s.arg == 0 {
			return true
		}
		a := int(s.arg - 1)
		return registry.FaceSturdy(w.BlockAt(x+dirDelta[a][0], y, z+dirDelta[a][2]), dirUp, registry.SupportRigid)
	case survivePlate:
		return registry.FaceSturdy(n, dirUp, registry.SupportRigid) || canSupportCenter(n, dirUp)
	case surviveWire:
		return registry.FaceSturdy(n, dirUp, registry.SupportFull) || hasBit(n, isHopperBit)
	case surviveSolid:
		return registry.IsSolid(n)
	case surviveNotAir:
		return !hasBit(n, isAirBit)
	case surviveMossyCarpet:
		if hasBit(state, isMossyBaseBit) {
			return !hasBit(n, isAirBit)
		}
		return hasBit(n, isMossyBaseBit)
	case surviveSnow:
		switch {
		case hasBit(n, tagNoSnow):
			return false
		case hasBit(n, tagSnowOverride):
			return true
		}
		return registry.CollisionTopFull(n) || hasBit(n, isFullSnowBit)
	case surviveCocoa:
		return hasBit(n, tagCocoa)
	case surviveSoil:
		return hasBit(neighbour, int(s.arg))
	case surviveMushroom:
		if hasBit(n, tagMushroomLight) {
			return true
		}
		return rawLightAt(w, x, y, z) < 13 && registry.IsSolidRender(n)
	case surviveCactusFlower:
		return hasBit(n, tagCactusFlowerOverride) || registry.FaceSturdy(n, dirUp, registry.SupportCenter)
	case surviveCrop:
		if registry.BlockOf(state) == registry.BlockPitcherCrop &&
			registry.StateValue(state, registry.PropHalf) == "upper" {
			return IsLowerHalfBelow(w, registry.BlockPitcherCrop, x, y, z)
		}
		return rawLightAt(w, x, y, z) >= 8 && stateInTag(neighbour, registry.TagIDSupportsCrops)
	case surviveVine:
		return vineFaces(w, x, y, z, s.arg) != 0
	case surviveMultiface:
		return s.arg != 0 && multifaceFaces(w, x, y, z, s.arg) == s.arg
	case surviveSpeleothem:
		return registry.FaceSturdy(n, face, registry.SupportFull) ||
			(blockOf[n] == blockOf[state] && survivalOf[n].dir == s.dir)
	case surviveGrowingPlant:
		if s.arg == kelpPair && hasBit(n, tagCannotSupportKelp) {
			return false
		}
		ns := survivalOf[n]
		return (ns.kind == surviveGrowingPlant && ns.arg == s.arg) ||
			registry.FaceSturdy(n, face, registry.SupportFull)
	case surviveBigDripleaf:
		k := survivalOf[n].kind
		return k == surviveBigDripleaf || k == surviveBigDripleafStem || hasBit(n, tagBigDripleaf)
	case surviveBigDripleafStem:
		above := survivalOf[w.BlockAt(x, y+1, z)].kind
		return (survivalOf[n].kind == surviveBigDripleafStem || hasBit(n, tagBigDripleaf)) &&
			(above == surviveBigDripleafStem || above == surviveBigDripleaf)
	case surviveHangingMoss:
		return registry.FaceAttachable(n, face) || blockOf[n] == blockOf[state]
	case surviveSporeBlossom:
		return canSupportCenter(n, face) && fluidHolding(w.BlockAt(x, y, z)).kind != fluidWater
	case surviveChorusFlower:
		return chorusFlowerCanSurvive(w, x, y, z)
	case surviveChorusPlant:
		return chorusPlantCanSurvive(w, x, y, z)
	case surviveSturdyUnless:
		return registry.FaceSturdy(n, face, registry.SupportFull) && !hasBit(n, int(s.arg))
	case surviveCollisionTop:
		return registry.CollisionReachesTop(n) || registry.FaceSturdy(n, face, registry.SupportFull)
	case surviveOnWater:
		return onWaterSource(w, x, y-1, z, int(s.arg))
	}
	return true
}

func onWaterSource(w BlockReader, x, y, z int32, tagBit int) bool {
	below := w.BlockAt(x, y, z)
	fs := fluidHolding(below)
	supported := (fs.kind == fluidWater && fs.isSource()) || hasBit(below, tagBit)
	return supported && fluidHolding(w.BlockAt(x, y+1, z)).kind == fluidNone
}

func chorusFlowerCanSurvive(w BlockReader, x, y, z int32) bool {
	belowState := w.BlockAt(x, y-1, z)
	below := registry.BlockOf(belowState)
	if below == registry.BlockChorusPlant || below.InTag(registry.TagIDSupportsChorusFlower) {
		return true
	}
	if !IsKnownAirState(belowState) {
		return false
	}
	oneNeighbour := false
	for _, d := range horizontal4 {
		state := w.BlockAt(x+d[0], y, z+d[1])
		if registry.BlockOf(state) == registry.BlockChorusPlant {
			if oneNeighbour {
				return false
			}
			oneNeighbour = true
			continue
		}
		if !IsKnownAirState(state) {
			return false
		}
	}
	return oneNeighbour
}

func chorusPlantCanSurvive(w BlockReader, x, y, z int32) bool {
	belowState := w.BlockAt(x, y-1, z)
	below := registry.BlockOf(belowState)
	aboveAndBelow := !IsKnownAirState(w.BlockAt(x, y+1, z)) && !IsKnownAirState(belowState)
	for _, d := range horizontal4 {
		nx, nz := x+d[0], z+d[1]
		if registry.BlockOf(w.BlockAt(nx, y, nz)) != registry.BlockChorusPlant {
			continue
		}
		if aboveAndBelow {
			return false
		}
		neighbourBelow := registry.BlockOf(w.BlockAt(nx, y-1, nz))
		if neighbourBelow == registry.BlockChorusPlant || neighbourBelow.InTag(registry.TagIDSupportsChorusPlant) {
			return true
		}
	}
	return below == registry.BlockChorusPlant || below.InTag(registry.TagIDSupportsChorusPlant)
}

func vineFaces(w BlockReader, x, y, z int32, mask uint8) uint8 {
	above := w.BlockAt(x, y+1, z)
	var kept, aboveMask uint8
	if survivalOf[above].kind == surviveVine {
		aboveMask = survivalOf[above].arg
	}
	if mask&(1<<dirUp) != 0 && registry.FaceAttachable(above, dirUp) {
		kept |= 1 << dirUp
	}
	for d := dirNorth; d < dirCount; d++ {
		if mask&(1<<d) == 0 {
			continue
		}
		n := w.BlockAt(x+dirDelta[d][0], y, z+dirDelta[d][2])
		if registry.FaceAttachable(n, blocklogic.Opposite(d)) || aboveMask&(1<<d) != 0 {
			kept |= 1 << d
		}
	}
	return kept
}

func multifaceFaces(w BlockReader, x, y, z int32, mask uint8) uint8 {
	var kept uint8
	for d := range dirCount {
		if mask&(1<<d) == 0 {
			continue
		}
		n := w.BlockAt(x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2])
		if registry.FaceAttachable(n, blocklogic.Opposite(d)) {
			kept |= 1 << d
		}
	}
	return kept
}

func (w *World) Survives(x, y, z int32, state uint16) bool {
	return canSurvive(w, x, y, z, state)
}

const anyDirection = -1

func (p *Physics) supportCheck(x, y, z int32, state uint16, toward int, changes *[]BlockChange, fromShape ...bool) bool {
	s := survivalOf[state]
	if toward != anyDirection && s.watch&(1<<toward) == 0 {
		return false
	}
	if s.kind == surviveVine || s.kind == surviveMultiface {
		return p.trimFaces(x, y, z, state, toward, changes, len(fromShape) > 0 && fromShape[0])
	}
	if canSurvive(p.w, x, y, z, state) {
		return false
	}
	if s.tick != 0 {
		p.scheduleSurvival(x, y, z, p.now+int64(s.tick))
		if s.kind == surviveSpeleothem && s.dir == dirUp {
			p.fallBooked[blockKey{x, y, z}] = true
		}
		return false
	}
	p.popSurvivalLoss(x, y, z, state, changes)
	return true
}

const survivalTickEvent = 1 << 5

func (p *Physics) scheduleSurvival(x, y, z int32, due int64) {
	p.scheduleBooked(p.survivalBooked, x, y, z, due, survivalTickEvent)
}

func (p *Physics) scheduleBooked(booked map[blockKey]bool, x, y, z int32, due int64, event uint8) {
	p.scheduleBookedFor(booked, x, y, z, due, tickPriorityNormal, event, registry.BlockAir)
}

func (p *Physics) scheduleBookedFor(booked map[blockKey]bool, x, y, z int32, due int64, priority int, event uint8, block registry.Block) {
	p.scheduleBookedTick(booked, scheduledTick{
		pos: blockKey{x, y, z}, due: due, priority: priority, event: event, block: block,
	})
}

func (p *Physics) scheduleBookedTick(booked map[blockKey]bool, t scheduledTick) {
	_, unloaded := p.w.prepareTick(t.pos.x, t.pos.z, false, false)
	p.discardUnloadedTicks(unloaded)
	if booked[t.pos] {
		return
	}
	booked[t.pos] = true
	if t.block == registry.BlockAir {
		t.block = registry.BlockOf(p.w.BlockAt(t.pos.x, t.pos.y, t.pos.z))
	}
	if t.seq >= 0 {
		p.seq++
		t.seq = p.seq
	}
	p.pushTick(t)
	p.w.touchContainerChunk(ChunkPos{X: t.pos.x >> 4, Z: t.pos.z >> 4})
}

func (p *Physics) survivalTick(x, y, z int32, state uint16, fallBooked bool, changes *[]BlockChange, falls *[]FallingSpawn) bool {
	s := survivalOf[state]
	if s.tick == 0 {
		return false
	}
	if s.kind == surviveSpeleothem && s.dir == dirUp {
		if !fallBooked {
			return false
		}
		p.fallStalactite(x, y, z, state, changes, falls)
		return true
	}
	if canSurvive(p.w, x, y, z, state) {
		return false
	}
	p.popBlock(x, y, z, state, changes)
	return true
}

func (p *Physics) fallStalactite(x, y, z int32, state uint16, changes *[]BlockChange, falls *[]FallingSpawn) {
	top := y
	for {
		if !isSpeleothemStalactite(state) {
			return
		}
		carried, _ := registry.WithBool(state, registry.PropWaterlogged, false)
		p.setShaped(x, y, z, RemovalLeaves(state), changes)
		spawn := FallingSpawn{X: x, Y: y, Z: z, State: carried}
		if isSpeleothemTip(state) {
			amount := max(1+top-y, 6)
			spawn.HurtEntities = true
			spawn.FallHurtAmount = float64(amount)
			spawn.FallHurtMax = 40
			*falls = append(*falls, spawn)
			return
		}
		*falls = append(*falls, spawn)
		y--
		state = p.w.BlockAt(x, y, z)
	}
}

func isSpeleothemTip(state uint16) bool {
	t := registry.StateValue(state, registry.PropThickness)
	return t == "tip" || t == "tip_merge"
}

func isSpeleothemStalactite(state uint16) bool {
	return isSpeleothem[registry.BlockOf(state)] &&
		registry.StateValue(state, registry.PropVerticalDirection) == "down"
}

func SpeleothemThickness(w BlockReader, block registry.Block, tip int, mergeOpposingTips bool, x, y, z int32) string {
	base := blocklogic.Opposite(tip)
	fs := w.BlockAt(x+dirDelta[tip][0], y+dirDelta[tip][1], z+dirDelta[tip][2])
	front := registry.BlockOf(fs)
	frontSpeleothem := front.InTag(registry.TagIDSpeleothems)
	fv := registry.StateValue(fs, registry.PropVerticalDirection)
	if frontSpeleothem && front == block && fv == blocklogic.FaceName(base) {
		if mergeOpposingTips || registry.StateValue(fs, registry.PropThickness) == "tip_merge" {
			return "tip_merge"
		}
		return "tip"
	}
	if !frontSpeleothem || fv != blocklogic.FaceName(tip) {
		return "tip"
	}
	if isSpeleothemTip(fs) {
		return "frustum"
	}
	bs := w.BlockAt(x+dirDelta[base][0], y+dirDelta[base][1], z+dirDelta[base][2])
	if !registry.BlockOf(bs).InTag(registry.TagIDSpeleothems) || registry.StateValue(bs, registry.PropVerticalDirection) != blocklogic.FaceName(tip) {
		return "base"
	}
	return "middle"
}

func (p *Physics) trimFaces(x, y, z int32, state uint16, toward int, changes *[]BlockChange, clientOnly bool) bool {
	s := survivalOf[state]
	var kept uint8
	switch {
	case s.kind == surviveVine:
		kept = vineFaces(p.w, x, y, z, s.arg)
	case toward == anyDirection:
		kept = multifaceFaces(p.w, x, y, z, s.arg)
	default:
		kept = s.arg &^ (1 << toward)
		kept |= multifaceFaces(p.w, x, y, z, s.arg&(1<<toward))
	}
	if kept == 0 {
		p.popBlock(x, y, z, state, changes)
		return true
	}
	if kept != s.arg {
		next := state
		for d, prop := range facePropIDs {
			next, _ = registry.WithBool(next, prop, kept&(1<<d) != 0)
		}
		if clientOnly {
			p.setClientShaped(x, y, z, next, changes)
		} else {
			p.setShaped(x, y, z, next, changes)
		}
	}
	return false
}

func (p *Physics) popBlock(x, y, z int32, state uint16, changes *[]BlockChange) {
	p.removeWithDrop(x, y, z, state, changes, true)
}

func (p *Physics) popSurvivalLoss(x, y, z int32, state uint16, changes *[]BlockChange) {
	if b := registry.BlockOf(state); railBlocks[b] || diodeBlocks[b] {
		p.dropBlock(x, y, z, state, changes)
		return
	}
	p.popBlock(x, y, z, state, changes)
}

func (p *Physics) dropBlock(x, y, z int32, state uint16, changes *[]BlockChange) {
	p.removeWithDrop(x, y, z, state, changes, false)
}

func (p *Physics) removeWithDrop(x, y, z int32, state uint16, changes *[]BlockChange, event bool) {
	if p.skipWireShape || p.silentShapes {
		p.removeWithDropResetFlags(x, y, z, state, changes, event)
		return
	}
	if event && p.templateShapes && p.templateShapePos == (blockKey{x, y, z}) {
		p.w.RemoveBlockEntity(x, y, z)
		p.setClientShaped(x, y, z, airState, changes)
		return
	}
	leave := RemovalLeaves(state)
	if !p.w.SetBlock(x, y, z, leave) {
		return
	}
	tag, _ := p.w.BlockEntityTag(x, y, z)
	p.w.RemoveBlockEntity(x, y, z)
	*changes = append(*changes, physicsChange(x, y, z, state, leave))
	p.redstoneAfterRemoval(x, y, z, state, false, false, changes)
	p.neighborUpdate(x, y, z, state, leave, changes, wakeWithShapePass)
	p.wireSlopeChanges(x, y, z, state, changes)
	p.shapeUpdateNeighbors(x, y, z, changes)
	e := destroyBlockEffect(state, tag, x, y, z)
	if !event {
		e.LevelEvent, e.LevelEventData, e.GameEvent = 0, 0, registry.GameEventNone
	}
	p.effects = append(p.effects, e)
}

func (p *Physics) removeWithDropResetFlags(x, y, z int32, state uint16, changes *[]BlockChange, event bool) {
	skip, silent := p.skipWireShape, p.silentShapes
	p.skipWireShape, p.silentShapes = false, false
	defer func() { p.skipWireShape, p.silentShapes = skip, silent }()
	p.removeWithDrop(x, y, z, state, changes, event)
}

func destroyBlockEffect(state uint16, tag nbt.Compound, x, y, z int32) Effect {
	event := 2001
	if registry.BlockOf(state) == registry.BlockStrawBed {
		event = 2014
	}
	return Effect{LevelEvent: event, LevelEventData: int32(state), BreakDrop: state, BreakTag: tag,
		GameEvent: gameEventBlockDestroy, GameEventAffected: state, X: x, Y: y, Z: z}
}

func (p *Physics) bellShapeUpdate(x, y, z int32, d [3]int32, state uint16, changes *[]BlockChange) {
	p.bellAttachment(x, y, z, d, state, changes)
	if cur := p.w.BlockAt(x, y, z); p.templateShapes && registry.BlockOf(cur) == registry.BlockBell && !canSurvive(p.w, x, y, z, cur) {
		p.popBlock(x, y, z, cur, changes)
	}
}

func (p *Physics) bellAttachment(x, y, z int32, d [3]int32, state uint16, changes *[]BlockChange) {
	toward := blocklogic.Opposite(directionOf(d))
	facing := dirIndex(registry.StateValue(state, registry.PropFacing))
	if toward != facing && toward != blocklogic.Opposite(facing) {
		return
	}
	neighbour := p.w.BlockAt(x+dirDelta[toward][0], y+dirDelta[toward][1], z+dirDelta[toward][2])
	var next uint16
	switch registry.StateValue(state, registry.PropAttachment) {
	case "double_wall":
		if registry.FaceSturdy(neighbour, toward, registry.SupportFull) {
			return
		}
		next, _ = registry.WithProps(state,
			registry.PropValue{P: registry.PropAttachment, V: "single_wall"},
			registry.PropValue{P: registry.PropFacing, V: blocklogic.FaceName(blocklogic.Opposite(toward))})
	case "single_wall":
		if toward != blocklogic.Opposite(facing) || !registry.FaceSturdy(neighbour, facing, registry.SupportFull) {
			return
		}
		next, _ = registry.WithProp(state, registry.PropAttachment, "double_wall")
	default:
		return
	}
	p.setClientShaped(x, y, z, next, changes)
}
