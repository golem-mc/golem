package entity

import (
	"math"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	HorseMaxTemper   = 100
	horseStandTicks  = 20
	horseTemperStep  = 5
	horseColours     = 7
	horseBaseJump    = 0.7
	horseMarkings    = 5
	llamaMaxTemper   = 30
	llamaVariants    = 4
	llamaMaxStrength = 5
	chestedBaseJump  = 0.5

	horseRunPace    = 1.2
	horseStrollPace = 0.7

	skeletonTrapRange = 10
	skeletonTrapLife  = 18000
)

type HorseState struct {
	Variant               int32
	Tame, Bred            bool
	Strength              int32
	didSpit               bool
	head, tail            *Mob
	knotHeld              bool
	traderLead            bool
	traderDelay           int32
	Chest                 bool
	Items                 []protocol.ItemStack
	Temper                int32
	Owner                 uuid.UUID
	Saddle                protocol.ItemStack
	Speed, Jump           float64
	healthSet, jumpSet    bool
	Rider                 uuid.UUID
	RiderID               int32
	ExtraRiderIDs         []int32
	Standing              int
	gallopSoundCounter    int
	Eating                bool
	eatingTicks           int
	mouthTicks            int
	NeedsStick, StickHeld bool
	Trap                  bool
	TrapTime              int32
}

func (h *HorseState) Controlled() bool {
	return h.Rider != uuid.Nil && !h.Saddle.Empty() && (!h.NeedsStick || h.StickHeld)
}

func IsEquine(t MobType) bool {
	return IsCamel(t) || t == TypeHorse || t == TypeDonkey || t == TypeMule || t == TypeSkeletonHorse || t == TypeZombieHorse || IsLlama(t)
}

func IsUndeadHorse(t MobType) bool { return t == TypeSkeletonHorse || t == TypeZombieHorse }

func IsLlama(t MobType) bool { return t == TypeLlama || t == TypeTraderLlama }

func (m *Mob) Chested() bool { return m.Type == TypeDonkey || m.Type == TypeMule || IsLlama(m.Type) }

func (m *Mob) maxTemper() int32 {
	if IsLlama(m.Type) {
		return llamaMaxTemper
	}
	return HorseMaxTemper
}

const HorseChestColumns = 5

func (m *Mob) ChestColumns() int32 {
	switch {
	case !m.Horse.Chest:
		return 0
	case IsLlama(m.Type):
		return m.Horse.Strength
	}
	return HorseChestColumns
}

func (m *Mob) EquipChest() bool {
	if !m.Alive() || !m.Chested() || !m.Horse.Tame || m.Horse.Chest {
		return false
	}
	m.fitChest()
	return true
}

func (m *Mob) fitChest() {
	m.SetMetadataHorseChest(true)
	m.Horse.Items = make([]protocol.ItemStack, 3*m.ChestColumns())
}

func (m *Mob) SetChest(on bool) {
	if on == m.Horse.Chest {
		return
	}
	if on {
		m.fitChest()
		return
	}
	m.SetMetadataHorseChest(false)
	m.Horse.Items = nil
}

func (m *Mob) Wears(slot string, stack protocol.ItemStack) bool {
	item, ok := registry.StackEquippable(stack)
	if !ok || item.Slot != slot || !item.AllowsEntity(m.Type.Name()) {
		return false
	}
	if IsNautilus(m.Type) && (slot == "saddle" || slot == "body") {
		return m.NautilusCanEquip()
	}
	return slot != "saddle" || m.Alive() && !m.IsBaby() && m.Horse.Tame
}

func (m *Mob) HorseFlags(tame, bred, eating, standing, mouth byte) byte {
	var b byte
	if m.Horse.Tame && !IsCamel(m.Type) {
		b |= tame
	}
	if m.Horse.Bred {
		b |= bred
	}
	if m.Horse.Eating {
		b |= eating
	}
	if m.Horse.Standing > 0 {
		b |= standing
	}
	if m.Horse.mouthTicks > 0 {
		b |= mouth
	}
	return b
}

func generateHorseHealth(dice Dice) float64 {
	return 15 + float64(dice.NextIntN(8)) + float64(dice.NextIntN(9))
}

func generateHorseJump(dice Dice) float64 {
	return float64(float32(0.4)) + dice.NextDouble()*0.2 + dice.NextDouble()*0.2 + dice.NextDouble()*0.2
}

func generateHorseSpeed(dice Dice) float64 {
	return (float64(float32(0.45)) + dice.NextDouble()*0.3 + dice.NextDouble()*0.3 + dice.NextDouble()*0.3) * 0.25
}

var (
	zombieHorseBaseJump    = 0.5
	zombieHorseJumpStep    = 0.06666666666666667
	zombieHorseBaseSpeed   = 9.0
	zombieHorseSpeedFactor = float64(float32(42.16))
)

func (m *Mob) finalizeHorse(dice Dice, group *SpawnGroup) {
	if IsCamel(m.Type) {
		m.camelResetFullStand()
		return
	}
	if m.Type == TypeSkeletonHorse {
		m.Horse.jumpSet = true
		m.Horse.Jump = generateHorseJump(dice)
		return
	}
	if m.Type == TypeZombieHorse {
		m.Horse.jumpSet = true
		m.Horse.Jump = zombieHorseBaseJump + dice.NextDouble()*zombieHorseJumpStep + dice.NextDouble()*zombieHorseJumpStep + dice.NextDouble()*zombieHorseJumpStep
		m.Horse.Speed = (zombieHorseBaseSpeed + dice.NextDouble() + dice.NextDouble() + dice.NextDouble()) / zombieHorseSpeedFactor
		return
	}
	if IsLlama(m.Type) {
		m.SetMetadataHorseStrength(1 + dice.NextIntN(llamaStrengthRange(dice.NextFloat() < 0.04)))
		if group != nil && group.llamaSet {
			m.SetMetadataHorseVariant(group.llamaVariant)
		} else {
			m.SetMetadataHorseVariant(dice.NextIntN(llamaVariants))
			if group != nil {
				group.llamaSet, group.llamaVariant = true, m.Horse.Variant
			}
		}
	}
	if m.Chested() {
		m.Horse.healthSet = true
		m.MaxHealth = generateHorseHealth(dice)
		m.syncMaxHealth()
		m.SetMetadataHealth(m.MaxHealth)
		return
	}
	var colour int32
	if group != nil && group.horseSet {
		colour = group.horseColour
	} else {
		colour = dice.NextIntN(horseColours)
		if group != nil {
			group.horseSet, group.horseColour = true, colour
		}
	}
	m.SetMetadataHorseVariant(colour&0xFF | dice.NextIntN(horseMarkings)<<8&0xFF00)
	m.Horse.healthSet, m.Horse.jumpSet = true, true
	m.MaxHealth = generateHorseHealth(dice)
	m.syncMaxHealth()
	m.SetMetadataHealth(m.MaxHealth)
	m.Horse.Speed = generateHorseSpeed(dice)
	m.Horse.Jump = generateHorseJump(dice)
}

func llamaStrengthRange(strong bool) int32 {
	if strong {
		return llamaMaxStrength
	}
	return 3
}

func IsSaddle(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID) == registry.ItemSaddle
}

func (m *Mob) CanTakeSaddle() bool {
	return IsEquine(m.Type) && !IsLlama(m.Type) && m.Alive() && !m.IsBaby() && m.Horse.Tame && m.Horse.Saddle.Empty()
}

func (m *Mob) CanBeRidden() bool {
	if m.Type == TypeHappyGhast {
		return m.Alive() && !m.IsBaby() && m.WearsHarness() && len(m.PassengerIDs()) < len(happyGhastSeats)
	}
	if IsCamel(m.Type) {
		return m.camelCanBeRidden()
	}
	if len(m.Passengers) > 0 || m.Horse.Rider != uuid.Nil || !m.Alive() {
		return false
	}
	if IsNautilus(m.Type) {
		return m.NautilusCanEquip()
	}
	if m.IsStrider() || m.Type == TypePig {
		return !m.Horse.Saddle.Empty() && (m.Type == TypePig || !m.lavaFluid.eyesIn)
	}
	if m.Type == TypeTraderLlama && m.Horse.traderLead {
		return false
	}
	return IsEquine(m.Type) && !m.IsBaby()
}

func (m *Mob) Steered() bool {
	if m.Type == TypeHappyGhast {
		return m.Horse.Rider != uuid.Nil && m.WearsHarness() && m.stillTimeout == 0
	}
	return m.Horse.Controlled()
}

func (m *Mob) Board(rider uuid.UUID) {
	m.Horse.Rider = rider
	m.SetMetadataHorseEating(false)
	m.SetMetadataHorseStanding(0)
}

func (m *Mob) Unboard() { m.Horse.Rider, m.Horse.RiderID = uuid.Nil, 0 }

func (m *Mob) MakeMad() bool {
	if m.Horse.Standing > 0 {
		return false
	}
	if !IsLlama(m.Type) {
		m.stand()
	}
	return true
}

func (m *Mob) RidingJump(power int32) bool {
	if !IsEquine(m.Type) || m.Horse.Saddle.Empty() || power <= 0 {
		return false
	}
	m.SetMetadataHorseEating(false)
	m.SetMetadataHorseStanding(max(m.Horse.Standing, horseStandTicks))
	return true
}

func (m *Mob) stand() {
	m.SetMetadataHorseEating(false)
	m.SetMetadataHorseStanding(horseStandTicks)
}

func (m *Mob) noteHorseHurt() {
	if IsCamel(m.Type) {
		m.CamelStandUpInstantly()
		return
	}
	if IsEquine(m.Type) && m.Alive() && m.Rand.Intn(3) == 0 {
		m.MakeMad()
	}
}

const (
	horseHealOdds   = 900
	horseGrazeOdds  = 300
	horseGrazeTicks = 50
	horseMouthTicks = 30
)

func (m *Mob) horseStep(w World) {
	if m.Horse.mouthTicks > 0 {
		if m.SetMetadataHorseMouthTicks(m.Horse.mouthTicks + 1); m.Horse.mouthTicks > horseMouthTicks {
			m.SetMetadataHorseMouthTicks(0)
		}
	}
	if m.Alive() {
		if m.Rand.Intn(horseHealOdds) == 0 {
			m.heal(1)
		}
		if !IsLlama(m.Type) {
			m.grazeStep(w)
		}
	}
	if m.Horse.Standing > 0 {
		m.SetMetadataHorseStanding(m.Horse.Standing - 1)
	}
	if !m.Persistence && m.Horse.Trap {
		if m.Horse.TrapTime >= skeletonTrapLife {
			m.Discarded = true
		}
		m.Horse.TrapTime++
	}
}

func (m *Mob) grazeStep(w World) {
	ridden := m.Horse.Rider != uuid.Nil || len(m.Passengers) > 0 || len(m.Horse.ExtraRiderIDs) > 0
	if !m.Horse.Eating && !ridden && m.Rand.Intn(horseGrazeOdds) == 0 {
		at := m.cell()
		m.SetMetadataHorseEating(registry.BlockOf(w.BlockAt(at.X, at.Y-1, at.Z)) == registry.BlockGrassBlock)
	}
	if m.Horse.Eating {
		if m.Horse.eatingTicks++; m.Horse.eatingTicks > horseGrazeTicks {
			m.Horse.eatingTicks = 0
			m.SetMetadataHorseEating(false)
		}
	}
}

type skeletonTrapGoal struct{ m *Mob }

func (g *skeletonTrapGoal) CanStart(t *tickView) bool {
	if !g.m.Horse.Trap {
		return false
	}
	for _, p := range t.players {
		if !p.Spectator && !p.Dead && Dist2(p.X, p.Y, p.Z, g.m.X, g.m.Y, g.m.Z) < skeletonTrapRange*skeletonTrapRange {
			return true
		}
	}
	return false
}

func (g *skeletonTrapGoal) Start(*tickView)               {}
func (g *skeletonTrapGoal) ShouldContinue(*tickView) bool { return g.m.Horse.Trap }

func (g *skeletonTrapGoal) Tick(t *tickView) {
	m := g.m
	if !m.Horse.Trap {
		return
	}
	m.Horse.Trap = false
	m.SetMetadataHorseTame(true)
	m.SetMetadataBabyAge(0)
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobSkeletonTrapSprung})
}

func (g *skeletonTrapGoal) Stop(*tickView) {}

type runAroundGoal struct {
	m       *Mob
	x, y, z float64
}

func (g *runAroundGoal) wild() bool {
	return !g.m.Horse.Tame && g.m.Horse.Rider != uuid.Nil
}

func (g *runAroundGoal) CanStart(t *tickView) bool {
	if !g.wild() {
		return false
	}
	cell, ok := defaultRandomPos(t.w, g.m, 5, 4)
	if !ok {
		return false
	}
	g.x, g.y, g.z = float64(cell.X)+0.5, float64(cell.Y), float64(cell.Z)+0.5
	return true
}

func (g *runAroundGoal) Start(t *tickView) {
	g.m.seekTo(t.w, g.x, g.y, g.z, horseRunPace, navReach)
}

func (g *runAroundGoal) ShouldContinue(*tickView) bool {
	return g.wild() && len(g.m.navOf().nav.path) > 0
}

func (g *runAroundGoal) Tick(t *tickView) {
	m := g.m
	if !g.wild() || m.Rand.Intn(reducedTickDelay(50)) != 0 {
		return
	}
	if m.Rand.Intn(int(m.maxTemper())) < int(m.Horse.Temper) {
		m.SetMetadataHorseTame(true)
		m.Horse.Owner = m.Horse.Rider
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobHorseTamed})
		return
	}
	m.Horse.Temper = min(m.maxTemper(), m.Horse.Temper+horseTemperStep)
	m.Unboard()
	m.MakeMad()
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobHorseThrewRider})
}

func (g *runAroundGoal) Stop(*tickView) { g.m.stopSeeking() }

type randomStandGoal struct {
	m         *Mob
	nextStand int
}

func newRandomStandGoal(m *Mob) *randomStandGoal {
	return &randomStandGoal{m: m, nextStand: -m.ambientSoundInterval()}
}

func (g *randomStandGoal) CanStart(*tickView) bool {
	g.nextStand++
	m := g.m
	if g.nextStand > 0 && m.Rand.Intn(1000) < g.nextStand {
		g.nextStand = -m.ambientSoundInterval()
		return m.Horse.Standing == 0 && m.Rand.Intn(10) == 0
	}
	return false
}

func (g *randomStandGoal) Start(t *tickView) {
	m := g.m
	m.stand()
	if ev, vol, pitch := m.AmbientVoice(); ev != registry.SoundNone {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: ev, Volume: vol, Pitch: pitch})
	}
}

func (g *randomStandGoal) ShouldContinue(*tickView) bool { return false }
func (g *randomStandGoal) Tick(*tickView)                {}
func (g *randomStandGoal) Stop(*tickView)                {}

func horseGoals(m *Mob) []goalEntry {
	if IsCamel(m.Type) {
		return camelGoals(m)
	}
	if m.Type == TypeSkeletonHorse {
		return []goalEntry{
			{&skeletonTrapGoal{m: m}, priorityPanic, 0, goalAlternateTicks},
			{&runAroundGoal{m: m}, priorityPanic, GoalMove, goalAlternateTicks},
			{&followParentGoal{m: m}, priorityFollowParent, 0, goalAlternateTicks},
			{&randomStroll{m: m, pace: horseStrollPace}, priorityStroll, GoalMove, goalAlternateTicks},
			{&lookAtPlayer{m: m, reach: 6}, priorityLookAt, GoalLook, goalBrainTicks},
			{&randomLookAround{m: m}, priorityLookAround, GoalMove | GoalLook, goalEveryTick},
			{newRandomStandGoal(m), 9, 0, goalEveryTick},
		}
	}
	if IsLlama(m.Type) {
		goals := []goalEntry{
			newFloatGoal(m),
			{&runAroundGoal{m: m}, priorityPanic, GoalMove, goalAlternateTicks},
			{&hurtByGoal{m: m, drop: m.takeDidSpit}, 1, GoalTarget, goalAlternateTicks},
			{&caravanGoal{m: m, speed: llamaCaravanSpeed}, priorityBreed, GoalMove, goalAlternateTicks},
			{&mobTargetGoal{m: m, victim: TypeWolf, victimOnly: true, unsighted: true, interval: 16,
				followShare: llamaWolfFollow, matches: isWildWolf}, 2, GoalTarget, goalAlternateTicks},
			{newSpitGoal(m), 3, GoalMove | GoalLook, goalEveryTick},
			{&panicGoal{m: m}, 3, GoalMove, goalBrainTicks},
			{&breedGoal{m: m}, 4, GoalMove | GoalLook, goalAlternateTicks},
			{&temptGoal{m: m}, 5, dynamicGoalFlags, goalAlternateTicks},
			{&followParentGoal{m: m}, 6, 0, goalAlternateTicks},
			{&randomStroll{m: m, pace: horseStrollPace}, 7, GoalMove, goalAlternateTicks},
			{&lookAtPlayer{m: m, reach: 6}, 8, GoalLook, goalBrainTicks},
			{&randomLookAround{m: m}, 9, GoalMove | GoalLook, goalEveryTick},
		}
		if m.Type == TypeTraderLlama {
			goals = withTraderLlamaTargets(m, goals)
		}
		return goals
	}
	if m.Type == TypeZombieHorse {
		return []goalEntry{
			newFloatGoal(m),
			{&runAroundGoal{m: m}, priorityPanic, GoalMove, goalAlternateTicks},
			{&temptGoal{m: m}, priorityTempt, dynamicGoalFlags, goalAlternateTicks},
			{&followParentGoal{m: m}, priorityFollowParent, 0, goalAlternateTicks},
			{&randomStroll{m: m, pace: horseStrollPace}, priorityStroll, GoalMove, goalAlternateTicks},
			{&lookAtPlayer{m: m, reach: 6}, priorityLookAt, GoalLook, goalBrainTicks},
			{&randomLookAround{m: m}, priorityLookAround, GoalMove | GoalLook, goalEveryTick},
			{newRandomStandGoal(m), 9, 0, goalEveryTick},
		}
	}
	return []goalEntry{
		newFloatGoal(m),
		{&panicGoal{m: m}, priorityPanic, GoalMove, goalBrainTicks},
		{&runAroundGoal{m: m}, priorityPanic, GoalMove, goalAlternateTicks},
		{&breedGoal{m: m}, priorityBreed, GoalMove | GoalLook, goalAlternateTicks},
		{&temptGoal{m: m}, priorityTempt, dynamicGoalFlags, goalAlternateTicks},
		{&followParentGoal{m: m}, priorityFollowParent, 0, goalAlternateTicks},
		{&randomStroll{m: m, pace: horseStrollPace}, priorityStroll, GoalMove, goalAlternateTicks},
		{&lookAtPlayer{m: m, reach: 6}, priorityLookAt, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, priorityLookAround, GoalMove | GoalLook, goalEveryTick},
		{newRandomStandGoal(m), 9, 0, goalEveryTick},
	}
}

type HorseClick int

const (
	HorseClickNone HorseClick = iota
	HorseClickRear
	HorseClickSaddle
	HorseClickChest
	HorseClickMount
	HorseClickFeed
	HorseClickInventory
	HorseClickArmor
)

func (m *Mob) UseItem(held protocol.ItemStack, sneaking bool) (click HorseClick, mad bool) {
	if !m.Alive() || m.Horse.Rider != uuid.Nil && !IsCamel(m.Type) || m.Type == TypeSkeletonHorse && !m.Horse.Tame {
		return HorseClickNone, false
	}
	if m.Horse.Tame && sneaking && !m.IsBaby() {
		return HorseClickInventory, false
	}
	if m.IsBaby() && m.Type != TypeZombieHorse && held.ItemID == int32(registry.ItemGoldenDandelion) {
		return HorseClickNone, false
	}
	if !held.Empty() {
		if m.Type != TypeSkeletonHorse && registry.Item(held.ItemID).InTag(registry.ItemTagOf(m.foodTag())) {
			return HorseClickFeed, false
		}
		if !m.Horse.Tame {
			return HorseClickRear, m.MakeMad()
		}
		if held.ItemID == int32(registry.ItemChest) && m.EquipChest() {
			return HorseClickChest, false
		}
		if !m.IsBaby() && IsSaddle(held) && m.CanTakeSaddle() {
			held.Count = 1
			m.SetEquipment(protocol.EquipSaddle, held)
			m.SaddleDropChance = guaranteedDropChance
			return HorseClickSaddle, false
		}
		if !m.IsBaby() && m.Body.Empty() && m.Wears("body", held) {
			held.Count = 1
			m.SetEquipment(6, held)
			m.BodyDropChance = guaranteedDropChance
			return HorseClickArmor, false
		}
	}
	if m.IsBaby() {
		return HorseClickNone, false
	}
	return HorseClickMount, false
}

type horseMeal struct {
	heal   float64
	ageUp  int
	temper int32
	love   bool
}

func (m *Mob) foodTag() string {
	if m.Type == TypeZombieHorse {
		return "minecraft:zombie_horse_food"
	}
	if m.Type == TypeCamelHusk {
		return "minecraft:camel_husk_food"
	}
	if IsCamel(m.Type) {
		return "minecraft:camel_food"
	}
	if IsLlama(m.Type) {
		return "minecraft:llama_food"
	}
	return "minecraft:horse_food"
}

var llamaMeals = map[registry.Item]horseMeal{
	registry.ItemWheat:    {heal: 2, ageUp: 10, temper: 3},
	registry.ItemHayBlock: {heal: 10, ageUp: 90, temper: 6, love: true},
}

var camelMeals = map[registry.Item]horseMeal{
	registry.ItemCactus: {heal: 2, ageUp: 10, love: true},
}

var camelHuskMeals = map[registry.Item]horseMeal{
	registry.ItemRabbitFoot: {heal: 2, ageUp: 10},
}

var horseMeals = map[registry.Item]horseMeal{
	registry.ItemWheat:                {heal: 2, ageUp: 20, temper: 3},
	registry.ItemSugar:                {heal: 1, ageUp: 30, temper: 3},
	registry.ItemHayBlock:             {heal: 20, ageUp: 180},
	registry.ItemApple:                {heal: 3, ageUp: 60, temper: 3},
	registry.ItemRedMushroom:          {heal: 3, temper: 3},
	registry.ItemCarrot:               {heal: 3, ageUp: 60, temper: 3},
	registry.ItemGoldenCarrot:         {heal: 4, ageUp: 60, temper: 5, love: true},
	registry.ItemGoldenApple:          {heal: 10, ageUp: 240, temper: 10, love: true},
	registry.ItemEnchantedGoldenApple: {heal: 10, ageUp: 240, temper: 10, love: true},
}

func (m *Mob) FeedHorse(w World, item int32) (ate, loved bool) {
	meals := horseMeals
	if IsLlama(m.Type) {
		meals = llamaMeals
	}
	switch m.Type {
	case TypeCamelHusk:
		meals = camelHuskMeals
	case TypeCamel:
		meals = camelMeals
	}
	meal, ok := meals[registry.Item(item)]
	if !ok {
		return false, false
	}
	if meal.love && m.Type != TypeZombieHorse && m.Horse.Tame && m.BabyAge == 0 && !m.IsInLove() {
		m.InLove = loveTicks
		ate, loved = true, true
	}
	if m.Health < m.MaxHealth && meal.heal > 0 {
		m.heal(meal.heal)
		ate = true
	}
	if m.IsBaby() && meal.ageUp > 0 && !m.AgeLocked {
		m.ageUp(w, meal.ageUp*20)
		ate = true
	}
	if meal.temper > 0 && (ate || !m.Horse.Tame) && m.Horse.Temper < m.maxTemper() {
		m.Horse.Temper = min(m.maxTemper(), m.Horse.Temper+meal.temper)
		ate = true
	}
	if ate && !IsLlama(m.Type) && !IsCamel(m.Type) {
		m.SetMetadataHorseMouthTicks(1)
	}
	return ate, loved
}

func (m *Mob) canParent() bool {
	return m.Horse.Rider == uuid.Nil && len(m.Passengers) == 0 && m.Vehicle == nil &&
		m.Horse.Tame && !m.IsBaby() && m.Health >= m.MaxHealth && m.IsInLove()
}

func (m *Mob) horseCanMate(o *Mob) bool {
	if IsLlama(m.Type) {
		return o != m && IsLlama(o.Type) && m.canParent() && o.canParent()
	}
	if IsCamel(m.Type) {
		return o != m && m.Type == TypeCamel && o.Type == TypeCamel && m.canParent() && o.canParent()
	}
	breeds := func(t MobType) bool { return t == TypeHorse || t == TypeDonkey }
	return o != m && breeds(m.Type) && breeds(o.Type) && m.canParent() && o.canParent()
}

func (m *Mob) OffspringType(partner *Mob) MobType {
	if m.Type == TypeHorse && partner.Type == TypeDonkey || m.Type == TypeDonkey && partner.Type == TypeHorse {
		return TypeMule
	}
	return m.Type
}

var (
	horseHealthMin, horseHealthMax = 15.0, 30.0
	horseJumpMin                   = float64(float32(float64(float32(0.4))))
	horseJumpMax                   = float64(float32(float64(float32(0.4)) + 0.6))
	horseSpeedMin                  = float64(float32(float64(float32(0.45)) * 0.25))
	horseSpeedMax                  = float64(float32((float64(float32(0.45)) + 0.9) * 0.25))
)

func (m *Mob) breedHorse(baby, partner *Mob) {
	if IsCamel(m.Type) {
		return
	}
	if baby.Type == TypeHorse {
		colour, markings := m.Horse.Variant&0xFF, m.Horse.Variant>>8&0xFF
		switch pick := m.Rand.Intn(9); {
		case pick >= 8:
			colour = int32(m.Rand.Intn(horseColours))
		case pick >= 4:
			colour = partner.Horse.Variant & 0xFF
		}
		switch pick := m.Rand.Intn(5); {
		case pick >= 4:
			markings = int32(m.Rand.Intn(horseMarkings))
		case pick >= 2:
			markings = partner.Horse.Variant >> 8 & 0xFF
		}
		baby.SetMetadataHorseVariant(colour | markings<<8)
	}
	if IsLlama(baby.Type) {
		strength := int32(m.Rand.Intn(int(max(m.Horse.Strength, partner.Horse.Strength)))) + 1
		if m.Rand.Float32() < 0.03 {
			strength++
		}
		baby.SetMetadataHorseStrength(min(strength, llamaMaxStrength))
		baby.SetMetadataHorseVariant(partner.Horse.Variant)
		if m.Rand.Intn(2) == 0 {
			baby.SetMetadataHorseVariant(m.Horse.Variant)
		}
	}
	baby.Horse.healthSet, baby.Horse.jumpSet = true, true
	baby.MaxHealth = offspringAttribute(m.MaxHealth, partner.MaxHealth, horseHealthMin, horseHealthMax, m)
	baby.syncMaxHealth()
	baby.SetMetadataHealth(min(baby.Health, baby.MaxHealth))
	baby.Horse.Jump = offspringAttribute(m.Horse.Jump, partner.Horse.Jump, horseJumpMin, horseJumpMax, m)
	baby.Horse.Speed = offspringAttribute(m.Horse.Speed, partner.Horse.Speed, horseSpeedMin, horseSpeedMax, m)
}

func offspringAttribute(a, b, lo, hi float64, m *Mob) float64 {
	a, b = max(lo, min(hi, a)), max(lo, min(hi, b))
	margin := 0.15 * (hi - lo)
	quality := (m.Rand.Float64()+m.Rand.Float64()+m.Rand.Float64())/3 - 0.5
	v := (a+b)/2 + (math.Abs(a-b)+margin*2)*quality
	switch {
	case v > hi:
		return hi - (v - hi)
	case v < lo:
		return lo + (lo - v)
	}
	return v
}

type BoxWorld interface {
	BoxCollides(minX, minY, minZ, maxX, maxY, maxZ float64) bool
}

func HorseDismountSpot(w BoxWorld, m *Mob, boxWidth, boxHeight float64) player.Position {
	width, _ := KindDims(m.Type)
	gap := (width + boxWidth + 1e-5) / 2
	for _, turn := range [...]float64{90, -90} {
		rad := (float64(m.Yaw) + turn) * math.Pi / 180
		dx, dz := -math.Sin(rad), math.Cos(rad)
		if scale := math.Max(math.Abs(dx), math.Abs(dz)); scale != 0 {
			dx, dz = dx/scale, dz/scale
		}
		x, z := m.X+dx*gap, m.Z+dz*gap
		for _, dy := range [...]float64{0, 1} {
			y := m.Y + dy
			half := boxWidth / 2
			if !w.BoxCollides(x-half, y, z-half, x+half, y+boxHeight, z+half) {
				return player.Position{X: x, Y: y, Z: z}
			}
		}
	}
	return player.Position{X: m.X, Y: m.Y, Z: m.Z}
}

type MoveCollisionWorld interface {
	CollidesAnew(from, to [6]float64) bool
}

func (m *Mob) RejectsMove(w MoveCollisionWorld, fromX, fromY, fromZ, x, y, z float64) bool {
	if MovedTooFar(fromX, fromY, fromZ, x, y, z, 0) {
		return true
	}
	width, height := KindDims(m.Type)
	half := width / 2
	return w.CollidesAnew(
		[6]float64{m.X - half, m.Y, m.Z - half, m.X + half, m.Y + height, m.Z + half},
		[6]float64{x - half, y, z - half, x + half, y + height, z + half})
}

func (m *Mob) RideLanding(w World, fromX, fromY, fromZ float64, onGround bool) (landed, damage float64, hurt, soft bool, effect rules.FallEffect) {
	if m.Type != TypeHappyGhast {
		m.bankFall(w, fromX, fromY, fromZ, m.waterAtFeet(w))
	}
	if !onGround || m.Type == TypeHappyGhast {
		return 0, 0, false, false, rules.FallEffect{Scale: 1, Modifier: 1, DamageType: rules.DamageTypeFall}
	}
	landed = m.FallDistance
	m.FallDistance = 0
	effect = rules.FallOn(rules.OnPosFall(w, m.X, m.Y, m.Z, m.BbWidth()/2, landed))
	if !effect.Powder {
		damage, hurt, soft = m.fallBlow(landed, effect)
	}
	m.climbed = false
	return landed, damage, hurt, soft, effect
}
