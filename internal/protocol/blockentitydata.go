package protocol

import (
	"github.com/golem-mc/golem/nbt"
	"slices"
)

var blockEntityTypeIDs = map[string]int32{
	"minecraft:furnace":                 BlockEntityFurnace,
	"minecraft:chest":                   BlockEntityChest,
	"minecraft:trapped_chest":           BlockEntityTrappedChest,
	"minecraft:ender_chest":             BlockEntityEnderChest,
	"minecraft:jukebox":                 BlockEntityJukebox,
	"minecraft:dispenser":               BlockEntityDispenser,
	"minecraft:dropper":                 BlockEntityDropper,
	"minecraft:sign":                    BlockEntitySign,
	"minecraft:hanging_sign":            BlockEntityHangingSign,
	"minecraft:mob_spawner":             BlockEntitySpawner,
	"minecraft:creaking_heart":          BlockEntityCreakingHeart,
	"minecraft:piston":                  BlockEntityPiston,
	"minecraft:brewing_stand":           BlockEntityBrewingStand,
	"minecraft:enchanting_table":        BlockEntityEnchantingTable,
	"minecraft:end_portal":              BlockEntityEndPortal,
	"minecraft:beacon":                  BlockEntityBeacon,
	"minecraft:skull":                   BlockEntitySkull,
	"minecraft:daylight_detector":       BlockEntityDaylightDetector,
	"minecraft:hopper":                  BlockEntityHopper,
	"minecraft:comparator":              BlockEntityComparator,
	"minecraft:banner":                  BlockEntityBanner,
	"minecraft:structure_block":         BlockEntityStructureBlock,
	"minecraft:end_gateway":             BlockEntityEndGateway,
	"minecraft:command_block":           BlockEntityCommandBlock,
	"minecraft:shulker_box":             BlockEntityShulkerBox,
	"minecraft:conduit":                 BlockEntityConduit,
	"minecraft:barrel":                  BlockEntityBarrel,
	"minecraft:smoker":                  BlockEntitySmoker,
	"minecraft:blast_furnace":           BlockEntityBlastFurnace,
	"minecraft:lectern":                 BlockEntityLectern,
	"minecraft:bell":                    BlockEntityBell,
	"minecraft:jigsaw":                  BlockEntityJigsaw,
	"minecraft:campfire":                BlockEntityCampfire,
	"minecraft:beehive":                 BlockEntityBeehive,
	"minecraft:sculk_sensor":            BlockEntitySculkSensor,
	"minecraft:calibrated_sculk_sensor": BlockEntityCalibratedSculkSensor,
	"minecraft:sculk_catalyst":          BlockEntitySculkCatalyst,
	"minecraft:sculk_shrieker":          BlockEntitySculkShrieker,
	"minecraft:chiseled_bookshelf":      BlockEntityChiseledBookshelf,
	"minecraft:shelf":                   BlockEntityShelf,
	"minecraft:brushable_block":         BlockEntityBrushableBlock,
	"minecraft:decorated_pot":           BlockEntityDecoratedPot,
	"minecraft:crafter":                 BlockEntityCrafter,
	"minecraft:trial_spawner":           BlockEntityTrialSpawner,
	"minecraft:vault":                   BlockEntityVault,
	"minecraft:test_block":              BlockEntityTestBlock,
	"minecraft:test_instance_block":     BlockEntityTestInstanceBlock,
	"minecraft:copper_golem_statue":     BlockEntityCopperGolemStatue,
	"minecraft:potent_sulfur":           BlockEntityPotentSulfur,
}

var blockEntityTypeNames = func() []string {
	names := make([]string, RegistrySizeBlockEntityType)
	for name, id := range blockEntityTypeIDs {
		names[id] = name
	}
	return names
}()

func BlockEntityTypeID(name string) (int32, bool) {
	id, ok := blockEntityTypeIDs[name]
	return id, ok
}

func BlockEntityTypeName(id int32) (string, bool) {
	if id < 0 || int(id) >= len(blockEntityTypeNames) || blockEntityTypeNames[id] == "" {
		return "", false
	}
	return blockEntityTypeNames[id], true
}

func (s *ItemStack) SetBlockEntityData(entityType int32, tag nbt.CompoundTag) bool {
	return s.setTypedEntityData(DataComponentBlockEntityData, RegistrySizeBlockEntityType, entityType, tag)
}

func (s *ItemStack) SetEntityData(entityType int32, tag nbt.CompoundTag) bool {
	return s.setTypedEntityData(DataComponentEntityData, RegistrySizeEntityType, entityType, tag)
}

func (s *ItemStack) setTypedEntityData(component, registrySize, entityType int32, tag nbt.CompoundTag) bool {
	if entityType < 0 || entityType >= registrySize {
		return false
	}
	encoded, err := nbt.EncodeNetwork(withoutEntityID(tag))
	if err != nil {
		return false
	}
	var value Buffer
	value.PutVarInt(entityType)
	value.PutRaw(encoded)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: component, Data: value.Bytes()})
	return true
}

func (s ItemStack) BlockEntityDataOf() (int32, nbt.Compound, bool) {
	id, tag, ok := s.BlockEntityDataTag()
	view, _ := nbt.CompoundView(tag)
	return id, view, ok
}

func (s ItemStack) BlockEntityDataTag() (int32, nbt.CompoundTag, bool) {
	return s.typedEntityDataOf(DataComponentBlockEntityData)
}

func (s ItemStack) EntityDataTag() (int32, nbt.CompoundTag, bool) {
	return s.typedEntityDataOf(DataComponentEntityData)
}

func (s ItemStack) typedEntityDataOf(component int32) (int32, nbt.CompoundTag, bool) {
	for _, raw := range s.Raw {
		if raw.Type != component {
			continue
		}
		r := NewReader(raw.Data)
		entityType := r.ReadVarInt()
		if r.Err() != nil {
			return 0, nil, false
		}
		tag, _, err := nbt.DecodeNetworkOrdered(r.Rest())
		if err != nil {
			return 0, nil, false
		}
		compound, ok := tag.(nbt.CompoundTag)
		if !ok {
			return 0, nil, false
		}
		return entityType, withoutEntityID(compound), true
	}
	return 0, nil, false
}

func withoutEntityID(tag nbt.CompoundTag) nbt.CompoundTag {
	if tag == nil {
		return nbt.NewOrderedCompound(0)
	}
	if _, hasID := tag.Entries()["id"]; !hasID {
		return tag
	}
	out := nbt.ShallowCopyCompound(tag)
	out.Delete("id")
	return out
}
