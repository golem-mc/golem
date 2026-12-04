package entity

import (
	"slices"

	"math"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func (m *Mob) RollExperience(killer rules.LootKiller) int {
	xp := m.baseExperience()
	if len(killer.CreditedPieces) == 0 {
		return xp
	}
	ctx := rules.EnchContext{DamageType: m.lastDamageSource(), Victim: m.typeID(), Attacker: int32(registry.EntityTypePlayer), DirectAttacker: -1}
	return rules.MobExperience(killer.CreditedPieces, &ctx, m.Rand, xp)
}

// baseExperience is the reward before the killer's enchantments.
func (m *Mob) baseExperience() int {
	if m.Type == TypeTadpole || m.IsBaby() && (!MonsterKind(m.Type) || m.Type == TypeZombieHorse || m.Type == TypeZombieNautilus) {
		return 0
	}
	if m.Type == TypeChicken && m.ChickenJockey {
		return 10
	}
	min, max, ok := rules.MobExperienceReward(m.Type.Name())
	if m.Type == TypeSulfurCube {
		if m.IsBaby() {
			return 0
		}
		return 1 + m.Rand.Intn(2)
	}
	if m.isCube() {
		min, max, ok = m.Size, m.Size, true
	}
	if !ok {
		return 0
	}
	mobBase := min == max && min > 0 && m.Type != TypePiglin && m.Type != TypeHoglin
	total := min
	if spare := max - min; spare > 0 {
		total += m.Rand.Intn(spare + 1)
	}
	if m.IsBaby() && m.is(TypeZombie) {
		total = total * 5 / 2
	}
	if m.Type == TypeHoglin && m.IsBaby() {
		total = 3
	}
	if !mobBase {
		return total
	}
	for _, held := range m.equipment() {
		if !held.stack.Empty() && !held.sure {
			total += 1 + m.Rand.Intn(3)
		}
	}
	return total
}

func (m *Mob) LootEntity() rules.LootEntity {
	e := rules.LootEntity{
		Type:        m.Type.Name(),
		OnFire:      m.OnFire(),
		Baby:        m.IsBaby(),
		Sheep:       m.Type == TypeSheep,
		SheepColour: m.Colour,
		Sheared:     m.Sheared,
		Raider:      IsRaiderType(m.Type),
		Captain:     m.Captain(),
		Mooshroom:   m.Mushroom,
		CubeSize:    m.Size,
		FrogVariant: m.Variant,
	}
	if m.Type == TypeChicken {
		e.ChickenVariant = m.Variant
	}
	if worn := [...]protocol.ItemStack{m.MainHand, m.OffHand, m.Worn[0], m.Worn[1], m.Worn[2], m.Worn[3], m.Body}; slices.ContainsFunc(worn[:], func(s protocol.ItemStack) bool { return !s.Empty() }) {
		e.Gear = &rules.LootGear{
			Mainhand: rules.ToolOf(m.MainHand), Offhand: rules.ToolOf(m.OffHand),
			Feet: rules.ToolOf(m.Worn[0]), Legs: rules.ToolOf(m.Worn[1]), Chest: rules.ToolOf(m.Worn[2]), Head: rules.ToolOf(m.Worn[3]),
			Body: rules.ToolOf(m.Body),
		}
	}
	e.Facts = func() rules.LootFacts {
		return rules.LootFacts{
			Flags: rules.LootEntityFlags{
				OnGround: m.OnGround, InWater: m.InWater(),
				Sneaking: m.Crouching, Sprinting: m.Sprinting, Swimming: m.Swimming,
			},
			Effects:   LootEffects(m.AllEffects()),
			TickCount: int64(m.Age),
		}
	}
	if m.LootExtra != nil {
		m.LootExtra(&e)
	}
	return e
}

func LootEffects(active []effect.Instance) []rules.LootEffect {
	out := make([]rules.LootEffect, len(active))
	for i, inst := range active {
		out[i] = rules.LootEffect{
			Name: registry.MobEffectName(inst.ID), Amplifier: inst.Amplifier, Duration: inst.Duration,
			Ambient: inst.Ambient, Visible: inst.Visible,
		}
	}
	return out
}

func (m *Mob) RollDrops(killer rules.LootKiller, level rules.LootLevel) []protocol.ItemStack {
	if m.IsBaby() && !babyDropsLoot(m.Type) {
		return nil
	}
	ctx := rules.LootContext{
		KilledByPlayer: m.PlayerKillCredit(),
		DamageType:     m.lastDamageSource(),
		This:           m.LootEntity(),
		Level:          level,
	}
	ctx.This.HasRaid = killer.ThisHasRaid
	ctx.This.NBT = killer.ThisNBT
	if killer.ThisFill != nil {
		killer.ThisFill(&ctx.This)
	}
	if m.PlayerKillCredit() {
		ctx.AttackingPlayer, ctx.Luck = killer.CreditedPlayer, killer.Luck
	}
	player := killer.Player || killer.Weapon.Item != ""
	var attacker rules.LootEntity
	attackerID := int32(-1)
	switch {
	case player:
		attackerID = int32(registry.EntityTypePlayer)
		attacker = rules.LootEntity{Type: "minecraft:player", Profile: killer.Profile, NBT: killer.PlayerNBT}
		if killer.Weapon.Item != "" {
			attacker.Equip().Mainhand = killer.Weapon
		}
		if killer.AttackerFill != nil {
			killer.AttackerFill(&attacker)
		}
	case killer.AttackerType != NoMobType:
		attackerID = int32(killer.AttackerType)
		attacker = rules.LootEntity{Type: killer.AttackerType.Name(), FrogVariant: killer.AttackerVariant}
		if killer.AttackerFill != nil {
			killer.AttackerFill(&attacker)
		}
	}
	if attacker.Type != "" {
		ctx.Attacker = attacker
		ctx.DirectAttacker = attacker
		if direct := projectileOf(m.lastDamageSource(), killer.AttackerType); direct != "" {
			ctx.DirectAttacker, ctx.Indirect = rules.LootEntity{Type: direct}, true
		} else if player && !killer.Melee {
			ctx.DirectAttacker, ctx.Indirect = rules.LootEntity{Type: "minecraft:arrow"}, true
		}
	}
	if m.lootRand == nil {
		m.lootRand = NewDice(m.lootSeed)
	}
	table := rules.EntityLootTable(m.Type.Name())
	if m.DeathLootTable != "" {
		table = m.DeathLootTable
	}
	ctx.Random = rules.SeededLootRandom(m.DeathLootTableSeed)
	drops := rules.RollLoot(table, &ctx, m.lootRand)
	m.DeathLootTable = ""
	drops = append(drops, m.carriedDrops(level)...)
	if m.Type != TypeAllay {
		drops = append(drops, m.inventoryDrops()...)
	}
	return append(drops, m.rollEquipment(killer, attackerID)...)
}

func (m *Mob) TakeChest() []protocol.ItemStack {
	if !m.Horse.Chest {
		return nil
	}
	var drops []protocol.ItemStack
	for _, stack := range m.Horse.Items {
		if !stack.Empty() && !rules.PreventsEquipmentDrop(stack) {
			drops = append(drops, stack)
		}
	}
	m.SetMetadataHorseChest(false)
	m.Horse.Items = nil
	return append(drops, protocol.ItemStack{ItemID: int32(registry.ItemChest), Count: 1})
}

func (m *Mob) TakeDeathEquipment() []protocol.ItemStack {
	switch m.Type {
	case TypeAllay:
		drops := m.inventoryDrops()
		if hand := m.MainHand; !hand.Empty() {
			if !rules.PreventsEquipmentDrop(hand) {
				drops = append(drops, hand)
			}
			m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{})
		}
		return drops
	case TypeCopperGolem:
		return m.TakePreservedEquipment()
	}
	return nil
}

func (m *Mob) RollChargedHead(level rules.LootLevel) []protocol.ItemStack {
	if m.lootRand == nil {
		m.lootRand = NewDice(m.lootSeed)
	}
	ctx := rules.LootContext{This: m.LootEntity(), Level: level}
	return rules.RollLoot("minecraft:charged_creeper/root", &ctx, m.lootRand)
}

func (m *Mob) giftContext(w World) *rules.LootContext {
	return &rules.LootContext{This: m.LootEntity(), Level: m.lootLevel(w)}
}

type heldStack struct {
	stack  protocol.ItemStack
	chance float32
	sure   bool
}

func (m *Mob) equipment() [8]heldStack {
	var slots [8]heldStack
	slots[0].stack = m.MainHand
	slots[1].stack = m.OffHand
	for i := range m.Worn {
		slots[2+i].stack = m.Worn[i]
	}
	for i := range m.DropChances {
		slots[i].chance = m.DropChances[i]
		slots[i].sure = m.DropChances[i] > 1
	}
	slots[6].stack, slots[6].chance, slots[6].sure = m.SaddleSlot(), m.SaddleDropChance, m.SaddleDropChance > 1
	slots[7].stack, slots[7].chance, slots[7].sure = m.Body, m.BodyDropChance, m.BodyDropChance > 1
	return slots
}

const equipmentDropChance = 0.085

func DefaultDropChances() [6]float32 {
	var chances [6]float32
	for i := range chances {
		chances[i] = equipmentDropChance
	}
	return chances
}

func (m *Mob) ResetDropChances() {
	m.DropChances = DefaultDropChances()
	m.BodyDropChance, m.SaddleDropChance = equipmentDropChance, equipmentDropChance
}

func (m *Mob) TakePreservedEquipment() []protocol.ItemStack {
	return m.takePreservedEquipment(func(int, protocol.ItemStack) bool { return true })
}

func (m *Mob) takePreservedEquipment(shouldDrop func(int, protocol.ItemStack) bool) []protocol.ItemStack {
	var taken []protocol.ItemStack
	for i, held := range m.equipment() {
		if held.stack.Empty() || !shouldDrop(i, held.stack) || !held.sure {
			continue
		}
		taken = append(taken, held.stack)
		switch {
		case i == 0:
			m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{})
		case i == 1:
			m.SetEquipment(protocol.EquipOffHand, protocol.ItemStack{})
		case i < 6:
			m.SetEquipment(protocol.EquipFeet+i-2, protocol.ItemStack{})
		case i == 6:
			m.SetEquipment(protocol.EquipSaddle, protocol.ItemStack{})
		default:
			m.SetEquipment(protocol.EquipBody, protocol.ItemStack{})
		}
	}
	return taken
}

func (m *Mob) rollEquipment(killer rules.LootKiller, attacker int32) []protocol.ItemStack {
	var drops []protocol.ItemStack
	ctx := rules.EnchContext{DamageType: m.lastDamageSource(), Victim: m.typeID(), Attacker: attacker, DirectAttacker: -1}
	victimPieces := m.enchPieces()
	for _, held := range m.equipment() {
		if held.chance == 0 {
			continue
		}
		if held.stack.Empty() || rules.PreventsEquipmentDrop(held.stack) || (!m.PlayerKillCredit() && !held.sure) {
			continue
		}
		chance := rules.EquipmentDropChance(victimPieces, killer.AttackerPieces, &ctx, m.lootRand, held.chance)
		if m.lootRand.Float32() >= chance {
			continue
		}
		stack := held.stack
		if !held.sure && registry.StackDamageable(stack) {
			wear := registry.StackMaxDamage(stack)
			stack.Damage = wear - int32(m.lootRand.Intn(1+m.lootRand.Intn(int(math.Max(float64(wear-3), 1)))))
		}
		drops = append(drops, stack)
	}
	return drops
}

func (m *Mob) Shearable() bool {
	switch m.Type {
	case TypeSulfurCube:
		return m.Alive() && m.SulfurCubeFilled()
	case TypeBogged:
		return !m.Sheared
	case TypeSheep:
		return !m.Sheared && !m.IsBaby()
	case TypeMooshroom:
		return !m.Sheared && !m.IsBaby() && !m.Dead
	case TypeCopperGolem:
		return m.Alive() && m.CopperShearable()
	case TypeSnowGolem:
		return !m.Sheared && m.Alive()
	}
	return false
}

func (m *Mob) RollShear(shears protocol.ItemStack, level rules.LootLevel) []protocol.ItemStack {
	if m.Type == TypeSulfurCube {
		stack := m.Body
		m.SetEquipment(6, protocol.ItemStack{})
		m.sulfur.pickupTimer = 100
		return []protocol.ItemStack{stack}
	}
	ctx := rules.LootContext{
		Tool:  rules.ToolOf(shears),
		Level: level,
		This: rules.LootEntity{
			Type:        m.Type.Name(),
			Sheep:       m.Type == TypeSheep,
			SheepColour: m.Colour,
			Sheared:     m.Sheared,
			Mooshroom:   m.Mushroom,
		},
	}
	return rules.RollLoot("minecraft:shearing/"+strings.TrimPrefix(m.Type.Name(), "minecraft:"), &ctx, m.Rand)
}

func lootSeed(seed int64) int64 {
	z := uint64(seed) + 0x9E3779B97F4A7C15
	z = (z ^ z>>30) * 0xBF58476D1CE4E5B9
	z = (z ^ z>>27) * 0x94D049BB133111EB
	return int64(z ^ z>>31)
}

func (m *Mob) lootLevel(w World) rules.LootLevel {
	return rules.LevelAt(w, w.LootReads(), m.X, m.Y, m.Z)
}

func projectileOf(damage registry.DamageType, attacker registry.EntityType) string {
	switch damage {
	case rules.DamageTypeArrow:
		return "minecraft:arrow"
	case rules.DamageTypeTrident:
		return "minecraft:trident"
	case rules.DamageTypeWitherSkull:
		return "minecraft:wither_skull"
	case rules.DamageTypeFireball:
		if attacker == TypeBlaze {
			return "minecraft:small_fireball"
		}
		return "minecraft:fireball"
	}
	return ""
}
