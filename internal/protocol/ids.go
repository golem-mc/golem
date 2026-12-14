package protocol

const (
	Version     = 777
	GameVersion = "26.3"
)

const (
	DebugSubscriptionTickTime                 = 0
	DebugSubscriptionBees                     = 1
	DebugSubscriptionBrains                   = 2
	DebugSubscriptionBreezes                  = 3
	DebugSubscriptionGoalSelectors            = 4
	DebugSubscriptionEntityPaths              = 5
	DebugSubscriptionEntityBlockIntersections = 6
	DebugSubscriptionBeeHives                 = 7
	DebugSubscriptionPOIs                     = 8
	DebugSubscriptionRedstoneWireOrientations = 9
	DebugSubscriptionVillageSections          = 10
	DebugSubscriptionRaids                    = 11
	DebugSubscriptionStructures               = 12
	DebugSubscriptionGameEventListeners       = 13
	DebugSubscriptionNeighborUpdates          = 14
	DebugSubscriptionGameEvents               = 15
	DebugSubscriptionCount                    = 16
	DebugSampleTickTime                       = 0

	DebugBlockIntersectionInBlock = 0
	DebugBlockIntersectionInFluid = 1
	DebugBlockIntersectionInAir   = 2
)

const (
	BossEventAdd        = 0
	BossEventRemove     = 1
	BossEventProgress   = 2
	BossEventName       = 3
	BossEventStyle      = 4
	BossEventProperties = 5
)

const (
	BossBarColorPurple     = 5
	BossBarOverlayProgress = 0
)

const (
	GameEventNoRespawnBlockAvailable = 0

	GameEventStartWaitingForChunks = 13

	GameEventDemoEvent = 5

	GameEventChangeGameMode = 3

	GameEventArrowHit = 6

	GameEventBeginRaining = 1
	GameEventEndRaining   = 2
	GameEventRainLevel    = 7
	GameEventThunderLevel = 8

	GameEventWinGame = 4

	GameEventImmediateRespawn = 11

	GameEventGuardianElderEffect = 10

	GameEventPufferFishSting = 9

	GameEventLimitedCrafting = 12
)

const (
	WaypointTrack   = 0
	WaypointUntrack = 1
	WaypointUpdate  = 2

	WaypointTypeEmpty   = 0
	WaypointTypeVec3i   = 1
	WaypointTypeChunk   = 2
	WaypointTypeAzimuth = 3
)

const (
	EntityStatusKineticHit           = 2
	EntityStatusDeath                = 3
	EntityStatusHoglinAttack         = 4
	EntityStatusIronGolemAttack      = 4
	EntityStatusIronGolemOfferFlower = 11
	EntityStatusIronGolemStopFlower  = 34
	EntityStatusDeathPoof            = 60
	EntityStatusBoatSink             = 71
	EntityStatusBoatLaunch           = 72

	EntityStatusArrowEffectPuff = 0

	EntityStatusLoveHearts = 18

	EntityStatusFireworkBurst = 17

	EntityStatusOpLevelBase = 24

	EntityStatusUseFinished = 9

	EntityStatusFoxEat = 45

	EntityStatusTeleportParticles  = 46
	EntityStatusWitchParticles     = 15
	EntityStatusVillagerHappy      = 14
	EntityStatusVillagerSplash     = 42
	EntityStatusZombieVillagerCure = 16
	EntityStatusVillagerAngry      = 13
	EntityStatusVillagerHearts     = 12

	EntityStatusFishingPull = 31

	EntityStatusRabbitJump = 1

	EntityStatusEatGrass = 10

	EntityStatusWolfShake     = 8
	EntityStatusWolfStopShake = 56

	EntityStatusGuardianAttack  = 21
	EntityStatusEvokerFangsBite = 4
	EntityStatusRavagerAttack   = 4
	EntityStatusRavagerStun     = 39
	EntityStatusRavagerRoar     = 69
	EntityStatusGoatLowerHead   = 58
	EntityStatusGoatRaiseHead   = 59
	EntityStatusWardenTendril   = 61
	EntityStatusWardenSonicBoom = 62

	EntityStatusSquidTentacles = 19

	EntityStatusReducedDebugOn  = 22
	EntityStatusReducedDebugOff = 23

	EntityStatusBreakMainHand = 47
	EntityStatusBreakOffHand  = 48
	EntityStatusBreakHead     = 49
	EntityStatusBreakChest    = 50
	EntityStatusBreakLegs     = 51
	EntityStatusBreakFeet     = 52
	EntityStatusBreakBody     = 65
	EntityStatusBreakSaddle   = 68

	EntityStatusTotem           = 35
	EntityStatusArmorStandShake = 32
)

const (
	ClientCommandPerformRespawn        = 0
	ClientCommandRequestStats          = 1
	ClientCommandRequestGameRuleValues = 2
)

const (
	ChatModeHidden = 2
	MainHandLeft   = 0
	MainHandRight  = 1
)

const ChatModeFull = 0

const (
	ServerLinkBugReport = 0
)

const (
	WorldEventBlockBreak              = 2001
	WorldEventDestroyBlockParticles   = 2014
	WorldEventDestroyProgress         = 2019
	WorldEventDestroyProgressSound    = 2020
	WorldEventFireExtinguish          = 1009
	WorldEventTurtleEggPlacement      = 2012
	WorldEventMaceSmash               = 2013
	WorldEventAnvilUse                = 1030
	WorldEventSmithingUse             = 1044
	WorldEventLecternPageTurn         = 1043
	WorldEventGrindstoneUsed          = 1042
	WorldEventZombieDrowned           = 1040
	WorldEventHuskDrowned             = 1041
	WorldEventZombieVillagerCured     = 1027
	WorldEventZombieVillagerInfected  = 1026
	WorldEventSkeletonToStray         = 1048
	WorldEventAnvilBroken             = 1029
	WorldEventAnvilLand               = 1031
	WorldEventPortalTravel            = 1032
	WorldEventDripstoneLand           = 1045
	WorldEventSulfurSpikeLand         = 1052
	WorldEventDispense                = 1000
	WorldEventDispenseFail            = 1001
	WorldEventProjectileLaunch        = 1002
	WorldEventDispenseAnim            = 2000
	WorldEventGhastWarn               = 1015
	WorldEventGhastShoot              = 1016
	WorldEventWitherBreak             = 1022
	WorldEventWitherSpawn             = 1023
	WorldEventWitherShoot             = 1024
	WorldEventBlazeShoot              = 1018
	WorldEventCrafterCraft            = 1049
	WorldEventCrafterFail             = 1050
	WorldEventCrafterAnim             = 2010
	WorldEventBeeGrowth               = 2011
	WorldEventBonemeal                = 1505
	WorldEventCobwebWeave             = 3018
	WorldEventEndPortalFrameFill      = 1503
	WorldEventEndPortalSpawn          = 1038
	WorldEventWaxOn                   = 3003
	WorldEventPotionSplash            = 2002
	WorldEventPotionSplashInstant     = 2007
	WorldEventPotionBreakSound        = 1053
	WorldEventInstantPotionBreakSound = 1054
	WorldEventJukeboxPlay             = 1010
	WorldEventJukeboxStop             = 1011
	WorldEventBrewing                 = 1035
	WorldEventDragonEggTeleport       = 2015
	WorldEventShulkerTeleport         = 2016
	WorldEventConsumeTeleport         = 2017
	WorldEventEndermanTeleport        = 2018
)

const (
	SoundCategoryMaster  = 0
	SoundCategoryMusic   = 1
	SoundCategoryRecord  = 2
	SoundCategoryWeather = 3
	SoundCategoryBlock   = 4
	SoundCategoryHostile = 5
	SoundCategoryNeutral = 6
	SoundCategoryPlayer  = 7
	SoundCategoryAmbient = 8
	SoundCategoryVoice   = 9
	SoundCategoryUI      = 10
)

const (
	AttributeMaxHealth     = 23
	AttributeMovementSpeed = 26
	AttributeJumpStrength  = 19
	AttributeArmor         = 1
)

const SoundEventWindChargeBurst = 1777

const SoundEventBreezeWindBurst = 211

const SoundEventGenericExplode = 704

const (
	AnimationLeaveBed         = 0
	AnimationCriticalHit      = 1
	AnimationMagicCriticalHit = 2
)

const (
	HandMain = iota
	HandOff
)

func IDOrZero(id, n int32) int32 {
	if id < 0 || id >= n {
		return 0
	}
	return id
}

func IDWrap(id, n int32) int32 {
	return (id%n + n) % n
}

const (
	PlayerCommandLeaveBed          = 0
	PlayerCommandStartSprinting    = 1
	PlayerCommandStopSprinting     = 2
	PlayerCommandStartFlyingElytra = 6
)

const (
	PlayerActionStartedDigging = 0

	PlayerActionChangeDestroyDirection = 1

	PlayerActionCancelledDigging = 2
	PlayerActionFinishedDigging  = 3
	PlayerActionDropItemStack    = 4
	PlayerActionDropItem         = 5

	PlayerActionReleaseUseItem = 6

	PlayerActionSwapItemInHand = 7

	PlayerActionStab = 8
)

const (
	FaceBottom = 0
	FaceTop    = 1
	FaceNorth  = 2
	FaceSouth  = 3
	FaceWest   = 4
	FaceEast   = 5
)

var FaceOffset = [6][3]int32{
	FaceBottom: {0, -1, 0},
	FaceTop:    {0, 1, 0},
	FaceNorth:  {0, 0, -1},
	FaceSouth:  {0, 0, 1},
	FaceWest:   {-1, 0, 0},
	FaceEast:   {1, 0, 0},
}

const (
	InputForward  = 0x01
	InputBackward = 0x02
	InputLeft     = 0x04
	InputRight    = 0x08
	InputJump     = 0x10
	InputSneak    = 0x20
	InputSprint   = 0x40
)

const (
	MetadataByte                          = 0
	MetadataVarInt                        = 1
	MetadataVarLong                       = 2
	MetadataFloat                         = 3
	MetadataString                        = 4
	MetadataText                          = 5
	MetadataSlot                          = 7
	MetadataBoolean                       = 8
	MetadataPose                          = 20
	MetadataHumanoidArm                   = 42
	MetadataResolvableProfile             = 41
	MetadataArmadilloState                = 36
	MetadataCopperGolemState              = 37
	MetadataWeatheringCopperState         = 38
	MetadataSnifferState                  = 35
	MetadataOptionalVarInt                = 19
	MetadataOptionalLivingEntityReference = 13
	MetadataBlockPos                      = 10
	MetadataOptionalPosition              = 11
	MetadataOptionalBlockState            = 15
	MetadataBlockState                    = 14
	MetadataParticles                     = 17
	MetadataParticle                      = 16
	MetadataOptionalText                  = 6
	MetadataDirection                     = 12
	MetadataCatVariant                    = 21
	MetadataCatSoundVariant               = 22
	MetadataCowVariant                    = 23
	MetadataCowSoundVariant               = 24
	MetadataPigVariant                    = 28
	MetadataPigSoundVariant               = 29
	MetadataChickenVariant                = 30
	MetadataChickenSoundVariant           = 31
	MetadataWolfVariant                   = 25
	MetadataWolfSoundVariant              = 26
	MetadataFrogVariant                   = 27
	MetadataPaintingVariant               = 34
	MetadataVillagerData                  = 18
	MetadataRotations                     = 9
	MetadataVector3                       = 39
	MetadataQuaternion                    = 40
	MetadataDyeColor                      = 43
)

const (
	DataComponentCustomData               = 0
	DataComponentDamage                   = 3
	DataComponentUnbreakable              = 4
	DataComponentCustomName               = 6
	DataComponentEnchantments             = 13
	DataComponentRepairCost               = 19
	DataComponentEnchantmentGlintOverride = 21
	DataComponentStoredEnchantments       = 45
	DataComponentContainer                = 77
)

const DataComponentTypeCount = 122

const (
	DataComponentBlockTransformer         = 43
	DataComponentDyedColor                = 47
	DataComponentSulfurCubeContent        = 80
	DataComponentBucketEntityData         = 61
	DataComponentSalmonSize               = 93
	DataComponentTropicalFishPattern      = 95
	DataComponentTropicalFishBaseColor    = 96
	DataComponentTropicalFishPatternColor = 97
	DataComponentAxolotlVariant           = 111
	DataComponentVillagerVariant          = 88
	DataComponentWolfVariant              = 89
	DataComponentWolfSoundVariant         = 90
	DataComponentWolfCollar               = 91
	DataComponentFoxVariant               = 92
	DataComponentParrotVariant            = 94
	DataComponentMooshroomVariant         = 98
	DataComponentPigVariant               = 100
	DataComponentPigSoundVariant          = 101
	DataComponentCowVariant               = 102
	DataComponentCowSoundVariant          = 103
	DataComponentChickenVariant           = 104
	DataComponentChickenSoundVariant      = 105
	DataComponentZombieNautilusVariant    = 106
	DataComponentFrogVariant              = 107
	DataComponentHorseVariant             = 108
	DataComponentLlamaVariant             = 110
	DataComponentCatVariant               = 112
	DataComponentCatSoundVariant          = 113
	DataComponentCatCollar                = 114
	DataComponentSheepColor               = 115
	DataComponentShulkerColor             = 116
	DataComponentCushionColor             = 121
	DataComponentBundleContents           = 52
	DataComponentChargedProjectiles       = 51
	DataComponentPotionContents           = 53
	DataComponentPotionDurationScale      = 54
	DataComponentSuspiciousStew           = 55
	DataComponentOminousBottleAmplifier   = 65
	DataComponentJukeboxPlayable          = 66
	DataComponentFireworkExplosion        = 70
	DataComponentFireworks                = 71
	DataComponentTrim                     = 58
	DataComponentInstrument               = 63
	DataComponentWritableBookContent      = 56
	DataComponentWrittenBookContent       = 57
	DataComponentProfile                  = 72
	DataComponentCustomModelData          = 17
	DataComponentBannerPatterns           = 74
	DataComponentItemName                 = 9
	DataComponentLore                     = 11
	DataComponentAttributeModifiers       = 16
	DataComponentRarity                   = 12
	DataComponentItemModel                = 10
	DataComponentTooltipStyle             = 35
	DataComponentCompostable              = 84
	DataComponentUseEffects               = 5
	DataComponentPiercingWeapon           = 38
	DataComponentKineticWeapon            = 39
	DataComponentAttackAnimation          = 40
	DataComponentInteractAnimation        = 41
	DataComponentVillagerFood             = 44
	DataComponentCookingFuel              = 85
	DataComponentBrewingFuel              = 86
	DataComponentMobVisibility            = 87
	DataComponentMaxStackSize             = 1
	DataComponentMaxDamage                = 2
	DataComponentMinimumAttackCharge      = 7
	DataComponentDamageType               = 8
	DataComponentEnchantable              = 31
	DataComponentRepairable               = 33
	DataComponentDye                      = 46
	DataComponentProvidesTrimMaterial     = 64
	DataComponentProvidesBannerPatterns   = 67
	DataComponentProvidesPotteryPattern   = 117
	DataComponentBreakSound               = 83
	DataComponentTooltipDisplay           = 18
	DataComponentBaseColor                = 75
	DataComponentPaintingVariant          = 109
	DataComponentRabbitVariant            = 99
	DataComponentLodestoneTracker         = 69
	DataComponentBlockState               = 78
	DataComponentEntityData               = 60
	DataComponentMapID                    = 48

	DataComponentMapDecorations    = 49
	DataComponentBlockEntityData   = 62
	DataComponentNoteBlockSound    = 73
	DataComponentPotDecorations    = 76
	DataComponentBees              = 79
	DataComponentSignTextFront     = 118
	DataComponentSignTextBack      = 119
	DataComponentWaxed             = 120
	DataComponentMapPostProcessing = 50
	DataComponentCanPlaceOn        = 14
	DataComponentCanBreak          = 15
	DataComponentEquippable        = 32
	DataComponentFood              = 23
	DataComponentConsumable        = 24
	DataComponentUseRemainder      = 25
	DataComponentUseCooldown       = 26
	DataComponentTool              = 28
	DataComponentWeapon            = 29
	DataComponentBlocksAttacks     = 37
	DataComponentDamageResistant   = 27
	DataComponentGlider            = 34
	DataComponentDeathProtection   = 36
	DataComponentAttackRange       = 30
)

const (
	RegistrySizeItem             = 1658
	RegistrySizePotion           = 46
	RegistrySizeMobEffect        = 40
	RegistrySizeBannerPattern    = 43
	RegistrySizePaintingVariant  = 51
	RegistrySizeInstrument       = 8
	RegistrySizeBlockTransformer = 3
	RegistrySizeJukeboxSong      = 22
	RegistrySizeTrimMaterial     = 11
	RegistrySizeTrimPattern      = 18
	RegistrySizeEntityType       = 161
	RegistrySizeSoundEvent       = 1991
	RegistrySizeBlockEntityType  = 49
	RegistrySizeBlock            = 1286
)

const (
	GlintUnset  int8 = 0
	GlintShown  int8 = 1
	GlintHidden int8 = 2
)

const (
	MetadataIndexEntityFlags       = 0
	MetadataIndexAir               = 1
	MetadataIndexCustomName        = 2
	MetadataIndexCustomNameVisible = 3
	MetadataIndexSilent            = 4
	MetadataIndexNoGravity         = 5
	MetadataIndexPose              = 6
	MetadataIndexTicksFrozen       = 7
	MetadataIndexSleepingPos       = 14
	MetadataIndexItemSlot          = 8
	MetadataIndexHandState         = 8
	MetadataIndexLivingHealth      = 9
	MetadataIndexArrowCount        = 12
	MetadataIndexStingerCount      = 13
	MetadataIndexCloudRadius       = 8
	MetadataIndexCloudWaiting      = 9
	MetadataIndexCloudParticle     = 10
	MetadataIndexEffectParticles   = 10
	MetadataIndexEffectAmbient     = 11
	MetadataIndexAbsorption        = 17
	MetadataIndexScore             = 18
	MetadataIndexShoulderLeft      = 19
	MetadataIndexShoulderRight     = 20
	MetadataIndexMainHand          = 15
	MetadataIndexSkinParts         = 16
	MetadataIndexMobFlags          = 15
	MetadataIndexBaby              = 16
	MetadataIndexPiglinImmune      = 16
	MetadataIndexPiglinBaby        = 17
	MetadataIndexPiglinCharging    = 18
	MetadataIndexPiglinDancing     = 19
	MetadataIndexAgeLocked         = 17

	MetadataIndexHoglinImmune            = 18
	MetadataIndexDolphinGotFish          = 18
	MetadataIndexDolphinMoistness        = 19
	MetadataIndexBeeFlags                = 18
	MetadataIndexBeeAngerEnd             = 19
	MetadataIndexTurtleHasEgg            = 18
	MetadataIndexTurtleLayingEgg         = 19
	MetadataIndexHappyGhastLeashHolder   = 18
	MetadataIndexHappyGhastStaysStill    = 19
	MetadataIndexHookedEntity            = 8
	MetadataIndexBite                    = 9
	MetadataIndexCowVariant              = 18
	MetadataIndexCowSoundVariant         = 19
	MetadataIndexChickenVariant          = 18
	MetadataIndexChickenSoundVariant     = 19
	MetadataIndexPigVariant              = 19
	MetadataIndexPigSoundVariant         = 20
	MetadataIndexWolfBegging             = 20
	MetadataIndexWolfCollar              = 21
	MetadataIndexWolfAngerEnd            = 22
	MetadataIndexWolfVariant             = 23
	MetadataIndexWolfSoundVariant        = 24
	MetadataIndexSheepColour             = 18
	MetadataIndexHorseFlags              = 18
	MetadataIndexHorseVariant            = 19
	MetadataIndexChestedHorseChest       = 19
	MetadataIndexLlamaStrength           = 20
	MetadataIndexLlamaVariant            = 21
	MetadataIndexTamableFlags            = 18
	MetadataIndexTamableOwner            = 19
	MetadataIndexNautilusDash            = 20
	MetadataIndexZombieNautilusVariant   = 21
	MetadataZombieNautilusVariant        = 32
	MetadataIndexParrotVariant           = 20
	MetadataIndexCatVariant              = 20
	MetadataIndexCatLying                = 21
	MetadataIndexCatRelaxing             = 22
	MetadataIndexCatCollar               = 23
	MetadataIndexCatSoundVariant         = 24
	MetadataIndexOcelotTrusting          = 18
	MetadataIndexMooshroomVariant        = 18
	MetadataIndexRabbitType              = 18
	MetadataIndexPolarBearStanding       = 18
	MetadataIndexCamelDash               = 19
	MetadataIndexCamelLastPoseChangeTick = 20
	MetadataIndexAllayDancing            = 16
	MetadataIndexAllayCanDuplicate       = 17
	MetadataIndexArmadilloState          = 18
	MetadataIndexCopperGolemWeather      = 16
	MetadataIndexCopperGolemState        = 17
	MetadataIndexSnifferState            = 18
	MetadataIndexSnifferDropSeedAt       = 19
	MetadataIndexPandaUnhappyCounter     = 18
	MetadataIndexPandaSneezeCounter      = 19
	MetadataIndexPandaEatCounter         = 20
	MetadataIndexPandaMainGene           = 21
	MetadataIndexPandaHiddenGene         = 22
	MetadataIndexPandaFlags              = 23
	MetadataIndexFoxType                 = 18
	MetadataIndexFoxFlags                = 19
	MetadataIndexAxolotlVariant          = 18
	MetadataIndexAxolotlPlayingDead      = 19
	MetadataIndexAxolotlFromBucket       = 20
	MetadataIndexFishFromBucket          = 16
	MetadataIndexTadpoleAgeLocked        = 17
	MetadataIndexFrogVariant             = 18
	MetadataIndexFrogTongueTarget        = 19
	MetadataIndexSalmonSize              = 17
	MetadataIndexTropicalFishVariant     = 17
	MetadataIndexPufferfishPuff          = 17
	MetadataIndexWardenAnger             = 16
	MetadataIndexGuardianMoving          = 16
	MetadataIndexBlazeFlags              = 16
	MetadataIndexWitherTargetA           = 16
	MetadataIndexWitherTargetB           = 17
	MetadataIndexWitherTargetC           = 18
	MetadataIndexWitherInvul             = 19
	MetadataIndexGhastCharging           = 16
	MetadataIndexDragonPhase             = 16
	MetadataIndexGuardianTarget          = 17
	MetadataIndexCreakingCanMove         = 16
	MetadataIndexCreakingActive          = 17
	MetadataIndexCreakingTearingDown     = 18
	MetadataIndexCreakingHome            = 19
	MetadataIndexShulkerFace             = 16
	MetadataIndexShulkerPeek             = 17
	MetadataIndexShulkerColor            = 18
	MetadataIndexStriderBoost            = 18
	MetadataIndexPigBoost                = MetadataIndexStriderBoost
	MetadataIndexStriderCold             = 19
	MetadataIndexGoatScreaming           = 18
	MetadataIndexGoatLeftHorn            = 19
	MetadataIndexGoatRightHorn           = 20
	MetadataIndexSpiderClimbing          = 16
	MetadataIndexCreeperSwell            = 16
	MetadataIndexCreeperPowered          = 17
	MetadataIndexCreeperIgnited          = 18
	MetadataIndexEndermanCarried         = 16
	MetadataIndexEndermanScreaming       = 17
	MetadataIndexEndermanStaring         = 18
	MetadataIndexRaiderCelebrating       = 16
	MetadataIndexWitchDrinking           = 17
	MetadataIndexPillagerCharging        = 17
	MetadataIndexVexFlags                = 16
	MetadataIndexSpellcasting            = 17
	MetadataIndexBoggedSheared           = 16
	MetadataIndexGolemFlags              = 16
	MetadataIndexPhantomSize             = 16
	MetadataIndexCubeSize                = 18
	MetadataIndexSulfurCubeMaxFuse       = 19
	MetadataIndexSulfurCubeFromBucket    = 20
	MetadataIndexZombieDrowning          = 18
	MetadataIndexSkeletonStraying        = 16
	MetadataIndexGlowSquidDark           = 18
	MetadataIndexZombieVillagerCuring    = 19
	MetadataIndexVillagerData            = 20
	MetadataIndexVillagerDataFinalized   = 21
	MetadataIndexVillagerUnhappy         = 18
	MetadataIndexVillagerVillagerData    = 19
	MetadataIndexVillagerFinalized       = 20
	MetadataIndexArrowFlags              = 8
	MetadataIndexArrowPierce             = 9
	MetadataIndexArrowInGround           = 10
	MetadataIndexArrowColor              = 11
	MetadataIndexTridentLoyalty          = 11
	MetadataIndexTridentFoil             = 12
	MetadataIndexOrbValue                = 8
	MetadataIndexTNTFuse                 = 8
	MetadataIndexTNTBlockState           = 9
	MetadataIndexFireworkAttachedTo      = 9
	MetadataIndexFireworkShotAtAngle     = 10
	MetadataIndexFallingBlockStartPos    = 8
	MetadataIndexHangingDirection        = 8
	MetadataIndexPaintingVariant         = 9
	MetadataIndexFrameItem               = 9
	MetadataIndexFrameRotation           = 10
	MetadataIndexVehicleShake            = 8
	MetadataIndexVehicleShakeDirection   = 9
	MetadataIndexVehicleShakeDamage      = 10
	MetadataIndexMinecartDisplayBlock    = 11
	MetadataIndexMinecartDisplayOffset   = 12
	MetadataIndexMinecartFurnaceFuel     = 13
	MetadataIndexMinecartCommand         = 13
	MetadataIndexMinecartLastOutput      = 14
	BoatHurtDirDefault                   = 1
	MetadataIndexBoatLeftPaddle          = 11
	MetadataIndexBoatRightPaddle         = 12
	MetadataIndexBoatBubbleTime          = 13
	MetadataIndexEndCrystalBeam          = 8
	MetadataIndexEndCrystalShowBottom    = 9
	MetadataIndexArmorStandFlags         = 15
	MetadataIndexArmorStandHead          = 16
	MetadataIndexArmorStandBody          = 17
	MetadataIndexArmorStandLeftArm       = 18
	MetadataIndexArmorStandRightArm      = 19
	MetadataIndexArmorStandLeftLeg       = 20
	MetadataIndexArmorStandRightLeg      = 21
	MetadataIndexAvatarMainHand          = 15
	MetadataIndexAvatarLayers            = 16
	MetadataIndexMannequinProfile        = 17
	MetadataIndexMannequinImmovable      = 18
	MetadataIndexMannequinLabel          = 19
	MetadataEnd                          = 0xFF
)

const (
	ArmorStandFlagSmall       = 0x01
	ArmorStandFlagArms        = 0x04
	ArmorStandFlagNoBasePlate = 0x08
	ArmorStandFlagMarker      = 0x10
)

const (
	EntityFlagArrowCrit   = 0x01
	EntityFlagArrowNoClip = 0x02
)

const EntityFlagClimbing = 0x01

const (
	EntityFlagHandActive    = 0x01
	EntityFlagActiveHandOff = 0x02
	EntityFlagSpinAttack    = 0x04
)

const (
	EntityFlagOnFire    = 0x01
	EntityFlagSneaking  = 0x02
	EntityFlagSprinting = 0x08
	EntityFlagSwimming  = 0x10
	EntityFlagInvisible = 0x20
	EntityFlagGlowing   = 0x40
	EntityFlagFlying    = 0x80
)

const EntityEventDrown = 67

const EntityEventHoneySlide = 54

const EntityEventHoneySlideParticles = 53

const (
	EntityFlagNoAI       = 0x01
	EntityFlagLeftHanded = 0x02
	EntityFlagAggressive = 0x04
)

const (
	PoseStanding = 0

	PoseFallFlying = 1

	PoseSleeping   = 2
	PoseSwimming   = 3
	PoseSpinAttack = 4
	PoseSneaking   = 5

	PoseLongJumping = 6
	PoseCroaking    = 8
	PoseUsingTongue = 9
	PoseSitting     = 10

	PoseDying = 7

	PoseRoaring  = 11
	PoseSniffing = 12
	PoseEmerging = 13
	PoseDigging  = 14
	PoseSliding  = 15
	PoseShooting = 16
	PoseInhaling = 17
)

const (
	EquipMainHand = 0
	EquipOffHand  = 1
	EquipFeet     = 2
	EquipLegs     = 3
	EquipChest    = 4
	EquipHead     = 5
	EquipBody     = 6
	EquipSaddle   = 7
)

const (
	GameModeSurvival = iota
	GameModeCreative
	GameModeAdventure
	GameModeSpectator
)

const (
	MenuGeneric9x1   = 0
	MenuGeneric9x3   = 2
	MenuGeneric9x6   = 5
	MenuCrafter      = 7
	MenuAnvil        = 8
	MenuBeacon       = 9
	MenuBlastFurnace = 10
	MenuBrewingStand = 11
	MenuCrafting     = 12
	MenuEnchantment  = 13
	MenuFurnace      = 14
	MenuGrindstone   = 15
	MenuHopper       = 16
	MenuLectern      = 17
	MenuLoom         = 18
	MenuMerchant     = 19
	MenuGeneric3x3   = 6
	MenuShulkerBox   = 20
	MenuSmithing     = 21
	MenuSmoker       = 22
	MenuCartography  = 23
	MenuStonecutter  = 24
)

const (
	BlockEntityFurnace               = 0
	BlockEntityChest                 = 1
	BlockEntityTrappedChest          = 2
	BlockEntityEnderChest            = 3
	BlockEntityJukebox               = 4
	BlockEntityDispenser             = 5
	BlockEntityDropper               = 6
	BlockEntitySign                  = 7
	BlockEntityHangingSign           = 8
	BlockEntitySpawner               = 9
	BlockEntityCreakingHeart         = 10
	BlockEntityPiston                = 11
	BlockEntityBrewingStand          = 12
	BlockEntityEnchantingTable       = 13
	BlockEntityEndPortal             = 14
	BlockEntityBeacon                = 15
	BlockEntitySkull                 = 16
	BlockEntityDaylightDetector      = 17
	BlockEntityHopper                = 18
	BlockEntityComparator            = 19
	BlockEntityBanner                = 20
	BlockEntityStructureBlock        = 21
	BlockEntityEndGateway            = 22
	BlockEntityCommandBlock          = 23
	BlockEntityShulkerBox            = 24
	BlockEntityConduit               = 25
	BlockEntityBarrel                = 26
	BlockEntitySmoker                = 27
	BlockEntityBlastFurnace          = 28
	BlockEntityLectern               = 29
	BlockEntityBell                  = 30
	BlockEntityJigsaw                = 31
	BlockEntityCampfire              = 32
	BlockEntityBeehive               = 33
	BlockEntitySculkSensor           = 34
	BlockEntityCalibratedSculkSensor = 35
	BlockEntitySculkCatalyst         = 36
	BlockEntitySculkShrieker         = 37
	BlockEntityChiseledBookshelf     = 38
	BlockEntityShelf                 = 39
	BlockEntityBrushableBlock        = 40
	BlockEntityDecoratedPot          = 41
	BlockEntityCrafter               = 42
	BlockEntityTrialSpawner          = 43
	BlockEntityVault                 = 44
	BlockEntityTestBlock             = 45
	BlockEntityTestInstanceBlock     = 46
	BlockEntityCopperGolemStatue     = 47
	BlockEntityPotentSulfur          = 48
)

const (
	BlockChest        = 245
	BlockTrappedChest = 523
	BlockFurnace      = 253
	BlockEnderChest   = 451
	BlockDispenser    = 114
	BlockDropper      = 536
	BlockHopper       = 530
	BlockBarrel       = 929
	BlockBell         = 938
	BlockNoteBlock    = 118
)

var BlockShulkerBoxIDs = map[string]int32{
	"shulker_box":            735,
	"white_shulker_box":      736,
	"orange_shulker_box":     737,
	"magenta_shulker_box":    738,
	"light_blue_shulker_box": 739,
	"yellow_shulker_box":     740,
	"lime_shulker_box":       741,
	"pink_shulker_box":       742,
	"gray_shulker_box":       743,
	"light_gray_shulker_box": 744,
	"cyan_shulker_box":       745,
	"purple_shulker_box":     746,
	"blue_shulker_box":       747,
	"brown_shulker_box":      748,
	"green_shulker_box":      749,
	"red_shulker_box":        750,
	"black_shulker_box":      751,
}

var BlockCopperChestIDs = map[string]int32{
	"copper_chest":                 1198,
	"exposed_copper_chest":         1199,
	"weathered_copper_chest":       1200,
	"oxidized_copper_chest":        1201,
	"waxed_copper_chest":           1202,
	"waxed_exposed_copper_chest":   1203,
	"waxed_weathered_copper_chest": 1204,
	"waxed_oxidized_copper_chest":  1205,
}

const (
	BlockPiston       = 149
	BlockStickyPiston = 138
	BlockPistonHead   = 150
	BlockMovingPiston = 199
	BlockComparator   = 526
	BlockObserver     = 734
)

const (
	PistonActionExtend  = 0
	PistonActionRetract = 1
)

const ChestActionLid = 1

const (
	FurnacePropertyFuelLeft      = 0
	FurnacePropertyFuelTotal     = 1
	FurnacePropertyProgress      = 2
	FurnacePropertyProgressTotal = 3
)

const (
	BrewingPropertyBrewTime  = 0
	BrewingPropertyFuel      = 1
	BrewingPropertyBrewTotal = 2
	BrewingPropertyFuelTotal = 3
)

const (
	CrafterPropertySlots     = 0
	CrafterPropertyTriggered = 9
)

const (
	EnchantPropertyCost0    = 0
	EnchantPropertyCost1    = 1
	EnchantPropertyCost2    = 2
	EnchantPropertySeed     = 3
	EnchantPropertyEnchant0 = 4
	EnchantPropertyEnchant1 = 5
	EnchantPropertyEnchant2 = 6
	EnchantPropertyLevel0   = 7
	EnchantPropertyLevel1   = 8
	EnchantPropertyLevel2   = 9
	EnchantPropertyCount    = 10
)

const (
	BeaconPropertyLevels    = 0
	BeaconPropertyPrimary   = 1
	BeaconPropertySecondary = 2
	BeaconPropertyCount     = 3
)

const (
	ClickModePickup = iota
	ClickModeQuickMove
	ClickModeSwap
	ClickModeClone
	ClickModeThrow
	ClickModeDrag
	ClickModeCollect
)

const ClickClaimLimit = 128

const HashedPatchLimit = 256

const (
	AbilityInvulnerable = 0x01
	AbilityFlying       = 0x02
	AbilityAllowFlying  = 0x04
	AbilityCreative     = 0x08
)

const (
	HorseFlagTame      = 0x02
	HorseFlagBred      = 0x08
	HorseFlagEating    = 0x10
	HorseFlagStanding  = 0x20
	HorseFlagMouthOpen = 0x40
)

const (
	FoxSitting   = 0x01
	FoxCrouching = 0x04
	FoxInterest  = 0x08
	FoxPouncing  = 0x10
	FoxSleeping  = 0x20
	FoxFaceplant = 0x40
	FoxDefending = 0x80
)

const (
	TamableSitting = 0x01
	TamableTame    = 0x04

	EntityEventTameFailed = 6
	EntityEventTamed      = 7
)

const (
	EntityEventTrustFailed = 40
	EntityEventTrusted     = 41
)

const (
	EntityEventHorseTameFailed = 6
	EntityEventHorseTamed      = 7
)

const (
	PlayerCommandStartRidingJump = 3
	PlayerCommandStopRidingJump  = 4
	PlayerCommandOpenInventory   = 5
)

var RegistryLen func(name string) (int, bool)

func registrySize(name string, builtin int32) int32 {
	if RegistryLen != nil {
		if n, ok := RegistryLen(name); ok {
			return int32(n)
		}
	}
	return builtin
}

func holderVariantRegistry(component int32) (string, int32) {
	switch component {
	case DataComponentVillagerVariant:
		return "minecraft:villager_type", 7
	case DataComponentWolfVariant:
		return "minecraft:wolf_variant", 9
	case DataComponentWolfSoundVariant:
		return "minecraft:wolf_sound_variant", 7
	case DataComponentPigVariant:
		return "minecraft:pig_variant", 3
	case DataComponentPigSoundVariant:
		return "minecraft:pig_sound_variant", 3
	case DataComponentCowVariant:
		return "minecraft:cow_variant", 3
	case DataComponentCowSoundVariant:
		return "minecraft:cow_sound_variant", 2
	case DataComponentChickenVariant:
		return "minecraft:chicken_variant", 3
	case DataComponentChickenSoundVariant:
		return "minecraft:chicken_sound_variant", 2
	case DataComponentZombieNautilusVariant:
		return "minecraft:zombie_nautilus_variant", 2
	case DataComponentFrogVariant:
		return "minecraft:frog_variant", 3
	case DataComponentCatVariant:
		return "minecraft:cat_variant", 11
	case DataComponentCatSoundVariant:
		return "minecraft:cat_sound_variant", 2
	}
	return "", 0
}

func sizeBannerPattern() int32 {
	return registrySize("minecraft:banner_pattern", RegistrySizeBannerPattern)
}
func sizePaintingVariant() int32 {
	return registrySize("minecraft:painting_variant", RegistrySizePaintingVariant)
}
func sizeInstrument() int32  { return registrySize("minecraft:instrument", RegistrySizeInstrument) }
func sizeJukeboxSong() int32 { return registrySize("minecraft:jukebox_song", RegistrySizeJukeboxSong) }
func sizeTrimMaterial() int32 {
	return registrySize("minecraft:trim_material", RegistrySizeTrimMaterial)
}
func sizeTrimPattern() int32 { return registrySize("minecraft:trim_pattern", RegistrySizeTrimPattern) }
