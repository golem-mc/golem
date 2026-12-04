package entity

import (
	"github.com/golem-mc/golem/internal/server/merchant"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type mobFieldPolicy uint16

const (
	mobOmitZero mobFieldPolicy = 1 << iota
	mobKeepAbsent
	mobOnlyTrue
	mobInvert
	mobOmitNonPositive
	mobTemper
	mobDefaultZero
	mobPositive
	mobStrictInt
	mobDefaultTrue
)

type mobCodec struct {
	tag  nbt.Compound
	load bool
	out  nbt.CompoundTag
}

func (m *Mob) scalarFields(tag nbt.Compound, load bool) {
	c := mobCodec{tag: tag, load: load}
	m.entityFields(c)
	m.mobFields(c, nil)
	m.kindFields(c, nil)
}

func (m *Mob) SaveEntityFields(tag nbt.CompoundTag) {
	tag.Set("Air", nbt.Short(clampToShort(m.AirSupply)))
	tag.Set("fall_distance", nbt.Double(m.FallDistance))
	m.entityFields(mobCodec{tag: tag.Entries(), out: tag})
}

func (m *Mob) entityFields(c mobCodec) {
	c.flag("Invulnerable", &m.Invulnerable, 0)
	c.flag("Silent", &m.Silent, mobOmitZero)
	c.flag("NoGravity", &m.NoGravity, mobOmitZero)
	c.flag("Glowing", &m.Glowing, mobOmitZero)
	mobInteger(&c, "TicksFrozen", &m.TicksFrozen, mobOmitNonPositive)
	c.flag("HasVisualFire", &m.VisualFire, mobOmitZero)
	if c.load {
		m.CustomData = nil
		if data, ok := nbt.Get[nbt.Compound](c.tag, "data"); ok && len(data) > 0 {
			m.CustomData = nbt.Copy(data).(nbt.Compound)
		}
	} else if len(m.CustomData) > 0 {
		c.set("data", nbt.Copy(m.CustomData))
	}
}

func (m *Mob) mobFields(c mobCodec, leash func()) {
	var pickupPolicy mobFieldPolicy
	if m.isPiglin() {
		pickupPolicy = mobDefaultTrue
	}
	pickup := &m.CanPickUpLoot
	if !c.load {
		enabled := m.LootPickupEnabled()
		pickup = &enabled
	}
	c.flag("CanPickUpLoot", pickup, pickupPolicy)
	c.flag("PersistenceRequired", &m.Persistence, 0)
	if !c.load {
		if chances := m.DropChancesTag(); len(chances.Entries()) > 0 {
			c.set("drop_chances", chances)
		}
		if leash != nil {
			leash()
		}
		if x, y, z, radius, ok := m.HomeRestriction(); ok {
			c.set("home_radius", nbt.Int(radius))
			c.set("home_pos", nbt.IntArray{x, y, z})
		}
	}
	if c.load && m.Type == TypePillager {
		m.CanPickUpLoot = true
	}
	c.flag("LeftHanded", &m.LeftHanded, 0)
	if !c.load {
		if m.DeathLootTable != "" {
			c.set("DeathLootTable", nbt.String(m.DeathLootTable))
		}
		if m.DeathLootTableSeed != 0 {
			c.set("DeathLootTableSeed", nbt.Long(m.DeathLootTableSeed))
		}
	}
	c.flag("NoAI", &m.NoAI, mobOmitZero)
}

func (m *Mob) kindFields(c mobCodec, raider func()) {
	load := c.load
	if m.Type == TypeWolf || m.Type == TypeCat || IsNautilus(m.Type) || m.Type == TypeParrot {
		if !load && m.Tamable.Owner != uuid.Nil {
			c.set("Owner", nbt.UUIDToIntArray(m.Tamable.Owner))
		}
		c.flag("Sitting", &m.Tamable.OrderedToSit, 0)
		if load {
			m.Tamable.SittingPose = m.Tamable.OrderedToSit
		}
	}
	if isRaiderType(m.Type) {
		c.optionalPos("patrol_target", &m.PatrolTarget)
		c.flag("PatrolLeader", &m.PatrolLeader, 0)
		c.flag("Patrolling", &m.Patrolling, 0)
		if !load && raider != nil {
			raider()
		}
	}
	switch m.Type {
	case TypeSulfurCube:
		mobInteger(&c, "pickup_timer", &m.sulfur.pickupTimer, 0)
		if !load {
			c.set("from_bucket", boolTag(m.FromBucket))
		}
		fuse := -1
		if m.sulfur.primed {
			fuse = m.sulfur.fuse
		}
		mobInteger(&c, "fuse", &fuse, 0)
		m.sulfur.primed, m.sulfur.fuse = fuse >= 0, max(fuse, 0)
		if c.load && fuse >= 0 {
			m.sulfur.maxFuse = fuse
		}
	case TypeDolphin:
		if load {
			m.dolphin.moistness = dolphinMaxMoistness
		}
		c.flag("GotFish", &m.dolphin.gotFish, 0)
		mobInteger(&c, "Moistness", &m.dolphin.moistness, 0)
	case TypeSheep:
		c.flag("Sheared", &m.Sheared, mobKeepAbsent)
	case TypeCamel, TypeCamelHusk, TypeHorse, TypeDonkey, TypeMule, TypeSkeletonHorse, TypeZombieHorse, TypeLlama, TypeTraderLlama:
		c.flag("EatingHaystack", &m.Horse.Eating, 0)
		c.flag("Bred", &m.Horse.Bred, 0)
		mobInteger(&c, "Temper", &m.Horse.Temper, mobTemper)
		tame := m.Horse.Tame || IsCamel(m.Type)
		c.flag("Tame", &tame, 0)
		if load {
			m.Horse.Tame = tame || IsCamel(m.Type)
		}
		if !load && m.Horse.Owner != uuid.Nil {
			c.set("Owner", nbt.UUIDToIntArray(m.Horse.Owner))
		}
		if m.Chested() {
			c.flag("ChestedHorse", &m.Horse.Chest, 0)
		}
		if !load {
			registry.PutSlottedItems(c.output(), m.Horse.Items, false)
		}
		switch {
		case IsCamel(m.Type):
			m.camelFields(&c)
		case IsLlama(m.Type):
			mobInteger(&c, "Variant", &m.Horse.Variant, 0)
			mobInteger(&c, "Strength", &m.Horse.Strength, 0)
		case m.Type == TypeHorse:
			mobInteger(&c, "Variant", &m.Horse.Variant, 0)
		case m.Type == TypeSkeletonHorse:
			c.flag("SkeletonTrap", &m.Horse.Trap, 0)
			mobInteger(&c, "SkeletonTrapTime", &m.Horse.TrapTime, 0)
		}
		if m.Type == TypeTraderLlama {
			mobInteger(&c, "DespawnDelay", &m.DespawnDelay, 0)
		}
	case TypeWither:
		mobInteger(&c, "Invul", &m.wither.invul, 0)
	case TypeHoglin:
		c.flag("IsImmuneToZombification", &m.ZombificationImmune, 0)
		mobInteger(&c, "TimeInOverworld", &m.hoglin.inOverworld, mobDefaultZero)
		c.flag("CannotBeHunted", &m.hoglin.CannotBeHunted, 0)
	case TypePiglin, TypePiglinBrute:
		c.flag("IsImmuneToZombification", &m.barter.Immune, 0)
		mobInteger(&c, "TimeInOverworld", &m.barter.inOverworld, mobDefaultZero)
		if m.Type == TypePiglin {
			if !load {
				c.set("IsBaby", boolTag(m.IsBaby()))
			}
			c.flag("CannotHunt", &m.barter.CannotHunt, 0)
		}
		m.piglinBrainFields(c.output(), load)
	case TypeGoat:
		c.flag("IsScreamingGoat", &m.Goat.Screaming, 0)
		m.goatBrainFields(c.output(), c.load)
		c.flag("HasLeftHorn", &m.Goat.NoLeftHorn, mobInvert|mobKeepAbsent)
		c.flag("HasRightHorn", &m.Goat.NoRightHorn, mobInvert|mobKeepAbsent)
	case TypeFox:
		if !load {
			trusted := nbt.List{Elem: nbt.TypeIntArray}
			for _, id := range m.Fox.Trusted {
				trusted.Items = append(trusted.Items, nbt.UUIDToIntArray(id))
			}
			c.set("Trusted", trusted)
		}
		c.flag("Sleeping", &m.Fox.Sleeping, 0)
		if !load {
			c.set("Type", nbt.String(FoxVariantName(m.Fox.Variant)))
		}
		c.flag("Sitting", &m.Fox.Sitting, 0)
		c.flag("Crouching", &m.Fox.Crouching, 0)
	case TypeOcelot:
		c.flag("Trusting", &m.Trusting, 0)
	case TypeArmadillo:
		m.armadilloFields(&c)
	case TypeAllay:
		m.allayFields(&c)
	case TypeHappyGhast:
		mobInteger(&c, "still_timeout", &m.stillTimeout, mobDefaultZero)
	case TypeCopperGolem:
		m.copperGolemFields(&c)
	case TypeChicken:
		c.flag("IsChickenJockey", &m.ChickenJockey, mobOnlyTrue)
		mobInteger(&c, "EggLayTime", &m.EggTimer, mobPositive)
	case TypeFrog:
		m.frogBrainFields(c.output(), c.load)
	case TypeTurtle:
		c.requiredHomePos(&m.Home)
		c.flag("has_egg", &m.HasEgg, 0)
	case TypeBogged:
		c.flag("sheared", &m.Sheared, 0)
	case TypeSnowGolem:
		c.flag("Pumpkin", &m.Sheared, mobInvert|mobKeepAbsent)
	case TypeIronGolem:
		c.flag("PlayerCreated", &m.PlayerCreated, 0)
	case TypeCreeper:
		c.flag("powered", &m.Powered, 0)
	case TypeRabbit:
		if !load {
			c.set("RabbitType", nbt.Int(m.RabbitType))
		}
		mobInteger(&c, "MoreCarrotTicks", &m.MoreCarrotTicks, 0)
	case TypeBat:
		if c.load {
			n, _ := nbt.ByteValue(c.tag["BatFlags"])
			m.Resting = n&1 != 0
		} else {
			c.flag("BatFlags", &m.Resting, 0)
		}
	case TypeGlowSquid:
		mobInteger(&c, "DarkTicksRemaining", &m.DarkTicks, mobDefaultZero)
	case TypeEndermite:
		mobInteger(&c, "Lifetime", &m.Life, mobDefaultZero)
	case TypeVillager:
		mobInteger(&c, "Xp", &m.VillagerXp, mobStrictInt)
	case TypeWanderingTrader:
		mobInteger(&c, "DespawnDelay", &m.DespawnDelay, mobDefaultZero)
		c.optionalPos("wander_target", &m.WanderTarget)
	case TypeWarden:
		m.wardenFields(c.output(), load)
	case TypeShulker:
		m.shulkerFields(c.output(), load)
	}
}

func (m *Mob) absorptionFields(c mobCodec) {
	mobTag(&c, "AbsorptionAmount", func() nbt.Float { return nbt.Float(m.Absorption) },
		func(v nbt.Float) { m.Absorption = max(float64(v), 0) })
}

func (m *Mob) ageFields(c mobCodec, w World) {
	if Family(m.Type) == TypeZombie {
		mobTag(&c, "InWaterTime", func() nbt.Int {
			if m.waterFluid.eyesIn {
				return nbt.Int(m.InWaterTime)
			}
			return nbt.Int(-1)
		}, func(v nbt.Int) { m.InWaterTime = int(v) })
		mobTag(&c, "DrownedConversionTime", func() nbt.Int {
			if m.DrownedConverting {
				return nbt.Int(m.DrownedConversionTime)
			}
			return nbt.Int(-1)
		}, func(v nbt.Int) {
			if v != -1 {
				m.DrownedConverting, m.DrownedConversionTime = true, int(v)
			}
		})
		mobTag(&c, "IsBaby", func() nbt.Byte { return boolTag(m.IsBaby()) },
			func(v nbt.Byte) { m.SetBaby(v != 0) })
		mobTag(&c, "CanBreakDoors", func() nbt.Byte { return boolTag(m.CanBreakDoors) },
			func(v nbt.Byte) { m.CanBreakDoors = v != 0 })
	} else if m.Type == TypeZoglin {
		mobTag(&c, "IsBaby", func() nbt.Byte { return boolTag(m.IsBaby()) },
			func(v nbt.Byte) { m.SetBaby(v != 0) })
	} else if savesAge(m.Type) {
		mobTag(&c, "Age", func() nbt.Int { return nbt.Int(m.BabyAge) },
			func(v nbt.Int) { m.SetAge(w, int(v)) })
		mobInteger(&c, "ForcedAge", &m.forcedAge, 0)
		c.flag("AgeLocked", &m.AgeLocked, 0)
	}
}

func (m *Mob) animalFields(c mobCodec) {
	mobInteger(&c, "InLove", &m.InLove, 0)
	if c.load {
		m.LoveCause, m.HasLoveCause = nbt.UUIDField(c.tag, "LoveCause")
		return
	}
	if m.HasLoveCause {
		c.set("LoveCause", nbt.UUIDToIntArray(m.LoveCause))
	}
}

func (m *Mob) sizeFields(c mobCodec) {
	if c.load {
		size, _ := nbt.IntField(c.tag, "Size")
		m.SetSize(int(size)+1, m.Type != TypeSulfurCube)
		return
	}
	if m.Size > 0 {
		c.set("Size", nbt.Int(m.Size-1))
		c.set("wasOnGround", boolTag(m.OnGround))
	}
}

func (m *Mob) creeperFields(c mobCodec) {
	if c.load {
		if nbt.BoolField(c.tag, "ignited") {
			m.Ignite()
		}
		return
	}
	c.set("ignited", boolTag(m.Ignited))
	mobShortValue(&c, "Fuse", &m.MaxSwell)
	mobByteValue(&c, "ExplosionRadius", &m.ExplosionRadius)
}

func (m *Mob) ghastFields(c mobCodec) {
	if c.load {
		power := 1
		if v, ok := nbt.ByteField(c.tag, "ExplosionPower"); ok {
			power = int(v)
		}
		m.SetGhastExplosionPower(power)
		return
	}
	c.set("ExplosionPower", nbt.Byte(clampToByte(m.GhastExplosionPower())))
}

func (m *Mob) phantomFields(c mobCodec) {
	if c.load {
		size, _ := nbt.IntField(c.tag, "size")
		m.SetPhantomSize(int(size))
		if anchor, ok := nbt.Get[nbt.IntArray](c.tag, "anchor_pos"); ok && len(anchor) == 3 {
			m.SetAnchorPos(anchor[0], anchor[1], anchor[2])
		}
		return
	}
	if x, y, z, ok := m.AnchorPos(); ok {
		c.set("anchor_pos", nbt.IntArray{x, y, z})
	}
	c.set("size", nbt.Int(int32(m.PhantomSize())))
}

func (m *Mob) spellFields(c mobCodec) {
	mobIntValue(&c, "SpellTicks", &m.spell.castTicks)
}

func (m *Mob) ravagerFields(c mobCodec) {
	mobIntValue(&c, "AttackTick", &m.ravager.attack)
	mobIntValue(&c, "StunTick", &m.ravager.stun)
	mobIntValue(&c, "RoarTick", &m.ravager.roar)
}

func (m *Mob) vexFields(c mobCodec) {
	if pos, ok := nbt.Get[nbt.IntArray](c.tag, "bound_pos"); c.load && ok && len(pos) == 3 {
		m.SetVexBound(pos[0], pos[1], pos[2])
	}
	if ticks, ok := nbt.IntField(c.tag, "life_ticks"); c.load && ok {
		m.SetVexLife(int(ticks))
	} else if !c.load {
		if ticks, limited := m.VexLife(); limited {
			c.set("life_ticks", nbt.Int(ticks))
		}
	}
	if c.load {
		if owner, ok := nbt.UUIDField(c.tag, "owner"); ok {
			m.SetVexOwnerUUID(owner)
		}
	} else {
		if owner := m.VexOwnerUUID(); owner != uuid.Nil {
			c.set("owner", nbt.UUIDToIntArray(owner))
		}
	}
}

func (m *Mob) johnnyFields(c mobCodec) {
	if c.load {
		if nbt.BoolField(c.tag, "Johnny") {
			m.MarkJohnny()
		}
		return
	}
	c.set("Johnny", boolTag(true))
}

func (m *Mob) fishFields(c mobCodec) {
	fromBucketFields(&c, &m.FromBucket, m.Type == TypeTadpole)
	if m.Type == TypeSalmon {
		mobTag(&c, "type", func() nbt.String { return nbt.String(SalmonSizeName(m.SalmonSize)) },
			func(v nbt.String) { m.SetSalmonVariant(SalmonSizeByName(string(v))) })
	}
	if m.Type == TypeTropicalFish {
		mobIntVariant(&c, func() nbt.Int { return nbt.Int(m.TropicalVariant) },
			func(v int32) { m.SetMetadataTropicalVariant(NormalizeTropicalVariant(v)) })
	}
	if m.Type == TypePufferfish {
		mobIntValue(&c, "PuffState", &m.puffer.state)
	}
}

func fromBucketFields(c *mobCodec, v *bool, tadpole bool) {
	if c.load {
		*v = nbt.BoolField(c.tag, "FromBucket") || tadpole
		return
	}
	c.set("FromBucket", boolTag(*v))
}

func mobIntVariant(c *mobCodec, save func() nbt.Int, load func(int32)) {
	if c.load {
		v, _ := nbt.IntValue(c.tag["Variant"])
		load(v)
		return
	}
	c.set("Variant", save())
}

func (m *Mob) beeFields(c mobCodec) {
	mem := m.BeeMemory()
	stung, nectar := m.HasStung(), m.HasNectar()
	if c.load {
		stung, nectar = nbt.BoolField(c.tag, "HasStung"), nbt.BoolField(c.tag, "HasNectar")
	} else {
		c.set("HasStung", boolTag(stung))
		c.set("HasNectar", boolTag(nectar))
	}
	m.SetBeeState(stung, nectar)
	mobTag(&c, "TicksSincePollination", func() nbt.Int { return nbt.Int(mem.NoNectar) }, func(v nbt.Int) { mem.NoNectar = int(v) })
	mobTag(&c, "CannotEnterHiveTicks", func() nbt.Int { return nbt.Int(mem.StayOut) }, func(v nbt.Int) { mem.StayOut = int(v) })
	mobTag(&c, "CropsGrownSincePollination", func() nbt.Int { return nbt.Int(mem.CropsGrown) }, func(v nbt.Int) { mem.CropsGrown = int(v) })
	if !c.load {
		if mem.Hive != nil {
			c.set("hive_pos", nbt.IntArray{mem.Hive[0], mem.Hive[1], mem.Hive[2]})
		}
		if mem.Flower != nil {
			c.set("flower_pos", nbt.IntArray{mem.Flower[0], mem.Flower[1], mem.Flower[2]})
		}
		return
	}
	mem.Hive, mem.Flower = blockPosTag(c.tag, "hive_pos"), blockPosTag(c.tag, "flower_pos")
	m.SetBeeMemory(mem)
}

func (m *Mob) angerFields(c mobCodec, gameTime func() int64) {
	if c.load {
		ticks, never := 0, false
		if end, ok := c.tag["anger_end_time"].(nbt.Long); ok {
			ticks, never = int(max(int64(end)-gameTime(), 0)), end == 0
		} else if legacy, ok := nbt.IntField(c.tag, "AngerTime"); ok {
			ticks = int(legacy)
		}
		target, hasTarget := nbt.UUIDField(c.tag, "angry_at")
		m.SetAnger(ticks, target, hasTarget)
		m.anger.neverAngered = never
		return
	}
	endTime := int64(-1)
	if ticks, _, _ := m.Anger(); ticks > 0 {
		endTime = gameTime() + int64(ticks)
	} else if m.anger.neverAngered {
		endTime = 0
	}
	c.set("anger_end_time", nbt.Long(endTime))
	if _, target, ok := m.Anger(); ok {
		c.set("angry_at", nbt.UUIDToIntArray(target))
	}
}

func (m *Mob) offersFields(c mobCodec) {
	if c.load {
		offers, _ := nbt.Get[nbt.CompoundTag](c.tag, "Offers")
		m.Offers = merchant.ReadOffers(offers)
		return
	}
	if m.Offers != nil {
		c.set("Offers", m.Offers)
	}
}

func (m *Mob) villagerFields(c mobCodec) {
	if !c.load {
		if m.Type == TypeVillager && m.vb.assignProfessionWhenSpawned {
			c.set("AssignProfessionWhenSpawned", nbt.Byte(1))
		}
		c.set("VillagerData", villagerDataTag(m.Villager))
		c.set("VillagerDataFinalized", boolTag(m.Villager.Finalized))
		return
	}
	if m.Type == TypeVillager {
		m.vb.assignProfessionWhenSpawned = nbt.BoolField(c.tag, "AssignProfessionWhenSpawned")
	}
	if c.load {
		if data, ok := nbt.Get[nbt.Compound](c.tag, "VillagerData"); ok {
			v := m.Villager
			if typ, ok := nbt.Get[nbt.String](data, "type"); ok {
				v.Type = registry.Qualify(string(typ))
			}
			if profession, ok := nbt.Get[nbt.String](data, "profession"); ok {
				v.Profession = registry.Qualify(string(profession))
			}
			if level, ok := nbt.IntValue(data["level"]); ok {
				v.Level = int(level)
			}
			if _, _, known := v.IDs(); known {
				m.Villager = v
			}
			m.Villager.Finalized = true
		}
		if nbt.BoolField(c.tag, "VillagerDataFinalized") {
			m.Villager.Finalized = true
		}
		return
	}
}

func (m *Mob) collarFields(c mobCodec) {
	if c.load {
		m.Collar = WolfDefaultCollar
		if dye, ok := nbt.IntValue(c.tag["CollarColor"]); ok {
			m.Collar = colourOfDye(uint8(dye))
		}
		return
	}
	c.set("CollarColor", nbt.Byte(DyeOfColour(m.Collar)))
}

func (m *Mob) parrotFields(c mobCodec) {
	mobIntVariant(&c, func() nbt.Int { return nbt.Int(m.parrot.variant) },
		func(v int32) { m.SetParrotVariant(int(v)) })
}

func (m *Mob) sheepFields(c mobCodec) {
	if c.load {
		if colour, ok := nbt.IntValue(c.tag["Color"]); ok {
			m.Colour = colourOfDye(uint8(colour))
		}
		return
	}
	c.set("Color", nbt.Byte(DyeOfColour(m.Colour)))
}

func (m *Mob) variantFields(c mobCodec, wolfSound bool) {
	if !c.load {
		if m.Variant != "" {
			c.set("variant", nbt.String(m.Variant))
		}
		if m.SoundVariant != "" && (m.Type == TypeWolf && wolfSound || m.Type != TypeWolf && m.Variant != "") {
			c.set("sound_variant", nbt.String(m.SoundVariant))
		}
		return
	}
	if variants, sounds, ok := VariantRegistries(m.Type); ok {
		m.Variant = registryEntryOr(c.tag, "variant", variants, m.Variant)
		m.SoundVariant = registryEntryOr(c.tag, "sound_variant", sounds, m.SoundVariant)
	}
}

func (c *mobCodec) requiredHomePos(v *Waypoint) {
	if c.load {
		if home, ok := nbt.Get[nbt.IntArray](c.tag, "home_pos"); ok && len(home) == 3 {
			*v = Waypoint{X: home[0], Y: home[1], Z: home[2]}
		}
		return
	}
	c.set("home_pos", nbt.IntArray{v.X, v.Y, v.Z})
}

func (m *Mob) skeletonFields(c mobCodec) {
	stray := -1
	if !c.load && m.StrayConverting {
		stray = m.StrayConversionTime
	}
	mobTag(&c, "StrayConversionTime", func() nbt.Int { return nbt.Int(stray) }, func(v nbt.Int) {
		if v != -1 {
			m.SetMetadataStrayConverting(true)
			m.StrayConversionTime = int(v)
		}
	})
	freeze := -1
	if !c.load && m.lastInPowderSnow {
		freeze = m.inPowderSnowTime
	}
	mobTag(&c, "FreezingTime", func() nbt.Int { return nbt.Int(freeze) }, func(v nbt.Int) {
		m.inPowderSnowTime = int(v)
	})
}

func (m *Mob) axolotlScalarFields(c mobCodec) {
	mobIntVariant(&c, func() nbt.Int { return nbt.Int(m.AxolotlVariant()) },
		func(v int32) { m.SetAxolotlVariant(int(v)) })
	fromBucketFields(&c, &m.FromBucket, false)
}

func (c *mobCodec) optionalPos(key string, v **Waypoint) {
	if !c.load {
		if *v != nil {
			c.set(key, nbt.IntArray{(*v).X, (*v).Y, (*v).Z})
		}
		return
	}
	*v = nil
	if p, ok := nbt.Get[nbt.IntArray](c.tag, key); ok && len(p) == 3 {
		*v = &Waypoint{p[0], p[1], p[2]}
	}
}

func (c *mobCodec) flag(key string, v *bool, policy mobFieldPolicy) {
	if c.load {
		n, ok := nbt.ByteValue(c.tag[key])
		if !ok && policy&mobKeepAbsent != 0 || n == 0 && policy&mobOnlyTrue != 0 {
			return
		}
		b := n != 0 || !ok && policy&mobDefaultTrue != 0
		if policy&mobInvert != 0 {
			b = !b
		}
		*v = b
	} else {
		b := *v
		if policy&mobInvert != 0 {
			b = !b
		}
		if b || policy&mobOmitZero == 0 {
			c.set(key, boolTag(b))
		}
	}
}

func mobIntValue(c *mobCodec, key string, v *int) {
	if n, ok := nbt.IntField(c.tag, key); c.load {
		if ok {
			*v = int(n)
		}
	} else {
		c.set(key, nbt.Int(*v))
	}
}

func mobTag[T nbt.Tag](c *mobCodec, key string, save func() T, load func(T)) {
	if c.load {
		if value, ok := nbt.Get[T](c.tag, key); ok {
			load(value)
		}
		return
	}
	c.set(key, save())
}

func mobShortValue(c *mobCodec, key string, v *int) {
	if c.load {
		n, ok := nbt.ShortField(c.tag, key)
		if ok {
			*v = int(n)
		}
		return
	}
	c.set(key, nbt.Short(clampToShort(*v)))
}

func mobByteValue(c *mobCodec, key string, v *int) {
	if c.load {
		n, ok := nbt.ByteField(c.tag, key)
		if ok {
			*v = int(n)
		}
		return
	}
	c.set(key, nbt.Byte(clampToByte(*v)))
}

func mobInteger[T ~int | ~int32](c *mobCodec, key string, v *T, policy mobFieldPolicy) {
	if c.load {
		n, ok := nbt.IntField(c.tag, key)
		if policy&mobStrictInt != 0 {
			raw, exact := c.tag[key].(nbt.Int)
			n, ok = int32(raw), exact
		}
		if !ok && policy&mobDefaultZero == 0 || n <= 0 && policy&mobPositive != 0 {
			return
		}
		if policy&mobTemper != 0 {
			n = max(0, min(n, HorseMaxTemper))
		}
		*v = T(n)
	} else if policy&mobOmitNonPositive == 0 || *v > 0 {
		c.set(key, nbt.Int(int32(*v)))
	}
}

func (c *mobCodec) set(key string, tag nbt.Tag) {
	if c.out != nil {
		c.out.Set(key, tag)
	} else {
		c.tag[key] = tag
	}
}

func (c *mobCodec) output() nbt.CompoundTag {
	if c.out != nil {
		return c.out
	}
	return c.tag
}
