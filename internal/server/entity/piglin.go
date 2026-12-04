package entity

import (
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	TypePiglin      = registry.EntityTypePiglin
	TypePiglinBrute = registry.EntityTypePiglinBrute
)

func init() {
	kinds[TypePiglin] = &kind{
		fireAverse: true,
		name:       "Piglin", width: 0.6, height: 1.95, eyeHeight: 1.79,
		babyWidth: 0.49, babyHeight: 0.98, babyEye: 0.78, babyable: true,
		maxHealth: 16, speed: float64(float32(0.35)), hostile: true, livesInPeaceful: true, attackDamage: 5,
		sounds: MobSounds{
			Ambient: registry.SoundEntityPiglinAmbient,
			Hurt:    registry.SoundEntityPiglinHurt,
			Death:   registry.SoundEntityPiglinDeath,
			Step:    registry.SoundEntityPiglinStep,
		},
	}
	kinds[TypePiglinBrute] = &kind{
		fireAverse: true,
		name:       "Piglin Brute", width: 0.6, height: 1.95, eyeHeight: 1.79,
		maxHealth: 50, speed: float64(float32(0.35)), hostile: true, attackDamage: 7, followRange: 12,
		sounds: MobSounds{
			Ambient: registry.SoundEntityPiglinBruteAmbient,
			Hurt:    registry.SoundEntityPiglinBruteHurt,
			Death:   registry.SoundEntityPiglinBruteDeath,
			Step:    registry.SoundEntityPiglinBruteStep,
		},
	}
	mobTracking[TypePiglin] = tracking{rangeChunks: 8, updateInterval: 3}
	mobTracking[TypePiglinBrute] = tracking{rangeChunks: 8, updateInterval: 3}
}

const (
	piglinAdmireTicks    = 119
	piglinWalkRange      = 9
	piglinReachTicks     = 200
	piglinScanRange      = 32
	piglinScanHeight     = 16
	piglinScanTicks      = 20
	piglinZombifyAfter   = 300
	piglinThrowSpeed     = 0.3
	piglinThrowDrop      = 0.3
	piglinThrowRange     = 16.0
	piglinArmourOdds     = 0.1
	piglinBabyOdds       = 0.2
	piglinAdmireOffTicks = 400
)

type barterState struct {
	admiring           int
	wanted             LootItem
	hasWanted          bool
	scanIn             int
	reachTime, walkOff int
	ate                int
	hurtBy             int32
	admireOff          int
	inOverworld        int
	Immune             bool
	CannotHunt         bool
	home               *GlobalPos
	Inventory          [piglinInventorySize]protocol.ItemStack
	huntState
}

var (
	goldenArmourItems = [4]registry.Item{
		wornFeet: registry.ItemGoldenBoots, wornLegs: registry.ItemGoldenLeggings,
		wornChest: registry.ItemGoldenChestplate, wornHead: registry.ItemGoldenHelmet,
	}
)

func (m *Mob) isPiglin() bool { return piglinKind(m.Type) }

func (m *Mob) piglinIdle() bool {
	b := &m.barter
	return m.TargetID == 0 && b.admiring == 0 && b.retreat == 0 && b.celebrate == 0 && b.ride == 0
}

var piglinKinds = mobKindsMatching(piglinKind)

func piglinKind(t MobType) bool { return t == TypePiglin || t == TypePiglinBrute }

func piglinSafeArmour(p *Player) bool {
	for _, piece := range p.Worn {
		if !piece.Empty() && registry.Item(piece.ItemID).InTag(registry.ItemTagIDPiglinSafeArmor) {
			return true
		}
	}
	return false
}

func piglinMindGoals(m *Mob) []goalEntry {
	m.CanPickUpLoot = true
	accept := func(t *tickView, p *Player) bool {
		return !m.IsBaby() && (m.Type == TypePiglinBrute || !piglinSafeArmour(p))
	}
	stroll := goalEntry{&randomStroll{m: m}, hostileStroll, GoalMove, goalAlternateTicks}
	if m.Type == TypePiglinBrute {
		home := func(t *tickView) (Waypoint, bool) {
			g := m.barter.home
			if g == nil || g.Dim != t.w.DimensionName() {
				return Waypoint{}, false
			}
			return g.at(), true
		}
		stroll = goalEntry{&runOneGoal{m: m, choices: []Goal{
			&randomStroll{m: m, pace: 0.6},
			&poiStrollGoal{m: m, poi: home, pace: 0.6, reach: 2, maxDist: 100, cooldown: 80, toPoi: true},
			&poiStrollGoal{m: m, poi: home, pace: 0.6, reach: navReach, maxDist: 5, cooldown: 180},
		}}, hostileStroll, dynamicGoalFlags, goalEveryTick}
	}
	goals := []goalEntry{
		{&admireGoal{m: m}, priorityFloat, GoalMove | GoalLook | GoalJump, goalEveryTick},
		{&retreatGoal{m: m}, priorityRetreat, GoalMove, goalAlternateTicks},
		{&piglinHurtByGoal{&hurtByGoal{
			m: m, brain: true,
			ignore: func(t MobType) bool {
				return t == TypePiglin || m.Type == TypePiglinBrute && t == TypePiglinBrute
			},
		}}, priorityHurtBy, GoalTarget, goalAlternateTicks},
		{&huntHoglinGoal{m: m}, priorityNearest, GoalTarget, goalAlternateTicks},
		{&huntNemesisGoal{m: m}, priorityNearest, GoalTarget, goalAlternateTicks},
		{&nearestTargetGoal{m: m, accept: accept, recheck: true,
			gate: func(t *tickView) bool { return !m.nearZombified(t) }}, priorityNearest, GoalTarget, goalAlternateTicks},
		{newPiglinCrossbowGoal(m), priorityMelee, GoalMove | GoalLook, goalEveryTick},
		{&spearGoal{m: m}, priorityMelee, GoalMove | GoalLook, goalEveryTick},
		{&meleeAttackGoal{m: m, brain: true, refuse: func() bool {
			return m.MainHand.ItemID == int32(registry.ItemCrossbow) && !m.MainHand.Empty() || m.holdsSpear()
		}}, priorityMelee, GoalMove | GoalLook, goalEveryTick},
		{newInteractWithDoor(m), 5, 0, goalEveryTick},
		{&celebrateGoal{m: m}, priorityCelebrate, GoalMove, goalEveryTick},
		{&rideGoal{m: m}, priorityCelebrate, GoalMove, goalEveryTick},
		stroll,
		{&lookAtPlayer{m: m}, hostileLookAt, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, hostileLookAround, GoalMove | GoalLook, goalEveryTick},
	}
	if m.Type != TypePiglin {
		return goals
	}
	look := &gatedGoal{
		Goal: &lookAtPlayer{m: m, reach: 14, chance: 1, brain: true,
			accept: func(p *Player) bool {
				return isPlayerHoldingLovedItem(p) && (m.barter.ride == 0 || m.celebrating() || m.distanceToPlayer(p) <= 8)
			}},
		enabled: func() bool { return m.TargetID == 0 && m.barter.admiring == 0 && m.barter.retreat == 0 },
	}
	i := slices.IndexFunc(goals, func(g goalEntry) bool { _, ok := g.Goal.(*lookAtPlayer); return ok })
	goals = slices.Insert(goals, i, goalEntry{look, hostileLookAt - 1, GoalLook | dynamicGoalFlags, goalBrainTicks})
	i = slices.IndexFunc(goals, func(g goalEntry) bool { _, ok := g.Goal.(*celebrateGoal); return ok })
	repel := &hoglinRepelGoal{m: m, pace: 1.0,
		source: func() (Waypoint, bool) { return m.barter.repellent, m.barter.repelSeen },
		idle: func() bool {
			return m.TargetID == 0 && m.barter.admiring == 0 && m.barter.retreat == 0 && m.barter.ride == 0 &&
				len(m.navOf().nav.path) == 0
		}}
	return slices.Insert(goals, i, goalEntry{repel, priorityCelebrate - 1, GoalMove, goalAlternateTicks})
}

type admireGoal struct{ m *Mob }

func (g *admireGoal) CanStart(*tickView) bool       { return g.m.barter.admiring > 0 }
func (g *admireGoal) Start(*tickView)               { g.m.stopSeeking() }
func (g *admireGoal) ShouldContinue(*tickView) bool { return g.m.barter.admiring > 0 }
func (g *admireGoal) Stop(*tickView)                {}

func (g *admireGoal) Tick(t *tickView) {
	m := g.m
	b := &m.barter
	if !m.OffHand.Empty() {
		return
	}
	if !b.hasWanted || sqDist3(m.X, m.Y, m.Z, b.wanted.X, b.wanted.Y, b.wanted.Z) >= piglinWalkRange*piglinWalkRange {
		b.admiring, b.reachTime = 0, 0
		return
	}
	if b.reachTime > piglinReachTicks {
		b.admiring, b.reachTime, b.walkOff = 0, 0, piglinReachTicks
		return
	}
	b.reachTime++
	m.seekTo(t.w, b.wanted.X, b.wanted.Y, b.wanted.Z, 1, 0)
}

func (m *Mob) startWalkAdmire() {
	b := &m.barter
	if b.walkOff > 0 {
		b.walkOff--
	}
	if m.Type == TypePiglin && b.admiring == 0 && b.walkOff == 0 && b.admireOff == 0 && b.hasWanted && isLoved(b.wanted.Stack) {
		b.admiring = piglinAdmireTicks
	}
}

func (m *Mob) canSenseWantedItem() bool {
	if m.Type == TypeAllay {
		return m.Alive() && m.AllayHolding()
	}
	return (m.Type == TypePiglin || m.Type == TypeVillager) && m.Alive() && m.CanPickUpLoot
}

func (m *Mob) wantedItemScanDue(mobGriefing bool) bool {
	if m.Type == TypeSulfurCube {
		return m.canSearchSulfurItems()
	}
	return mobGriefing && m.barter.scanIn <= 1 && m.canSenseWantedItem()
}

func (mobs Mobs) SenseWantedItems(w World, items []LootItem) {
	mobs.SenseWantedItemsWithGrid(w, items, nil, w.MobGriefing())
}

func (mobs Mobs) SenseWantedItemsWithGrid(w World, items []LootItem, grid *BoxGrid, mobGriefing bool) {
	for _, m := range mobs {
		if m.Type == TypeSulfurCube {
			m.senseSulfurItems(items, grid)
			continue
		}
		if !mobGriefing || !m.canSenseWantedItem() {
			if m.Type == TypeAllay {
				m.barter.hasWanted = false
			}
			continue
		}
		b := &m.barter
		if b.scanIn--; b.scanIn > 0 {
			continue
		}
		b.scanIn = piglinScanTicks
		b.hasWanted = false
		staged := stagedSlots{main: m.MainHand, off: m.OffHand, worn: m.Worn}
		best := float64(piglinScanRange * piglinScanRange)
		searchBox := func() AABB {
			return m.mobBox().inflate(piglinScanRange, piglinScanHeight, piglinScanRange)
		}
		var box AABB
		boxReady := false
		consider := func(it *LootItem) {
			if it.Stack.Empty() {
				return
			}
			d := Dist2(m.X, m.Y, m.Z, it.X, it.Y, it.Z)
			if d >= best {
				return
			}
			if !boxReady {
				box, boxReady = searchBox(), true
			}
			if !box.Crosses(it.box()) {
				return
			}
			// A successful take writes the slot, so keep the visibility check ahead of it.
			probe := staged
			if _, _, ok := probe.take(m, it.Stack); !ok {
				return
			}
			if !rayClear(w, m.X, m.Y+m.eyeHeight(), m.Z, it.X, it.Y+itemEyeHeight, it.Z) {
				return
			}
			staged, best, b.wanted, b.hasWanted = probe, d, *it, true
		}
		if grid == nil {
			for i := range items {
				consider(&items[i])
			}
			continue
		}
		box, boxReady = searchBox(), true
		grid.Query(box, func(i int32) { consider(&items[i]) })
	}
}

func (m *Mob) InitBruteHome(dim string) {
	if m.Type == TypePiglinBrute {
		m.barter.home = &GlobalPos{dim, rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z)}
	}
}

func (m *Mob) piglinBrainFields(out nbt.CompoundTag, load bool) {
	tag := out.Entries()
	b := &m.barter
	if load {
		memories := brainMemories(tag)
		b.home, b.huntRest = nil, 0
		if m.Type == TypePiglinBrute {
			b.home = brainGlobalPos(memories, "minecraft:home")
			return
		}
		hunted, _ := nbt.Get[nbt.Compound](memories, "minecraft:hunted_recently")
		if nbt.BoolField(hunted, "value") {
			ttl, _ := nbt.LongValue(hunted["ttl"])
			b.huntRest = int(max(ttl, 0))
		}
		return
	}
	memories := m.newMemoryMap()
	if m.Type == TypePiglinBrute {
		putBrainGlobalPos(memories, "minecraft:home", b.home)
	}
	if b.huntRest > 0 && m.Type == TypePiglin {
		memories.Set("minecraft:hunted_recently", memoryTag(nbt.Byte(1), int64(b.huntRest)))
	}
	out.Set("Brain", brainTag(memories))
}

func (m *Mob) finalizePiglin(dice Dice, local rules.LocalDifficulty, structure bool) {
	if m.Type == TypePiglinBrute {
		m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemGoldenAxe), Count: 1})
		return
	}
	if structure {
		m.barter.huntRest = piglinHuntRestMin + int(dice.NextIntN(piglinHuntRestMax-piglinHuntRestMin+1))
		m.wearPiglinArmour(dice.NextFloat)
		m.rollSpawnEnchantments(dice, local)
		return
	}
	rnd := m.equipmentRand()
	if rnd.Float32() < piglinBabyOdds {
		m.SetBaby(true)
	} else {
		weapon := int32(registry.ItemGoldenSword)
		if rnd.Float64() < 0.5 {
			weapon = int32(registry.ItemCrossbow)
		} else if rnd.Intn(10) == 0 {
			weapon = int32(registry.ItemGoldenSpear)
		}
		m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: weapon, Count: 1})
	}
	m.wearPiglinArmour(rnd.Float32)
	m.rollSpawnEnchantments(GoDice{rnd}, local)
	m.barter.huntRest = piglinHuntRestMin + rnd.Intn(piglinHuntRestMax-piglinHuntRestMin+1)
}

func (m *Mob) wearPiglinArmour(roll func() float32) {
	if m.IsBaby() {
		return
	}
	for _, slot := range populationOrder {
		if roll() < piglinArmourOdds {
			m.SetEquipment(protocol.EquipFeet+slot, protocol.ItemStack{ItemID: int32(goldenArmourItems[slot]), Count: 1})
		}
	}
}

func (s *stagedSlots) takePiglin(m *Mob, stack protocol.ItemStack) (slot string, count int32, ok bool) {
	if m.Type != TypePiglin || !m.Alive() || m.barter.admireOff > 0 && m.TargetID != 0 ||
		registry.Item(stack.ItemID).InTag(registry.ItemTagIDPiglinRepellents) ||
		m.IsBaby() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDIgnoredByPiglinBabies) {
		return "", 0, false
	}
	if stack.ItemID == int32(registry.ItemGoldIngot) {
		if isLoved(s.off) {
			return "", 0, false
		}
		s.off = stack
		s.off.Count = 1
		return "offhand", 1, true
	}
	if registry.Item(stack.ItemID) == registry.ItemGoldNugget {
		return "inventory", stack.Count, m.canAddToInventory(stack)
	}
	if registry.Item(stack.ItemID).InTag(registry.ItemTagIDPiglinFood) {
		return "eat", 1, m.barter.ate == 0 && m.canAddToInventory(stack)
	}
	if isLoved(stack) {
		if isLoved(s.off) || !m.canAddToInventory(stack) {
			return "", 0, false
		}
		s.off = stack
		s.off.Count = 1
		return "offhand", 1, true
	}
	slot = lootSlotOf(stack)
	if !replaceLoot(m, stack, s.currentOf(slot), slot) {
		return "", 0, false
	}
	if !equippableInMobSlot(stack, slot) {
		// Unlike vanilla, a full piglin inventory leaves the unequippable item on the ground.
		return "inventory", 1, m.canAddToInventory(stack)
	}
	equipped := stack
	equipped.Count = 1
	s.set(slot, equipped)
	return slot, 1, true
}

func (m *Mob) PiglinImmune() bool { return m.isPiglin() && m.barter.Immune }

func (m *Mob) canBarter() bool { return m.Type == TypePiglin && m.Alive() && !m.IsBaby() }

func (m *Mob) AdmireGold(stack protocol.ItemStack) bool {
	if stack.ItemID != int32(registry.ItemGoldIngot) || !m.canBarter() || m.barter.admireOff > 0 || m.barter.admiring > 0 {
		return false
	}
	if !m.OffHand.Empty() {
		vx, vy, vz := PopVelocity(m.Rand)
		m.queued = append(m.queued, MobEvent{
			Mob: m, Kind: MobThrewItem, Stack: m.OffHand, X: m.X, Y: m.Y, Z: m.Z,
			VX: vx, VY: vy, VZ: vz,
		})
	}
	m.SetEquipment(protocol.EquipOffHand, protocol.ItemStack{ItemID: int32(registry.ItemGoldIngot), Count: 1})
	m.DropChances[1] = guaranteedDropChance
	m.barter.admiring = piglinAdmireTicks
	return true
}

func (m *Mob) piglinStep(t *tickView) MobType {
	if m.barter.provoker != 0 {
		m.takeProvocation(t)
	}
	if m.barter.ate > 0 {
		m.barter.ate--
	}
	if m.barter.admireOff > 0 {
		m.barter.admireOff--
	}
	m.celebrateStep(t)
	if m.Type == TypePiglin && (m.Age+int(m.ID))%piglinSenseInterval == 0 {
		m.barter.repellent, m.barter.repelSeen = nearestRepellent(t.w, m.cell(), isPiglinRepellent)
	}
	m.piglinSounds(t)
	if id := m.barter.hurtBy; id != 0 {
		m.barter.hurtBy = 0
		m.piglinWasHurt(t, id)
	}
	m.startWalkAdmire()
	if m.barter.admiring > 0 {
		m.barter.admiring--
		if m.barter.admiring == 0 {
			m.finishAdmiring(t, true)
		}
	}
	if m.barter.Immune || !t.w.PiglinsZombify(m.X, m.Y, m.Z) {
		m.barter.inOverworld = 0
		return NoMobType
	}
	m.barter.inOverworld++
	if m.barter.inOverworld > piglinZombifyAfter && m.mayConvert(TypeZombifiedPiglin) {
		m.dropAdmired(t)
		for _, stack := range m.inventoryDrops() {
			m.throwOnConversion(t, stack)
		}
		return TypeZombifiedPiglin
	}
	return NoMobType
}

func (m *Mob) dropAdmired(t *tickView) {
	if m.barter.admiring == 0 || m.OffHand.Empty() {
		return
	}
	m.throwOnConversion(t, m.OffHand)
	m.SetEquipment(protocol.EquipOffHand, protocol.ItemStack{})
	m.barter.admiring = 0
}

func (m *Mob) throwOnConversion(t *tickView, stack protocol.ItemStack) {
	t.events = append(t.events, MobEvent{
		Mob: m, Kind: MobThrewItem, Stack: stack, X: m.X, Y: m.Y, Z: m.Z,
		VX: m.Rand.Float64()*0.2 - 0.1, VY: 0.2, VZ: m.Rand.Float64()*0.2 - 0.1,
	})
}

func (m *Mob) piglinWasHurt(t *tickView, id int32) {
	if o := t.mobByID(id); o != nil && o.Type == TypePiglin {
		return
	}
	if !m.OffHand.Empty() {
		m.finishAdmiring(t, false)
	}
	m.barter.admiring, m.barter.reachTime = 0, 0
	if t.playerByID(id) != nil {
		m.barter.admireOff = piglinAdmireOffTicks
	}
}

func (m *Mob) finishAdmiring(t *tickView, barter bool) {
	held := m.OffHand
	m.SetEquipment(protocol.EquipOffHand, protocol.ItemStack{})
	switch {
	case held.Empty():
		return
	case m.IsBaby():
		if !m.wearLoved(t, held) {
			m.releaseMainHand(t)
			m.SetEquipment(protocol.EquipMainHand, held)
			m.Persistence = true
		}
		return
	case held.ItemID != int32(registry.ItemGoldIngot):
		if !m.wearLoved(t, held) {
			m.stow(t, held)
		}
		return
	}
	if !barter {
		return
	}
	tx, ty, tz := m.randomThrowTarget()
	best := piglinThrowRange * piglinThrowRange
	for i := range t.players {
		p := &t.players[i]
		if p.Spectator || p.Dead {
			continue
		}
		dx, dz := p.X-m.X, p.Z-m.Z
		if d := dx*dx + (p.Y-m.Y)*(p.Y-m.Y) + dz*dz; d < best && m.seesTarget(t.w, p) {
			best, tx, ty, tz = d, p.X, p.Y, p.Z
		}
	}
	thrown := rules.RollLoot("minecraft:gameplay/piglin_bartering", m.giftContext(t.w), m.Rand)
	if m.Barter != nil && m.Barter.Listening() {
		thrown = m.Barter.Ask(m, held, thrown)
	}
	if len(thrown) > 0 {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSwungOffHand})
	}
	for _, stack := range thrown {
		m.throwToward(t, stack, tx, ty, tz)
	}
}

func (m *Mob) releaseMainHand(t *tickView) {
	main := m.MainHand
	m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{})
	if main.Empty() {
		return
	}
	if isLoved(main) {
		m.stow(t, main)
		return
	}
	tx, ty, tz := m.randomThrowTarget()
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobSwungOffHand})
	m.throwToward(t, main, tx, ty, tz)
}

func (m *Mob) randomThrowTarget() (x, y, z float64) {
	return m.X + float64(m.Rand.Intn(9)-4), m.Y, m.Z + float64(m.Rand.Intn(9)-4)
}

func (m *Mob) throwToward(t *tickView, stack protocol.ItemStack, tx, ty, tz float64) {
	m.throwAt(t, stack, tx, ty+1, tz)
}

func (m *Mob) throwAt(t *tickView, stack protocol.ItemStack, tx, ty, tz float64) {
	t.events = append(t.events, m.throwEvent(stack, tx, ty, tz, piglinThrowSpeed, piglinThrowSpeed, piglinThrowDrop))
}

func (m *Mob) throwEvent(stack protocol.ItemStack, tx, ty, tz, horizontal, vertical, drop float64) MobEvent {
	dx, dy, dz := tx-m.X, ty-m.Y, tz-m.Z
	norm := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if norm == 0 {
		norm = 1
	}
	return MobEvent{
		Mob: m, Kind: MobThrewItem, Stack: stack, Owned: true,
		X: m.X, Y: m.Y + m.eyeHeight() - drop, Z: m.Z,
		VX: dx / norm * horizontal, VY: dy / norm * vertical, VZ: dz / norm * horizontal,
	}
}

func sqDist3(x0, y0, z0, x1, y1, z1 float64) float64 {
	dx, dy, dz := x1-x0, y1-y0, z1-z0
	return dx*dx + dy*dy + dz*dz
}
