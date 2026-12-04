package entity

import (
	"strings"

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
	tag           nbt.Compound
	load          bool
	out           nbt.CompoundTag
	w             World
	leash, raider func()
}

func (m *Mob) SaveEntityFields(tag nbt.CompoundTag) {
	m.entityFields(mobCodec{tag: tag.Entries(), out: tag})
}

func (m *Mob) entityFields(c mobCodec) {
	mobNumber(&c, "Air", c.built(func() nbt.Tag { return nbt.Short(clampToShort(m.AirSupply)) }), nbt.IntElement, func(v int32) { m.AirSupply = int(v) })
	c.field("fall_distance", c.built(func() nbt.Tag { return nbt.Double(m.FallDistance) }), func(t nbt.Tag) {
		v, ok := nbt.NumberValue(t)
		if !ok {
			v = nbt.DoubleFieldOr(c.tag, "FallDistance", 0)
		}
		m.FallDistance = max(0, v)
	})
	c.flag("Invulnerable", &m.Invulnerable, 0)
	c.flag("Silent", &m.Silent, mobOmitZero)
	c.flag("NoGravity", &m.NoGravity, mobOmitZero)
	c.flag("Glowing", &m.Glowing, mobOmitZero)
	mobInteger(&c, "TicksFrozen", &m.TicksFrozen, mobOmitNonPositive)
	c.flag("HasVisualFire", &m.VisualFire, mobOmitZero)
	var data nbt.Tag
	if !c.load && len(m.CustomData) > 0 {
		data = nbt.Copy(m.CustomData)
	}
	c.field("data", data, func(t nbt.Tag) {
		m.CustomData = nil
		if data, ok := nbt.CompoundView(t); ok && len(data) > 0 {
			m.CustomData = nbt.Copy(data).(nbt.Compound)
		}
	})
}

func (m *Mob) healthField(c mobCodec) {
	mobNumber(&c, "Health", c.built(func() nbt.Tag { return nbt.Float(m.Health) }), nbt.FloatValue, func(v float32) { m.Health = min(max(float64(v), 0), m.healthCap()) })
}

func (m *Mob) absorptionField(c mobCodec) {
	mobNumber(&c, "AbsorptionAmount", c.built(func() nbt.Tag { return nbt.Float(m.Absorption) }), nbt.FloatValue, func(v float32) { m.Absorption = max(float64(v), 0) })
}

func (m *Mob) fields(c mobCodec, now func() int64) {
	if !c.load {
		m.absorptionField(c)
	}
	var equipment nbt.Tag
	if !c.load {
		if tag := equipmentTag(m); len(tag.Entries()) > 0 {
			equipment = tag
		}
	}
	c.field("equipment", equipment, m.loadEquipment)
	m.mobFields(c)
	m.ageFields(c)
	if IsAnimal(m.Type) {
		mobInteger(&c, "InLove", &m.InLove, 0)
		c.field("LoveCause", c.uuidTag(m.HasLoveCause, m.LoveCause), func(t nbt.Tag) { m.LoveCause, m.HasLoveCause = nbt.UUIDElement(t) })
	}
	if !c.load {
		m.restoreFirst(c)
	}
	if m.Type == TypeVillager || m.Type == TypeZombieVillager || m.Type == TypeWanderingTrader {
		c.field("Offers", tagIf(m.Offers != nil, m.Offers), func(t nbt.Tag) {
			offers, _ := t.(nbt.CompoundTag)
			m.Offers = merchant.ReadOffers(offers)
		})
	}
	if m.homeAfterAge() {
		m.homeFields(c)
	}
	m.kindFields(c, now)
	m.variantFields(c)
}

// Everything LoadFrom restores before it loads the health these cap.
func (m *Mob) restoreFirst(c mobCodec) {
	if m.Size > 0 {
		mobNumber(&c, "Size", nbt.Int(m.Size-1), orElse(nbt.IntElement, 0), func(v int32) { m.SetSize(int(v)+1, m.Type != TypeSulfurCube) })
		c.field("wasOnGround", boolTag(m.OnGround), nil)
	}
	if c.load {
		m.ownerField(c)
	}
	if m.tameable() {
		if c.load {
			m.Collar = WolfDefaultCollar
		}
		collar := tagIf(m.Type == TypeWolf || m.Type == TypeCat, nbt.Byte(DyeOfColour(m.Collar)))
		mobNumber(&c, "CollarColor", collar, nbt.IntValue, func(v int32) { m.Collar = colourOfDye(uint8(v)) })
	}
	if m.Type == TypeRabbit {
		mobNumber(&c, "RabbitType", nbt.Int(m.RabbitType), nbt.IntValue, func(v int32) {
			if ValidRabbitType(v) {
				m.RabbitType = v
			}
		})
	}
}

func (m *Mob) ownerField(c mobCodec) {
	equine := IsEquine(m.Type)
	if !equine && !m.tameable() {
		return
	}
	owner := &m.Tamable.Owner
	if equine {
		owner = &m.Horse.Owner
	}
	c.field("Owner", c.uuidTag(*owner != uuid.Nil, *owner), func(t nbt.Tag) {
		id, ok := animalOwner(t)
		switch {
		case equine:
			*owner = id
		case ok:
			m.Tamable.Tame, *owner = true, id
			if m.Type == TypeWolf {
				m.MaxHealth = 40
				m.syncMaxHealth()
			}
		}
	})
}

func (m *Mob) tameable() bool {
	return m.Type == TypeWolf || m.Type == TypeCat || IsNautilus(m.Type) || m.Type == TypeParrot
}

func (m *Mob) mobFields(c mobCodec) {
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
	var chances nbt.Tag
	if !c.load {
		if tag := m.DropChancesTag(); len(tag.Entries()) > 0 {
			chances = tag
		}
	}
	c.field("drop_chances", chances, func(t nbt.Tag) {
		if saved, ok := nbt.CompoundView(t); ok {
			m.DropChances, m.BodyDropChance, m.SaddleDropChance = ReadDropChances(saved)
		}
	})
	if !c.load && c.leash != nil {
		c.leash()
	}
	if !m.homeAfterAge() {
		m.homeFields(c)
	}
	if c.load && m.Type == TypePillager {
		m.CanPickUpLoot = true
	}
	c.flag("LeftHanded", &m.LeftHanded, 0)
	c.field("DeathLootTable", tagIf(m.DeathLootTable != "", nbt.String(m.DeathLootTable)), func(t nbt.Tag) {
		m.DeathLootTable = ""
		if name, ok := t.(nbt.String); ok {
			m.DeathLootTable = string(name)
			if !strings.Contains(m.DeathLootTable, ":") {
				m.DeathLootTable = "minecraft:" + m.DeathLootTable
			}
		}
	})
	c.field("DeathLootTableSeed", tagIf(m.DeathLootTableSeed != 0, nbt.Long(m.DeathLootTableSeed)), func(t nbt.Tag) { m.DeathLootTableSeed, _ = nbt.LongValue(t) })
	c.flag("NoAI", &m.NoAI, mobOmitZero)
}

func (m *Mob) homeAfterAge() bool {
	_, _, _, _, restricted := m.HomeRestriction()
	return m.Type == TypeTurtle && !restricted
}

func (m *Mob) homeFields(c mobCodec) {
	creaking := m.IsCreaking()
	x, y, z, r, restricted := m.HomeRestriction()
	var home nbt.Tag
	switch {
	case c.load:
	case creaking:
		if x, y, z, bound := m.CreakingHome(); bound {
			home = nbt.IntArray{x, y, z}
		}
	case m.Type == TypeTurtle:
		home = nbt.IntArray{m.Home.X, m.Home.Y, m.Home.Z}
	case restricted:
		home = nbt.IntArray{x, y, z}
	}
	var at nbt.IntArray
	c.field("home_pos", home, func(t nbt.Tag) {
		if at, _ = pos3(t); at != nil && creaking {
			m.CreakingBind(at[0], at[1], at[2])
		} else if at != nil && m.Type == TypeTurtle {
			m.Home = Waypoint{X: at[0], Y: at[1], Z: at[2]}
		}
	})
	if creaking {
		return
	}
	mobNumber(&c, "home_radius", tagIf(restricted, nbt.Int(r)), nbt.IntElement, func(v int32) {
		if v >= 0 {
			var x, y, z int32
			if at != nil {
				x, y, z = at[0], at[1], at[2]
			}
			m.RestrictTo(x, y, z, v)
		}
	})
}

func (m *Mob) kindFields(c mobCodec, now func() int64) {
	load := c.load
	var typeName nbt.Tag
	var setType func(string)
	if m.IsGhast() {
		mobNumber(&c, "ExplosionPower", nbt.Byte(clampToByte(m.GhastExplosionPower())), orElse(nbt.ByteValue, 1), func(v int8) { m.SetGhastExplosionPower(int(v)) })
	}
	sitting := &m.Tamable.OrderedToSit
	if m.Type == TypeFox {
		sitting = &m.Fox.Sitting
	}
	if m.tameable() || m.Type == TypeFox {
		if !load && m.tameable() {
			m.ownerField(c)
		}
		c.flag("Sitting", sitting, 0)
		if load && m.tameable() {
			m.Tamable.SittingPose = m.Tamable.OrderedToSit
		}
	}
	if isRaiderType(m.Type) {
		c.optionalPos("patrol_target", &m.PatrolTarget)
		c.flag("PatrolLeader", &m.PatrolLeader, 0)
		c.flag("Patrolling", &m.Patrolling, 0)
		if !load && c.raider != nil {
			c.raider()
		}
	}
	switch m.Type {
	case TypeSulfurCube:
		mobInteger(&c, "pickup_timer", &m.sulfur.pickupTimer, 0)
		c.flag("from_bucket", &m.FromBucket, 0)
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
		mobNumber(&c, "Color", nbt.Byte(DyeOfColour(m.Colour)), nbt.IntValue, func(v int32) { m.Colour = colourOfDye(uint8(v)) })
	case TypeCamel, TypeCamelHusk, TypeHorse, TypeDonkey, TypeMule, TypeSkeletonHorse, TypeZombieHorse, TypeLlama, TypeTraderLlama:
		c.flag("EatingHaystack", &m.Horse.Eating, 0)
		c.flag("Bred", &m.Horse.Bred, 0)
		mobInteger(&c, "Temper", &m.Horse.Temper, mobTemper)
		tame := m.Horse.Tame || IsCamel(m.Type)
		c.flag("Tame", &tame, 0)
		if load {
			m.Horse.Tame = tame || IsCamel(m.Type)
		} else {
			m.ownerField(c)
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
			mobInteger(&c, "Strength", &m.Horse.Strength, 0)
		case m.Type == TypeSkeletonHorse:
			c.flag("SkeletonTrap", &m.Horse.Trap, 0)
			mobInteger(&c, "SkeletonTrapTime", &m.Horse.TrapTime, 0)
		}
	case TypeWither:
		mobInteger(&c, "Invul", &m.wither.invul, 0)
	case TypeHoglin, TypePiglin, TypePiglinBrute:
		immune, inOverworld := &m.barter.Immune, &m.barter.inOverworld
		if m.Type == TypeHoglin {
			immune, inOverworld = &m.ZombificationImmune, &m.hoglin.inOverworld
		}
		c.flag("IsImmuneToZombification", immune, 0)
		mobInteger(&c, "TimeInOverworld", inOverworld, mobDefaultZero)
		switch m.Type {
		case TypeHoglin:
			c.flag("CannotBeHunted", &m.hoglin.CannotBeHunted, 0)
		case TypePiglin:
			c.flag("CannotHunt", &m.barter.CannotHunt, 0)
			fallthrough
		default:
			m.piglinBrainFields(c.output(), load)
		}
	case TypeGoat:
		c.flag("IsScreamingGoat", &m.Goat.Screaming, 0)
		m.goatBrainFields(c.output(), c.load)
		c.flag("HasLeftHorn", &m.Goat.NoLeftHorn, mobInvert|mobKeepAbsent)
		c.flag("HasRightHorn", &m.Goat.NoRightHorn, mobInvert|mobKeepAbsent)
	case TypeFox:
		var trusted nbt.Tag
		if !load {
			list := nbt.List{Elem: nbt.TypeIntArray}
			for _, id := range m.Fox.Trusted {
				list.Items = append(list.Items, nbt.UUIDToIntArray(id))
			}
			trusted = list
		}
		c.field("Trusted", trusted, func(t nbt.Tag) {
			m.Fox.Trusted = nil
			if list, ok := t.(nbt.List); ok {
				for _, item := range list.Items {
					if words, ok := item.(nbt.IntArray); ok {
						if id, ok := nbt.UUIDFromIntArray(words); ok {
							m.FoxTrust(id)
						}
					}
				}
			}
		})
		c.flag("Sleeping", &m.Fox.Sleeping, 0)
		typeName, setType = nbt.String(FoxVariantName(m.Fox.Variant)), func(name string) { m.Fox.Variant = FoxVariantByName(name) }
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
		c.flag("has_egg", &m.HasEgg, 0)
	case TypeBogged:
		c.flag("sheared", &m.Sheared, 0)
	case TypeSnowGolem:
		c.flag("Pumpkin", &m.Sheared, mobInvert|mobKeepAbsent)
	case TypeIronGolem:
		c.flag("PlayerCreated", &m.PlayerCreated, 0)
	case TypeCreeper:
		c.flag("powered", &m.Powered, 0)
		mobNumber(&c, "Fuse", nbt.Short(clampToShort(m.MaxSwell)), nbt.ShortValue, func(v int16) { m.MaxSwell = int(v) })
		mobNumber(&c, "ExplosionRadius", nbt.Byte(clampToByte(m.ExplosionRadius)), nbt.ByteValue, func(v int8) { m.ExplosionRadius = int(v) })
		ignited := m.Ignited
		c.flag("ignited", &ignited, 0)
		if load && ignited {
			m.Ignite()
		}
	case TypeRabbit:
		mobInteger(&c, "MoreCarrotTicks", &m.MoreCarrotTicks, 0)
	case TypeBat:
		mobNumber(&c, "BatFlags", boolTag(m.Resting), orElse(nbt.ByteValue, 0), func(v int8) { m.Resting = v&1 != 0 })
	case TypeGlowSquid:
		mobInteger(&c, "DarkTicksRemaining", &m.DarkTicks, mobDefaultZero)
	case TypeEndermite:
		mobInteger(&c, "Lifetime", &m.Life, mobDefaultZero)
	case TypeEnderman:
		var carried nbt.Tag
		if state := m.CarriedBlock(); state != 0 && !load {
			carried = registry.BlockStateCodecTag(state)
		}
		c.field(BlockStateKeyCarried, carried, func(t nbt.Tag) {
			m.SetCarriedBlock(0)
			if t != nil {
				name, props := registry.BlockStateOf(t)
				if state, found := registry.FindState(registry.Qualify(name), props); found && state != 0 {
					m.SetCarriedBlock(state)
				}
			}
		})
	case TypeVillager:
		m.villagerFields(c)
	case TypeZombieVillager:
		m.villagerDataFields(c)
		if !load {
			m.saveCure(c.output())
		}
	case TypeWanderingTrader:
		c.optionalPos("wander_target", &m.WanderTarget)
	case TypeWarden:
		m.wardenFields(c.output(), load)
	case TypeShulker:
		m.shulkerFields(c.output(), load)
	case TypeMooshroom:
		typeName, setType = nbt.String(m.Mushroom), func(kind string) {
			if kind == "brown" {
				m.Mushroom = kind
			}
		}
		var stew nbt.Tag
		if m.StewEffects != nil && !load {
			list := nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{}}
			for _, e := range m.StewEffects {
				entry := nbt.NewOrderedCompound(2)
				entry.Set("id", nbt.String(registry.MobEffectName(e.Effect)))
				entry.Set("duration", nbt.Int(e.Duration))
				list.Items = append(list.Items, entry)
			}
			stew = list
		}
		c.field("stew_effects", stew, func(t nbt.Tag) { m.StewEffects = readMooshroomStewEffects(t) })
	case TypeBee:
		m.beeFields(c)
	case TypePhantom:
		c.pos("anchor_pos", m.AnchorPos, m.SetAnchorPos)
		mobNumber(&c, "size", nbt.Int(m.PhantomSize()), orElse(nbt.IntElement, 0), func(v int32) { m.SetPhantomSize(int(v)) })
	case TypeEvoker, TypeIllusioner:
		mobInteger(&c, "SpellTicks", &m.spell.castTicks, mobDefaultZero)
	case TypeRavager:
		mobInteger(&c, "AttackTick", &m.ravager.attack, mobDefaultZero)
		mobInteger(&c, "StunTick", &m.ravager.stun, mobDefaultZero)
		mobInteger(&c, "RoarTick", &m.ravager.roar, mobDefaultZero)
	case TypeVex:
		c.pos("bound_pos", m.VexBound, m.SetVexBound)
		ticks, limited := m.VexLife()
		mobNumber(&c, "life_ticks", tagIf(limited, nbt.Int(ticks)), nbt.IntElement, func(v int32) { m.SetVexLife(int(v)) })
		mobNumber(&c, "owner", c.uuidTag(m.VexOwnerUUID() != uuid.Nil, m.VexOwnerUUID()), nbt.UUIDElement, m.SetVexOwnerUUID)
	case TypeSkeleton:
		mobIntTag(&c, "StrayConversionTime", m.StrayConverting, m.StrayConversionTime, func(v int) {
			if v != -1 {
				m.SetMetadataStrayConverting(true)
				m.StrayConversionTime = v
			}
		})
		mobIntTag(&c, "FreezingTime", m.lastInPowderSnow, m.inPowderSnowTime, func(v int) { m.inPowderSnowTime = v })
	}
	if setType != nil {
		c.field("Type", typeName, func(t nbt.Tag) {
			if name, ok := t.(nbt.String); ok {
				setType(string(name))
			}
		})
	}
	if m.Type == TypeTraderLlama || m.Type == TypeWanderingTrader {
		policy := mobFieldPolicy(0)
		if m.Type == TypeWanderingTrader {
			policy = mobDefaultZero
		}
		mobInteger(&c, "DespawnDelay", &m.DespawnDelay, policy)
	}
	if m.Type == TypeAxolotl || m.IsFish() || m.Type == TypeTadpole {
		fromBucket := m.FromBucket
		c.flag("FromBucket", &fromBucket, 0)
		switch {
		case !load:
		case m.Type == TypeAxolotl:
			m.FromBucket = fromBucket
		default:
			m.SetMetadataFromBucket(m.Type == TypeTadpole || fromBucket)
		}
	}
	if m.Type == TypeSalmon {
		c.field("type", nbt.String(SalmonSizeName(m.SalmonSize)), func(t nbt.Tag) {
			if name, ok := t.(nbt.String); ok {
				m.SetSalmonVariant(SalmonSizeByName(string(name)))
			}
		})
	}
	if m.Type == TypePufferfish {
		mobNumber(&c, "PuffState", nbt.Int(m.puffer.state), orElse(nbt.IntElement, 0), func(v int32) { m.SetPuffState(int(v)) })
	}
	if m.Type == TypeAxolotl {
		m.axolotlBrain(c)
	}
	m.dragonFields(c.output(), load)
	if !load {
		m.savePandaGenes(c.out)
	}
	if m.Type == TypeTadpole {
		m.tadpoleFields(c.output(), load)
		m.tadpoleBrainFields(c.output(), load)
	}
	if IsNautilus(m.Type) {
		m.nautilusFields(c.output(), load)
	}
	if m.Type == TypeSniffer {
		m.snifferFields(c.output(), load)
	}
	if m.HasAnger() {
		m.angerFields(c, now())
	}
	if !c.load || m.Type == TypeVindicator {
		c.flag("Johnny", &m.Johnny, mobOnlyTrue|mobOmitZero)
	}
	if m.Type == TypePiglin || m.Type == TypePillager || m.Type == TypeWanderingTrader {
		if load {
			m.loadInventory(c.tag)
		} else {
			m.putInventory(c.out)
		}
	}
}

func (m *Mob) variantFields(c mobCodec) {
	var save nbt.Tag
	read := nbt.IntElement
	var set func(int32)
	switch {
	case m.Type == TypeHorse || IsLlama(m.Type):
		save, set = nbt.Int(m.Horse.Variant), func(v int32) { m.Horse.Variant = v }
	case m.Type == TypeParrot:
		save, read, set = nbt.Int(m.parrot.variant), orElse(nbt.IntValue, 0), func(v int32) { m.SetParrotVariant(int(v)) }
	case m.Type == TypeAxolotl:
		save, read, set = nbt.Int(m.AxolotlVariant()), orElse(nbt.IntValue, 0), func(v int32) { m.SetAxolotlVariant(int(v)) }
	case m.Type == TypeTropicalFish:
		save, read, set = nbt.Int(m.TropicalVariant), orElse(nbt.IntValue, 0), func(v int32) { m.SetMetadataTropicalVariant(NormalizeTropicalVariant(v)) }
	}
	if set != nil {
		mobNumber(&c, "Variant", save, read, set)
	}
	variants, sounds, ok := VariantRegistries(m.Type)
	c.field("variant", optionalString(m.Variant), func(t nbt.Tag) {
		if ok {
			m.Variant = registryEntryOr(t, variants, m.Variant)
		}
	})
	c.field("sound_variant", tagIf(m.Variant != "" || m.Type == TypeWolf, optionalString(m.SoundVariant)), func(t nbt.Tag) {
		if ok {
			m.SoundVariant = registryEntryOr(t, sounds, m.SoundVariant)
		}
	})
}

func (m *Mob) ageFields(c mobCodec) {
	family := Family(m.Type)
	if family == TypeZombie {
		mobIntTag(&c, "InWaterTime", m.waterFluid.eyesIn, m.InWaterTime, func(v int) { m.InWaterTime = v })
		mobIntTag(&c, "DrownedConversionTime", m.DrownedConverting, m.DrownedConversionTime, func(v int) {
			if v != -1 {
				m.DrownedConverting, m.DrownedConversionTime = true, v
			}
		})
		c.flag("CanBreakDoors", &m.CanBreakDoors, 0)
	}
	switch {
	case family == TypeZombie || m.Type == TypeZoglin || m.Type == TypePiglin:
		baby := m.IsBaby()
		c.flag("IsBaby", &baby, 0)
		if c.load {
			m.SetBaby(baby)
		}
	case savesAge(m.Type):
		mobIntTag(&c, "Age", true, m.BabyAge, func(v int) { m.SetAge(c.w, v) })
		mobInteger(&c, "ForcedAge", &m.forcedAge, 0)
		c.flag("AgeLocked", &m.AgeLocked, 0)
	}
}

func (c *mobCodec) field(key string, save nbt.Tag, load func(nbt.Tag)) {
	if !c.load {
		if save != nil {
			c.set(key, save)
		}
	} else if load != nil {
		load(c.tag[key])
	}
}

func (c *mobCodec) pos(key string, get func() (x, y, z int32, ok bool), set func(x, y, z int32)) {
	var save nbt.Tag
	if x, y, z, ok := get(); ok && !c.load {
		save = nbt.IntArray{x, y, z}
	}
	c.field(key, save, func(t nbt.Tag) {
		if p, ok := pos3(t); ok {
			set(p[0], p[1], p[2])
		}
	})
}

func (c *mobCodec) optionalPos(key string, v **Waypoint) {
	var save nbt.Tag
	if *v != nil && !c.load {
		save = nbt.IntArray{(*v).X, (*v).Y, (*v).Z}
	}
	c.field(key, save, func(t nbt.Tag) {
		*v = nil
		if p, ok := pos3(t); ok {
			*v = &Waypoint{p[0], p[1], p[2]}
		}
	})
}

func pos3(t nbt.Tag) (nbt.IntArray, bool) {
	p, ok := t.(nbt.IntArray)
	if !ok || len(p) != 3 {
		return nil, false
	}
	return p, true
}

func (c *mobCodec) built(build func() nbt.Tag) nbt.Tag {
	if c.load {
		return nil
	}
	return build()
}

func (c *mobCodec) uuidTag(ok bool, id uuid.UUID) nbt.Tag {
	if c.load || !ok {
		return nil
	}
	return nbt.UUIDToIntArray(id)
}

func tagIf(ok bool, t nbt.Tag) nbt.Tag {
	if ok {
		return t
	}
	return nil
}

func optionalString(s string) nbt.Tag {
	if s == "" {
		return nil
	}
	return nbt.String(s)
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

func mobNumber[T any](c *mobCodec, key string, save nbt.Tag, read func(nbt.Tag) (T, bool), set func(T)) {
	c.field(key, save, func(t nbt.Tag) {
		if v, ok := read(t); ok {
			set(v)
		}
	})
}

func orElse[T any](read func(nbt.Tag) (T, bool), fallback T) func(nbt.Tag) (T, bool) {
	return func(t nbt.Tag) (T, bool) {
		if v, ok := read(t); ok {
			return v, true
		}
		return fallback, true
	}
}

func mobIntTag(c *mobCodec, key string, active bool, v int, load func(int)) {
	if !c.load {
		if !active {
			v = -1
		}
		c.set(key, nbt.Int(int32(v)))
	} else if v, ok := nbt.IntField(c.tag, key); ok {
		load(int(v))
	}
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

func (m *Mob) villagerFields(c mobCodec) {
	mobInteger(&c, "Xp", &m.VillagerXp, mobStrictInt)
	m.villagerDataFields(c)
	c.flag("AssignProfessionWhenSpawned", &m.vb.assignProfessionWhenSpawned, mobOmitZero)
	if c.load {
		m.loadBrain(c.tag)
		m.loadSleepingPos(c.tag)
		m.loadFood(c.tag)
	} else {
		m.saveBrain(c.out)
		m.putInventory(c.out)
		m.saveFood(c.out)
		m.saveGossip(c.out)
	}
	c.field("LastRestock", nbt.Long(m.vb.lastRestock), nil)
	c.field("LastGossipDecay", nbt.Long(m.vg.lastDecay), nil)
	c.field("RestocksToday", nbt.Int(m.vb.restocksToday), nil)
}

func (m *Mob) villagerDataFields(c mobCodec) {
	var saved nbt.Tag
	if !c.load {
		data := nbt.NewOrderedCompound(3)
		data.Set("type", nbt.String(m.Villager.Type))
		data.Set("profession", nbt.String(m.Villager.Profession))
		data.Set("level", nbt.Int(m.Villager.Level))
		saved = data
	}
	c.field("VillagerData", saved, func(t nbt.Tag) {
		data, ok := nbt.CompoundView(t)
		if !ok {
			return
		}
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
	})
	c.field("VillagerDataFinalized", boolTag(m.Villager.Finalized), func(t nbt.Tag) {
		if n, ok := nbt.ByteValue(t); ok && n != 0 {
			m.Villager.Finalized = true
		}
	})
}

func (m *Mob) beeFields(c mobCodec) {
	mem := m.BeeMemory()
	if c.load {
		mem = BeeMemory{}
	}
	stung, nectar := m.HasStung(), m.HasNectar()
	c.arrayPos("hive_pos", &mem.Hive)
	c.arrayPos("flower_pos", &mem.Flower)
	c.flag("HasNectar", &nectar, 0)
	c.flag("HasStung", &stung, 0)
	mobInteger(&c, "TicksSincePollination", &mem.NoNectar, mobDefaultZero)
	mobInteger(&c, "CannotEnterHiveTicks", &mem.StayOut, mobDefaultZero)
	mobInteger(&c, "CropsGrownSincePollination", &mem.CropsGrown, mobDefaultZero)
	if c.load {
		m.SetBeeState(stung, nectar)
		m.SetBeeMemory(mem)
	}
}

func (c *mobCodec) arrayPos(key string, p **[3]int32) {
	c.pos(key, func() (x, y, z int32, ok bool) {
		if *p == nil {
			return 0, 0, 0, false
		}
		return (*p)[0], (*p)[1], (*p)[2], true
	}, func(x, y, z int32) { *p = &[3]int32{x, y, z} })
}

func (m *Mob) angerFields(c mobCodec, now int64) {
	ticks, target, hasTarget := m.Anger()
	endTime := int64(-1)
	if ticks > 0 {
		endTime = now + int64(ticks)
	} else if m.anger.neverAngered {
		endTime = 0
	}
	ticks, never := 0, false
	c.field("anger_end_time", nbt.Long(endTime), func(t nbt.Tag) {
		if end, ok := t.(nbt.Long); ok {
			ticks, never = int(max(int64(end)-now, 0)), end == 0
		} else if legacy, ok := nbt.IntField(c.tag, "AngerTime"); ok {
			ticks = int(legacy)
		}
	})
	c.field("angry_at", c.uuidTag(hasTarget, target), func(t nbt.Tag) { target, hasTarget = nbt.UUIDElement(t) })
	if c.load {
		m.SetAnger(ticks, target, hasTarget)
		m.anger.neverAngered = never
	}
}
