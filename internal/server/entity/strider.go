package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const TypeStrider = registry.EntityTypeStrider

const (
	striderColdSpeed                         = float64(float32(-0.34))
	striderStrollEvery                       = 60
	striderLiquidTop                         = 0.5
	striderLavaSearch, striderLavaRise       = 8, 2
	striderJockeyOdds, striderBabyJockeyOdds = 30, 10
	itemBoostMin, itemBoostSpread            = 140, 841
)

func init() {
	kinds[TypeStrider] = &kind{
		name: "Strider", width: 0.9, height: 1.7,
		maxHealth: 20, speed: float64(float32(0.175)), fireImmune: true, walksOnLava: true, waterSensitive: true,
		babyWidth: 0.45, babyHeight: 0.85, babyEye: 0.4375,
		// The derived-kind pass in mob.go has already run when this init starts.
		babyable: true,
		temptTag: &registry.ItemTagIDStriderTemptItems,
		sounds: MobSounds{
			Ambient:    registry.SoundEntityStriderAmbient,
			Hurt:       registry.SoundEntityStriderHurt,
			Death:      registry.SoundEntityStriderDeath,
			Eat:        registry.SoundEntityStriderEat,
			Step:       registry.SoundEntityStriderStep,
			StepVolume: 1,
		},

		followPace:      1.0,
		panicPace:       1.65,
		temptPace:       1.4,
		strollPace:      1.0,
		ambientInterval: 120,
	}
	mobTracking[TypeStrider] = tracking{rangeChunks: 10, updateInterval: 3}
}

type striderState struct {
	cold bool
}

type itemSteeringState struct {
	boosting              bool
	boostTime, boostTotal int
}

func (m *Mob) IsStrider() bool { return m.Type == TypeStrider }

func (m *Mob) StriderCold() bool { return m.strider.cold }

func striderGoals(m *Mob) []goalEntry {
	return []goalEntry{
		{&panicGoal{m: m}, priorityPanic, GoalMove, goalBrainTicks},
		{&breedGoal{m: m}, priorityBreed, GoalMove | GoalLook, goalAlternateTicks},
		{&temptGoal{m: m}, priorityTempt, dynamicGoalFlags, goalAlternateTicks},
		{newStriderGoToLavaGoal(m), 4, GoalMove | GoalJump, goalEveryTick},
		{&followParentGoal{m: m}, priorityFollowParent, 0, goalAlternateTicks},
		{&randomStroll{m: m, interval: striderStrollEvery}, priorityStroll, GoalMove, goalAlternateTicks},
		{&lookAtPlayer{m: m}, priorityLookAround, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, priorityLookAround, GoalMove | GoalLook, goalEveryTick},
		{&lookAtStrider{m: m}, priorityLookAround + 1, GoalLook, goalAlternateTicks},
	}
}

type lookAtStrider struct {
	m       *Mob
	remains int
	target  *Mob
}

func (g *lookAtStrider) CanStart(t *tickView) bool {
	if g.m.Rand.Float64() >= lookChance {
		return false
	}
	var best *Mob
	bestSq := lookRange * lookRange
	for _, o := range t.others {
		if o == g.m || !o.IsStrider() || !o.Alive() || math.Abs(o.Y-g.m.Y) > 3 {
			continue
		}
		dx, dy, dz := o.X-g.m.X, o.Y-g.m.Y, o.Z-g.m.Z
		if sq := dx*dx + dy*dy + dz*dz; sq <= bestSq {
			best, bestSq = o, sq
		}
	}
	g.target = best
	return best != nil
}

func (g *lookAtStrider) Start(*tickView) {
	g.remains = reducedTickDelay(lookForTicks + g.m.Rand.Intn(lookForVaries))
}

func (g *lookAtStrider) ShouldContinue(*tickView) bool {
	o := g.target
	if o == nil || !o.Alive() || g.remains <= 0 {
		return false
	}
	dx, dy, dz := o.X-g.m.X, o.Y-g.m.Y, o.Z-g.m.Z
	return dx*dx+dy*dy+dz*dz <= lookRange*lookRange
}

func (g *lookAtStrider) Tick(*tickView) {
	g.remains--
	if o := g.target; o != nil && o.Alive() {
		dx, dz := o.X-g.m.X, o.Z-g.m.Z
		g.m.HeadYaw = float32(yawToward(dx, dz))
		g.m.Pitch = float32(pitchToward(dx, o.Y+o.eyeHeight()-(g.m.Y+g.m.height()*0.85), dz))
	}
}

func (g *lookAtStrider) Stop(*tickView) { g.target = nil }

func (m *Mob) striderColdPace() float64 {
	if m.strider.cold && m.attrs == nil {
		return m.kind().speed * striderColdSpeed
	}
	return 0
}

func IsStriderWarm(state uint16) bool {
	return int(state) < registry.StateCount && registry.BlockOf(state).InTag(registry.TagIDStriderWarmBlocks)
}

func (m *Mob) striderColdStep(w World) {
	at := m.cell()
	warm := IsStriderWarm(w.BlockAt(at.X, at.Y, at.Z)) ||
		IsStriderWarm(w.BlockAt(at.X, int32(math.Floor(m.Y-0.2)), at.Z)) ||
		m.lavaFluid.height > 0
	if v := m.Vehicle; v != nil && v.IsStrider() && !v.strider.cold {
		warm = true
	}
	if m.strider.cold != !warm {
		m.SetMetadataStriderCold(!warm)
		if m.attrs != nil {
			m.SyncSpeedModifiers(m.attrs)
		}
	}
}

func (m *Mob) standsOnFluid(w World) bool {
	if !m.kind().walksOnLava {
		return false
	}
	at := m.cell()
	return rules.IsLava(w.BlockAt(at.X, at.Y, at.Z))
}

func lavaStandBoxes(w World, state uint16, x, y, z int32, bottom float64) []world.CollisionBox {
	if !rules.IsLavaSource(state) || !world.BodyAbove(bottom, float64(y)+striderLiquidTop) || rules.IsLava(w.BlockAt(x, y+1, z)) {
		return nil
	}
	return lavaStandColumn
}

var lavaStandColumn = []world.CollisionBox{{MaxX: 1, MaxY: striderLiquidTop, MaxZ: 1}}

func (m *Mob) floatStrider(w World) {
	if !m.InLava() {
		return
	}
	at := m.cell()
	if !world.BodyAbove(m.Y, float64(at.Y)+striderLiquidTop) || rules.IsLava(w.BlockAt(at.X, at.Y+1, at.Z)) {
		m.VX *= 0.5
		m.VY = m.VY*0.5 + 0.05
		m.VZ *= 0.5
		return
	}
	m.OnGround = true
}

func (m *Mob) StriderCanTakeSaddle() bool {
	return (m.IsStrider() || m.Type == TypePig) && m.Alive() && !m.IsBaby() && m.Horse.Saddle.Empty()
}

type StriderClick int

const (
	StriderClickNone StriderClick = iota
	StriderClickMount
	StriderClickSaddle
)

func (m *Mob) StriderUseItem(held protocol.ItemStack, sneaking bool) StriderClick {
	if !m.Horse.Saddle.Empty() && m.Horse.Rider == uuid.Nil && !sneaking {
		return StriderClickMount
	}
	if !held.Empty() && IsSaddle(held) && m.StriderCanTakeSaddle() {
		held.Count = 1
		m.SetEquipment(protocol.EquipSaddle, held)
		m.SaddleDropChance = guaranteedDropChance
		return StriderClickSaddle
	}
	return StriderClickNone
}

func IsStriderFood(stack protocol.ItemStack) bool {
	return !stack.Empty() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDStriderFood)
}

func IsSteeringStick(kind MobType, stack protocol.ItemStack) bool {
	if stack.Empty() {
		return false
	}
	return kind == TypeStrider && registry.Item(stack.ItemID) == registry.ItemWarpedFungusOnAStick ||
		kind == TypePig && registry.Item(stack.ItemID) == registry.ItemCarrotOnAStick
}

type striderGoToLavaGoal struct{ *moveToBlock }

func newStriderGoToLavaGoal(m *Mob) *striderGoToLavaGoal {
	g := &striderGoToLavaGoal{newMoveToBlock(m, 1.0, striderLavaSearch, striderLavaTarget)}
	g.vertRange = striderLavaRise
	g.onBlock = true
	g.recalcEvery = 20
	return g
}

func striderLavaTarget(w World, x, y, z int32) bool {
	return rules.IsLava(w.BlockAt(x, y, z)) && landPathfindable(w.BlockAt(x, y+1, z))
}

func landPathfindable(state uint16) bool {
	if state == 0 {
		return true
	}
	if rules.IsLava(state) {
		return false
	}
	if int(state) >= registry.StateCount {
		return true
	}
	block := registry.BlockOf(state)
	switch block {
	case registry.BlockSnow:
		layers, _ := registry.StateInt(state, registry.PropLayers)
		return layers < 5
	case registry.BlockPowderSnow:
		return true
	case registry.BlockChest, registry.BlockTrappedChest, registry.BlockEnderChest, registry.BlockCake,
		registry.BlockCampfire, registry.BlockSoulCampfire, registry.BlockComposter, registry.BlockCactus,
		registry.BlockAnvil, registry.BlockChippedAnvil, registry.BlockDamagedAnvil, registry.BlockHopper,
		registry.BlockFarmland, registry.BlockDirtPath, registry.BlockMud, registry.BlockSoulSand,
		registry.BlockBrewingStand, registry.BlockEnchantingTable, registry.BlockGrindstone,
		registry.BlockLectern, registry.BlockBell, registry.BlockConduit, registry.BlockDragonEgg,
		registry.BlockStonecutter, registry.BlockEndPortalFrame, registry.BlockRespawnAnchor,
		registry.BlockSeaPickle, registry.BlockCocoa, registry.BlockBamboo,
		registry.BlockLightningRod, registry.BlockEndRod, registry.BlockDecoratedPot, registry.BlockHeavyCore,
		registry.BlockSculkSensor, registry.BlockCalibratedSculkSensor, registry.BlockSnifferEgg,
		registry.BlockDriedGhast, registry.BlockPointedDripstone, registry.BlockChorusPlant, registry.BlockFloweringAzalea, registry.BlockAzalea:
		return false
	}
	switch {
	case block.InGroup(registry.GroupSlab | registry.GroupStairs | registry.GroupWall | registry.GroupFence |
		registry.GroupBed | registry.GroupHead | registry.GroupCauldron | registry.GroupLantern |
		registry.GroupHangingSign | registry.GroupCake | registry.GroupFlowerPot | registry.GroupChain |
		registry.GroupShelf | registry.GroupCopperGolemStatue | registry.GroupBars):
		return false
	case block.InGroup(registry.GroupDoor | registry.GroupTrapdoor | registry.GroupFenceGate):
		return registry.StateBool(state, registry.PropOpen)
	}
	return !registry.CollisionShapeFull(state)
}

func (g *striderGoToLavaGoal) CanStart(t *tickView) bool {
	return !g.m.InLava() && g.canUse(t)
}

func (g *striderGoToLavaGoal) Start(t *tickView) { g.start(t) }

func (g *striderGoToLavaGoal) ShouldContinue(t *tickView) bool {
	return !g.m.InLava() && g.valid(t.w, g.target.X, g.target.Y, g.target.Z)
}

func (g *striderGoToLavaGoal) Tick(t *tickView) { g.tick(t) }

func (m *Mob) striderWalkTargetValue(w World, cell Waypoint) float64 {
	if rules.IsLava(w.BlockAt(cell.X, cell.Y, cell.Z)) {
		return 10
	}
	if m.InLava() {
		return math.Inf(-1)
	}
	return 0
}

func (m *Mob) striderTempted() bool {
	for _, g := range m.ai.running {
		if _, ok := g.Goal.(*temptGoal); ok {
			return true
		}
	}
	return false
}

func (m *Mob) striderVoiceStep(events []MobEvent) []MobEvent {
	var sound registry.Sound
	switch {
	case m.striderTempted() && m.Rand.Intn(140) == 0:
		sound = registry.SoundEntityStriderHappy
	case m.panicking() && m.Rand.Intn(60) == 0:
		sound = registry.SoundEntityStriderRetreat
	default:
		return events
	}
	if m.Silent {
		return events
	}
	return append(events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: m.SoundVolume(), Pitch: m.VoicePitch()})
}

func (m *Mob) ItemSteeringBoost() bool {
	s := &m.itemSteering
	if s.boosting {
		return false
	}
	s.boosting, s.boostTime = true, 0
	m.SetMetadataItemSteeringBoostTotal(m.Rand.Intn(itemBoostSpread) + itemBoostMin)
	return true
}

func (m *Mob) ItemSteeringBoostTime() int32 { return int32(m.itemSteering.boostTotal) }

func (m *Mob) itemSteeringBoostStep() {
	s := &m.itemSteering
	if s.boosting {
		s.boostTime++
		if s.boostTime-1 > s.boostTotal {
			s.boosting = false
		}
	}
}

func (m *Mob) finalizeStrider(dice Dice, ctx rules.SpawnContext, local rules.LocalDifficulty) {
	if m.IsBaby() {
		return
	}
	var rider *Mob
	if dice.NextIntN(striderJockeyOdds) == 0 && !m.MonsterJockeysDisabled {
		rider = m.striderRider(TypeZombifiedPiglin)
		group := &SpawnGroup{rng: dice, claimed: true, zombie: true, noChicken: true}
		group.baby = dice.NextFloat() < babyOdds
		rider.finalizeSpawn(dice, ctx, group, local, false)
		rider.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemWarpedFungusOnAStick), Count: 1})
		m.SetEquipment(protocol.EquipSaddle, protocol.ItemStack{ItemID: int32(registry.ItemSaddle), Count: 1})
		m.SaddleDropChance = guaranteedDropChance
	} else if dice.NextIntN(striderBabyJockeyOdds) == 0 {
		rider = m.striderRider(TypeStrider)
		rider.SetBaby(true)
		rider.finalizeSpawn(dice, ctx, nil, local, false)
	} else {
		return
	}
	m.Jockey, m.Rider = JockeyBuiltRider, rider
}

func (m *Mob) striderRider(t MobType) *Mob {
	rider := NewMob(t, 0, m.X, m.Y, m.Z, m.lootSeed^striderRiderSalt)
	rider.Yaw = m.Yaw
	return rider
}

const striderRiderSalt = 0x5DEECE66D2B7E151

func StriderDismountSpot(w rules.BoatWorld, m *Mob, riderYaw float32) player.Position {
	width, height := m.width(), m.height()
	poses := rules.PlayerDismountPoses
	passengerWidth := poses[0].Dims.Width
	span := (width + passengerWidth + 1e-5) / 2
	top, bottom := m.Y+height, m.Y-0.5
	var cells []Waypoint
	seen := map[Waypoint]bool{}
	for _, turn := range [...]float64{0, -22.5, 22.5, -45, 45} {
		rad := (float64(riderYaw) + turn) * math.Pi / 180
		sin, cos := -math.Sin(rad), math.Cos(rad)
		scale := math.Max(math.Abs(sin), math.Abs(cos))
		cell := cellAt(m.X+sin*span/scale, top, m.Z+cos*span/scale)
		for y := top; y > bottom; y-- {
			if !seen[cell] {
				seen[cell] = true
				cells = append(cells, cell)
			}
			cell.Y--
		}
	}
	for _, c := range cells {
		if rules.IsLava(w.BlockAt(c.X, c.Y, c.Z)) {
			continue
		}
		floor := rules.DismountHeightAt(w, c.X, c.Y, c.Z)
		if !rules.CanDismountInBlock(floor) {
			continue
		}
		x, y, z := float64(c.X)+0.5, float64(c.Y)+floor, float64(c.Z)+0.5
		for _, p := range poses {
			half := p.Dims.Width / 2
			if !w.BoxCollides(x-half, y, z-half, x+half, y+p.Dims.Height, z+half) {
				return player.Position{X: x, Y: y, Z: z}
			}
		}
	}
	return player.Position{X: m.X, Y: m.Y + m.height(), Z: m.Z}
}

func striderSpawnOk(w SpawnWorld, x, y, z int32) bool {
	if !rules.IsLava(w.BlockAt(x, y, z)) {
		return false
	}
	for y++; rules.IsLava(w.BlockAt(x, y, z)); y++ {
	}
	return rules.IsAir(w.BlockAt(x, y, z))
}
