package entity

import (
	"cmp"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

var livingAttributes = []string{
	"max_health", "knockback_resistance", "movement_speed", "armor", "armor_toughness",
	"max_absorption", "step_height", "scale", "gravity", "safe_fall_distance",
	"fall_damage_multiplier", "jump_strength", "entity_interaction_range", "oxygen_bonus",
	"burning_time", "explosion_knockback_resistance", "water_movement_efficiency",
	"movement_efficiency", "attack_knockback", "camera_distance", "waypoint_transmit_range",
	"bounciness", "air_drag_modifier", "friction_modifier", "name_tag_distance",
	"below_name_distance",
}

type supplierKey struct {
	t                MobType
	size             int
	speed, maxHealth float64
	killerBunny      bool
}

var supplierCache sync.Map // supplierKey entries are read-only after publication.

func (m *Mob) AttributeSupplier() *player.Supplier {
	if m.zombie.LeaderHealth != 0 || IsEquine(m.Type) {
		return m.buildSupplier()
	}
	speed := m.paceBase()
	key := supplierKey{m.Type, m.Size, speed, m.MaxHealth, m.KillerBunny()}
	if s, ok := supplierCache.Load(key); ok {
		return s.(*player.Supplier)
	}
	s, _ := supplierCache.LoadOrStore(key, m.buildSupplier())
	return s.(*player.Supplier)
}

func (m *Mob) buildSupplier() *player.Supplier {
	s := &player.Supplier{Names: map[string]bool{"minecraft:follow_range": true}, Bases: map[string]float64{}}
	for _, name := range livingAttributes {
		s.Names["minecraft:"+name] = true
	}
	k := m.kind()
	family := m.family()
	speed := m.paceBase()
	s.Bases["minecraft:follow_range"] = m.BaseFollowRange()
	if m.Size > 0 && m.Type != TypeSulfurCube || Enemy(m.Type) && family != TypeGhast && !m.IsShulker() || k.attackDamage > 0 {
		s.Names["minecraft:attack_damage"] = true
		s.Bases["minecraft:attack_damage"] = cmp.Or(k.attackDamage, 2)
	}
	if m.Type == TypeSulfurCube {
		s.Names["minecraft:tempt_range"] = true
		s.Bases["minecraft:tempt_range"] = 8
	}
	if mobIsAnimal(family) || IsEquine(m.Type) || m.Type == TypeTadpole {
		s.Names["minecraft:tempt_range"] = true
	}
	if family == TypeHappyGhast {
		s.Bases["minecraft:tempt_range"] = 16
		s.Bases["minecraft:camera_distance"] = 8
	}
	if fs := flyingSpeedBase(family); fs != 0 {
		s.Names["minecraft:flying_speed"] = true
		s.Bases["minecraft:flying_speed"] = fs
	}
	if k.cameraDistance != 0 {
		s.Bases["minecraft:camera_distance"] = k.cameraDistance
	}
	if family == TypeGhast {
		s.Bases["minecraft:camera_distance"] = 8
	}
	if family == TypeZombie {
		s.Names["minecraft:spawn_reinforcements"] = true
	}
	if k.stepHeight != 0 {
		s.Bases["minecraft:step_height"] = k.stepHeight
	}
	if a := m.kindArmor(); a != 0 {
		s.Bases["minecraft:armor"] = a
	}
	if k.attackKnockback != 0 {
		s.Bases["minecraft:attack_knockback"] = k.attackKnockback
	}
	if kr := k.knockbackResist; kr != 0 {
		s.Bases["minecraft:knockback_resistance"] = kr
	}
	s.Bases["minecraft:safe_fall_distance"], s.Bases["minecraft:fall_damage_multiplier"] = m.fallAttributeBases()
	s.Bases["minecraft:movement_speed"] = speed
	if family == TypeHappyGhast {
		s.Bases["minecraft:movement_speed"] = 0.05
	}
	if family == TypeGhast {
		s.Bases["minecraft:movement_speed"] = 0.7
	}
	s.Bases["minecraft:max_health"] = m.MaxHealth
	if lh := m.zombie.LeaderHealth; lh != 0 {
		s.Bases["minecraft:max_health"] = m.MaxHealth / (1 + lh)
	}
	if m.Size > 0 {
		if m.Type != TypeSulfurCube {
			s.Bases["minecraft:attack_damage"] = float64(m.Size)
		}
		if m.Type == TypeMagmaCube {
			s.Bases["minecraft:armor"] = float64(3 * m.Size)
		}
	}
	if IsEquine(m.Type) {
		s.Bases["minecraft:movement_speed"] = m.Horse.Speed
		s.Bases["minecraft:jump_strength"] = m.Horse.Jump
	}
	return s
}

func (m *Mob) fallAttributeBases() (safe, multiplier float64) {
	switch {
	case IsEquine(m.Type):
		return 6, 0.5
	case m.Type == TypeFox:
		return 5, 1
	default:
		return 3, 1
	}
}

func flyingSpeedBase(t MobType) float64 {
	switch t {
	case TypeGhast:
		return 0.06
	case TypeHappyGhast:
		return 0.05
	case TypeBee:
		return beeFlyingSpeed
	case TypeParrot:
		return parrotFlyingSpeed
	case TypeAllay:
		return float64(float32(0.1))
	case TypeWither:
		return float64(float32(0.6))
	}
	return 0
}

func mobIsAnimal(t MobType) bool {
	switch t {
	case TypeCow, TypeMooshroom, TypePig, TypeSheep, TypeChicken, TypeTurtle, TypeHappyGhast, TypeRabbit,
		TypeArmadillo, TypeSniffer, TypeCat, TypeOcelot, TypePanda, TypePolarBear, TypeGoat, TypeFox, TypeStrider, TypeAxolotl, TypeNautilus, TypeZombieNautilus, TypeParrot,
		TypeBee, TypeWolf, TypeFrog:
		return true
	}
	return false
}

func (m *Mob) kindArmor() float64 {
	if m.KillerBunny() {
		return rabbitEvilArmor
	}
	return m.kind().armor
}

func (m *Mob) baseArmor() float64 {
	if m.IsShulker() && m.shulker.covered {
		return m.kindArmor() + shulkerCoveredArmor
	}
	return m.kindArmor()
}

const modCovered = "minecraft:covered"

type equipmentSlot struct {
	stack protocol.ItemStack
	name  string
}

func livingEquipmentSlots(worn [4]protocol.ItemStack, mainHand, offHand protocol.ItemStack) [8]equipmentSlot {
	var out [8]equipmentSlot
	for i, name := range ArmorSlotNames {
		out[i] = equipmentSlot{worn[i], name}
	}
	out[4], out[5] = equipmentSlot{mainHand, "mainhand"}, equipmentSlot{offHand, "offhand"}
	return out
}

func (m *Mob) equipmentSlots() [8]equipmentSlot {
	out := livingEquipmentSlots(m.Worn, m.MainHand, m.OffHand)
	out[6], out[7] = equipmentSlot{m.Body, "body"}, equipmentSlot{m.SaddleSlot(), "saddle"}
	return out
}

func (m *Mob) SyncEquipmentModifiers(a *player.Attributes) {
	if !m.attrWornValid || m.attrWornRead != m.EquipmentRevision() {
		syncEquipmentModifiers(a, m.equipmentSlots(), &m.attrWorn)
		m.attrWornRead, m.attrWornValid = m.EquipmentRevision(), true
	}
	if m.IsShulker() {
		m.syncShulkerArmor(a)
	}
}

// Remove every changed slot's modifiers first so an ID can move between slots.
func syncEquipmentModifiers(a *player.Attributes, slots [8]equipmentSlot, previous *[8]protocol.ItemStack) {
	var changed [8]bool
	for i, sl := range slots {
		if sl.stack.Equal(previous[i]) {
			continue
		}
		changed[i] = true
		for _, mod := range rules.EquipmentModifiers(previous[i], sl.name) {
			a.RemoveModifier(mod.Attribute, mod.ID)
		}
	}
	for i, sl := range slots {
		if !changed[i] {
			continue
		}
		applyEquipment(a, sl.stack, sl.name, nil)
		previous[i] = sl.stack
	}
}

func applyEquipment(a *player.Attributes, stack protocol.ItemStack, slot string, fresh *[]registry.AttributeID) {
	for _, mod := range rules.EquipmentModifiers(stack, slot) {
		if !a.Has(mod.Attribute) {
			continue
		}
		if fresh != nil && !a.Instantiated(mod.Attribute) {
			*fresh = append(*fresh, mod.Attribute)
		}
		a.AddModifier(mod.Attribute, player.Modifier{ID: mod.ID, Amount: mod.Amount, Operation: mod.Operation})
	}
}

func (m *Mob) paceBase() float64 {
	switch {
	case m.isCube():
		return m.cubePace()
	case IsEquine(m.Type) && m.Horse.Speed > 0:
		return m.Horse.Speed
	case m.Type == TypeRavager:
		return ravagerWalkPace
	case m.Type == TypePanda && m.pandaVariant() == GeneLazy:
		return float64(float32(0.07))
	}
	return m.kind().speed
}

func (m *Mob) attrPaced() bool { return m.family() != TypeGhast }

func (m *Mob) BuildAttributes(saved nbt.List) *player.Attributes {
	a := player.NewAttributes(m.AttributeSupplier())
	if m.is(TypeZombie) {
		a.Instance(registry.AttributeMovementSpeed)
	}
	if m.Size > 0 {
		a.Instance(registry.AttributeMaxHealth)
		a.Instance(registry.AttributeMovementSpeed)
		if m.Type != TypeSulfurCube {
			a.Instance(registry.AttributeAttackDamage)
		}
		if m.Type == TypeMagmaCube {
			a.Instance(registry.AttributeArmor)
		}
	}
	if m.Type == TypeRabbit {
		a.Instance(registry.AttributeAttackDamage)
	}
	if m.KillerBunny() {
		a.Instance(registry.AttributeArmor)
		a.AddModifier(registry.AttributeAttackDamage, player.Modifier{ID: "minecraft:evil",
			Amount: rabbitEvilAttack, Operation: registry.AttributeAddValue})
	}
	if IsEquine(m.Type) {
		if m.Horse.healthSet {
			a.Instance(registry.AttributeMaxHealth)
		}
		if m.Horse.jumpSet {
			a.Instance(registry.AttributeJumpStrength)
		}
	}
	if lh := m.zombie.LeaderHealth; lh != 0 {
		a.AddModifier(registry.AttributeMaxHealth, player.Modifier{ID: modLeaderBonus, Amount: lh,
			Operation: registry.AttributeAddMultipliedTotal, Persistent: true})
	}
	m.syncFollowSpawnBonus(a)
	m.syncZombieTraits(a)
	synthetic := make([]registry.AttributeID, 0, registry.NumAttributes)
	for _, sl := range m.equipmentSlots() {
		applyEquipment(a, sl.stack, sl.name, &synthetic)
	}
	if m.Type != TypeEnderDragon && !a.Instantiated(registry.AttributeMovementSpeed) {
		a.Instance(registry.AttributeMovementSpeed)
		synthetic = append(synthetic, registry.AttributeMovementSpeed)
	}
	// Mark synthetic instances only after all Instance calls, which clear the mark.
	for _, id := range synthetic {
		a.MarkSynthetic(id)
	}
	a.Load(saved)
	if m.IsShulker() {
		m.syncShulkerArmor(a)
	}
	m.syncPiglinBabySpeed(a)
	m.SyncSpeedModifiers(a)
	return a
}

func (m *Mob) syncPiglinBabySpeed(a *player.Attributes) {
	if m.Type != TypePiglin || a == nil {
		return
	}
	a.RemoveModifier(registry.AttributeMovementSpeed, modBaby)
	if m.IsBaby() {
		a.AddModifier(registry.AttributeMovementSpeed, player.Modifier{ID: modBaby, Amount: float64(float32(0.2)),
			Operation: registry.AttributeAddMultipliedBase})
	}
}

func (m *Mob) NativeAttributeInstances() bool {
	return m.Type == TypeRabbit || m.is(TypeZombie) || m.isCube()
}

func (m *Mob) Ticked() bool { return m.ticked }

func (m *Mob) SetAttributes(a *player.Attributes) {
	if m.attrs != nil {
		m.attrs.SetScaleChangeHook(nil)
	}
	m.attrs = a
	if a != nil {
		a.SetScaleChangeHook(m.cacheAttributeDimensions)
	}
	m.cacheAttributeDimensions()
	m.attrWorn = [8]protocol.ItemStack{}
	m.attrWornValid = false
}

func (m *Mob) cacheAttributeDimensions() {
	if m.loadScaleRefresh != pendingLoadedScale {
		m.cacheBoxDimensions()
	}
}

func (m *Mob) applyLoadedScale(w World) {
	if m.loadScaleRefresh != pendingLoadedScale {
		return
	}
	oldWidth, oldHeight := m.width(), m.height()
	m.loadScaleRefresh = noLoadedScaleRefresh
	m.cacheBoxDimensions()
	m.refreshScaleDimensions(w, oldWidth, oldHeight)
}

func (m *Mob) Attributes() *player.Attributes { return m.attrs }

func (m *Mob) loadAttributes(compound nbt.Compound) {
	list, ok := nbt.Get[nbt.List](compound, "attributes")
	checkScale := m.loadScaleRefresh == checkLoadedScale
	if !ok {
		if checkScale {
			m.loadScaleRefresh = noLoadedScaleRefresh
		}
		return
	}
	var oldScale float64
	if checkScale {
		oldScale = m.attrScale()
		m.loadScaleRefresh = pendingLoadedScale
	}
	if savedAttrEdits(list, m) {
		m.SetAttributes(m.BuildAttributes(list))
	} else if m.attrs != nil {
		m.attrs.Load(list)
	}
	if checkScale && m.attrScale() == oldScale {
		m.loadScaleRefresh = noLoadedScaleRefresh
	}
}

func (m *Mob) setAttackDamageBase(base float64) {
	if m.attrs == nil {
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
	}
	m.attrs.SetBase(registry.AttributeAttackDamage, base)
}

func (m *Mob) attrOr(attr registry.AttributeID, direct float64) float64 {
	if m.attrs != nil && m.attrs.Has(attr) {
		return m.attrs.Value(attr)
	}
	return direct
}

const (
	modBaby        = "minecraft:baby"
	modDrink       = "minecraft:drinking"
	modFrost       = "minecraft:powder_snow"
	modAttacking   = "minecraft:attacking"
	modSuffocating = "minecraft:suffocating"
)

func (m *Mob) SyncSpeedModifiers(a *player.Attributes) {
	if m.Type == TypeSulfurCube {
		m.syncSulfurModifiers(a)
	}
	if m.TicksFrozen > 0 && !m.underfootAir && m.Type != TypeEnderDragon {
		a.AddModifier(registry.AttributeMovementSpeed, player.Modifier{ID: modFrost,
			Amount: rules.FreezeSpeedAmount(m.TicksFrozen), Operation: registry.AttributeAddValue})
	} else {
		a.RemoveModifier(registry.AttributeMovementSpeed, modFrost)
	}
	switch {
	case m.IsStrider():
		if m.StriderCold() {
			a.AddModifier(registry.AttributeMovementSpeed, player.Modifier{ID: modSuffocating, Amount: striderColdSpeed, Operation: registry.AttributeAddMultipliedBase})
		} else {
			a.RemoveModifier(registry.AttributeMovementSpeed, modSuffocating)
		}
	case m.Type == TypeWitch:
		if m.DrinkingPotion() {
			a.AddModifier(registry.AttributeMovementSpeed, player.Modifier{ID: modDrink, Amount: witchDrinkSpeed,
				Operation: registry.AttributeAddValue})
		} else {
			a.RemoveModifier(registry.AttributeMovementSpeed, modDrink)
		}
	case m.Type == TypeEnderman:
		if m.Creepy() {
			a.AddModifier(registry.AttributeMovementSpeed, player.Modifier{ID: modAttacking,
				Amount: float64(float32(0.15)), Operation: registry.AttributeAddValue})
		} else {
			a.RemoveModifier(registry.AttributeMovementSpeed, modAttacking)
		}
	case m.is(TypeZombie):
		if m.IsBaby() && !m.isCube() {
			a.AddModifier(registry.AttributeMovementSpeed, player.Modifier{ID: modBaby, Amount: 0.5,
				Operation: registry.AttributeAddMultipliedBase})
		} else {
			a.RemoveModifier(registry.AttributeMovementSpeed, modBaby)
		}
	}
}

func (m *Mob) healthCap() float64 {
	if m.attrs != nil {
		return m.attrs.Value(registry.AttributeMaxHealth)
	}
	return m.MaxHealth
}

func (m *Mob) syncMaxHealth() {
	if m.attrs == nil {
		return
	}
	lh := m.zombie.LeaderHealth
	m.attrs.SetBase(registry.AttributeMaxHealth, m.MaxHealth/(1+lh))
	if lh != 0 {
		m.attrs.AddModifier(registry.AttributeMaxHealth, player.Modifier{ID: modLeaderBonus, Amount: lh,
			Operation: registry.AttributeAddMultipliedTotal, Persistent: true})
	} else {
		m.attrs.RemoveModifier(registry.AttributeMaxHealth, modLeaderBonus)
	}
}

func (m *Mob) attrScale() float64 {
	if m.attrs == nil {
		return 1
	}
	s := float64(float32(m.attrs.Value(registry.AttributeScale)))
	switch m.Type {
	case TypeEnderDragon:
		return 1
	case TypeHappyGhast:
		return min(s, 1)
	case TypeShulker:
		return min(s, 3)
	}
	return s
}

func (m *Mob) EditAttributes(w World, edit func(*player.Attributes)) bool {
	oldScale := m.attrScale()
	oldWidth, oldHeight := m.width(), m.height()
	edit(m.attrs)
	if cap := m.healthCap(); m.Health > cap {
		m.SetMetadataHealth(cap)
	}
	if m.attrScale() == oldScale {
		return false
	}
	if m.loadScaleRefresh != pendingLoadedScale {
		m.refreshScaleDimensions(w, oldWidth, oldHeight)
	}
	return true
}

func (m *Mob) refreshScaleDimensions(w World, oldWidth, oldHeight float64) {
	if m.Type == TypeVex {
		return
	}
	m.refreshDimensions(w, oldWidth, oldHeight)
	if m.IsShulker() && !m.RidesVehicle {
		m.snapShulker()
	}
}

// Restore the mob's native bases before deciding whether the saved list needs a map.
func savedAttrEdits(list nbt.List, m *Mob) bool {
	t := m.Type
	for _, item := range list.Items {
		c, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		id, _ := nbt.Get[nbt.String](c, "id")
		name := registry.Qualify(string(id))
		if t == TypeShulker && name == attrArmor && onlyShulkerArmor(c) {
			continue
		}
		if t == TypeWolf && name == attrMaxHealth {
			if wolfTamingBase(m, c) {
				continue
			}
			return true
		}
		if Family(t) == TypeZombie && name == attrMaxHealth {
			base, ok := nbt.NumberValue(c["base"])
			if ok && base != m.MaxHealth/(1+m.zombie.LeaderHealth) {
				return true
			}
			mods, _ := nbt.Get[nbt.List](c, "modifiers")
			for _, item := range mods.Items {
				mod, _ := nbt.CompoundView(item)
				id, _ := nbt.Get[nbt.String](mod, "id")
				op, _ := nbt.Get[nbt.String](mod, "operation")
				if registry.Qualify(string(id)) != modLeaderBonus || string(op) != opAddMultiplyTot {
					return true
				}
			}
		}
		if IsEquine(t) && horseAttrs[name] {
			mods, _ := nbt.Get[nbt.List](c, "modifiers")
			if nbt.DoubleFieldOr(c, "base", 0) <= 0 || len(mods.Items) != 0 {
				return true
			}
			continue
		}
		if traitAttributes(t)[name] ||
			name == attrFollowRange && onlySpawnBonus(c, m.BaseFollowRange()) {
			continue
		}
		return true
	}
	return false
}

var horseAttrs = map[string]bool{
	attrMaxHealth: true, "minecraft:movement_speed": true, "minecraft:jump_strength": true,
}
