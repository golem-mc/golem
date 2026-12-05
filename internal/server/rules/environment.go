package rules

import (
	"math"
	"math/rand"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	MaxAirSupply = 300

	FireSecondTicks = 20

	FireIgniteTicks = 160
	LavaIgniteTicks = 300

	DouseCooldown = 20

	AirDrownFloor = -20

	FullyFrozenTicks = 140

	FreezeThawTicks = 2

	FreezeHurtTicks = 40

	airRefillPerTick = 4

	lavaDamage  = 4.0
	drownDamage = 2.0
	fireDamage  = 1.0
	soulFireDmg = 2.0
	burnDamage  = 1.0
	touchDamage = 1.0
	crushingDmg = 1.0
	freezeDmg   = 1.0
	freezeExtra = 5.0

	freezeSlow = 0.05

	berryPrickStep = 0.003
)

func BerryBushMoving(dx, dz float64) bool {
	return math.Abs(dx) >= berryPrickStep || math.Abs(dz) >= berryPrickStep
}

const (
	DamageTypeOnFire         = registry.DamageTypeOnFire
	DamageTypeInFire         = registry.DamageTypeInFire
	DamageTypeLava           = registry.DamageTypeLava
	DamageTypeDrown          = registry.DamageTypeDrown
	DamageTypeCramming       = registry.DamageTypeCramming
	DamageTypeDragonBreath   = registry.DamageTypeDragonBreath
	DamageTypeInWall         = registry.DamageTypeInWall
	DamageTypeCactus         = registry.DamageTypeCactus
	DamageTypeSulfurCubeHot  = registry.DamageTypeSulfurCubeHot
	DamageTypeHotFloor       = registry.DamageTypeHotFloor
	DamageTypeSweetBerryBush = registry.DamageTypeSweetBerryBush
	DamageTypeFreeze         = registry.DamageTypeFreeze
	DamageTypeCampfire       = registry.DamageTypeCampfire
)

type Hurt struct {
	DamageType registry.DamageType
	Amount     float64
}

const CrammingDamage = 6

func CrammingHurt(limit, total, standing int, roll func() int) bool {
	if limit <= 0 || total <= limit-1 || roll() != 0 {
		return false
	}
	return standing > limit-1
}

type Habitat struct {
	Overlapped []uint16

	Ground uint16

	EyesInWater bool

	EyesInBubbleColumn bool

	WaterBreathing bool

	HoldAir bool

	EyesInWall bool

	BurningTimeDelta float64

	Raining bool

	Sneaking bool

	Moving bool

	OnGround bool

	InLava bool

	FreezeImmune bool

	Cauldrons []CauldronCell

	PowderSnows []CauldronCell
}

type CauldronCell struct {
	X, Y, Z int32
}

type Douse struct {
	Sound       bool
	Cauldrons   []CauldronCell
	PowderSnows []CauldronCell
}

func IsLava(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockLava
}

func IsLavaCauldron(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockLavaCauldron
}

func IsFire(state uint16) bool {
	b := registry.BlockOf(state)
	return b == registry.BlockFire || b == registry.BlockSoulFire
}

var campfireBlocks = registry.BlockTagOf("minecraft:campfires")

func CampfireDamage(state uint16) (float64, bool) {
	b := registry.BlockOf(state)
	if !b.InTag(campfireBlocks) || !registry.StateLit(state) {
		return 0, false
	}
	if b == registry.BlockSoulCampfire {
		return 2, true
	}
	return 1, true
}

func IsSoulFire(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockSoulFire
}

func IsCactus(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockCactus
}

func IsHotFloor(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockMagmaBlock
}

func IsRedstoneOre(state uint16) bool {
	b := registry.BlockOf(state)
	return b == registry.BlockRedstoneOre || b == registry.BlockDeepslateRedstoneOre
}

func IsSweetBerryBush(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockSweetBerryBush
}

func IsWitherRose(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockWitherRose
}

func IsTrampledCrop(state uint16) bool {
	switch registry.BlockOf(state) {
	case registry.BlockWheat, registry.BlockCarrots, registry.BlockPotatoes, registry.BlockBeetroots,
		registry.BlockTorchflowerCrop, registry.BlockPitcherCrop:
		return true
	}
	return false
}

const eyeblossomPoisonTicks = 25

func EyeblossomPoison(difficulty uint8, state uint16, hasPoison bool) (effect.Instance, bool) {
	if difficulty == DifficultyPeaceful || hasPoison || !BeeAttracts(state) {
		return effect.Instance{}, false
	}
	return effect.New(effectPoison, eyeblossomPoisonTicks, 0, false, true, true), true
}

const witherRoseTicks = 40

func WitherRoseEffect(difficulty uint8, invulnerableToWither bool) (effect.Instance, bool) {
	if difficulty == DifficultyPeaceful || invulnerableToWither {
		return effect.Instance{}, false
	}
	return effect.New(effectWither, witherRoseTicks, 0, false, true, true), true
}

func IsStuckIn(state uint16) bool {
	b := registry.BlockOf(state)
	return b == registry.BlockCobweb || b == registry.BlockSweetBerryBush
}

func StuckMultiplier(state uint16, living, weaving bool) (x, y, z float64, ok bool) {
	switch registry.BlockOf(state) {
	case registry.BlockCobweb:
		if living && weaving {
			return 0.5, 0.25, 0.5, true
		}
		return 0.25, float64(float32(0.05)), 0.25, true
	case registry.BlockSweetBerryBush:
		return float64(float32(0.8)), 0.75, float64(float32(0.8)), living
	case registry.BlockPowderSnow:
		return float64(float32(0.9)), 1.5, float64(float32(0.9)), true
	}
	return 0, 0, 0, false
}

func IsPowderSnow(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockPowderSnow
}

func IsLayeredCauldron(state uint16) bool {
	b := registry.BlockOf(state)
	return b == registry.BlockWaterCauldron || b == registry.BlockPowderSnowCauldron
}

func FreezeHurt(hurtsExtra bool) float64 {
	if hurtsExtra {
		return freezeExtra
	}
	return freezeDmg
}

func FreezeImmuneWearables(stacks ...protocol.ItemStack) bool {
	for _, stack := range stacks {
		if !stack.Empty() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDFreezeImmuneWearables) {
			return true
		}
	}
	return false
}

func FreezeTicksStep(ticks int, inSnow, canFreeze bool) int {
	if inSnow && canFreeze {
		return min(FullyFrozenTicks, ticks+1)
	}
	return max(0, ticks-FreezeThawTicks)
}

func TickArrowCount(v *player.Vitals) {
	StuckStep(&v.ArrowCount, &v.RemoveArrowTime)
}

func TickStingerCount(v *player.Vitals) {
	StuckStep(&v.StingerCount, &v.RemoveStingerTime)
}

func StuckStep(count, timer *int) {
	if *count <= 0 {
		return
	}
	if *timer <= 0 {
		*timer = 20 * (30 - *count)
	}
	*timer--
	if *timer <= 0 {
		*count--
	}
}

func TickFreeze(v *player.Vitals, inSnow, canFreeze bool) []Hurt {
	v.TicksFrozen = FreezeTicksStep(v.TicksFrozen, inSnow, canFreeze)
	if v.TicksFrozen >= FullyFrozenTicks && v.AgeTicks%FreezeHurtTicks == 0 {
		return []Hurt{{DamageTypeFreeze, FreezeHurt(false)}}
	}
	return nil
}

func FreezeSpeedAmount(ticksFrozen int) float64 {
	return -freezeSlow * float64(ticksFrozen) / float64(FullyFrozenTicks)
}

func IsAir(state uint16) bool { return state == airState }

func BerryBushBears(state uint16) bool {
	age := registry.StateValue(state, registry.PropAge)
	return age != "" && age != "0"
}

func IsSuffocating(state uint16) bool {
	if int(state) >= registry.StateCount {
		return false
	}
	b := registry.BlockOf(state)
	if alwaysSuffocating(b) {
		return true
	}
	return registry.CollisionShapeFull(state) && registry.IsSolid(state) && !neverSuffocatingBlocks[b]
}

func alwaysSuffocating(b registry.Block) bool {
	switch b {
	case registry.BlockSoulSand, registry.BlockMud, registry.BlockFarmland, registry.BlockDirtPath:
		return true
	}
	return false
}

var neverSuffocatingBlocks = registry.BlocksOf(neverSuffocating)

func neverSuffocating(b registry.Block) bool {
	switch {
	case b == registry.BlockGlass, b == registry.BlockTintedGlass,
		b == registry.BlockMangroveRoots, b == registry.BlockCopperGrate,
		b.InGroup(registry.GroupStainedGlass),
		b.InGroup(registry.GroupGrateVariant):
		return true
	}
	return b.IsLeaves()
}

type BlockAt interface {
	BlockAt(x, y, z int32) uint16
}

func CellRange(from, to float64) (int32, int32) {
	return int32(math.Floor(from)), int32(math.Ceil(to)) - 1
}

func OnPos(w BlockAt, x, y, z, halfWidth float64) uint16 {
	return OnPosFall(w, x, y, z, halfWidth, 0)
}

func OnPosFall(w BlockAt, x, y, z, halfWidth, fall float64) uint16 {
	_, _, _, state := onPosCell(w, x, y, z, halfWidth, fall)
	return state
}

func OnPosCell(w BlockAt, x, y, z, halfWidth float64) (int32, int32, int32, uint16) {
	return onPosCell(w, x, y, z, halfWidth, 0)
}

func OnPosCellFall(w BlockAt, x, y, z, halfWidth, fall float64) (int32, int32, int32, uint16) {
	return onPosCell(w, x, y, z, halfWidth, fall)
}

func onPosCell(w BlockAt, x, y, z, halfWidth, fall float64) (int32, int32, int32, uint16) {
	sx, sy, sz, sstate, found := supportCell(w, x, y, z, halfWidth, world.PowderSnowFalling(fall))
	return onPosFrom(w, x, y, z, sx, sy, sz, sstate, found)
}

func onPosFrom(w BlockAt, x, y, z float64, sx, sy, sz int32, sstate uint16, found bool) (int32, int32, int32, uint16) {
	if found && isPostBlock(sstate) {
		return sx, sy, sz, sstate
	}
	cy := int32(math.Floor(y - 0.2))
	if !found {
		sx, sz = int32(math.Floor(x)), int32(math.Floor(z))
	}
	state := sstate
	if !found || sy != cy {
		state = w.BlockAt(sx, cy, sz)
	}
	if !found && registry.CollisionHeight(state) <= 0 {
		state = airState
	}
	return sx, cy, sz, state
}

func isPostBlock(state uint16) bool {
	b := registry.BlockOf(state)
	return b.InTag(registry.TagIDFences) || b.InTag(registry.TagIDWalls) || fenceGateBlocks[b]
}

var fenceGateBlocks = registry.BlocksInGroup(registry.GroupFenceGate)

func BlockBelowForMovement(w BlockAt, x, y, z, halfWidth float64) uint16 {
	sx, sy, sz, state, found := supportCell(w, x, y, z, halfWidth, nil)
	belowY := int32(math.Floor(y - float64(float32(0.500001))))
	if found {
		block := registry.BlockOf(state)
		if sy == belowY || block.InTag(registry.TagIDWalls) || fenceGateBlocks[block] {
			return state
		}
	}
	return w.BlockAt(sx, belowY, sz)
}

func StandingBlock(w BlockAt, x, y, z, halfWidth float64) (bx, by, bz int32) {
	bx, by, bz, _ = standingBlock(w, x, y, z, halfWidth)
	return bx, by, bz
}

func StandingBlockFall(w BlockAt, x, y, z, halfWidth, fall float64) (bx, by, bz int32) {
	bx, by, bz, _, _ = supportCell(w, x, y, z, halfWidth, world.PowderSnowFalling(fall))
	return bx, by, bz
}

type Support struct {
	X, Y, Z int32
	Found   bool
}

func BelowState(w BlockAt, feetY, x, z float64, sup Support, supState uint16) uint16 {
	by := int32(math.Floor(feetY - float64(float32(0.999999))))
	if !sup.Found {
		return w.BlockAt(int32(math.Floor(x)), by, int32(math.Floor(z)))
	}
	if by == sup.Y {
		return supState
	}
	if b := registry.BlockOf(supState); b.InTag(registry.TagIDWalls) || fenceGateBlocks[b] {
		return supState
	}
	return w.BlockAt(sup.X, by, sup.Z)
}

func OnPosSupport(w BlockAt, x, y, z float64, sup Support) (int32, int32, int32, uint16) {
	var state uint16
	if sup.Found {
		state = w.BlockAt(sup.X, sup.Y, sup.Z)
	}
	return OnPosState(w, x, y, z, sup, state)
}

func OnPosState(w BlockAt, x, y, z float64, sup Support, state uint16) (int32, int32, int32, uint16) {
	return onPosFrom(w, x, y, z, sup.X, sup.Y, sup.Z, state, sup.Found)
}

func standingBlock(w BlockAt, x, y, z, halfWidth float64) (bx, by, bz int32, state uint16) {
	bx, by, bz, state, _ = supportCell(w, x, y, z, halfWidth, nil)
	return bx, by, bz, state
}

func supportCell(w BlockAt, x, y, z, halfWidth float64, powder []world.CollisionBox) (bx, by, bz int32, state uint16, found bool) {
	cx, cz := int32(math.Floor(x)), int32(math.Floor(z))
	cy := int32(math.Floor(y - supportSlab))
	centre := w.BlockAt(cx, cy, cz)
	if supportCollides(centre, cx, cy, cz, x-halfWidth, y-supportSlab, z-halfWidth, x+halfWidth, y, z+halfWidth, powder) {
		return cx, cy, cz, centre, true
	}
	if bx, by, bz, state, found = searchSupport(w, x, y, z, x, z, halfWidth, powder, true); found {
		return bx, by, bz, state, true
	}
	return cx, cy, cz, centre, false
}

const supportSlab = 1e-6

func supportCollides(state uint16, x, y, z int32, minX, minY, minZ, maxX, maxY, maxZ float64, powder []world.CollisionBox) bool {
	if powder != nil && registry.BlockOf(state) == registry.BlockPowderSnow {
		return world.BoxesCross(powder, float64(x), float64(y), float64(z), minX, minY, minZ, maxX, maxY, maxZ)
	}
	return world.StateCollides(state, x, y, z, minX, minY, minZ, maxX, maxY, maxZ)
}

func searchSupport(w BlockAt, x, y, z, boxX, boxZ, halfWidth float64, powder []world.CollisionBox, skipCentre bool) (bx, by, bz int32, state uint16, found bool) {
	cy := int32(math.Floor(y - supportSlab))
	loX, loY, loZ, hiX, hiZ := boxX-halfWidth, y-supportSlab, boxZ-halfWidth, boxX+halfWidth, boxZ+halfWidth
	minX, maxX := CellRange(loX, hiX)
	minZ, maxZ := CellRange(loZ, hiZ)
	bestD := math.Inf(1)

	for row := cy - 1; row <= cy; row++ {
		dy := float64(row) + 0.5 - y
		for zz := minZ; zz <= maxZ; zz++ {
			for xx := minX; xx <= maxX; xx++ {
				if skipCentre && row == cy && xx == int32(math.Floor(x)) && zz == int32(math.Floor(z)) {
					continue
				}
				s := w.BlockAt(xx, row, zz)
				if !supportCollides(s, xx, row, zz, loX, loY, loZ, hiX, y, hiZ, powder) {
					continue
				}
				dx, dz := float64(xx)+0.5-x, float64(zz)+0.5-z
				if d := dx*dx + dy*dy + dz*dz; d <= bestD {
					bestD, bx, by, bz, state, found = d, xx, row, zz, s, true
				}
			}
		}
	}
	return bx, by, bz, state, found
}

func OnPosCellMoved(w BlockAt, x, y, z, halfWidth, dx, dz, fall float64, noBlocks bool) (sx, sy, sz int32, state uint16, unsupported bool) {
	sup, supState := supportMoved(w, x, y, z, halfWidth, dx, dz, fall, noBlocks)
	sx, sy, sz, state = onPosFrom(w, x, y, z, sup.X, sup.Y, sup.Z, supState, sup.Found)
	return sx, sy, sz, state, !sup.Found
}

func SupportMoved(w BlockAt, x, y, z, halfWidth, dx, dz float64, noBlocks bool) (Support, uint16) {
	return supportMoved(w, x, y, z, halfWidth, dx, dz, 0, noBlocks)
}

func supportMoved(w BlockAt, x, y, z, halfWidth, dx, dz, fall float64, noBlocks bool) (Support, uint16) {
	powder := world.PowderSnowFalling(fall)
	cx, cy, cz, state, found := supportCell(w, x, y, z, halfWidth, powder)
	if !found && !noBlocks && (dx != 0 || dz != 0) {
		if bx, by, bz, st, ok := searchSupport(w, x, y, z, x-dx, z-dz, halfWidth, powder, false); ok {
			return Support{bx, by, bz, true}, st
		}
	}
	return Support{cx, cy, cz, found}, state
}

func FrostSlowAir(w BlockAt, x, y, z, halfWidth float64, onGround bool) bool {
	if onGround {
		return IsAir(OnPos(w, x, y, z, halfWidth))
	}
	return IsAir(w.BlockAt(int32(math.Floor(x)), int32(math.Floor(y-0.2)), int32(math.Floor(z))))
}

func EyesInWall(w BlockAt, x, y, z, width, eyeHeight float64) bool {
	hw := width * 0.8 / 2
	const eyeHalf = 5e-7
	eyeY := y + eyeHeight
	minX, maxX := CellRange(x-hw, x+hw)
	minY, maxY := CellRange(eyeY-eyeHalf, eyeY+eyeHalf)
	minZ, maxZ := CellRange(z-hw, z+hw)
	for cy := minY; cy <= maxY; cy++ {
		for cz := minZ; cz <= maxZ; cz++ {
			for cx := minX; cx <= maxX; cx++ {
				state := w.BlockAt(cx, cy, cz)

				if IsSuffocating(state) &&
					eyeY-eyeHalf < float64(cy)+registry.CollisionHeight(state) {
					return true
				}
			}
		}
	}
	return false
}

func (h Habitat) igniteTicks(ticks int) int {
	return ScaledIgniteTicks(ticks, 1+h.BurningTimeDelta)
}

func OnFire(v *player.Vitals) bool { return v.FireTicks > 0 }

func setFireTicks(v *player.Vitals, ticks int) {
	if ModeInvulnerable(v.GameMode) && ticks > 1 {
		ticks = 1
	}
	v.FireTicks = ticks
}

func IgniteForTicks(v *player.Vitals, ticks int) {
	if ticks > v.FireTicks {
		setFireTicks(v, ticks)
	}
	v.TicksFrozen = 0
}

func TickEnvironment(v *player.Vitals, around Habitat, rng *rand.Rand, oxygenBonus float64) (hurts []Hurt, douse Douse) {

	invulnerable := ModeInvulnerable(v.GameMode)

	inLava := overlaps(around.Overlapped, IsLava)
	if v.FireTicks > 0 {
		if v.FireTicks%FireSecondTicks == 0 && !inLava {
			hurts = append(hurts, Hurt{DamageTypeOnFire, burnDamage})
		}
		setFireTicks(v, v.FireTicks-1)
	}

	if around.EyesInWall {
		hurts = append(hurts, Hurt{DamageTypeInWall, crushingDmg})
	}
	hurts = append(hurts, tickAir(v, around, rng, oxygenBonus, !invulnerable)...)

	fireBefore := v.FireTicks
	if around.OnGround && !around.Sneaking && IsHotFloor(around.Ground) {
		hurts = append(hurts, Hurt{DamageTypeHotFloor, touchDamage})
	}
	inWater := false
	for _, state := range around.Overlapped {
		switch {
		case IsFire(state):
			if invulnerable {

				break
			}
			if v.FireTicks < 0 {
				v.FireTicks++
			} else if rng != nil {
				v.FireTicks += 1 + rng.Intn(2)
			}

			if v.FireTicks >= 0 {
				if ticks := around.igniteTicks(FireIgniteTicks); v.FireTicks < ticks {
					setFireTicks(v, ticks)
				}
				v.TicksFrozen = 0
			}
			amount := fireDamage
			if IsSoulFire(state) {
				amount = soulFireDmg
			}
			hurts = append(hurts, Hurt{DamageTypeInFire, amount})
		case IsLava(state), IsLavaCauldron(state):
			if invulnerable {
				break
			}
			if ticks := around.igniteTicks(LavaIgniteTicks); v.FireTicks < ticks {
				setFireTicks(v, ticks)
			}
			v.TicksFrozen = 0
			hurts = append(hurts, Hurt{DamageTypeLava, lavaDamage})
		case IsCactus(state):
			hurts = append(hurts, Hurt{DamageTypeCactus, touchDamage})
		case IsSweetBerryBush(state):
			if around.Moving && BerryBushBears(state) {
				hurts = append(hurts, Hurt{DamageTypeSweetBerryBush, touchDamage})
			}
		case IsWater(state):
			inWater = true
		default:
			if amount, lit := CampfireDamage(state); lit {
				hurts = append(hurts, Hurt{DamageTypeCampfire, amount})
			}
		}
	}
	if inWater && v.FireTicks > 0 {
		setFireTicks(v, 0)

		if fireBefore > 0 {
			douse.Sound = true
		}
	}

	if v.GameMode != protocol.GameModeSpectator && len(around.Cauldrons) > 0 && v.FireTicks > 0 {
		setFireTicks(v, 0)
		douse.Cauldrons = around.Cauldrons
		if fireBefore > 0 {
			douse.Sound = true
		}
	}

	if v.GameMode != protocol.GameModeSpectator && len(around.PowderSnows) > 0 && v.FireTicks > 0 {
		setFireTicks(v, 0)
		douse.PowderSnows = around.PowderSnows
		if fireBefore > 0 {
			douse.Sound = true
		}
	}

	if around.Raining && v.FireTicks > 0 {
		setFireTicks(v, 0)
		if fireBefore > 0 {
			douse.Sound = true
		}
	}

	if v.FireTicks <= 0 && v.FireTicks <= fireBefore {
		setFireTicks(v, -DouseCooldown)
	}
	return hurts, douse
}

func tickAir(v *player.Vitals, around Habitat, rng *rand.Rand, oxygenBonus float64, canDrown bool) (hurts []Hurt) {
	if around.EyesInWater && !around.EyesInBubbleColumn && !around.WaterBreathing && canDrown {
		if oxygenBonus <= 0 || rng == nil || rng.Float64() < 1.0/(oxygenBonus+1.0) {
			v.AirSupply--
		}
		if v.AirSupply <= AirDrownFloor {
			v.AirSupply = 0
			hurts = append(hurts, Hurt{DamageTypeDrown, drownDamage})
		}
	} else if v.AirSupply < MaxAirSupply &&
		(!around.EyesInWater || around.EyesInBubbleColumn || !around.HoldAir) {
		v.AirSupply = min(v.AirSupply+airRefillPerTick, MaxAirSupply)
	}
	return hurts
}

func overlaps(states []uint16, match func(uint16) bool) bool {
	return slices.ContainsFunc(states, match)
}

type RainReader interface {
	RainingAt(x, y, z int32) bool
}

func RainsOnBody(w RainReader, x, y, z, top float64) bool {
	if w.RainingAt(int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))) {
		return true
	}
	return w.RainingAt(int32(math.Floor(x)), int32(math.Floor(top)), int32(math.Floor(z)))
}

func IsCobweb(state uint16) bool {
	return registry.BlockOf(state) == registry.BlockCobweb
}
