package entity

import (
	"math"
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func animalOwner(tag nbt.Tag) (uuid.UUID, bool) {
	if id, ok := nbt.UUIDElement(tag); ok {
		return id, true
	}
	text, ok := tag.(nbt.String)
	if !ok || len(text) != 36 {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(string(text))
	return id, err == nil
}

func (m *Mob) SaveTo(tag nbt.Compound, gameTime func() int64) {
	m.SaveEntityFields(tag)
	m.SaveWith(tag, gameTime, tag["attributes"], nil, nil, nil)
	for key, value := range tag {
		tag[key] = nbt.PlainCopy(value)
	}
}

func (m *Mob) SaveWith(tag nbt.CompoundTag, gameTime func() int64, keptAttributes nbt.Tag, attributes, leash, raider func()) {
	c := mobCodec{tag: tag.Entries(), out: tag, now: gameTime, leash: leash, raider: raider}
	m.healthField(c)
	m.saveHurtBy(tag)
	var sleepingPos nbt.IntArray
	if m.Type == TypeVillager && m.Sleeping {
		bed := m.vb.sleepPos
		sleepingPos = nbt.IntArray{bed.X, bed.Y, bed.Z}
	}
	m.SaveWithSleepingPos(tag, func() {
		var list nbt.Tag = nbt.List{Elem: nbt.TypeCompound}
		if keptAttributes != nil {
			list = nbt.Copy(keptAttributes)
		}
		if IsEquine(m.Type) {
			list = horseAttributesTag(m)
		}
		if m.Type == TypeWolf {
			list = wolfAttributesTag(m, list)
		}
		if Family(m.Type) == TypeZombie {
			list = zombieAttributesTag(m, list)
		} else if spawned, ok := spawnBonusAttributes(m, list); ok {
			list = spawned
		}
		if m.IsShulker() {
			list = shulkerAttributesTag(m, list)
		}
		tag.Set("attributes", list)
		if attributes != nil {
			attributes()
		}
		m.effectFields(c)
	}, sleepingPos)
	m.fields(c)
}

func (m *Mob) LoadFrom(compound nbt.Compound, w World, gameTime func() int64) {
	c := mobCodec{tag: compound, load: true, w: w, now: gameTime}
	m.LivingState.LoadFrom(compound)
	m.loadHurtBy(compound)
	// Restore the leader bonus before loading the health it caps.
	if Family(m.Type) == TypeZombie {
		if t, ok := zombieTraitsOfTag(compound); ok {
			m.SetTraits(t)
		}
	}
	m.readRolledAttributes(compound)
	m.loadPandaGenes(compound)
	m.restoreFirst(c)
	m.loadAttributes(compound)
	m.healthField(c)
	m.entityFields(c)
	m.fields(c)
	if IsLlama(m.Type) {
		m.Horse.Strength = max(1, min(m.Horse.Strength, llamaMaxStrength))
		m.Horse.Variant = max(0, min(m.Horse.Variant, llamaVariants-1))
	}
	if m.Horse.Chest {
		m.fitChest()
		registry.LoadSlottedItems(compound, m.Horse.Items)
	}
	m.effectFields(c)
	if m.Type == TypeZombieVillager {
		difficulty := rules.DifficultyNormal
		if w != nil {
			difficulty = w.Difficulty()
		}
		m.loadCure(compound, difficulty)
	}
	m.absorptionField(c)
	m.InvalidateMetadata()
	m.cacheAttributeDimensions()
	m.equipmentRevision++
}

func (m *Mob) effectFields(c mobCodec) {
	var saved nbt.Tag
	if !c.load {
		if effects := effect.Encode(m.AllEffects()); effects != nil {
			saved = *effects
		}
	}
	c.field("active_effects", saved, func(t nbt.Tag) {
		if list, ok := t.(nbt.List); ok {
			m.RestoreEffects(effect.Decode(list))
			if m.attrs == nil && slices.ContainsFunc(m.effects.All(), func(in effect.Instance) bool { return rules.HasEffectModifier(in.ID) }) {
				stored, _ := nbt.Get[nbt.List](c.tag, "attributes")
				m.SetAttributes(m.BuildAttributes(stored))
			}
		}
	})
}

func (m *Mob) loadEquipment(tag nbt.Tag) {
	if saved, ok := tag.(nbt.CompoundTag); ok {
		equipment := saved.Entries()
		m.SetEquipment(protocol.EquipMainHand, StoredSlot(equipment, "mainhand"))
		m.SetEquipment(protocol.EquipOffHand, StoredSlot(equipment, "offhand"))
		for i, slot := range ArmorSlotNames {
			m.SetEquipment(protocol.EquipFeet+i, StoredSlot(equipment, slot))
		}
		m.SetEquipment(protocol.EquipBody, StoredSlot(equipment, "body"))
		m.SetEquipment(protocol.EquipSaddle, StoredSlot(equipment, "saddle"))
	}
}

func Ageable(t MobType) bool {
	switch t {
	case TypeChicken, TypeCow, TypeMooshroom, TypePig, TypeSheep, TypeTurtle, TypeHappyGhast, TypeCamel, TypeCamelHusk, TypeHorse, TypeDonkey, TypeMule, TypeLlama, TypeTraderLlama, TypeSkeletonHorse, TypeZombieHorse, TypeVillager, TypeRabbit, TypeWolf,
		TypeArmadillo, TypeSniffer, TypeCat, TypeOcelot, TypePanda, TypePolarBear, TypeGoat, TypeHoglin, TypeStrider, TypeBee, TypeSulfurCube, TypeAxolotl, TypeNautilus, TypeZombieNautilus, TypeDolphin, TypeFrog, TypeFox, TypeSquid, TypeGlowSquid, TypeWanderingTrader:
		return true
	}
	return false
}

func savesAge(t MobType) bool {
	return Ageable(t) && kindOf(t).babyable
}

func DyeOfColour(colour string) uint8 {
	for dye, name := range registry.DyeNames {
		if colour == name {
			return uint8(dye)
		}
	}
	return 0
}

func colourOfDye(dye uint8) string {
	if int(dye) < len(registry.DyeNames) {
		return registry.DyeNames[dye]
	}
	return "white"
}

func registryEntryOr(tag nbt.Tag, registryName, fallback string) string {
	name, ok := tag.(nbt.String)
	if !ok {
		return fallback
	}
	entry := string(name)
	if !strings.Contains(entry, ":") {
		entry = "minecraft:" + entry
	}
	if r, ok := registry.Get(registryName); !ok || r.ID(entry) < 0 {
		return fallback
	}
	return entry
}

func (m *Mob) DropChancesTag() *nbt.OrderedCompound {
	chances := &nbt.OrderedCompound{}
	order := m.dropChancesOrder
	if order == nil {
		order = defaultDropChancesOrder
	}
	for _, i := range order.slots {
		var name string
		var chance float32
		switch {
		case i < len(LootSlotNames):
			name, chance = LootSlotNames[i], m.DropChances[i]
		case i == 6:
			name, chance = "body", m.BodyDropChance
		default:
			name, chance = "saddle", m.SaddleDropChance
		}
		if chance != equipmentDropChance {
			chances.Set(name, nbt.Float(chance))
		}
	}
	return chances
}

func ReadDropChances(compound nbt.Compound) (chances [6]float32, body, saddle float32) {
	chances, body, saddle = DefaultDropChances(), equipmentDropChance, equipmentDropChance
	read := func(name string, to *float32) {
		if chance, ok := nbt.FloatField(compound, name); ok && chance >= 0 && !math.IsInf(float64(chance), 0) {
			*to = chance
		}
	}
	for i, slot := range LootSlotNames {
		read(slot, &chances[i])
	}
	read("body", &body)
	read("saddle", &saddle)
	return chances, body, saddle
}

func equipmentTag(m *Mob) *nbt.OrderedCompound {
	equipment := &nbt.OrderedCompound{}
	if !m.MainHand.Empty() {
		equipment.Set("mainhand", registry.StackTag(m.MainHand))
	}
	if !m.OffHand.Empty() {
		equipment.Set("offhand", registry.StackTag(m.OffHand))
	}
	for i, slot := range ArmorSlotNames {
		if !m.Worn[i].Empty() {
			equipment.Set(slot, registry.StackTag(m.Worn[i]))
		}
	}
	if !m.Body.Empty() {
		equipment.Set("body", registry.StackTag(m.Body))
	}
	if saddle := m.SaddleSlot(); !saddle.Empty() {
		equipment.Set("saddle", registry.StackTag(saddle))
	}

	return equipment
}

func StoredSlot(equipment nbt.Compound, slot string) protocol.ItemStack {
	tag, ok := nbt.Get[nbt.Compound](equipment, slot)
	if !ok {
		return protocol.ItemStack{}
	}
	stack, _ := registry.StoredStackPartial(tag)
	return stack
}

func boolTag(v bool) nbt.Byte {
	if v {
		return 1
	}
	return 0
}

func clampToShort(v int) int16 {
	return int16(min(max(v, -32768), 32767))
}

func clampToByte(v int) uint8 {
	return uint8(min(max(v, 0), 255))
}
