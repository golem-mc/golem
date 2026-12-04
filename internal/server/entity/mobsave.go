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

func animalOwnerUUID(tag nbt.Compound) (uuid.UUID, bool) {
	if id, ok := nbt.UUIDField(tag, "Owner"); ok {
		return id, true
	}
	text, ok := nbt.Get[nbt.String](tag, "Owner")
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
	tag.Set("Health", nbt.Float(m.Health))
	m.saveHurtBy(tag)
	var sleepingPos nbt.IntArray
	if m.Type == TypeVillager && m.Sleeping {
		bed := m.vb.sleepPos
		sleepingPos = nbt.IntArray{bed.X, bed.Y, bed.Z}
	}
	m.SaveWithSleepingPos(tag, func() {
		if keptAttributes != nil {
			tag.Set("attributes", nbt.Copy(keptAttributes))
		} else {
			tag.Set("attributes", nbt.List{Elem: nbt.TypeCompound})
		}
		if IsEquine(m.Type) {
			tag.Set("attributes", horseAttributesTag(m))
		}
		if m.Type == TypeWolf {
			tag.Set("attributes", wolfAttributesTag(m, tag.Entries()["attributes"]))
		}
		if Family(m.Type) == TypeZombie {
			tag.Set("attributes", zombieAttributesTag(m, tag.Entries()["attributes"]))
		} else if list, ok := spawnBonusAttributes(m, tag.Entries()["attributes"]); ok {
			tag.Set("attributes", list)
		}
		if m.IsShulker() {
			tag.Set("attributes", shulkerAttributesTag(m, tag.Entries()["attributes"]))
		}
		if attributes != nil {
			attributes()
		}
		if effects := effect.Encode(m.AllEffects()); effects != nil {
			tag.Set("active_effects", *effects)
		}
	}, sleepingPos)
	c := mobCodec{tag: tag.Entries(), out: tag}
	m.absorptionFields(c)
	if equipment := equipmentTag(m); len(equipment.Entries()) > 0 {
		tag.Set("equipment", equipment)
	}
	m.mobFields(c, leash)
	m.ageFields(c, nil)
	if IsAnimal(m.Type) {
		m.animalFields(c)
	}
	m.sizeFields(c)

	if m.Type == TypeWanderingTrader && m.Offers != nil {
		m.offersFields(c)
	}
	m.kindFields(c, raider)
	m.dragonFields(tag, false)
	m.pandaFields(tag, false)
	if m.Type == TypeTadpole {
		m.tadpoleBrainFields(tag, false)
	}
	if IsNautilus(m.Type) {
		m.nautilusFields(tag, false)
	}
	if m.Type == TypeWolf {
		m.collarFields(c)
	}
	if m.Variant != "" {
		m.variantFields(c, false)
	}
	if m.Type == TypeCat {
		m.collarFields(c)
	}
	if m.Type == TypeSheep {
		m.sheepFields(c)
	}
	if m.Type == TypeParrot {
		m.parrotFields(c)
	}
	if m.Type == TypeSniffer {
		m.snifferFields(tag, false)
	}
	if m.Type == TypeAxolotl {
		m.axolotlScalarFields(c)
		memories := m.newMemoryMap()
		if m.axolotl.huntingCooldown > 0 {
			memories.Set("minecraft:has_hunting_cooldown", memoryTag(nbt.Byte(1), int64(m.axolotl.huntingCooldown)))
		}
		if m.axolotl.playDead > 0 {
			memories.Set("minecraft:play_dead_ticks", memoryTag(nbt.Int(m.axolotl.playDead)))
		}
		if m.axolotl.temptationCooldown > 0 {
			memories.Set("minecraft:temptation_cooldown_ticks", memoryTag(nbt.Int(m.axolotl.temptationCooldown)))
		}
		tag.Set("Brain", brainTag(memories))
	}
	if m.IsFish() || m.Type == TypeTadpole {
		m.fishFields(c)
	}
	if m.Type == TypeTadpole {
		m.tadpoleFields(tag, false)
	}
	if m.Type == TypeBee {
		m.beeFields(c)
	}
	if m.Type == TypeMooshroom {
		tag.Set("Type", nbt.String(m.Mushroom))
		tag.Delete("stew_effects")
		if m.StewEffects != nil {
			list := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{}}
			for _, e := range m.StewEffects {
				entry := nbt.NewOrderedCompound(2)
				entry.Set("id", nbt.String(registry.MobEffectName(e.Effect)))
				entry.Set("duration", nbt.Int(e.Duration))
				list.Items = append(list.Items, entry)
			}
			tag.Set("stew_effects", list)
		}
	}
	if x, y, z, bound := m.CreakingHome(); bound {
		tag.Set("home_pos", nbt.IntArray{x, y, z})
	}
	if m.Type == TypeCreeper {
		m.creeperFields(c)
	}
	if m.IsGhast() {
		m.ghastFields(c)
	}
	if m.Type == TypeEnderman {
		if state := m.CarriedBlock(); state != 0 {
			tag.Set("carriedBlockState", registry.BlockStateCodecTag(state))
		}
	}
	if m.HasAnger() {
		m.angerFields(c, gameTime)
	}
	if m.Type == TypeWolf && m.SoundVariant != "" {
		m.variantFields(c, true)
	}
	if m.Type == TypePhantom {
		m.phantomFields(c)
	}

	if m.Type == TypeVillager {
		m.saveBrain(tag)
		if m.Offers != nil {
			m.offersFields(c)
		}
		m.putInventory(tag)
		m.villagerFields(c)
		m.saveFood(tag)
		m.saveGossip(tag)
		tag.Set("LastRestock", nbt.Long(m.vb.lastRestock))
		tag.Set("LastGossipDecay", nbt.Long(m.vg.lastDecay))
		tag.Set("RestocksToday", nbt.Int(m.vb.restocksToday))
	}

	if m.Type == TypeEvoker || m.Type == TypeIllusioner {
		m.spellFields(c)
	}
	if m.Type == TypeRavager {
		m.ravagerFields(c)
	}
	if m.Type == TypeVex {
		m.vexFields(c)
	}
	if m.Johnny {
		m.johnnyFields(c)
	}
	if m.Type == TypeZombieVillager {
		m.villagerFields(c)
		if m.Offers != nil {
			m.offersFields(c)
		}
		m.saveCure(tag)
	}
	if m.Type == TypeSkeleton {
		m.skeletonFields(c)
	}
	if m.Type == TypePiglin || m.Type == TypePillager || m.Type == TypeWanderingTrader {
		m.putInventory(tag)
	}
}

func (m *Mob) LoadFrom(compound nbt.Compound, w World, gameTime func() int64) {
	c := mobCodec{tag: compound, load: true}
	m.LivingState.LoadFrom(compound)
	m.loadHurtBy(compound)
	m.dragonFields(compound, true)
	m.pandaFields(compound, true)
	m.loadDeathLootTable(compound)
	if Family(m.Type) == TypeZombie {
		if t, ok := zombieTraitsOfTag(compound); ok {
			m.SetTraits(t)
		}
	}
	m.readRolledAttributes(compound)
	if m.Size > 0 {
		m.sizeFields(c)
	}
	if m.Type == TypeWolf || m.Type == TypeCat || IsNautilus(m.Type) || m.Type == TypeParrot {
		if owner, ok := animalOwnerUUID(compound); ok {
			m.Tamable.Tame, m.Tamable.Owner = true, owner
			if m.Type == TypeWolf {
				m.MaxHealth = 40
				m.syncMaxHealth()
			}
		}
		m.collarFields(c)
	}
	if v, ok := nbt.IntValue(compound["RabbitType"]); ok && m.Type == TypeRabbit && ValidRabbitType(v) {
		m.RabbitType = v
	}
	m.loadAttributes(compound)
	if health, ok := nbt.FloatField(compound, "Health"); ok {
		m.Health = min(max(float64(health), 0), m.healthCap())
	}
	if air, ok := nbt.IntField(compound, "Air"); ok {
		m.AirSupply = int(air)
	}
	m.FallDistance = max(0, nbt.DoubleFieldOr(compound, "fall_distance",
		nbt.DoubleFieldOr(compound, "FallDistance", 0)))
	if IsEquine(m.Type) {
		m.Horse.Owner, _ = animalOwnerUUID(compound)
	}
	if m.Type == TypeSheep {
		m.sheepFields(c)
	}
	if m.Type == TypeSulfurCube {
		m.FromBucket = nbt.BoolField(compound, "from_bucket")
	}
	if m.Type == TypeParrot {
		m.parrotFields(c)
	}
	if m.Type == TypeSniffer {
		m.snifferFields(compound, true)
	}
	if m.Type == TypeAxolotl {
		m.axolotlScalarFields(c)
		brain, _ := nbt.Get[nbt.Compound](compound, "Brain")
		memories, _ := nbt.Get[nbt.Compound](brain, "memories")
		cooldown, _ := nbt.Get[nbt.Compound](memories, "minecraft:has_hunting_cooldown")
		m.axolotl.huntingCooldown = 0
		if nbt.BoolField(cooldown, "value") {
			m.axolotl.huntingCooldown, _ = nbt.LongValue(cooldown["ttl"])
		}
		playDead, _ := nbt.Get[nbt.Compound](memories, "minecraft:play_dead_ticks")
		playTicks, _ := nbt.IntValue(playDead["value"])
		m.axolotl.playDead = int(playTicks)
		temptation, _ := nbt.Get[nbt.Compound](memories, "minecraft:temptation_cooldown_ticks")
		temptTicks, _ := nbt.IntValue(temptation["value"])
		m.axolotl.temptationCooldown = int(temptTicks)
	}
	if m.IsFish() || m.Type == TypeTadpole {
		m.fishFields(c)
	}
	if m.Type == TypeBee {
		m.beeFields(c)
	}
	if m.Type == TypeFox {
		if name, ok := nbt.Get[nbt.String](compound, "Type"); ok {
			m.Fox.Variant = FoxVariantByName(string(name))
		}
		m.Fox.Trusted = nil
		if list, ok := nbt.Get[nbt.List](compound, "Trusted"); ok {
			for _, item := range list.Items {
				if words, ok := item.(nbt.IntArray); ok {
					if id, ok := nbt.UUIDFromIntArray(words); ok {
						m.FoxTrust(id)
					}
				}
			}
		}
	}
	if m.Type == TypeMooshroom {
		if kind, ok := nbt.Get[nbt.String](compound, "Type"); ok && kind == "brown" {
			m.Mushroom = "brown"
		}
		m.StewEffects = readMooshroomStewEffects(compound)
	}
	if m.Type == TypeCreeper {
		m.creeperFields(c)
	}
	if m.IsGhast() {
		m.ghastFields(c)
	}
	if m.Type == TypeEnderman {
		m.SetCarriedBlock(0)
		if block, ok := compound[BlockStateKeyCarried]; ok {
			name, props := registry.BlockStateOf(block)
			if state, found := registry.FindState(registry.Qualify(name), props); found && state != 0 {
				m.SetCarriedBlock(state)
			}
		}
	}
	if m.HasAnger() {
		m.angerFields(c, gameTime)
	}
	if m.Type == TypePhantom {
		m.phantomFields(c)
	}
	if m.Type == TypeEvoker || m.Type == TypeIllusioner {
		m.spellFields(c)
	}
	if m.Type == TypeRavager {
		m.ravagerFields(c)
	}
	if m.Type == TypeVex {
		m.vexFields(c)
	}
	if m.Type == TypeVindicator {
		m.johnnyFields(c)
	}
	if m.Type == TypeZombieVillager || m.Type == TypeVillager {
		m.villagerFields(c)
	}
	if m.Type == TypeVillager {
		m.loadBrain(compound)
		m.loadSleepingPos(compound)
		m.loadFood(compound)
	}
	if m.Type == TypeVillager || m.Type == TypeZombieVillager || m.Type == TypeWanderingTrader {
		m.offersFields(c)
	}
	if m.IsCreaking() {
		if home, ok := nbt.Get[nbt.IntArray](compound, "home_pos"); ok && len(home) == 3 {
			m.CreakingBind(home[0], home[1], home[2])
		}
	} else if radius, ok := nbt.IntField(compound, "home_radius"); ok && radius >= 0 {
		var x, y, z int32
		if home, ok := nbt.Get[nbt.IntArray](compound, "home_pos"); ok && len(home) == 3 {
			x, y, z = home[0], home[1], home[2]
		}
		m.RestrictTo(x, y, z, int32(radius))
	}
	if m.Type == TypeSkeleton {
		m.skeletonFields(c)
	}
	m.ageFields(c, w)
	if IsAnimal(m.Type) {
		m.animalFields(c)
	}
	m.scalarFields(compound, true)
	if m.Type == TypeTadpole {
		m.tadpoleFields(compound, true)
		m.tadpoleBrainFields(compound, true)
	}
	if IsNautilus(m.Type) {
		m.nautilusFields(compound, true)
	}
	if IsLlama(m.Type) {
		m.Horse.Strength = max(1, min(m.Horse.Strength, llamaMaxStrength))
		m.Horse.Variant = max(0, min(m.Horse.Variant, llamaVariants-1))
	}
	if m.Horse.Chest {
		m.fitChest()
		registry.LoadSlottedItems(compound, m.Horse.Items)
	}
	m.variantFields(c, true)
	m.loadEquipment(compound["equipment"])
	if m.Type == TypePiglin || m.Type == TypePillager || m.Type == TypeWanderingTrader {
		m.loadInventory(compound)
	}
	if chances, ok := nbt.Get[nbt.Compound](compound, "drop_chances"); ok {
		m.DropChances, m.BodyDropChance, m.SaddleDropChance = ReadDropChances(chances)
	}
	if list, ok := nbt.Get[nbt.List](compound, "active_effects"); ok {
		m.RestoreEffects(effect.Decode(list))
		if m.attrs == nil && slices.ContainsFunc(m.effects.All(), func(in effect.Instance) bool { return rules.HasEffectModifier(in.ID) }) {
			saved, _ := nbt.Get[nbt.List](compound, "attributes")
			m.SetAttributes(m.BuildAttributes(saved))
		}
	}
	if m.Type == TypeZombieVillager {
		difficulty := rules.DifficultyNormal
		if w != nil {
			difficulty = w.Difficulty()
		}
		m.loadCure(compound, difficulty)
	}
	m.absorptionFields(c)
	m.InvalidateMetadata()
	m.cacheAttributeDimensions()
	m.equipmentRevision++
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

func (m *Mob) loadDeathLootTable(compound nbt.Compound) {
	m.DeathLootTable = ""
	if name, ok := nbt.Get[nbt.String](compound, "DeathLootTable"); ok {
		m.DeathLootTable = string(name)
		if !strings.Contains(m.DeathLootTable, ":") {
			m.DeathLootTable = "minecraft:" + m.DeathLootTable
		}
	}
	m.DeathLootTableSeed = 0
	if v, ok := compound["DeathLootTableSeed"]; ok {
		m.DeathLootTableSeed, _ = nbt.LongValue(v)
	}
}

var MobSavedKeys = []string{
	"HasVisualFire", "Invul", "BatFlags", "DarkTicksRemaining", "Inventory", "Items", "stew_effects",
	"ChestedHorse", "Strength", "DespawnDelay", "LastPoseTick", "IsImmuneToZombification",
	"AttachFace", "Peek", "state", "scute_time", "DuplicationCooldown", "listener", "anger",
	"MainGene", "HiddenGene", "DragonPhase", "DragonDeathTime", "sitting_damage_received",
	"HurtTime", "DeathTime", "FallFlying", "current_impulse_context_reset_grace_time", "Brain",
	"fall_distance", "FallDistance", "data",
	"Air", "NoGravity", "TicksFrozen", "Health", "AbsorptionAmount", "PersistenceRequired",
	"CanPickUpLoot", "DeathLootTable", "DeathLootTableSeed",
	"home_pos", "home_radius", "has_egg", "Color", "Sheared", "EggLayTime", "IsChickenJockey",
	"IsBaby", "CanBreakDoors", "Age", "ForcedAge", "AgeLocked", "InLove", "LoveCause", "variant", "sound_variant", "NoAI", "Silent", "Glowing", "LeftHanded",
	"RabbitType", "MoreCarrotTicks", "IsScreamingGoat", "HasLeftHorn", "HasRightHorn", "GotFish", "Moistness", "Trusting",
	"CollarColor", "PuffState", "anchor_pos", "size",
	"Invulnerable", "FromBucket", "from_bucket", "pickup_timer", "fuse", "type", "HasNectar", "HasStung",
	"sleeping_pos", "hive_pos", "flower_pos", "TicksSincePollination", "CannotEnterHiveTicks", "CropsGrownSincePollination",
	"weather_state", "next_weather_age", "equipment", "drop_chances", "sheared", "Offers", "FoodLevel", "LastRestock", "LastGossipDecay", "Gossips", "RestocksToday", "VillagerData", "VillagerDataFinalized", "AssignProfessionWhenSpawned", "Type",
	"PlayerCreated", "Pumpkin", "ConversionTime", "ConversionPlayer", "Xp", "Size", "wasOnGround", "InWaterTime", "DrownedConversionTime", "StrayConversionTime", "FreezingTime",
	"ignited", "powered", "Fuse", "ExplosionRadius", "ExplosionPower", "active_effects",
	"Tame", "Bred", "Temper", "Owner", "EatingHaystack", "Variant", "Lifetime", "SkeletonTrap", "SkeletonTrapTime",
	"SpellTicks", "AttackTick", "StunTick", "RoarTick", "bound_pos", "life_ticks", "owner",
	"patrol_target", "Patrolling", "PatrolLeader", "wander_target", "Johnny", "carriedBlockState", "anger_end_time", "angry_at", "AngerTime", "Sitting", "Sleeping", "Crouching", "Trusted",
	"last_hurt_by_player", "last_hurt_by_player_memory_time", "last_hurt_by_mob", "ticks_since_last_hurt_by_mob",
	"TimeInOverworld", "CannotHunt", "CannotBeHunted", "still_timeout",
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
	return Ageable(t) && kinds[t].babyable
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

func registryEntryOr(compound nbt.Compound, key, registryName, fallback string) string {
	name, ok := nbt.Get[nbt.String](compound, key)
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

func villagerDataTag(v VillagerData) *nbt.OrderedCompound {
	tag := nbt.NewOrderedCompound(3)
	tag.Set("type", nbt.String(v.Type))
	tag.Set("profession", nbt.String(v.Profession))
	tag.Set("level", nbt.Int(v.Level))
	return tag
}

func blockPosTag(compound nbt.Compound, key string) *[3]int32 {
	arr, ok := compound[key].(nbt.IntArray)
	if !ok || len(arr) != 3 {
		return nil
	}
	return &[3]int32{arr[0], arr[1], arr[2]}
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
