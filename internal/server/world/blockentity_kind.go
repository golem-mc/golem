package world

type BlockEntityKind uint8

const KindNone BlockEntityKind = 0

const (
	KindBrushable BlockEntityKind = iota + 1
	KindChest
	KindTrappedChest
	KindFurnace
	KindBlastFurnace
	KindSmoker
	KindBrewingStand
	KindCrafter
	KindBarrel
	KindShulkerBox
	KindEnderChest
	KindDispenser
	KindDropper
	KindHopper
	KindComparator
	KindPiston
	KindSpawner
	KindCommandBlock
	KindBell
	KindJukebox
	KindLectern
	KindDaylightDetector
	KindBeacon
	KindSign
	KindHangingSign
	KindDecoratedPot
	KindShelf
	KindBanner
	KindSkull
	KindBeehive
	KindVault
	KindTrialSpawner
	KindCreakingHeart
	KindChiseledBookshelf
	KindConduit
	KindPotentSulfur
	KindCampfire
	KindSculkSensor
	KindCalibratedSculkSensor
	KindSculkShrieker
	KindSculkCatalyst
	KindCopperGolemStatue
	KindEnchantingTable
)

var kindNames = [...]string{
	KindBrushable:             "minecraft:brushable_block",
	KindChest:                 "minecraft:chest",
	KindTrappedChest:          "minecraft:trapped_chest",
	KindFurnace:               "minecraft:furnace",
	KindBlastFurnace:          "minecraft:blast_furnace",
	KindSmoker:                "minecraft:smoker",
	KindBrewingStand:          "minecraft:brewing_stand",
	KindCrafter:               "minecraft:crafter",
	KindBarrel:                "minecraft:barrel",
	KindShulkerBox:            "minecraft:shulker_box",
	KindEnderChest:            "minecraft:ender_chest",
	KindDispenser:             "minecraft:dispenser",
	KindDropper:               "minecraft:dropper",
	KindHopper:                "minecraft:hopper",
	KindComparator:            "minecraft:comparator",
	KindPiston:                "minecraft:piston",
	KindSpawner:               "minecraft:mob_spawner",
	KindCommandBlock:          "minecraft:command_block",
	KindBell:                  "minecraft:bell",
	KindJukebox:               "minecraft:jukebox",
	KindLectern:               "minecraft:lectern",
	KindDaylightDetector:      "minecraft:daylight_detector",
	KindBeacon:                "minecraft:beacon",
	KindSign:                  "minecraft:sign",
	KindHangingSign:           "minecraft:hanging_sign",
	KindDecoratedPot:          "minecraft:decorated_pot",
	KindShelf:                 "minecraft:shelf",
	KindBanner:                "minecraft:banner",
	KindSkull:                 "minecraft:skull",
	KindBeehive:               "minecraft:beehive",
	KindVault:                 "minecraft:vault",
	KindTrialSpawner:          "minecraft:trial_spawner",
	KindCreakingHeart:         "minecraft:creaking_heart",
	KindChiseledBookshelf:     "minecraft:chiseled_bookshelf",
	KindConduit:               "minecraft:conduit",
	KindCopperGolemStatue:     "minecraft:copper_golem_statue",
	KindPotentSulfur:          "minecraft:potent_sulfur",
	KindCampfire:              "minecraft:campfire",
	KindSculkSensor:           "minecraft:sculk_sensor",
	KindCalibratedSculkSensor: "minecraft:calibrated_sculk_sensor",
	KindSculkShrieker:         "minecraft:sculk_shrieker",
	KindSculkCatalyst:         "minecraft:sculk_catalyst",
	KindEnchantingTable:       "minecraft:enchanting_table",
}

func (k BlockEntityKind) Name() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return ""
}

func (k BlockEntityKind) String() string { return k.Name() }

var kindByName = func() map[string]BlockEntityKind {
	m := make(map[string]BlockEntityKind, len(kindNames))
	for k, name := range kindNames {
		if name != "" {
			m[name] = BlockEntityKind(k)
		}
	}
	return m
}()

func BlockEntityKindByName(name string) (BlockEntityKind, bool) {
	k, ok := kindByName[name]
	return k, ok
}
