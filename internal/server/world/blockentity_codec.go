package world

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type beCodec struct {
	load      bool
	updateTag bool // Client output must not traverse private plugin data.
	in        nbt.Compound
	out       nbt.CompoundTag
}

type beValue[T any] struct {
	read  func(c nbt.Compound, key string) (T, bool)
	write func(v T) (nbt.Tag, bool)
}

func field[T any](c *beCodec, key string, v *T, as beValue[T], def T) {
	if c.load {
		if got, ok := as.read(c.in, key); ok {
			*v = got
		} else {
			*v = def
		}
		return
	}
	if tag, ok := as.write(*v); ok {
		c.out.Set(key, tag)
	}
}

var (
	// Saves outlive the entity lock; never share the mutable private compound.
	bePluginData = beValue[nbt.Compound]{
		read: func(c nbt.Compound, key string) (nbt.Compound, bool) {
			v, ok := nbt.Get[nbt.Compound](c, key)
			if !ok {
				return nil, false
			}
			return nbt.PlainCopy(v).(nbt.Compound), true
		},
		write: func(v nbt.Compound) (nbt.Tag, bool) {
			if len(v) == 0 {
				return nil, false
			}
			return nbt.Copy(v), true
		},
	}
	beInt   = beValue[int]{read: readIntField, write: func(v int) (nbt.Tag, bool) { return nbt.Int(v), true }}
	beShort = beValue[int]{
		read: func(c nbt.Compound, key string) (int, bool) {
			v, ok := nbt.ShortField(c, key)
			return int(v), ok
		},
		write: func(v int) (nbt.Tag, bool) { return nbt.Short(v), true },
	}
	beIntShort        = beValue[int]{read: readIntField, write: func(v int) (nbt.Tag, bool) { return nbt.Short(v), true }}
	beInt32           = beValue[int32]{read: nbt.IntField, write: func(v int32) (nbt.Tag, bool) { return nbt.Int(v), true }}
	beFloat32         = beValue[float32]{read: nbt.FloatField, write: func(v float32) (nbt.Tag, bool) { return nbt.Float(v), true }}
	beLegacyDirection = beValue[int8]{
		read: func(c nbt.Compound, key string) (int8, bool) {
			v, ok := nbt.IntValue(c[key])
			d := int8(v) % 6
			return max(d, -d), ok
		},
		write: func(v int8) (nbt.Tag, bool) { return nbt.Byte(v), true },
	}
	beFlag = beValue[bool]{
		read: func(c nbt.Compound, key string) (bool, bool) {
			v, ok := nbt.ByteField(c, key)
			return v != 0, ok
		},
		write: func(v bool) (nbt.Tag, bool) { return nbt.Byte(boolByte(v)), true },
	}
	beTrueFlag  = beValue[bool]{read: beFlag.read, write: func(v bool) (nbt.Tag, bool) { return nbt.Byte(1), v }}
	beOptString = beValue[string]{read: readString, write: func(v string) (nbt.Tag, bool) { return nbt.String(v), v != "" }}
	beLootTable = beValue[string]{
		read: func(c nbt.Compound, key string) (string, bool) {
			v, ok := readString(c, key)
			if v != "" {
				v = registry.Qualify(v)
			}
			return v, ok
		},
		write: beOptString.write,
	}
	beSeed = beValue[int64]{read: readLongValue, write: func(v int64) (nbt.Tag, bool) { return nbt.Long(v), v != 0 }}
	beLong = beValue[int64]{read: readLongValue, write: func(v int64) (nbt.Tag, bool) { return nbt.Long(v), true }}
	beUUID = beValue[uuid.UUID]{
		read: func(c nbt.Compound, key string) (uuid.UUID, bool) {
			ids, ok := nbt.Get[nbt.IntArray](c, key)
			if !ok {
				return uuid.Nil, false
			}
			return nbt.UUIDFromIntArray(ids)
		},
		write: func(v uuid.UUID) (nbt.Tag, bool) { return nbt.UUIDToIntArray(v), v != uuid.Nil },
	}
	beComponentName = beValue[*protocol.Text]{
		read: func(c nbt.Compound, key string) (*protocol.Text, bool) {
			components, ok := nbt.Get[nbt.Compound](c, key)
			if !ok {
				return nil, false
			}
			return beText.read(components, "minecraft:custom_name")
		},
		write: func(v *protocol.Text) (nbt.Tag, bool) {
			tag, ok := beText.write(v)
			if !ok {
				return nil, false
			}
			return nbt.Compound{"minecraft:custom_name": tag}, true
		},
	}
	beText = beValue[*protocol.Text]{
		read: func(c nbt.Compound, key string) (*protocol.Text, bool) {
			tag, ok := c[key]
			if !ok {
				return nil, false
			}
			text, ok := protocol.LenientTextOf(tag)
			if !ok {
				return nil, false
			}
			return &text, true
		},
		write: func(v *protocol.Text) (nbt.Tag, bool) {
			if v == nil {
				return nil, false
			}
			return protocol.TextTag(*v), true
		},
	}
	beCompound  = blockCompoundValue(saveLock, false)
	beSpawnData = blockCompoundValue(qualifiedSpawnData, false)

	beSpawnPotentials = beValue[nbt.List]{
		read: func(c nbt.Compound, key string) (nbt.List, bool) {
			list, ok := nbt.Get[nbt.List](c, key)
			if !ok || list.Elem != nbt.TypeCompound {
				return list, ok
			}
			items := make([]nbt.Tag, len(list.Items))
			for i, item := range list.Items {
				items[i] = item
				if entry, ok := item.(nbt.CompoundTag); ok {
					if data, ok := nbt.Get[nbt.CompoundTag](entry.Entries(), "data"); ok {
						next := blockRecord(entry, "data", "weight")
						next.Set("data", qualifiedSpawnData(data))
						items[i] = next
					}
				}
			}
			list.Items = items
			return list, true
		},
		write: func(v nbt.List) (nbt.Tag, bool) { return v, true },
	}

	beOptCompound = blockCompoundValue(func(v nbt.CompoundTag) nbt.CompoundTag {
		return blockRecord(v, "back", "left", "right", "front")
	}, true)
)

func readLongValue(c nbt.Compound, key string) (int64, bool) {
	return nbt.LongValue(c[key])
}

func readString(c nbt.Compound, key string) (string, bool) {
	v, ok := nbt.Get[nbt.String](c, key)
	return string(v), ok
}

func readIntField(c nbt.Compound, key string) (int, bool) {
	v, ok := nbt.IntField(c, key)
	return int(v), ok
}

var (
	beRecipesUsed = beValue[recipeHistory]{
		read: func(c nbt.Compound, key string) (recipeHistory, bool) {
			used, ok := nbt.Get[nbt.CompoundTag](c, key)
			var out recipeHistory
			if ok {
				for _, recipe := range nbt.HashOrderedKeys(used) {
					if n, ok := nbt.Get[nbt.Int](used.Entries(), recipe); ok && n > 0 {
						out.add(recipe, int(n))
					}
				}
			}
			return out, ok
		},
		write: func(v recipeHistory) (nbt.Tag, bool) {
			used := nbt.NewOrderedCompound(v.Len())
			for _, recipe := range v.keys {
				used.Set(recipe, nbt.Int(v.counts[recipe]))
			}
			return used, true
		},
	}
	beCampfireTimes = beValue[[CampfireSlots]int32]{
		read: func(c nbt.Compound, key string) ([CampfireSlots]int32, bool) {
			var out [CampfireSlots]int32
			times, ok := nbt.Get[nbt.IntArray](c, key)
			copy(out[:], times)
			return out, ok
		},
		write: func(v [CampfireSlots]int32) (nbt.Tag, bool) {
			return nbt.IntArray(append([]int32(nil), v[:]...)), true
		},
	}
	beSignText = beValue[SignText]{
		read: func(c nbt.Compound, key string) (SignText, bool) {
			side, ok := nbt.Get[nbt.Compound](c, key)
			if !ok {
				return SignText{}, false
			}
			return decodeSignText(side), true
		},
		write: func(v SignText) (nbt.Tag, bool) { return v.encode(), true },
	}
	beBeaconEffect = beValue[int32]{
		read: func(c nbt.Compound, key string) (int32, bool) {
			name, ok := nbt.Get[nbt.String](c, key)
			if !ok {
				return 0, false
			}
			id, known := registry.MobEffectID(registry.Qualify(string(name)))
			return id, known && registry.BeaconOffersEffect(id)
		},
		write: func(v int32) (nbt.Tag, bool) {
			name := registry.MobEffectName(v)
			return nbt.String(name), name != ""
		},
	}
	beMovedState = beValue[uint16]{
		read: func(c nbt.Compound, key string) (uint16, bool) {
			blockState, ok := c[key]
			if !ok {
				return 0, false
			}
			name, props := registry.BlockStateOf(blockState)
			return registry.FindState(name, props)
		},
		write: func(v uint16) (nbt.Tag, bool) { return registry.BlockStateCodecTag(v), true },
	}
	beListener = beValue[vibrationListener]{
		read: func(c nbt.Compound, key string) (vibrationListener, bool) {
			listener, ok := nbt.Get[nbt.Compound](c, key)
			if !ok {
				return vibrationListener{}, false
			}
			return decodeListener(listener)
		},
		write: func(v vibrationListener) (nbt.Tag, bool) { return v.encode(), true },
	}
	beCursors = beValue[[]chargeCursor]{
		read:  func(c nbt.Compound, _ string) ([]chargeCursor, bool) { return cursorsFromNBT(c), true },
		write: func(v []chargeCursor) (nbt.Tag, bool) { return cursorsToNBT(v), true },
	}
)

// Order matters: contents are loaded before kind fields that inspect slots.
func (b *BlockEntity) codec(c *beCodec) {
	if !c.updateTag {
		field(c, "plugins", &b.pluginData, bePluginData, nil)
	}
	if lockableKind(b.Kind) && b.Kind != KindBeacon {
		field(c, "lock", &b.Lock, beCompound, nil)
	}
	if nameableKind(b.Kind) && b.Kind != KindBeacon {
		field(c, "CustomName", &b.CustomName, beText, nil)
	}
	delayedContents := IsCooking(b.Kind) || b.Kind == KindBrewingStand || b.Kind == KindCrafter || b.Kind == KindDecoratedPot
	if c.load || !delayedContents {
		b.contents(c)
	}
	switch b.Kind {
	case KindFurnace, KindBlastFurnace, KindSmoker:
		field(c, "cooking_time_spent", &b.CookingSpent, beInt32, 0)
		field(c, "cooking_total_time", &b.CookingTotal, beInt32, 0)
		field(c, "lit_time_remaining", &b.LitRemaining, beInt32, 0)
		field(c, "lit_total_time", &b.LitTotal, beInt32, 0)
		field(c, "speed_multiplier", &b.SpeedMultiplier, beFloat32, 1)
		if !c.load {
			b.contents(c)
		}
		field(c, "RecipesUsed", &b.RecipesUsed, beRecipesUsed, recipeHistory{})
	case KindBrewingStand:
		field(c, "BrewTime", &b.BrewTime, beInt, 0)
		field(c, "total_brew_time", &b.BrewTotal, beInt, 400)
		if !c.load {
			b.contents(c)
		}
		field(c, "Fuel", &b.Fuel, beInt, 0)
		field(c, "total_fuel", &b.FuelTotal, beInt, 20)
		field(c, "speed_multiplier", &b.SpeedMultiplier, beFloat32, 1)
		if c.load && b.BrewTime > 0 {
			b.BrewingIngredient = b.Slots[3].ItemID
		}
	case KindCrafter:
		field(c, "crafting_ticks_remaining", &b.CraftingTicks, beInt, 0)
		if !c.load {
			b.contents(c)
		}
		b.disabledSlots(c)
		field(c, "triggered", &b.Triggered, beInt, b.Triggered)
	case KindCampfire:
		field(c, "CookingTimes", &b.CampfireProgress, beCampfireTimes, [CampfireSlots]int32{})
		field(c, "CookingTotalTimes", &b.CampfireTotals, beCampfireTimes, [CampfireSlots]int32{})
	case KindShelf:
		field(c, "align_items_to_bottom", &b.BottomAligned, beFlag, false)
	case KindChiseledBookshelf:
		field(c, "last_interacted_slot", &b.LastInteractedSlot, beInt, -1)
	case KindHopper:
		field(c, "TransferCooldown", &b.Cooldown, beInt32, -1)
	case KindSpawner:
		field(c, "Delay", &b.Delay, beShort, 20)
		field(c, "MinSpawnDelay", &b.MinSpawnDelay, beIntShort, 200)
		field(c, "MaxSpawnDelay", &b.MaxSpawnDelay, beIntShort, 800)
		field(c, "SpawnCount", &b.SpawnCount, beIntShort, 4)
		field(c, "MaxNearbyEntities", &b.MaxNearbyEntities, beIntShort, 6)
		field(c, "RequiredPlayerRange", &b.RequiredPlayerRange, beIntShort, 16)
		field(c, "SpawnRange", &b.SpawnRange, beIntShort, 4)
		field(c, "SpawnData", &b.SpawnData, beSpawnData, b.SpawnData)
		potentials := nbt.List{}
		if c.load {
			data := b.SpawnData
			if data == nil {
				data = nbt.Compound{"entity": nbt.Compound{}}
			}
			potentials = nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
				nbt.Compound{"data": data, "weight": nbt.Int(1)},
			}}
		}
		field(c, "SpawnPotentials", &b.SpawnPotentials, beSpawnPotentials, potentials)
	case KindComparator:
		field(c, "OutputSignal", &b.Output, beInt, 0)
	case KindJukebox:
		if c.load || b.JukeboxPlaying() {
			field(c, "ticks_since_song_started", &b.TicksSinceSongStarted, beLong, -1)
		}
		if c.load && (!b.JukeboxPlaying() || b.JukeboxFinished()) {
			b.TicksSinceSongStarted = -1
		}
	case KindLectern:
		if c.load || c.out.Entries()["Book"] != nil {
			field(c, "Page", &b.Page, beInt, 0)
		}
		if c.load {
			b.Page = clampPage(b.Page, b.BookPages())
		}
	case KindBeacon:
		field(c, "primary_effect", &b.BeaconPrimary, beBeaconEffect, -1)
		field(c, "secondary_effect", &b.BeaconSecondary, beBeaconEffect, -1)
		if !c.load {
			c.out.Set("Levels", nbt.Int(b.BeaconLevels))
		}
		field(c, "CustomName", &b.CustomName, beText, nil)
		field(c, "lock", &b.Lock, beCompound, nil)
	case KindSign, KindHangingSign:
		field(c, "allow_op_features", &b.AllowOpFeatures, beTrueFlag, false)
		field(c, "front_text", &b.SignFront, beSignText, SignText{Color: "black"})
		field(c, "back_text", &b.SignBack, beSignText, SignText{Color: "black"})
		field(c, "is_waxed", &b.Waxed, beFlag, false)
	case KindDecoratedPot:
		field(c, "sherds", &b.Sherds, beOptCompound, nil)
		if !c.load {
			b.contents(c)
		}
	case KindSculkSensor, KindCalibratedSculkSensor:
		field(c, "last_vibration_frequency", &b.SculkFrequency, beInt, 0)
		b.vibrationData(c)
	case KindSculkShrieker:
		field(c, "warning_level", &b.WarningLevel, beInt, 0)
		b.vibrationData(c)
	case KindSculkCatalyst:
		field(c, "cursors", &b.cursors, beCursors, nil)
		if c.load {
			b.hasCursors.Store(len(b.cursors) > 0)
		}
	case KindConduit:
		field(c, "Target", &b.Target, beUUID, uuid.Nil)
	case KindPotentSulfur:
		field(c, "countdown", &b.Countdown, beInt, -1)
	case KindCreakingHeart:
		field(c, "creaking", &b.Creaking, beUUID, uuid.Nil)
	case KindCommandBlock:
		b.commandBlockFields(c)
	}
	if !c.updateTag {
		if b.Kind == KindCopperGolemStatue {
			field(c, "components", &b.CustomName, beComponentName, nil)
			if c.load {
				b.Components = leftoverNamed(c.in)
			}
		} else {
			field(c, "components", &b.Components, bePluginData, nil)
		}
	}
}

func (b *BlockEntity) contents(c *beCodec) {
	key := stackKey(b.Kind)
	stacked := false
	if !c.load {
		stacked = b.saveStacks(c.out, key)
	}
	if lootTableKind(b.Kind) && !stacked {
		field(c, "LootTable", &b.LootTable, beLootTable, "")
		if c.load || b.LootTable != "" {
			field(c, "LootTableSeed", &b.LootTableSeed, beSeed, 0)
		}
	}
	if !c.load {
		if !stacked && key == "" && len(b.Slots) > 0 && b.Kind != KindShulkerBox && (b.LootTable == "" || !lootTableKind(b.Kind)) {
			c.out.Set("Items", nbt.List{Elem: nbt.TypeEnd})
		}
		return
	}
	if b.LootTable != "" {
		return
	}
	if key == "" {
		b.loadItems(c.in)
		return
	}
	if stack, ok := nbt.Get[nbt.Compound](c.in, key); ok {
		b.loadOneStack(stack)
	}
}

func stackKey(kind BlockEntityKind) string {
	switch kind {
	case KindJukebox:
		return "RecordItem"
	case KindLectern:
		return "Book"
	case KindDecoratedPot:
		return "item"
	}
	return ""
}

func (b *BlockEntity) saveStacks(out nbt.CompoundTag, key string) bool {
	if key != "" {
		if stored, ok := b.Stored[0]; ok {
			out.Set(key, stored)
			return true
		}
		if s := b.Slots[0]; !s.Empty() {
			if _, known := registry.ItemName(s.ItemID); known {
				out.Set(key, registry.StackTag(s))
				return true
			}
		}
		return false
	}
	items := make([]nbt.Tag, 0, len(b.Slots))
	for slot, stack := range b.Slots {
		if stored, ok := b.Stored[slot]; ok {
			items = append(items, stored)
			continue
		}
		if stack.Empty() {
			continue
		}
		if _, ok := registry.ItemName(stack.ItemID); ok {
			items = append(items, registry.SlottedStackTag(slot, stack))
		}
	}
	if len(items) == 0 {
		return false
	}
	out.Set("Items", nbt.List{Elem: nbt.TypeCompound, Items: items})
	return true
}

func (b *BlockEntity) loadItems(entry nbt.Compound) {
	items, ok := nbt.Get[nbt.List](entry, "Items")
	if !ok {
		return
	}
	for _, item := range items.Items {
		compound, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		slot, hasSlot := nbt.ByteValue(compound["Slot"])
		if !hasSlot || slot < 0 || int(slot) >= len(b.Slots) {
			continue
		}
		stack, stored, ok := storedStack(compound)
		if !ok {
			continue
		}
		if stored != nil {
			if b.Stored == nil {
				b.Stored = make(map[int]nbt.Compound)
			}
			b.Stored[int(slot)] = stored
			continue
		}
		b.Slots[slot] = stack
		b.setFilled(int(slot), stack.Count > 0)
	}
}

func (b *BlockEntity) loadOneStack(tag nbt.Compound) {
	stack, stored, _ := storedStack(tag)
	if stored == nil {
		b.Slots[0] = stack
		b.setFilled(0, stack.Count > 0)
		return
	}
	b.Slots[0], _ = registry.StoredStackBase(stored)
	b.setFilled(0, b.Slots[0].Count > 0)
	if b.Stored == nil {
		b.Stored = make(map[int]nbt.Compound)
	}
	b.Stored[0] = stored
}

func (b *BlockEntity) disabledSlots(c *beCodec) {
	if !c.load {
		disabled := nbt.IntArray{}
		for slot, off := range b.DisabledSlots {
			if off {
				disabled = append(disabled, int32(slot))
			}
		}
		c.out.Set("disabled_slots", disabled)
		return
	}
	b.DisabledSlots = [9]bool{}
	disabled, _ := nbt.Get[nbt.IntArray](c.in, "disabled_slots")
	for _, slot := range disabled {
		if b.crafterSlotCanBeDisabled(int(slot)) {
			b.DisabledSlots[slot] = true
		}
	}
}

func (b *BlockEntity) vibrationData(c *beCodec) {
	field(c, "listener", &b.listener, beListener, vibrationListener{})
	if c.load {
		b.listenerLoaded.Store(true)
	}
}

const BlockStateKeyPiston = "blockState"

var BlockStateNBTKeys = []string{
	BlockStateKeyPiston,
}

func (b *BlockEntity) commandBlockFields(c *beCodec) {
	if c.load {
		b.Load(c.in)
	} else {
		b.Save(c.out)
	}
	field(c, "powered", &b.Powered, beFlag, false)
	field(c, "conditionMet", &b.ConditionMet, beFlag, false)
	field(c, "auto", &b.Automatic, beFlag, false)
}

func qualifiedSpawnData(data nbt.CompoundTag) nbt.CompoundTag {
	if data == nil {
		return nil
	}
	next := blockRecord(data, "entity", "custom_spawn_rules", "equipment")
	entity, ok := nbt.Get[nbt.CompoundTag](data.Entries(), "entity")
	if !ok {
		return next
	}
	nextEntity := nbt.OrderedCopy(entity).(nbt.CompoundTag)
	if id, ok := nbt.Get[nbt.String](entity.Entries(), "id"); ok {
		nextEntity.Set("id", nbt.String(registry.Qualify(string(id))))
	}
	next.Set("entity", nextEntity)
	return next
}

func blockRecord(value nbt.CompoundTag, fields ...string) nbt.CompoundTag {
	if value == nil {
		return nil
	}
	out := nbt.NewOrderedCompound(len(value.Entries()))
	for _, key := range fields {
		if tag, ok := value.Entries()[key]; ok {
			out.Set(key, tag)
		}
	}
	for _, key := range nbt.HashOrderedKeys(value) {
		if _, exists := out.Entries()[key]; !exists {
			out.Set(key, value.Entries()[key])
		}
	}
	return out
}

func saveLock(value nbt.CompoundTag) nbt.CompoundTag {
	if lock := registry.LockTag(value); lock != nil {
		return lock
	}
	return nil
}

func blockCompoundValue(normalize func(nbt.CompoundTag) nbt.CompoundTag, omitEmpty bool) beValue[nbt.CompoundTag] {
	return beValue[nbt.CompoundTag]{
		read: func(c nbt.Compound, key string) (nbt.CompoundTag, bool) {
			value, ok := nbt.Get[nbt.CompoundTag](c, key)
			return normalize(value), ok
		},
		write: func(value nbt.CompoundTag) (nbt.Tag, bool) {
			return value, value != nil && (!omitEmpty || len(value.Entries()) > 0)
		},
	}
}

func leftoverNamed(c nbt.Compound) nbt.Compound {
	read, ok := bePluginData.read(c, "components")
	if !ok {
		return nil
	}
	delete(read, "minecraft:custom_name")
	if len(read) == 0 {
		return nil
	}
	return read
}
