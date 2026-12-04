package entity

import (
	"math"
	"math/rand"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type MobType = registry.EntityType

const NoMobType MobType = 0

func MobTypeOf(name string) MobType {
	if t, ok := registry.EntityTypeByName(registry.Qualify(name)); ok {
		return t
	}
	return NoMobType
}

const (
	TypeCow            = registry.EntityTypeCow
	TypeMooshroom      = registry.EntityTypeMooshroom
	TypePig            = registry.EntityTypePig
	TypeSheep          = registry.EntityTypeSheep
	TypeChicken        = registry.EntityTypeChicken
	TypeTurtle         = registry.EntityTypeTurtle
	TypeSquid          = registry.EntityTypeSquid
	TypeGlowSquid      = registry.EntityTypeGlowSquid
	TypeBat            = registry.EntityTypeBat
	TypeHappyGhast     = registry.EntityTypeHappyGhast
	TypeHorse          = registry.EntityTypeHorse
	TypeDonkey         = registry.EntityTypeDonkey
	TypeMule           = registry.EntityTypeMule
	TypeLlama          = registry.EntityTypeLlama
	TypeTraderLlama    = registry.EntityTypeTraderLlama
	TypeSkeletonHorse  = registry.EntityTypeSkeletonHorse
	TypeZombieHorse    = registry.EntityTypeZombieHorse
	TypeZombie         = registry.EntityTypeZombie
	TypeSpider         = registry.EntityTypeSpider
	TypeCreeper        = registry.EntityTypeCreeper
	TypeEnderman       = registry.EntityTypeEnderman
	TypeWitch          = registry.EntityTypeWitch
	TypeSkeleton       = registry.EntityTypeSkeleton
	TypeHusk           = registry.EntityTypeHusk
	TypeStray          = registry.EntityTypeStray
	TypeBogged         = registry.EntityTypeBogged
	TypeParched        = registry.EntityTypeParched
	TypeWitherSkeleton = registry.EntityTypeWitherSkeleton
	TypeCaveSpider     = registry.EntityTypeCaveSpider
	TypeDrowned        = registry.EntityTypeDrowned
	TypeZombieVillager = registry.EntityTypeZombieVillager
	TypeVillager       = registry.EntityTypeVillager
	TypeSlime          = registry.EntityTypeSlime
	TypeMagmaCube      = registry.EntityTypeMagmaCube
	TypeSnowGolem      = registry.EntityTypeSnowGolem
	TypeIronGolem      = registry.EntityTypeIronGolem
	TypePhantom        = registry.EntityTypePhantom
	TypeWolf           = registry.EntityTypeWolf
	TypeEndermite      = registry.EntityTypeEndermite
	TypeSilverfish     = registry.EntityTypeSilverfish
	TypeRabbit         = registry.EntityTypeRabbit
	TypeCat            = registry.EntityTypeCat
	TypeOcelot         = registry.EntityTypeOcelot
	TypeFox            = registry.EntityTypeFox
	TypeGiant          = registry.EntityTypeGiant
)

type MobSounds struct {
	Ambient, Hurt, Death, Eat, Squirt, Step registry.Sound
	StepVolume                              float32
}

type kind struct {
	typeID                   int32
	typeIDOK                 bool
	width, height, eyeHeight float64

	tempting []registry.Item
	temptTag *registry.ItemTagID

	babyWidth, babyHeight, babyEye float64

	family MobType

	hostile                                bool
	livesInPeaceful                        bool
	pathLength                             float64
	headRotSpeed, maxHeadXRot, maxHeadYRot int
	sounds                                 MobSounds

	water bool

	volume float64

	ambientInterval int

	burnsInDaylight bool

	bornWithBow bool

	arrowEffect ArrowEffect
	cube        bool
	spawnScale  float64
	fireImmune  bool
	walksOnLava bool

	fireAverse bool

	waterSensitive bool

	rangedInterval, rangedIntervalHard int

	followPace float64

	panicPace, temptPace, strollPace float64

	babyable bool

	ambient bool

	flying bool

	flyPath *flyMaluses
}

var kinds = initKinds([registry.EntityTypeCount]*kind{
	TypeEnderDragon: dragonKind,
	TypeSilverfish:  silverfishKind,
	TypeCat:         catKind,
	TypeOcelot:      ocelotKind,
	TypeFox:         foxKind,
	TypeCow: &kind{
		fireAverse: true,

		babyWidth:  0.45,
		babyHeight: 0.7,
		babyEye:    0.69,
		tempting:   []registry.Item{registry.ItemWheat},
		sounds:     MobSounds{Ambient: registry.SoundEntityCowAmbient, Step: registry.SoundEntityCowStep},
		volume:     0.4,

		followPace:      1.25,
		panicPace:       2.0,
		temptPace:       1.25,
		ambientInterval: 120,
	},
	TypeMooshroom: {
		fireAverse: true,

		babyWidth:  0.45,
		babyHeight: 0.7,
		babyEye:    0.69,
		tempting:   []registry.Item{registry.ItemWheat},
		sounds: MobSounds{
			Ambient: registry.SoundEntityCowAmbient,
			Hurt:    registry.SoundEntityCowHurt,
			Death:   registry.SoundEntityCowDeath,
			Step:    registry.SoundEntityCowStep,
		},
		volume:          0.4,
		followPace:      1.25,
		panicPace:       2.0,
		temptPace:       1.25,
		ambientInterval: 120,
	},
	TypePig: &kind{
		fireAverse: true,

		babyWidth:  0.45,
		babyHeight: 0.45,
		babyEye:    0.40625,
		tempting:   []registry.Item{registry.ItemCarrot, registry.ItemPotato, registry.ItemBeetroot, registry.ItemCarrotOnAStick},
		sounds:     MobSounds{Ambient: registry.SoundEntityPigAmbient, Eat: registry.SoundEntityPigEat, Step: registry.SoundEntityPigStep},

		followPace:      1.1,
		panicPace:       1.25,
		temptPace:       1.2,
		ambientInterval: 120,
	},
	TypeSheep: &kind{
		fireAverse: true,

		babyWidth:  0.45,
		babyHeight: 0.65,
		babyEye:    0.65625,
		tempting:   []registry.Item{registry.ItemWheat},
		sounds:     MobSounds{Ambient: registry.SoundEntitySheepAmbient, Step: registry.SoundEntitySheepStep},

		followPace:      1.1,
		panicPace:       1.25,
		temptPace:       1.1,
		ambientInterval: 120,
	},
	TypePolarBear: &kind{
		fireAverse: true,

		babyWidth:  0.7,
		babyHeight: 0.7,
		babyEye:    0.34375,
		sounds: MobSounds{
			Ambient: registry.SoundEntityPolarBearAmbient,
			Hurt:    registry.SoundEntityPolarBearHurt,
			Death:   registry.SoundEntityPolarBearDeath,
			Step:    registry.SoundEntityPolarBearStep,
		},
		followPace:      1.25,
		panicPace:       2.0,
		strollPace:      1.0,
		ambientInterval: 120,
	},
	TypeRabbit: &kind{
		fireAverse: true,

		babyWidth:  0.24,
		babyHeight: 0.4,
		babyEye:    0.39,
		temptTag:   &registry.ItemTagIDRabbitFood,
		sounds: MobSounds{
			Ambient: registry.SoundEntityRabbitAmbient,
			Hurt:    registry.SoundEntityRabbitHurt,
			Death:   registry.SoundEntityRabbitDeath,
		},
		followPace:      1.0,
		panicPace:       2.2,
		temptPace:       1.0,
		strollPace:      0.6,
		ambientInterval: 120,
	},
	TypeChicken: &kind{
		fireAverse: true,

		babyWidth:  0.3,
		babyHeight: 0.4,
		babyEye:    0.28125,
		temptTag:   &registry.ItemTagIDChickenFood,
		sounds:     MobSounds{Ambient: registry.SoundEntityChickenAmbient, Step: registry.SoundEntityChickenStep},

		followPace:      1.1,
		panicPace:       1.4,
		temptPace:       1.0,
		ambientInterval: 120,
	},
	TypeTurtle: &kind{
		fireAverse: true,

		babyWidth:  0.36,
		babyHeight: 0.12,
		babyEye:    0.102,
		temptTag:   &registry.ItemTagIDTurtleFood,
		sounds:     MobSounds{Ambient: registry.SoundEntityTurtleAmbientLand},

		ambientInterval: 200,
	},
	TypeSquid: &kind{

		babyWidth:  0.5,
		babyHeight: 0.5,
		babyEye:    0.37,
		water:      true,
		sounds: MobSounds{
			Ambient: registry.SoundEntitySquidAmbient,
			Hurt:    registry.SoundEntitySquidHurt,
			Death:   registry.SoundEntitySquidDeath,
			Squirt:  registry.SoundEntitySquidSquirt,
		},
		volume:          0.4,
		ambientInterval: 120,
	},
	TypeGlowSquid: &kind{
		family: TypeSquid,

		babyWidth:  0.5,
		babyHeight: 0.5,
		babyEye:    0.37,
		water:      true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityGlowSquidAmbient,
			Hurt:    registry.SoundEntityGlowSquidHurt,
			Death:   registry.SoundEntityGlowSquidDeath,
			Squirt:  registry.SoundEntityGlowSquidSquirt,
		},
		volume:          0.4,
		ambientInterval: 120,
	},
	TypeBat: &kind{

		ambient: true,
		volume:  0.1,
		sounds: MobSounds{
			Ambient: registry.SoundEntityBatAmbient,
			Hurt:    registry.SoundEntityBatHurt,
			Death:   registry.SoundEntityBatDeath,
		},
	},
	TypeHappyGhast: &kind{
		fireAverse: true,

		temptTag:   &registry.ItemTagIDHappyGhastTemptItems,
		babyWidth:  0.95,
		babyHeight: 0.95,
		babyEye:    0.46875,
		sounds: MobSounds{
			Ambient: registry.SoundEntityHappyGhastAmbient,
			Hurt:    registry.SoundEntityHappyGhastHurt,
			Death:   registry.SoundEntityHappyGhastDeath,
		},
		volume:          4.0,
		ambientInterval: 120,
		flying:          true,
	},
	TypeHorse: &kind{

		fireAverse: true,

		babyWidth:  0.97753908,
		babyHeight: 1.12,
		babyEye:    1.064,
		sounds: MobSounds{
			Ambient: registry.SoundEntityHorseAmbient,
			Hurt:    registry.SoundEntityHorseHurt,
			Death:   registry.SoundEntityHorseDeath,
		},
		volume:          0.8,
		followPace:      1.0,
		panicPace:       1.2,
		ambientInterval: 400,
		temptTag:        &registry.ItemTagIDHorseTemptItems,
		temptPace:       1.25,
	},
	TypeDonkey: &kind{

		fireAverse: true,

		babyWidth:  0.6982422,
		babyHeight: 0.75,
		babyEye:    0.7125,
		sounds: MobSounds{
			Ambient: registry.SoundEntityDonkeyAmbient,
			Hurt:    registry.SoundEntityDonkeyHurt,
			Death:   registry.SoundEntityDonkeyDeath,
		},
		volume:          0.8,
		followPace:      1.0,
		panicPace:       1.2,
		ambientInterval: 400,
		temptTag:        &registry.ItemTagIDHorseTemptItems,
		temptPace:       1.25,
	},
	TypeMule: &kind{

		fireAverse: true,

		babyWidth:  0.6982422,
		babyHeight: 0.8,
		babyEye:    0.76,
		sounds: MobSounds{
			Ambient: registry.SoundEntityMuleAmbient,
			Hurt:    registry.SoundEntityMuleHurt,
			Death:   registry.SoundEntityMuleDeath,
		},
		volume:          0.8,
		followPace:      1.0,
		panicPace:       1.2,
		ambientInterval: 400,
		temptTag:        &registry.ItemTagIDHorseTemptItems,
		temptPace:       1.25,
	},
	TypeSkeletonHorse: &kind{

		fireAverse: true,

		babyWidth:  0.97753908,
		babyHeight: 1.12,
		babyEye:    1.064,
		sounds: MobSounds{
			Ambient: registry.SoundEntitySkeletonHorseAmbient,
			Hurt:    registry.SoundEntitySkeletonHorseHurt,
			Death:   registry.SoundEntitySkeletonHorseDeath,
		},
		volume:          0.8,
		followPace:      1.0,
		ambientInterval: 400,
	},
	TypeZombieHorse: &kind{

		hostile:         true,
		livesInPeaceful: true,
		burnsInDaylight: true,
		fireAverse:      true,

		babyWidth:  0.97753908,
		babyHeight: 1.12,
		babyEye:    1.064,
		sounds: MobSounds{
			Ambient: registry.SoundEntityZombieHorseAmbient,
			Hurt:    registry.SoundEntityZombieHorseHurt,
			Death:   registry.SoundEntityZombieHorseDeath,
		},
		volume:          0.8,
		followPace:      1.0,
		panicPace:       1.2,
		ambientInterval: 400,
		temptTag:        &registry.ItemTagIDZombieHorseFood,
		temptPace:       1.25,
	},
	TypeLlama: &kind{
		pathLength: 40,
		fireAverse: true,

		babyWidth:  0.45,
		babyHeight: 0.935,
		babyEye:    0.88825,
		sounds: MobSounds{
			Ambient: registry.SoundEntityLlamaAmbient,
			Step:    registry.SoundEntityLlamaStep,
			Hurt:    registry.SoundEntityLlamaHurt,
			Death:   registry.SoundEntityLlamaDeath,
		},
		volume:          0.8,
		followPace:      1.0,
		panicPace:       1.2,
		ambientInterval: 400,
		temptTag:        &registry.ItemTagIDLlamaTemptItems,
		temptPace:       1.25,
	},
	TypeTraderLlama: &kind{
		pathLength: 40,
		fireAverse: true,

		babyWidth:  0.45,
		babyHeight: 0.935,
		babyEye:    0.88825,
		sounds: MobSounds{
			Ambient: registry.SoundEntityLlamaAmbient,
			Step:    registry.SoundEntityLlamaStep,
			Hurt:    registry.SoundEntityLlamaHurt,
			Death:   registry.SoundEntityLlamaDeath,
		},
		volume:          0.8,
		followPace:      1.0,
		panicPace:       1.2,
		ambientInterval: 400,
		temptTag:        &registry.ItemTagIDLlamaTemptItems,
		temptPace:       1.25,
	},
	TypePhantom: &kind{

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityPhantomAmbient,
			Hurt:    registry.SoundEntityPhantomHurt,
			Death:   registry.SoundEntityPhantomDeath,
		},
		burnsInDaylight: true,
	},
	TypeZombie: &kind{

		hostile: true,

		babyWidth:  0.49,
		babyHeight: 0.98,
		babyEye:    0.775,
		sounds: MobSounds{
			Ambient: registry.SoundEntityZombieAmbient,
			Hurt:    registry.SoundEntityZombieHurt,
			Death:   registry.SoundEntityZombieDeath,
			Step:    registry.SoundEntityZombieStep,
		},
		burnsInDaylight: true,
	},
	TypeSpider: &kind{
		strollPace: 0.8,

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntitySpiderAmbient,
			Hurt:    registry.SoundEntitySpiderHurt,
			Death:   registry.SoundEntitySpiderDeath,
			Step:    registry.SoundEntitySpiderStep,
		},
	},
	TypeCreeper: &kind{
		strollPace: 0.8,

		hostile: true,

		sounds: MobSounds{
			Hurt:  registry.SoundEntityCreeperHurt,
			Death: registry.SoundEntityCreeperDeath,
		},
	},
	TypeEnderman: &kind{
		waterSensitive: true,

		hostile: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityEndermanAmbient,
			Hurt:    registry.SoundEntityEndermanHurt,
			Death:   registry.SoundEntityEndermanDeath,
		},
	},
	TypeWitch: &kind{

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityWitchAmbient,
			Hurt:    registry.SoundEntityWitchHurt,
			Death:   registry.SoundEntityWitchDeath,
		},
	},
	TypeSkeleton: &kind{

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntitySkeletonAmbient,
			Hurt:    registry.SoundEntitySkeletonHurt,
			Death:   registry.SoundEntitySkeletonDeath,
			Step:    registry.SoundEntitySkeletonStep,
		},
		burnsInDaylight: true,
		bornWithBow:     true,
	},
	TypeHusk: &kind{
		family: TypeZombie,

		hostile: true,

		babyWidth:  0.49,
		babyHeight: 0.98,
		babyEye:    0.825,
		sounds: MobSounds{
			Ambient: registry.SoundEntityHuskAmbient,
			Hurt:    registry.SoundEntityHuskHurt,
			Death:   registry.SoundEntityHuskDeath,
			Step:    registry.SoundEntityHuskStep,
		},
	},
	TypeStray: &kind{
		family: TypeSkeleton,

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityStrayAmbient,
			Hurt:    registry.SoundEntityStrayHurt,
			Death:   registry.SoundEntityStrayDeath,
			Step:    registry.SoundEntityStrayStep,
		},
		burnsInDaylight: true,
		bornWithBow:     true,
		arrowEffect:     ArrowEffect{Name: "minecraft:slowness", Ticks: 600},
	},
	TypeBogged: &kind{
		family: TypeSkeleton,

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityBoggedAmbient,
			Hurt:    registry.SoundEntityBoggedHurt,
			Death:   registry.SoundEntityBoggedDeath,
			Step:    registry.SoundEntityBoggedStep,
		},
		burnsInDaylight:    true,
		bornWithBow:        true,
		arrowEffect:        ArrowEffect{Name: "minecraft:poison", Ticks: 100},
		rangedInterval:     70,
		rangedIntervalHard: 50,
	},
	TypeParched: &kind{
		family: TypeSkeleton,

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityParchedAmbient,
			Hurt:    registry.SoundEntityParchedHurt,
			Death:   registry.SoundEntityParchedDeath,
			Step:    registry.SoundEntityParchedStep,
		},
		bornWithBow:        true,
		arrowEffect:        ArrowEffect{Name: "minecraft:weakness", Ticks: 600},
		rangedInterval:     70,
		rangedIntervalHard: 50,
	},
	TypeWitherSkeleton: &kind{
		family: TypeSkeleton,

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityWitherSkeletonAmbient,
			Hurt:    registry.SoundEntityWitherSkeletonHurt,
			Death:   registry.SoundEntityWitherSkeletonDeath,
			Step:    registry.SoundEntityWitherSkeletonStep,
		},
	},
	TypeCaveSpider: &kind{
		family:     TypeSpider,
		strollPace: 0.8,

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntitySpiderAmbient,
			Hurt:    registry.SoundEntitySpiderHurt,
			Death:   registry.SoundEntitySpiderDeath,
			Step:    registry.SoundEntitySpiderStep,
		},
	},
	TypeEndermite: &kind{

		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityEndermiteAmbient,
			Hurt:    registry.SoundEntityEndermiteHurt,
			Death:   registry.SoundEntityEndermiteDeath,
			Step:    registry.SoundEntityEndermiteStep,
		},
	},
	TypeDrowned: &kind{
		family: TypeZombie,

		hostile: true,

		babyWidth:  0.49,
		babyHeight: 0.98,
		babyEye:    0.775,
		sounds: MobSounds{
			Ambient: registry.SoundEntityDrownedAmbient,
			Hurt:    registry.SoundEntityDrownedHurt,
			Death:   registry.SoundEntityDrownedDeath,
			Step:    registry.SoundEntityDrownedStep,
		},
		burnsInDaylight: true,
	},
	TypeVillager: &kind{
		pathLength: 48,
		fireAverse: true,

		babyWidth:  0.49,
		babyHeight: 0.98,
		babyEye:    0.63,
		sounds: MobSounds{
			Ambient: registry.SoundEntityVillagerAmbient,
			Hurt:    registry.SoundEntityVillagerHurt,
			Death:   registry.SoundEntityVillagerDeath,
		},
	},
	TypeWanderingTrader: &kind{
		fireAverse: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityWanderingTraderAmbient,
			Hurt:    registry.SoundEntityWanderingTraderHurt,
			Death:   registry.SoundEntityWanderingTraderDeath,
		},
	},
	TypeZombieVillager: &kind{
		family: TypeZombie,

		hostile: true,

		babyWidth:  0.49,
		babyHeight: 0.98,
		babyEye:    0.67,
		sounds: MobSounds{
			Ambient: registry.SoundEntityZombieVillagerAmbient,
			Hurt:    registry.SoundEntityZombieVillagerHurt,
			Death:   registry.SoundEntityZombieVillagerDeath,
			Step:    registry.SoundEntityZombieVillagerStep,
		},
		burnsInDaylight: true,
	},
	TypeZombifiedPiglin: &kind{
		family: TypeZombie,

		hostile: true,

		babyWidth:  0.49,
		babyHeight: 0.98,
		babyEye:    0.78,
		sounds: MobSounds{
			Ambient: registry.SoundEntityZombifiedPiglinAmbient,
			Hurt:    registry.SoundEntityZombifiedPiglinHurt,
			Death:   registry.SoundEntityZombifiedPiglinDeath,
			Step:    registry.SoundEntityZombieStep,
		},
	},
	TypeSlime: &kind{

		hostile: true,

		cube:       true,
		spawnScale: 4,
	},
	TypeMagmaCube: &kind{

		hostile: true,

		cube:       true,
		spawnScale: 4,
	},
	TypeSnowGolem: &kind{
		waterSensitive: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntitySnowGolemAmbient,
			Hurt:    registry.SoundEntitySnowGolemHurt,
			Death:   registry.SoundEntitySnowGolemDeath,
		},
		ambientInterval: 120,
	},
	TypeWolf: &kind{
		fireAverse: true,
		babyWidth:  0.3,
		babyHeight: 0.425,
		babyEye:    0.34375,
		volume:     0.4,
		sounds: MobSounds{Ambient: registry.SoundEntityWolfAmbient,
			Hurt: registry.SoundEntityWolfHurt, Death: registry.SoundEntityWolfDeath},
		ambientInterval: 120,
	},
	TypeIronGolem: &kind{

		sounds: MobSounds{
			Hurt:       registry.SoundEntityIronGolemHurt,
			Death:      registry.SoundEntityIronGolemDeath,
			Step:       registry.SoundEntityIronGolemStep,
			StepVolume: 1,
		},
	},
	TypeAllay: {
		volume: 0.4, flying: true, flyPath: &allayFlight,
		sounds: MobSounds{Ambient: registry.SoundEntityAllayAmbientWithoutItem, Hurt: registry.SoundEntityAllayHurt, Death: registry.SoundEntityAllayDeath},
	},
	TypeArmadillo: {
		fireAverse: true,
		babyWidth:  float64(float32(0.7) * float32(0.6)), babyHeight: float64(float32(0.65) * float32(0.6)), babyEye: 0.21875,
		temptTag: &registry.ItemTagIDArmadilloFood, temptPace: 1.25, followPace: 1.25, strollPace: 1,
		ambientInterval: 120,
		sounds:          MobSounds{Ambient: registry.SoundEntityArmadilloAmbient, Hurt: registry.SoundEntityArmadilloHurt, Death: registry.SoundEntityArmadilloDeath, Eat: registry.SoundEntityArmadilloEat, Step: registry.SoundEntityArmadilloStep},
	},
	TypeAxolotl: {
		fireAverse:  true,
		maxHeadXRot: 1, maxHeadYRot: 1,
		babyWidth: 0.375, babyHeight: float64(float32(0.21)), babyEye: 0.09375,
		temptTag: &registry.ItemTagIDAxolotlFood, temptPace: 0.5, followPace: 0.6, strollPace: 0.5,
		ambientInterval: 120,
		sounds:          MobSounds{Ambient: registry.SoundEntityAxolotlIdleAir, Hurt: registry.SoundEntityAxolotlHurt, Death: registry.SoundEntityAxolotlDeath},
	},
	TypeBee: {
		volume: 0.4, flying: true, flyPath: &beeFlight,
		babyWidth: 0.275, babyHeight: 0.25, babyEye: 0.15,
		temptTag:   &registry.ItemTagIDBeeFood,
		followPace: 1.25, temptPace: 1.25,
		sounds: MobSounds{
			Hurt:  registry.SoundEntityBeeHurt,
			Death: registry.SoundEntityBeeDeath,
		},
		ambientInterval: 120,
	},
	TypeBlaze: {
		hostile:        true,
		waterSensitive: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityBlazeAmbient,
			Hurt:    registry.SoundEntityBlazeHurt,
			Death:   registry.SoundEntityBlazeDeath,
		},
	},
	TypeBreeze: {
		headRotSpeed: 25, maxHeadYRot: 30,

		hostile: true,
		sounds:  MobSounds{Hurt: registry.SoundEntityBreezeHurt, Death: registry.SoundEntityBreezeDeath},
	},
	TypeCamel: {
		fireAverse:  true,
		maxHeadYRot: 30,
		babyWidth:   float64(float32(0.95)), babyHeight: float64(float32(1.4)), babyEye: float64(float32(1.38)),
		temptTag: &registry.ItemTagIDCamelFood, temptPace: 2.5, followPace: 2.5, panicPace: 4, strollPace: 2,
		volume: 0.8, ambientInterval: 400,
		sounds: MobSounds{Ambient: registry.SoundEntityCamelAmbient, Hurt: registry.SoundEntityCamelHurt, Death: registry.SoundEntityCamelDeath, Eat: registry.SoundEntityCamelEat, Step: registry.SoundEntityCamelStep},
	},
	TypeCamelHusk: {
		fireAverse: true,
		hostile:    true, livesInPeaceful: true,
		temptTag: &registry.ItemTagIDCamelHuskFood, temptPace: 2.5, followPace: 2.5, panicPace: 4, strollPace: 2,
		volume: 0.8, ambientInterval: 400,
		sounds: MobSounds{Ambient: registry.SoundEntityCamelHuskAmbient, Hurt: registry.SoundEntityCamelHuskHurt, Death: registry.SoundEntityCamelHuskDeath, Eat: registry.SoundEntityCamelHuskEat, Step: registry.SoundEntityCamelHuskStep},
	},
	TypeCopperGolem: {
		pathLength: 48, fireAverse: true,
		sounds: MobSounds{Hurt: registry.SoundEntityCopperGolemHurt, Death: registry.SoundEntityCopperGolemDeath,
			Step: registry.SoundEntityCopperGolemStep, StepVolume: 1},
	},
	TypeCreaking: {
		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityCreakingAmbient,
			Death:   registry.SoundEntityCreakingDeath,
			Step:    registry.SoundEntityCreakingStep,
		},
	},
	TypeDolphin: {
		maxHeadXRot: 1, maxHeadYRot: 1,
		babyWidth: float64(float32(0.9) * float32(0.65)), babyHeight: float64(float32(0.6) * float32(0.65)), babyEye: 0.09375,
		water:           true,
		ambientInterval: 120,
		sounds:          MobSounds{Ambient: registry.SoundEntityDolphinAmbient, Hurt: registry.SoundEntityDolphinHurt, Death: registry.SoundEntityDolphinDeath},
	},
	TypeEvoker: {
		hostile: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityEvokerAmbient,
			Hurt:    registry.SoundEntityEvokerHurt,
			Death:   registry.SoundEntityEvokerDeath,
		},
	},
	TypeCod: {
		water: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityCodAmbient,
			Hurt:    registry.SoundEntityCodHurt,
			Death:   registry.SoundEntityCodDeath,
		},
		ambientInterval: 120,
	},
	TypeSalmon: {
		water: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntitySalmonAmbient,
			Hurt:    registry.SoundEntitySalmonHurt,
			Death:   registry.SoundEntitySalmonDeath,
		},
		ambientInterval: 120,
	},
	TypeFrog: {
		fireAverse:   true,
		headRotSpeed: 35, maxHeadYRot: 5,

		temptTag: &registry.ItemTagIDFrogFood, temptPace: 1.25, strollPace: 1,
		sounds:          MobSounds{Ambient: registry.SoundEntityFrogAmbient, Hurt: registry.SoundEntityFrogHurt, Death: registry.SoundEntityFrogDeath, Step: registry.SoundEntityFrogStep, Eat: registry.SoundEntityFrogEat},
		ambientInterval: 120,
	},
	TypeGhast: {
		hostile: true,
		flying:  true, volume: 5.0,
		sounds: MobSounds{
			Ambient: registry.SoundEntityGhastAmbient,
			Hurt:    registry.SoundEntityGhastHurt,
			Death:   registry.SoundEntityGhastDeath,
		},
	},
	TypeGiant: {
		hostile: true,
		sounds: MobSounds{
			Hurt:  registry.SoundEntityHostileHurt,
			Death: registry.SoundEntityHostileDeath,
		},
	},
	TypeGoat: {
		maxHeadYRot: 15,
		fireAverse:  true,

		babyWidth:  0.45,
		babyHeight: 0.65,
		babyEye:    0.59375,
		temptTag:   &registry.ItemTagIDGoatFood,
		sounds:     goatSounds,

		followPace:      1.25,
		panicPace:       2.0,
		temptPace:       1.25,
		strollPace:      1.0,
		ambientInterval: 120,
	},
	TypeGuardian: {
		maxHeadXRot: 180,
		hostile:     true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityGuardianAmbient,
			Hurt:    registry.SoundEntityGuardianHurt,
			Death:   registry.SoundEntityGuardianDeath,
		},
		ambientInterval: 160,
	},
	TypeElderGuardian: {
		family:  TypeGuardian,
		hostile: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityElderGuardianAmbient,
			Hurt:    registry.SoundEntityElderGuardianHurt,
			Death:   registry.SoundEntityElderGuardianDeath,
		},
		ambientInterval: 160,
	},
	TypeHoglin: {
		fireAverse: true,
		babyWidth:  0.75, babyHeight: 0.85, babyEye: 0.625,
		hostile:  true,
		temptTag: &registry.ItemTagIDHoglinFood, followPace: 0.6,
		sounds: MobSounds{
			Ambient: registry.SoundEntityHoglinAmbient,
			Hurt:    registry.SoundEntityHoglinHurt,
			Death:   registry.SoundEntityHoglinDeath,
			Step:    registry.SoundEntityHoglinStep,
		},
		ambientInterval: 120,
	},
	TypeZoglin: {
		babyWidth: 0.75, babyHeight: 0.85, babyEye: 0.625,
		hostile: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityZoglinAmbient,
			Hurt:    registry.SoundEntityZoglinHurt,
			Death:   registry.SoundEntityZoglinDeath,
			Step:    registry.SoundEntityZoglinStep,
		},
	},
	TypeVindicator: {
		hostile: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityVindicatorAmbient,
			Hurt:    registry.SoundEntityVindicatorHurt,
			Death:   registry.SoundEntityVindicatorDeath,
		},
	},
	TypeIllusioner: {
		hostile:        true,
		rangedInterval: illusionerBowInterval, rangedIntervalHard: illusionerBowInterval,
		sounds: MobSounds{
			Ambient: registry.SoundEntityIllusionerAmbient,
			Hurt:    registry.SoundEntityIllusionerHurt,
			Death:   registry.SoundEntityIllusionerDeath,
		},
	},
	TypeNautilus: {
		babyWidth: 0.4375, babyHeight: float64(float32(0.475)), babyEye: float64(float32(0.13755)),
		temptTag: &registry.ItemTagIDNautilusFood, temptPace: 1.3, strollPace: 1,
		ambientInterval: 120,
		sounds:          MobSounds{Ambient: registry.SoundEntityNautilusAmbient},
	},
	TypePanda: {
		fireAverse: true,
		babyWidth:  float64(float32(1.3) * float32(0.5)), babyHeight: float64(float32(1.25) * float32(0.5)), babyEye: 0.28125,
		temptTag: &registry.ItemTagIDPandaFood, temptPace: 1, followPace: 1.25, strollPace: 1,
		sounds:          MobSounds{Ambient: registry.SoundEntityPandaAmbient, Hurt: registry.SoundEntityPandaHurt, Death: registry.SoundEntityPandaDeath, Eat: registry.SoundEntityPandaEat, Step: registry.SoundEntityPandaStep},
		ambientInterval: 120,
	},
	TypeParrot: {
		flying: true, flyPath: &parrotFlight,
		sounds: MobSounds{
			Ambient: registry.SoundEntityParrotAmbient, Hurt: registry.SoundEntityParrotHurt,
			Death: registry.SoundEntityParrotDeath, Step: registry.SoundEntityParrotStep,
		},
		ambientInterval: 120,
	},
	TypePiglin: {
		fireAverse: true,
		babyWidth:  0.49, babyHeight: 0.98, babyEye: 0.78, babyable: true,
		hostile: true, livesInPeaceful: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityPiglinAmbient,
			Hurt:    registry.SoundEntityPiglinHurt,
			Death:   registry.SoundEntityPiglinDeath,
			Step:    registry.SoundEntityPiglinStep,
		},
	},
	TypePiglinBrute: {
		fireAverse: true,
		hostile:    true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityPiglinBruteAmbient,
			Hurt:    registry.SoundEntityPiglinBruteHurt,
			Death:   registry.SoundEntityPiglinBruteDeath,
			Step:    registry.SoundEntityPiglinBruteStep,
		},
	},
	TypePillager: {
		hostile: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityPillagerAmbient,
			Hurt:    registry.SoundEntityPillagerHurt,
			Death:   registry.SoundEntityPillagerDeath,
		},
	},
	TypePufferfish: {
		water: true,
		sounds: MobSounds{
			Hurt:  registry.SoundEntityPufferFishHurt,
			Death: registry.SoundEntityPufferFishDeath,
		},
		ambientInterval: 120,
	},
	TypeRavager: {
		maxHeadYRot: 45,
		hostile:     true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityRavagerAmbient,
			Hurt:    registry.SoundEntityRavagerHurt,
			Death:   registry.SoundEntityRavagerDeath,
			Step:    registry.SoundEntityRavagerStep,
		},
	},
	TypeShulker: {
		maxHeadXRot: 180, maxHeadYRot: 180,
		hostile: true, livesInPeaceful: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityShulkerAmbient,
			Hurt:    registry.SoundEntityShulkerHurt,
			Death:   registry.SoundEntityShulkerDeath,
		},
		ambientInterval: 120,
	},
	TypeSniffer: {
		maxHeadYRot: 50,
		babyWidth:   float64(float32(1.9) * float32(0.5)), babyHeight: float64(float32(1.75) * float32(0.5)), babyEye: float64(float32(1.05) * float32(0.5)),
		temptTag: &registry.ItemTagIDSnifferFood, temptPace: 1.25, strollPace: 1,
		ambientInterval: 120, fireAverse: true,
		sounds: MobSounds{Ambient: registry.SoundEntitySnifferIdle, Hurt: registry.SoundEntitySnifferHurt, Death: registry.SoundEntitySnifferDeath, Eat: registry.SoundEntitySnifferEat, Step: registry.SoundEntitySnifferStep},
	},
	TypeStrider: {
		walksOnLava: true, waterSensitive: true,
		babyWidth: 0.45, babyHeight: 0.85, babyEye: 0.4375,
		temptTag: &registry.ItemTagIDStriderTemptItems,
		sounds: MobSounds{
			Ambient:    registry.SoundEntityStriderAmbient,
			Hurt:       registry.SoundEntityStriderHurt,
			Death:      registry.SoundEntityStriderDeath,
			Eat:        registry.SoundEntityStriderEat,
			Step:       registry.SoundEntityStriderStep,
			StepVolume: 1,
		},
		followPace:      1.0,
		panicPace:       1.65,
		temptPace:       1.4,
		strollPace:      1.0,
		ambientInterval: 120,
	},
	TypeSulfurCube: {
		hostile: true, livesInPeaceful: true, cube: true, spawnScale: 2,
		sounds:   MobSounds{Eat: registry.SoundEntitySmallSulfurCubeEat},
		babyable: true, temptTag: &registry.ItemTagIDSulfurCubeSwallowable,
	},
	TypeTadpole: {
		water:    true,
		temptTag: &registry.ItemTagIDFrogFood, temptPace: 1.25, panicPace: 2,
		sounds: MobSounds{Hurt: registry.SoundEntityTadpoleHurt, Death: registry.SoundEntityTadpoleDeath},
	},
	TypeTropicalFish: {
		water: true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityTropicalFishAmbient,
			Hurt:    registry.SoundEntityTropicalFishHurt,
			Death:   registry.SoundEntityTropicalFishDeath,
		},
		ambientInterval: 120,
	},
	TypeVex: {
		hostile: true,

		sounds: MobSounds{
			Ambient: registry.SoundEntityVexAmbient,
			Hurt:    registry.SoundEntityVexHurt,
			Death:   registry.SoundEntityVexDeath,
		},
	},
	TypeWarden: {
		hostile: true,

		volume: 4,
		sounds: MobSounds{Ambient: registry.SoundEntityWardenAmbient, Hurt: registry.SoundEntityWardenHurt,
			Death: registry.SoundEntityWardenDeath, Step: registry.SoundEntityWardenStep, StepVolume: 10},
	},
	TypeWither: {
		hostile: true,
		flying:  true,
		sounds: MobSounds{
			Ambient: registry.SoundEntityWitherAmbient,
			Hurt:    registry.SoundEntityWitherHurt,
			Death:   registry.SoundEntityWitherDeath,
		},
	},
	TypeZombieNautilus: {
		hostile: true, livesInPeaceful: true, burnsInDaylight: true,
		temptTag: &registry.ItemTagIDNautilusFood, temptPace: 0.9, strollPace: 1, ambientInterval: 120,
		sounds: MobSounds{Ambient: registry.SoundEntityZombieNautilusAmbient},
	},
})

const (
	eggIntervalMin = 6000
	eggIntervalMax = 12000
)

type Player struct {
	Age                        int
	X, Y, Z                    float64
	Width, Height              float64
	EyeHeight                  float64
	VX, VY, VZ                 float64
	KnownVX, KnownVY, KnownVZ  float64
	Yaw, Pitch                 float64
	HeldItem                   protocol.ItemStack
	ArmourEffectiveness        float64
	OffHandItem                protocol.ItemStack
	EntityID                   int32
	UUID                       uuid.UUID
	Huntable                   bool
	Pushable                   bool
	Team                       string
	TeamCollision              CollisionRule
	Passenger                  bool
	OnHappyGhast               bool
	BoatDriver, NautilusDriver bool
	RideBox                    AABB
	RideRoot                   struct{ X, Y, Z, Top float64 }

	Spectator bool
	Dead      bool

	Flying, InWater, InPowderSnow, OnGround bool
	ShoulderSlots                           int

	Creative bool

	Sneaking   bool
	Sprinting  bool
	Swimming   bool
	Sleeping   bool
	SleepTimer int
	Invisible  bool
	Worn       [4]protocol.ItemStack

	Health                     float64
	Slowed, Poisoned, Weakened bool
	Hero                       bool
	HurtBy                     int32
	HurtByStamp                int
	HurtNoWolfRetaliation      bool
	HurtMob                    int32
	HurtMobStamp               int
}

const playerEyeHeight = 1.62

func (p *Player) box() (w, h, eye float64) {
	w, h, eye = p.Width, p.Height, p.EyeHeight
	if w == 0 {
		w = playerWidth
	}
	if h == 0 {
		h = playerHeight
		if p.Width == 0 && eye == 0 {
			eye = playerEyeHeight
		}
	}
	if eye == 0 {
		eye = h * 0.9
	}
	return w, h, eye
}

func (p *Player) width() float64 {
	w, _, _ := p.box()
	return w
}

func (p *Player) height() float64 {
	_, h, _ := p.box()
	return h
}

func (p *Player) eyeHeight() float64 {
	_, _, eye := p.box()
	return eye
}

const (
	hurtCooldown      = 10
	invulnerableTime  = 20
	knockbackStrength = 0.4
	lastDamageExpiry  = 40
	playerMemoryTicks = 100
)

type loadedScaleRefresh uint8

const (
	noLoadedScaleRefresh loadedScaleRefresh = iota
	checkLoadedScale
	pendingLoadedScale
)

type Mob struct {
	LivingState
	ID   int32
	Type MobType

	Place
	VX, VY, VZ          float64
	Yaw, Pitch, HeadYaw float32
	OnGround            bool
	GroundGuess         bool
	look                lookControl

	Health, MaxHealth float64
	damagedEvent      bool
	Persistence       bool
	RidesVehicle      bool
	InRaid            bool
	LeashHolderID     int32
	LivingEffects
	AirSupply                         int
	TicksFrozen                       int
	ArrowCount, removeArrowTime       int
	wasInPowderSnow, lastInPowderSnow bool

	dimsValid         bool
	loadScaleRefresh  loadedScaleRefresh
	bbWidth, bbHeight float64

	wolf                     wolfShake
	attrs                    *player.Attributes
	followSpawnBonus         float64
	attrWorn                 [8]protocol.ItemStack
	attrWornRead             uint64
	attrWornValid            bool
	Tamable                  Tamable
	underfootAir             bool
	FallDistance             float64
	locCell                  [3]int32
	locSeen                  bool
	locRevision              uint64
	locPieces                [6]protocol.ItemStack
	locChecked, locEnchanted bool
	locGen                   uint64
	loc                      rules.LocatedState
	moveOrder                bool
	NoPush                   bool
	InvulnTicks              int
	lastHurt                 float64
	Gate                     HurtGate
	EffectGate               EffectGate
	EffectCause              effect.Cause
	Barter                   BarterGate
	Career                   func(m *Mob, profession string) bool
	Convert                  func(m *Mob, into MobType) bool
	Combust                  func(m *Mob, ticks int, src CombustSource) int
	GameTime                 int64
	Effective                float32
	Age                      int
	BabyAge                  int
	InLove                   int
	LoveCause                uuid.UUID
	HasLoveCause             bool
	Life                     int
	Invulnerable             bool
	CanPickUpLoot            bool
	AgeLocked                bool
	ageLockCooldown          int
	forcedAge                int
	forcedAgeTimer           int
	ZombificationImmune      bool
	NoAI                     bool
	NoGravity                bool
	Team                     string
	TeamCollision            CollisionRule
	Silent                   bool
	Glowing                  bool
	VisualFire               bool
	LeftHanded               bool
	BoardingCooldown         int32
	Carrier                  uuid.UUID
	Vehicle                  *Mob
	Passengers               []*Mob
	sharedSeatOccupied       bool

	CanBreakDoors bool
	zombie        zombieState
	enderman      endermanState
	queued        []MobEvent
	infestRng     *rand.Rand
	friends       *wakeFriendsGoal
	anger         angerState
	polar         polarState
	Standing      bool
	piglin        piglinState
	bee           beeState
	barter        barterState

	ChickenJockey bool

	Horse        HorseState
	stillTimeout int

	CamelHuskFits          bool
	MonsterJockeysDisabled bool
	Jockey                 JockeyKind
	RiderKind              MobType
	Rider                  *Mob
	Rand                   *rand.Rand
	lootSeed               int64
	lootRand               *rand.Rand
	DeathLootTable         string
	DeathLootTableSeed     int64

	EggTimer int

	ScuteTimer                                                    int
	armadilloState                                                int
	armadilloTicks, armadilloDanger, armadilloPeek, armadilloScan int
	armadilloDangerAround, armadilloPendingRoll                   bool
	copper                                                        copperGolemState
	Antenna                                                       protocol.ItemStack

	sniffer snifferBrain
	panda   pandaState

	Home          Waypoint
	HasEgg        bool
	LayingEgg     bool
	layEggCounter int
	goingHome     bool

	Squirt bool

	DarkTicks int

	Unhappy int

	squid struct {
		moveX, moveY, moveZ float64
		tentacle            float64
		pace                float64
		pitch, oldPitch     float32
		oldYaw              float32
	}

	phantom phantomState

	Resting bool
	bat     batState

	FromBucket      bool
	Named           bool
	Johnny          bool
	PatrolLeader    bool
	Patrolling      bool
	PatrolTarget    *Waypoint
	banner          bannerSeek
	raidWalk        raidWalk
	Celebrating     bool
	SalmonSize      int
	TropicalVariant int32
	axolotl         axolotlState
	parrot          parrotState
	allay           allayState
	tadpole         tadpoleState
	nautilus        nautilusState
	camel           camelState
	dolphin         dolphinState
	fish            fishState
	puffer          pufferState
	guardian        guardianState
	shulker         shulkerState
	hoglin          hoglinState
	blaze           blazeState
	breeze          breezeState
	spell           spellState
	ravager         ravagerState
	vex             vexState
	ghast           ghastState
	wither          witherState
	reflected       bool
	strider         striderState
	itemSteering    itemSteeringState
	home            homeState
	// WardenIdentities resolves mob identities while the caller holds the herd lock.
	WardenIdentities MobIdentities
	// NautilusIdentities resolves the saved anger target under the herd lock.
	NautilusIdentities MobIdentities
	DolphinItems       []FoxItem

	warden   wardenState
	creaking creakingState
	dragon   *dragonState

	CustomData               nbt.Compound
	Colour                   string
	Collar                   string
	Body                     protocol.ItemStack
	sulfur                   sulfurState
	armorCracked, armorBroke bool
	golemCracked             bool
	Begging                  bool

	PlayerCreated bool

	Mushroom string

	StewEffects []protocol.StewEffect

	RabbitType int32

	Goat            GoatData
	frog            frogTongue
	pregnant        bool
	Fox             FoxState
	MoreCarrotTicks int
	rabbit          rabbitState

	Trusting bool

	Lying, RelaxStateOne bool
	catTempt             *temptGoal
	ChestOpen            func(x, y, z int32) bool
	Chests               ChestAccess

	Variant, SoundVariant string

	Sheared bool

	Impulse bool

	TargetID int32

	recordSlot int32

	alerted int32

	Aggressive bool

	Climbing bool

	MainHand, OffHand                protocol.ItemStack
	equipmentRevision                uint64
	totemSaved                       bool
	totemChanges                     []effect.Change
	Worn                             [4]protocol.ItemStack
	DropChances                      [6]float32
	BodyDropChance, SaddleDropChance float32
	dropChancesOrder                 *DropChancesOrder

	Size int
	cube cubeMove

	Offers        nbt.Compound
	OfferUpdater  OfferUpdater
	DespawnDelay  int32
	WanderTarget  *Waypoint
	useLeft       int32
	VillagerXp    int32
	cure          zombieCure
	Trading       bool
	TradingPlayer uuid.UUID
	vb            villagerMemory
	vg            villagerGossip
	FoodLevel     int32
	Sleeping      bool
	// DrawTrades requests lazy Offers population after the mob lock.
	DrawTrades       func(*Mob)
	Village          VillageView
	DayTime          int64
	OfferFlowerTicks int
	forceFlowerOffer bool
	Villager         VillagerData

	InWaterTime           int
	DrownedConverting     bool
	DrownedConversionTime int

	StrayConverting     bool
	StrayConversionTime int
	inPowderSnowTime    int

	Swimming         bool
	swimSpeed        float64
	searchingForLand bool

	LootExtra func(*rules.LootEntity)

	Crouching, Sprinting bool

	UsingItem        bool
	UseOffHand       bool
	ChargingCrossbow bool
	witch            witchState

	SwellDir int

	Ignited bool

	Powered bool

	MaxSwell        int
	ExplosionRadius int

	FireTicks int

	NoActionTicks int

	Dead          bool
	deathTold     bool
	deathSoftened bool

	gone                 bool
	discarded            bool
	herdTicked, herdKept bool
	Dormant              bool
	ticked               bool

	hurtByPlayer      bool
	hurtByMelee       bool
	lastAttackerID    int32
	lastAttackerAge   int
	retaliate         int32
	TargetWhy         TargetWhy
	retaliateStamp    int
	playerMemoryTicks int
	playerCreditID    int32
	UUID              uuid.UUID
	credit, grudge    hurtRef
	lastDamageType    registry.DamageType
	lastDamageStamp   int
	blowAttacker      int32
	blowDirect        string
	combat            rules.CombatTracker
	hurt              rules.CombatEntry
	climbedFrom       rules.FallLocation

	ai     goalSelector
	nav    mobNav
	motion struct {
		last, speed [3]float64
		set         bool
	}
	walk struct {
		dirX, dirZ, speed float64
	}
	riderWalk struct {
		dirX, dirZ, speed float64
		set               bool
	}
	jump       bool
	stuck      stuckFactor
	justLanded bool
	bounced    bool
	bouncedOff bool
	flap       flapState
	stride     stepState
	crystal    rules.CrystalStep

	waterFluid  fluidTracker
	lavaFluid   fluidTracker
	canFloat    bool
	noJumpDelay int

	ghastBaby bool

	leash *LeashHolder

	leashDelayed      bool
	leashDelayedTicks int
	leashMomentum     float64

	LandedFall float64

	horizontalCollision bool

	swell int

	ambientTimer int

	kin *kind

	push           *pushGrid
	tickPaths      *MobPathScratch
	prey           []*Mob
	preyKnown      bool
	villagers      []*Mob
	villagersKnown bool
	stands         []StandTarget
	corpses        []*Mob
	pushCell       pushCellKey
	pushIdx        int
	pushSlot       int

	BlowResisted, BlowAbsorbed float64

	metadataRevision uint64
	metadataDirty    MobMetadataMask
	metadataExternal mobMetadataExternal
	memoryMapOrder   *MemoryMapOrder
}

func KindDims(t MobType) (width, height float64) {
	k := lookupKind(t)
	if k == nil {
		panic("entity: unknown mob type " + t.Name())
	}
	return k.width, k.height
}

func NewMob(t MobType, id int32, x, y, z float64, seed int64) *Mob {
	resolveKinds()
	k := lookupKind(t)
	if k == nil {
		panic("entity: unknown mob type " + t.Name())
	}
	rng := NewDice(seed)
	m := &Mob{
		ID:        id,
		Type:      t,
		kin:       k,
		X:         x,
		Y:         y,
		Z:         z,
		MaxHealth: 0,
		Health:    0,
		AirSupply: rules.MaxAirSupply,
		Rand:      rng,
		lootSeed:  lootSeed(seed),
	}
	m.MaxHealth = m.defaultAttribute(registry.AttributeMaxHealth)
	m.Health = m.MaxHealth
	m.ResetDropChances()
	m.anger.neverAngered = startsNeverAngered(t)
	if t == TypeWarden {
		m.warden.digCooldown, m.warden.vibrationOfferedAge = wardenDigCooldown, -1
		m.ai.wire(wardenGoals(m)...)
	} else if golemKind(t) {
		m.ai.wire(golemGoals(m)...)
	} else if t == TypeEnderDragon {
		m.dragon = newDragonState()
	} else if t == TypePhantom {
	} else if m.IsShulker() {
		m.ai.wire(shulkerGoals(m)...)
		m.snapShulker()
	} else if t == TypeBreeze {
	} else if m.IsBlaze() {
		m.ai.wire(blazeGoals(m)...)
	} else if m.IsGhast() {
		m.ai.wire(ghastGoals(m)...)
	} else if m.IsWither() {
		m.ai.wire(witherGoals(m)...)
	} else if m.IsCreaking() {
		m.ai.wire(creakingGoals(m)...)
	} else if m.IsGuardian() {
		m.ai.wire(guardianGoals(m)...)
		m.Persistence = m.Type == TypeElderGuardian
	} else if t == TypeVindicator {
		m.ai.wire(vindicatorGoals(m)...)
	} else if t == TypeHoglin {
		m.ai.wire(hoglinGoals(m)...)
	} else if t == TypeZoglin {
		m.ai.wire(zoglinGoals(m)...)
	} else if t == TypePillager {
		m.ai.wire(pillagerGoals(m)...)
	} else if t == TypeEvoker {
		m.ai.wire(evokerGoals(m)...)
	} else if t == TypeIllusioner {
		m.ai.wire(illusionerGoals(m)...)
	} else if t == TypeRavager {
		m.ai.wire(ravagerGoals(m)...)
	} else if t == TypeVex {
		m.ai.wire(vexGoals(m)...)
	} else if k.hostile && t != TypeZombieHorse && t != TypeZombieNautilus && t != TypeCamelHusk && t != TypeGiant {
		m.ai.wire(hostileGoals(m)...)
	} else if t == TypeBee {
		m.ai.wire(beeGoals(m)...)
	} else if t == TypeAllay {
		m.ai.wire(allayGoals(m)...)
	} else if k.flying && t != TypeParrot {
		m.ai.wire(flyingGoals(m)...)
	} else if t == TypeTurtle {
		m.ai.wire(turtleGoals(m)...)
	} else if t == TypeWolf {
		m.ai.wire(wolfGoals(m)...)
	} else if t == TypeCat {
		m.ai.wire(catGoals(m)...)
	} else if t == TypeOcelot {
		m.ai.wire(ocelotGoals(m)...)
	} else if t == TypeParrot {
		m.SetParrotSoundRandom(NewDice(seed ^ spawnDiceSalt))
		m.ai.wire(parrotGoals(m)...)
	} else if IsEquine(t) {
		m.ai.wire(horseGoals(m)...)
	} else if t == TypeStrider {
		m.ai.wire(striderGoals(m)...)
		m.Horse.NeedsStick = true
	} else if t == TypePig {
		m.Horse.NeedsStick = true
		m.ai.wire(passiveGoals(m)...)
	} else if t == TypeVillager {
		m.CanPickUpLoot = true
		m.ai.wire(villagerGoals(m)...)
	} else if t == TypeWanderingTrader {
		m.ai.wire(traderGoals(m)...)
	} else if t == TypeRabbit {
		m.ai.wire(rabbitGoals(m)...)
	} else if t == TypeSniffer {
		m.ai.everyTick = true
		m.ai.wire(snifferGoals(m)...)
	} else if t == TypeArmadillo {
		m.ScuteTimer = 6000 + m.Rand.Intn(6000)
		m.ai.wire(armadilloGoals(m)...)
	} else if t == TypeCopperGolem {
		m.Persistence = true
		m.copper.nextWeathering = copperNextUnset
		m.copper.cooldown = 60 + m.Rand.Intn(40)
		m.ai.wire(copperGolemGoals(m)...)
	} else if t == TypePanda {
		m.CanPickUpLoot = true
		m.ai.wire(pandaGoals(m)...)
	} else if t == TypePolarBear {
		m.ai.wire(polarBearGoals(m)...)
	} else if t == TypeFox {
		m.CanPickUpLoot = true
		m.ai.wire(foxGoals(m)...)
	} else if t == TypeDolphin {
		m.CanPickUpLoot = true
		m.AirSupply = dolphinMaxAir
		m.dolphin.moistness = dolphinMaxMoistness
		m.ai.wire(dolphinGoals(m)...)
	} else if IsNautilus(t) {
		m.nautilus.attackCooldown = 2400 + m.Rand.Intn(1201)
		m.ai.wire(nautilusGoals(m)...)
	} else if t == TypeFrog {
		m.ai.everyTick = true
		m.frog.scan = m.Rand.Intn(20)
		m.frog.jump.cooldown = rollJumpGap(m, GoDice{m.Rand})
		tempt := &temptGoal{m: m}
		m.ai.wire(
			goalEntry{&panicGoal{m: m, pace: 2, brain: true}, priorityPanic, GoalMove, goalBrainTicks},
			goalEntry{&frogTongueGoal{m: m}, priorityBreed, GoalMove | GoalLook, goalEveryTick},
			goalEntry{&breedGoal{m: m}, priorityBreed, GoalMove | GoalLook, goalAlternateTicks},
			goalEntry{&frogLaySpawnGoal{m: m}, priorityBreed, GoalMove, goalEveryTick},
			goalEntry{&goatJumpGoal{m: m, tempt: tempt}, priorityBreed, GoalMove | GoalLook, goalEveryTick},
			goalEntry{tempt, priorityTempt, dynamicGoalFlags, goalAlternateTicks},
			goalEntry{&frogSwimGoal{m: m}, priorityTempt + 1, GoalMove, goalEveryTick},
			goalEntry{&frogCroakGoal{m: m}, priorityStroll, GoalMove | GoalLook, goalEveryTick},
			goalEntry{&randomStroll{m: m, blocked: m.InWater}, priorityStroll, GoalMove, goalAlternateTicks},
			goalEntry{&lookAtPlayer{m: m}, priorityLookAt, GoalLook, goalBrainTicks},
			goalEntry{&randomLookAround{m: m}, priorityLookAround, GoalMove | GoalLook, goalEveryTick},
		)
	} else if t == TypeTadpole {
		m.FromBucket = true
		m.ai.everyTick = true
		m.ai.wire(tadpoleGoals(m)...)
	} else if t == TypeAxolotl {
		m.AirSupply = axolotlMaxAir
		m.ai.everyTick = true
		m.ai.wire(axolotlGoals(m)...)
	} else if t == TypePufferfish {
		m.initFish()
		m.ai.wire(pufferfishGoals(m)...)
	} else if FishKind(t) {
		m.initFish()
		m.ai.wire(fishGoals(m)...)
	} else if t == TypeGoat {
		m.ai.wire(goatGoals(m)...)
		m.initGoatMemories()
	} else if !k.water && !k.ambient {
		m.ai.wire(passiveGoals(m)...)
	}
	if t == TypeTraderLlama {
		m.DespawnDelay = traderLlamaDespawn
	}
	if t == TypeTurtle {
		m.Home = m.cell()
	}
	if m.is(TypeSquid) {
		m.squid.pace = squidSwimArm / (1 + rng.Float64())
	}
	if t == TypeBat {
		m.Resting = true
	}
	if t == TypeChicken {
		m.EggTimer = eggIntervalMin + rng.Intn(eggIntervalMax-eggIntervalMin+1)
	}
	if t == TypeSheep {
		m.Colour = "white"
	}
	if t == TypeMooshroom {
		m.Mushroom = "red"
	}
	if _, _, ok := VariantRegistries(t); ok {
		m.Variant, m.SoundVariant = DefaultVariants(t)
	}
	if t == TypeWolf || t == TypeCat {
		m.Collar = WolfDefaultCollar
	}
	if IsEquine(t) {
		m.Horse.Speed = m.defaultAttribute(registry.AttributeMovementSpeed)
		m.Horse.Jump = horseBaseJump
		if IsCamel(t) {
			m.Horse.Tame, m.Horse.Jump = true, camelJump
		}
		if m.Chested() {
			m.Horse.Jump = chestedBaseJump
		}
		if IsLlama(t) {
			m.Horse.Strength = 1
		}
	}
	if t == TypeCreeper {
		m.SwellDir = -1
		m.MaxSwell = creeperMaxSwell
		m.ExplosionRadius = creeperExplosionRadius
	}
	if t == TypeZombieVillager {
		m.Villager = newZombieVillagerData(rng)
	}
	if t == TypeVillager {
		m.Villager = VillagerData{Type: "minecraft:plains", Profession: "minecraft:none", Level: 1}
	}
	if k.cube {
		size := 1
		if t == TypeSulfurCube {
			size = 2
		}
		m.SetSize(size, true)
	}
	m.cacheBoxDimensions()
	return m
}

func (m *Mob) SetLoveCause(id uuid.UUID) { m.LoveCause, m.HasLoveCause = id, true }

func (m *Mob) RecordSlot() int { return int(m.recordSlot) }

func (m *Mob) SetRecordSlot(slot int) { m.recordSlot = int32(slot) }

var zeroKind kind

func lookupKind(t MobType) *kind {
	if uint32(t) < uint32(len(kinds)) {
		return kinds[t]
	}
	return nil
}

func kindOf(t MobType) *kind {
	if k := lookupKind(t); k != nil {
		return k
	}
	return &zeroKind
}

func (m *Mob) kind() *kind {
	if m.kin != nil {
		return m.kin
	}
	return kindOf(m.Type)
}

const BabyAgeStart = -24000

func (m *Mob) SetBaby(baby bool) {
	wasBaby := m.IsBaby()
	if baby {
		m.SetMetadataBabyAge(BabyAgeStart)
		if m.Type == TypeSniffer {
			m.SetMetadataBabyAge(snifferBabyAge)
		}
	} else {
		m.SetMetadataBabyAge(0)
	}
	if wasBaby != m.IsBaby() {
		m.ageBoundaryReached()
	}
	if m.Type == TypeZoglin && baby {
		m.setAttackDamageBase(hoglinBabyAttack)
	}
	m.syncPiglinBabySpeed(m.attrs)
	m.syncFlyingGoals()
}

func (m *Mob) syncFlyingGoals() {
	if !m.is(TypeHappyGhast) {
		return
	}
	baby := m.IsBaby()
	if m.ghastBaby == baby {
		return
	}
	m.ghastBaby = baby
	m.ai.clear()
	if baby {
		m.ai.wire(flyingBabyGoals(m)...)
	} else {
		m.ai.wire(flyingGoals(m)...)
	}
}

func (m *Mob) IsBaby() bool { return m.BabyAge < 0 && m.kind().babyable }

func (m *Mob) SetAge(w World, age int) {
	wasBaby := m.IsBaby()
	oldWidth, oldHeight := m.BbWidth(), m.BbHeight()
	m.SetMetadataBabyAge(age)
	if wasBaby != m.IsBaby() {
		m.ageBoundaryReached()
	}
	if m.loadScaleRefresh != pendingLoadedScale {
		m.refreshDimensions(w, oldWidth, oldHeight)
	}
	m.syncFlyingGoals()
}

func (m *Mob) ageBoundaryReached() {
	switch m.Type {
	case TypeHoglin:
		base := hoglinAttack
		if m.IsBaby() {
			base = hoglinBabyAttack
		}
		m.setAttackDamageBase(base)
	case TypeGoat:
		base := float64(goatAdultDamage)
		if m.IsBaby() {
			base = goatBabyDamage
		}
		m.setAttackDamageBase(base)
	case TypeSulfurCube:
		m.syncSulfurSize()
	}
}

func (m *Mob) refreshDimensions(w World, oldWidth, oldHeight float64) {
	newWidth, newHeight := m.BbWidth(), m.BbHeight()
	if newWidth > 4 || newHeight > 4 {
		return
	}
	if newWidth <= oldWidth && newHeight <= oldHeight {
		return
	}
	m.fudgePositionAfterSizeChange(w, oldWidth, oldHeight, newWidth, newHeight)
}

func (m *Mob) fudgePositionAfterSizeChange(w World, oldWidth, oldHeight, newWidth, newHeight float64) {
	oldCenter := [3]float64{m.X, m.Y + oldHeight/2, m.Z}
	widthDelta := max(0, newWidth-oldWidth) + 1e-6
	heightDelta := max(0, newHeight-oldHeight) + 1e-6
	allowed := boxOfSize(oldCenter, widthDelta, heightDelta, widthDelta)
	if c, ok := findFreePosition(w, allowed, oldCenter, newWidth, newHeight, newWidth); ok {
		m.SetPos(c[0], c[1]-newHeight/2, c[2])
		return
	}
	if newWidth > oldWidth && newHeight > oldHeight {
		allowed = boxOfSize(oldCenter, widthDelta, 1e-6, widthDelta)
		if c, ok := findFreePosition(w, allowed, oldCenter, newWidth, oldHeight, newWidth); ok {
			m.SetPos(c[0], c[1]-oldHeight/2+1e-6, c[2])
		}
	}
}

const loveTicks = 600

const breedCooldownTicks = 6000

func (m *Mob) IsInLove() bool { return m.InLove > 0 }

func (m *Mob) Feed() (loved, grew bool) {
	loved, grew = m.feed()
	if m.Type == TypeHoglin && (loved || grew) {
		m.Persistence = true
	}
	return loved, grew
}

func (m *Mob) feed() (loved, grew bool) {
	if m.ArmadilloScared() {
		return false, false
	}
	if m.Type == TypePanda {
		if m.panda.scared {
			return false, false
		}
		m.panda.gotBamboo = m.panda.gotBamboo || m.TargetID != 0
	}
	if m.Type == TypeTadpole {
		if m.AgeLocked {
			return false, false
		}
		m.tadpole.age += int(float64(max(0, tadpoleGrowTicks-m.tadpole.age)/20)*0.1) * 20
		return false, true
	}
	if m.Type == TypeSulfurCube {
		if !m.IsBaby() || m.AgeLocked {
			return false, false
		}
		m.forceAgeUp()
		return false, true
	}
	if !ageableAnimal(m.Type) {
		return false, false
	}
	switch {
	case m.BabyAge == 0 && m.InLove <= 0 && !m.HasEgg && m.hoglin.pacified == 0 && m.Type != TypeHappyGhast:
		m.InLove = loveTicks
		return true, false
	case m.IsBaby() && !m.AgeLocked:
		m.forceAgeUp()
		return false, true
	}
	return false, false
}

func (m *Mob) forceAgeUp() {
	delta := int(float64(-m.BabyAge/20)*0.1) * 20
	m.SetMetadataBabyAge(m.BabyAge + delta)
	m.forcedAge += delta
	if m.forcedAgeTimer == 0 {
		m.forcedAgeTimer = 40
	}
}

func (m *Mob) forcedAgeStep(out []MobEvent) []MobEvent {
	if m.forcedAgeTimer <= 0 {
		return out
	}
	if m.forcedAgeTimer%4 == 0 {
		w := m.BbWidth()
		x := m.X + (2*m.Rand.Float64()-1)*w
		y := m.Y + m.BbHeight()*m.Rand.Float64() + 0.5
		z := m.Z + (2*m.Rand.Float64()-1)*w
		out = append(out, MobEvent{Mob: m, Kind: MobSparkled, Status: protocol.ParticleHappyVillager, X: x, Y: y, Z: z})
	}
	m.forcedAgeTimer--
	return out
}

func (m *Mob) ageLockStep(out []MobEvent) []MobEvent {
	if m.ageLockCooldown <= 0 {
		return out
	}
	if m.ageLockCooldown%2 == 0 {
		particle, lift := int32(protocol.ParticleResetMobGrowth), 0.0
		if m.AgeLocked {
			particle, lift = protocol.ParticlePauseMobGrowth, 0.2
		}
		w, h := m.BbWidth(), m.BbHeight()
		x := m.X + (2*m.Rand.Float64()-1)*w
		y := m.Y + h*(2*m.Rand.Float64()-1)*0.2 + h + lift
		z := m.Z + (2*m.Rand.Float64()-1)*w
		out = append(out, MobEvent{Mob: m, Kind: MobSparkled, Status: particle, X: x, Y: y, Z: z})
	}
	m.ageLockCooldown--
	return out
}

func (m *Mob) BredWith(partner *Mob) {
	m.InLove, partner.InLove = 0, 0
	m.SetMetadataBabyAge(breedCooldownTicks)
	partner.SetMetadataBabyAge(breedCooldownTicks)
}

func (m *Mob) Dye(colour string) bool {
	if m.Type != TypeSheep || !m.Alive() || m.Sheared || m.Colour == colour {
		return false
	}
	m.SetMetadataColour(colour)
	return true
}

func (m *Mob) TemptedBy(stack protocol.ItemStack) bool { return m.tempts(stack) }

func (m *Mob) FedBy(stack protocol.ItemStack) bool {
	if m.Type == TypePig {
		return !stack.Empty() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDPigFood)
	}
	if m.Type == TypeSulfurCube {
		return m.IsBaby() && !stack.Empty() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDSulfurCubeFood)
	}
	if m.Type == TypeBee {
		if _, ok := registry.Item(stack.ItemID).BeeInteractionEffect(); ok {
			return false
		}
	}
	return m.tempts(stack)
}

func (m *Mob) FinalizeSpawn(dice Dice, biome registry.Biome, group *SpawnGroup, local rules.LocalDifficulty) {
	m.finalizeSpawn(dice, rules.SpawnContext{Biome: biome, MoonBrightness: local.Moon}, group, local, false)
}

func (m *Mob) FinalizeSpawnAt(dice Dice, ctx rules.SpawnContext, group *SpawnGroup, local rules.LocalDifficulty) {
	m.finalizeSpawn(dice, ctx, group, local, false)
}

func (m *Mob) FinalizeStructureSpawn(dice Dice, biome registry.Biome, blackCat bool, local rules.LocalDifficulty) {
	ctx := rules.SpawnContext{Biome: biome, MoonBrightness: local.Moon}
	if blackCat {
		ctx.InStructure = func(id string) bool { return id == "minecraft:swamp_hut" }
	}
	m.finalizeSpawn(dice, ctx, nil, local, true)
}

func (m *Mob) FinalizeStructureSpawnAt(dice Dice, ctx rules.SpawnContext, local rules.LocalDifficulty) {
	m.finalizeSpawn(dice, ctx, nil, local, true)
}

func (m *Mob) SpawnDice() Dice {
	return GoDice{NewDice(m.lootSeed ^ spawnDiceSalt)}
}

const spawnDiceSalt = 0x2545F4914F6CDD1D

func (m *Mob) finalizeSpawn(dice Dice, ctx rules.SpawnContext, group *SpawnGroup, local rules.LocalDifficulty, structure bool) {
	if m.Type == TypeCaveSpider {
		return
	}
	biome := ctx.Biome
	if !structure && isRaiderType(m.Type) {
		if dice.NextFloat() < patrolLeaderOdds && IsIllagerType(m.Type) {
			m.PatrolLeader = true
		}
	}
	if m.Type == TypeCat {
		catDice := Dice(GoDice{m.Rand})
		if structure {
			catDice = dice
		}
		defer m.finalizeCat(catDice, ctx)
	}
	if m.Type == TypeVindicator {
		m.finalizeMob(dice)
	} else if m.is(TypeZombie) {
		m.finalizeMob(dice)
		m.finalizeZombie(dice, group, local)
		if m.Type == TypeHusk {
			m.finalizeHusk(dice, group, local)
		}
		if m.Type == TypeDrowned {
			defer m.finalizeDrowned(dice, biome, group, structure)
		}
	} else {
		defer m.finalizeMob(dice)
	}
	if m.Type == TypeAxolotl {
		m.finalizeAxolotl(group)
		return
	}
	if m.Type == TypeParrot {
		m.SetParrotVariant(int(dice.NextIntN(parrotVariants)))
	}
	if m.IsFish() {
		m.finalizeFish(group)
		return
	}
	m.rollJockey(group)
	if m.Type == TypeStrider {
		m.finalizeStrider(dice, ctx, local)
	}
	m.finalizeSpiderEffect(group, local)
	if m.Type == TypePhantom {
		m.finalizePhantom()
	}
	if m.Type == TypeSheep {
		m.SetMetadataColour(rules.SheepSpawnColour(biome, dice))
	}
	if IsEquine(m.Type) {
		m.finalizeHorse(dice, group)
	}
	if m.Type == TypeWitherSkeleton {
		m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemStoneSword), Count: 1})
		m.setAttackDamageBase(4)
	}
	if m.Type == TypeVindicator {
		m.finalizeVindicator(dice, local)
	}
	if m.hoglinKind() {
		roll := m.Rand.Float32
		if structure {
			roll = dice.NextFloat
		}
		if roll() < hoglinBabyOdds {
			m.SetBaby(true)
		}
	}
	if m.Type == TypePillager {
		m.finalizePillager(local)
	}
	if m.Type == TypeVex {
		m.finalizeVex(local)
	}
	if m.Type == TypeRabbit {
		m.finalizeRabbit(dice, biome, group)
	}
	if m.Type == TypeGoat {
		m.finalizeGoat(dice)
	}
	if m.Type == TypePanda {
		m.finalizePanda(dice)
	}
	if m.Type == TypeFox {
		m.finalizeFox(dice, biome, group)
	}
	if m.Type == TypeIllusioner {
		m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemBow), Count: 1})
	}
	if m.kind().bornWithBow {
		dice := m.equipmentDice()
		m.rollSpawnArmour(dice, local)
		m.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: int32(registry.ItemBow), Count: 1})
		m.rollSpawnEnchantments(dice, local)
	}
	if m.is(TypeSkeleton) {
		m.rollHalloweenHead(m.halloweenDice(), local)
	}
	if m.Type == TypeFrog {
		m.finalizeFrog(dice, ctx)
	} else if IsNautilus(m.Type) {
		if m.Type == TypeZombieNautilus {
			if v, ok := rules.SelectVariantToSpawn("minecraft:zombie_nautilus_variant", ctx, dice); ok {
				m.Variant = v
			}
		}
		m.nautilus.attackCooldown = 2400 + int(dice.NextIntN(1201))
	} else if variants, sounds, ok := VariantRegistries(m.Type); ok && m.Type != TypeCat {
		if m.Type == TypeWolf {
			m.finalizeWolfVariant(dice, ctx, group)
		} else if v, ok := rules.SelectVariantToSpawn(variants, ctx, dice); ok {
			m.Variant = v
		}
		m.SoundVariant = rules.RandomRegistryEntry(sounds, dice)
	}
	if (m.Type == TypeZombieVillager || m.Type == TypeVillager) && !m.Villager.Finalized {
		m.SetMetadataVillagerType(VillagerTypeByBiome(biome))
		m.SetMetadataVillagerFinalized(true)
	}
	if m.is(TypeSkeleton) {
		m.CanPickUpLoot = NewDice(m.lootSeed^lootPickupSalt).Float64() < lootPickupOdds*float64(local.Special)
	}
	if m.isPiglin() {
		m.finalizePiglin(dice, local, structure)
	}
	if group == nil {
		return
	}
	if m.hoglinKind() {
		return
	}
	if !ageableAnimal(m.Type) || m.Type == TypeStrider || (group.claimed && (group.zombie || group.spider)) {
		return
	}
	group.claimed = true
	odds := float32(babyOdds)
	if group.rabbitSet || m.Type == TypeOcelot {
		odds = rabbitPackBabyOdds
	}
	if IsEquine(m.Type) && !IsLlama(m.Type) && m.Type != TypeHorse {
		odds = equinePackBabyOdds
	}
	if m.Type == TypeDolphin {
		odds = 0.1
	}
	if m.Type == TypePanda {
		odds = equinePackBabyOdds
	}
	if m.Type == TypePolarBear {
		odds = 1
	}
	if m.Type == TypeFox {
		if group.size >= 2 {
			m.SetBaby(true)
		}
	} else if m.Type != TypeWolf && group.size > 0 && group.rng.NextFloat() <= odds {
		m.SetBaby(true)
	}
	group.size++
}

const equinePackBabyOdds = 0.2

const babyOdds = 0.05

const rabbitPackBabyOdds = 1.0

const leftHandedOdds = 0.05

const followSpawnSpread = 0.11485000000000001

func (m *Mob) finalizeMob(dice Dice) {
	if m.followSpawnBonus == 0 {
		m.followSpawnBonus = followSpawnSpread * (dice.NextDouble() - dice.NextDouble())
		if m.attrs != nil {
			m.syncFollowSpawnBonus(m.attrs)
		}
	}
	m.SetMetadataLeftHanded(dice.NextFloat() < leftHandedOdds)
}

func (m *Mob) finalizeZombie(dice Dice, group *SpawnGroup, local rules.LocalDifficulty) {
	m.CanPickUpLoot = dice.NextFloat() < lootPickupOdds*local.Special
	if group != nil && group.claimed && !group.zombie {
		m.rollHalloweenHead(dice, local)
		m.handleAttributes(local.Special, false)
		return
	}
	baby := false
	switch {
	case group == nil:
		baby = dice.NextFloat() < babyOdds
	case !group.claimed:
		group.claimed, group.zombie = true, true
		group.baby = group.rng.NextFloat() < babyOdds
		baby = group.baby
	default:
		baby = group.baby
	}
	if baby {
		m.SetBaby(true)
	}
	if group == nil || !group.noChicken {
		m.rollChickenJockey(dice)
	}
	m.rollBreakDoors(dice, local.Special)
	m.populateEquipment(dice, local)
	m.rollHalloweenHead(dice, local)
	m.handleAttributes(local.Special, false)
}

const lootPickupOdds = 0.55

const lootPickupSalt = 0x6A09E667F3BCC909

type SpawnGroup struct {
	axolotlVariants [2]int
	axolotlCount    int
	axolotlSet      bool
	rng             Dice

	school                        *Mob
	tropicalVariant               int32
	tropicalSet, tropicalSolitary bool

	claimed, zombie bool

	natural bool

	baby      bool
	noChicken bool

	spider, hasEffect bool
	spiderEffect      int32

	horseSet     bool
	llamaSet     bool
	llamaVariant int32
	horseColour  int32

	wolfVariant string

	rabbitSet  bool
	rabbitType int32

	foxSet     bool
	foxVariant int32

	size int
}

func NewSpawnGroup(rng Dice) *SpawnGroup { return &SpawnGroup{rng: rng} }

func NewNaturalSpawnGroup(rng Dice) *SpawnGroup {
	return &SpawnGroup{rng: rng, natural: true}
}

func (g *SpawnGroup) Natural() bool { return g != nil && g.natural }

func ageableAnimal(t MobType) bool {
	switch t {
	case TypeChicken, TypeCow, TypeMooshroom, TypePig, TypeSheep, TypeTurtle, TypeSquid, TypeGlowSquid, TypeDolphin, TypeHappyGhast, TypeCamel, TypeHorse, TypeDonkey, TypeMule, TypeLlama, TypeTraderLlama, TypeSkeletonHorse, TypeZombieHorse, TypeRabbit, TypeWolf,
		TypeArmadillo, TypeSniffer, TypeCat, TypeOcelot, TypePanda, TypePolarBear, TypeGoat, TypeFox, TypeHoglin, TypeStrider, TypeBee, TypeAxolotl, TypeNautilus, TypeZombieNautilus, TypeFrog:
		return true
	}
	return false
}

func IsAnimal(t MobType) bool {
	switch t {
	case TypeChicken, TypeCow, TypeMooshroom, TypePig, TypeSheep, TypeTurtle, TypeHappyGhast, TypeCamel, TypeCamelHusk, TypeHorse, TypeDonkey, TypeMule, TypeLlama, TypeTraderLlama, TypeSkeletonHorse, TypeZombieHorse, TypeRabbit,
		TypeArmadillo, TypeSniffer, TypeCat, TypeOcelot, TypePanda, TypePolarBear, TypeGoat, TypeHoglin, TypeStrider, TypeBee, TypeAxolotl, TypeNautilus, TypeZombieNautilus, TypeFrog, TypeParrot, TypeFox, TypeWolf:
		return true
	}
	return false
}

func VariantRegistries(t MobType) (variants, sounds string, ok bool) {
	switch t {
	case TypeZombieNautilus:
		return "minecraft:zombie_nautilus_variant", "", true
	case TypeFrog:
		return "minecraft:frog_variant", "", true
	case TypeCow:
		return "minecraft:cow_variant", "minecraft:cow_sound_variant", true
	case TypePig:
		return "minecraft:pig_variant", "minecraft:pig_sound_variant", true
	case TypeChicken:
		return "minecraft:chicken_variant", "minecraft:chicken_sound_variant", true
	case TypeWolf:
		return "minecraft:wolf_variant", "minecraft:wolf_sound_variant", true
	case TypeCat:
		return "minecraft:cat_variant", "minecraft:cat_sound_variant", true
	}
	return "", "", false
}

func DefaultVariants(t MobType) (variant, sound string) {
	switch t {
	case TypeFrog, TypeZombieNautilus:
		return "minecraft:temperate", ""
	case TypeWolf:
		return "minecraft:pale", "minecraft:classic"
	case TypeCat:
		return "minecraft:black", "minecraft:classic"
	}
	return "minecraft:temperate", "minecraft:classic"
}

func Family(t MobType) MobType {
	if f := kindOf(t).family; f != NoMobType {
		return f
	}
	return t
}

func (m *Mob) family() MobType {
	if f := m.kind().family; f != NoMobType {
		return f
	}
	return m.Type
}

func (m *Mob) is(family MobType) bool { return m.family() == family }

func MobSoundsOf(t MobType) MobSounds { return kindOf(t).sounds }

func MobSoundVolume(t MobType) float32 {
	if v := kindOf(t).volume; v > 0 {
		return float32(v)
	}
	return 1.0
}

func (m *Mob) Sounds() MobSounds {
	s := m.kind().sounds
	if m.Type == TypeBreeze {
		if !m.OnGround {
			s.Ambient = registry.SoundEntityBreezeIdleAir
		} else if m.TargetID == 0 {
			s.Ambient = registry.SoundEntityBreezeIdleGround
		}
	}
	if IsNautilus(m.Type) {
		return MobSounds{Ambient: m.NautilusSound(NautilusAmbient), Hurt: m.NautilusSound(NautilusHurt), Death: m.NautilusSound(NautilusDeath), Eat: m.NautilusSound(NautilusEat)}
	}
	if m.Type == TypeDolphin && m.InWater() {
		s.Ambient = registry.SoundEntityDolphinAmbientWater
	}
	if m.Type == TypeAxolotl && m.InWater() {
		s.Ambient = registry.SoundEntityAxolotlIdleWater
	}
	if m.Type == TypeSniffer && (m.sniffer.state == SnifferDigging || m.sniffer.state == SnifferSearching) {
		s.Ambient = registry.SoundNone
	}
	if m.Type == TypePanda {
		switch m.pandaVariant() {
		case GeneAggressive:
			s.Ambient = registry.SoundEntityPandaAggressiveAmbient
		case GeneWorried:
			s.Ambient = registry.SoundEntityPandaWorriedAmbient
		}
	}
	if m.Type == TypeWarden {
		s.Ambient = m.wardenAngerSound()
		if m.wardenUnderground() || m.WardenPose() == protocol.PoseRoaring {
			s.Ambient = registry.SoundNone
		}
	}
	if m.Type == TypeCow || m.Type == TypePig || m.Type == TypeChicken {
		s = m.farmSounds(s)
	}
	if m.Type == TypeGoat && m.Goat.Screaming {
		s = screamingGoatSounds
	}
	if m.IsBaby() {
		if baby, ok := babySounds(m.Type); ok {
			s = baby
		}
	}
	if m.Type == TypeWolf {
		s = m.wolfSounds()
	}
	if m.Type == TypeCat {
		s = m.catSounds()
	}
	if m.Type == TypePanda {
		switch m.pandaVariant() {
		case GeneAggressive:
			s.Ambient = registry.SoundEntityPandaAggressiveAmbient
		case GeneWorried:
			s.Ambient = registry.SoundEntityPandaWorriedAmbient
		}
	}
	if m.Type == TypeFox && m.Fox.Sleeping {
		s.Ambient = registry.SoundEntityFoxSleep
	}
	if m.Type == TypeTurtle && (m.InWater() || !m.OnGround || m.IsBaby()) {
		s.Ambient = registry.SoundNone
	}
	if m.Type == TypeStrider && (m.panicking() || m.striderTempted()) {
		s.Ambient = registry.SoundNone
	}
	if m.Creepy() {
		s.Ambient = registry.SoundEntityEndermanScream
	}
	if m.Type == TypeZombifiedPiglin && m.Angry() {
		s.Ambient = registry.SoundEntityZombifiedPiglinAngry
	}
	if m.Type == TypeZoglin && m.TargetID != 0 {
		s.Ambient = registry.SoundEntityZoglinAngry
	}
	if m.Type == TypeHoglin {
		switch {
		case m.hoglin.retreat > 0 || !m.NoAI && !m.ZombificationImmune && m.hoglin.inOverworld > 0:
			s.Ambient = registry.SoundEntityHoglinRetreat
		case m.TargetID != 0:
			s.Ambient = registry.SoundEntityHoglinAngry
		case m.hoglin.seen:
			s.Ambient = registry.SoundEntityHoglinRetreat
		}
	}
	if m.Type == TypePiglin && m.barter.ambient != registry.SoundNone {
		s.Ambient = m.barter.ambient
	}
	if m.IsCreaking() {
		s = m.creakingSounds(s)
	}
	if m.wardenUnderground() {
		s.Ambient = registry.SoundNone
	}
	if m.ArmadilloScared() {
		s.Ambient = registry.SoundNone
		s.Hurt = registry.SoundEntityArmadilloHurtReduced
	}
	if m.ShulkerClosed() {
		s.Ambient = registry.SoundNone
		s.Hurt = registry.SoundEntityShulkerHurtClosed
	}
	if m.IsGuardian() && !m.InWater() {
		if m.Type == TypeElderGuardian {
			s.Ambient, s.Hurt, s.Death = registry.SoundEntityElderGuardianAmbientLand, registry.SoundEntityElderGuardianHurtLand, registry.SoundEntityElderGuardianDeathLand
		} else {
			s.Ambient, s.Hurt, s.Death = registry.SoundEntityGuardianAmbientLand, registry.SoundEntityGuardianHurtLand, registry.SoundEntityGuardianDeathLand
		}
	}
	if m.Type == TypeDrowned && m.InWater() {
		s.Ambient = registry.SoundEntityDrownedAmbientWater
		s.Hurt = registry.SoundEntityDrownedHurtWater
		s.Death = registry.SoundEntityDrownedDeathWater
	}
	if m.Type == TypeCopperGolem {
		s = m.copperSounds(s)
	}
	if m.isCube() {
		sounds := cubeVoiceSounds[m.Type]
		if m.tiny() {
			s.Hurt, s.Death = sounds.smallHurt, sounds.smallDeath
		} else {
			s.Hurt, s.Death = sounds.hurt, sounds.death
		}
	}
	return s
}

var cubeVoiceSounds = [registry.EntityTypeCount]struct{ hurt, death, smallHurt, smallDeath registry.Sound }{
	TypeSlime:      {registry.SoundEntitySlimeHurt, registry.SoundEntitySlimeDeath, registry.SoundEntitySlimeHurtSmall, registry.SoundEntitySlimeDeathSmall},
	TypeMagmaCube:  {registry.SoundEntityMagmaCubeHurt, registry.SoundEntityMagmaCubeDeath, registry.SoundEntityMagmaCubeHurtSmall, registry.SoundEntityMagmaCubeDeathSmall},
	TypeSulfurCube: {registry.SoundEntitySulfurCubeHurt, registry.SoundEntitySulfurCubeDeath, registry.SoundEntitySmallSulfurCubeHurt, registry.SoundEntitySmallSulfurCubeDeath},
}

func (m *Mob) variantSounds() registry.SoundVariantSet {
	_, regName, _ := VariantRegistries(m.Type)
	if set, ok := registry.SoundVariantOf(regName, m.SoundVariant, m.IsBaby()); ok {
		return set
	}
	set, _ := registry.SoundVariantOf(regName, "minecraft:classic", m.IsBaby())
	return set
}

func (m *Mob) farmSounds(s MobSounds) MobSounds {
	p := m.variantSounds()
	for _, f := range [...]struct {
		dst *registry.Sound
		src registry.Sound
	}{
		{&s.Ambient, p.Ambient}, {&s.Hurt, p.Hurt}, {&s.Death, p.Death}, {&s.Eat, p.Eat}, {&s.Step, p.Step},
	} {
		if f.src != registry.SoundNone {
			*f.dst = f.src
		}
	}
	return s
}

func babySounds(t MobType) (MobSounds, bool) {
	switch t {
	case TypeTurtle:
		return MobSounds{
			Hurt:  registry.SoundEntityTurtleHurtBaby,
			Death: registry.SoundEntityTurtleDeathBaby,
			Step:  registry.SoundEntityTurtleShambleBaby,
		}, true
	case TypePolarBear:
		bear := kinds[TypePolarBear].sounds
		bear.Ambient = registry.SoundEntityPolarBearAmbientBaby
		return bear, true
	case TypeHorse:
		horse := kinds[TypeHorse].sounds
		horse.Ambient = registry.SoundEntityBabyHorseAmbient
		horse.Hurt = registry.SoundEntityBabyHorseHurt
		horse.Death = registry.SoundEntityBabyHorseDeath
		return horse, true
	case TypeHappyGhast:
		return MobSounds{
			Ambient: registry.SoundEntityGhastlingAmbient,
			Hurt:    registry.SoundEntityGhastlingHurt,
			Death:   registry.SoundEntityGhastlingDeath,
		}, true
	}
	return MobSounds{}, false
}

func (m *Mob) OnFire() bool { return m.FireTicks > 0 && !m.kind().fireImmune }

func (m *Mob) fallDamageImmune() bool {
	return m.inTag(registry.EntityTypeTagIDFallDamageImmune)
}

func (m *Mob) SoundVolume() float32 {
	if m.isCube() {
		return 0.4 * float32(m.Size)
	}
	if m.is(TypeHappyGhast) && m.IsBaby() {
		return 1.0
	}
	return MobSoundVolume(m.Type)
}

func (m *Mob) BbWidth() float64 {
	if m.dimsValid {
		return m.bbWidth
	}
	width, _ := m.boxDimensions()
	return width
}

func (m *Mob) BbHeight() float64 {
	if m.dimsValid {
		return m.bbHeight
	}
	_, height := m.boxDimensions()
	return height
}

func (m *Mob) cacheBoxDimensions() {
	m.bbWidth, m.bbHeight = m.boxDimensions()
	m.dimsValid = true
}

func (m *Mob) DeferLoadedScaleRefresh() {
	m.loadScaleRefresh = checkLoadedScale
}

func (m *Mob) boxDimensions() (width, height float64) {
	if m.Sleeping && m.Type == TypeVillager {
		return sleepingBox, sleepingBox
	}
	scale := m.attrScale()
	return m.poseWidth() * scale, m.poseHeight() * scale
}

func (m *Mob) poseWidth() float64 {
	if m.IsBaby() && m.kind().babyWidth > 0 {
		return m.kind().babyWidth * m.poseScale()
	}
	return m.kind().width * m.scale() * m.poseScale()
}

func (m *Mob) scale() float64 {
	if m.isCube() {
		return float64(m.Size)
	}
	if m.Type == TypePhantom {
		return m.phantomScale()
	}
	if m.Type == TypeSalmon {
		return salmonScale[m.SalmonSize]
	}
	if m.Type == TypePufferfish {
		return puffScale[m.puffer.state]
	}
	return 1
}

func (m *Mob) poseHeight() float64 {
	if m.wardenUnderground() {
		return 1
	}
	if IsCamel(m.Type) && m.CamelSitting() {
		if m.IsBaby() {
			return camelBabySittingH
		}
		return m.kind().height - camelSitHeightDrop
	}
	if m.IsBaby() && m.kind().babyHeight > 0 {
		return m.kind().babyHeight * m.poseScale()
	}
	if m.snifferDigging() {
		return snifferDigHeight
	}
	return m.kind().height * m.scale() * m.poseScale()
}

func (m *Mob) Pace() float64 {
	var speed, mapValue float64
	mapPaced := m.attrs != nil && m.attrPaced()
	if mapPaced {
		mapValue = m.attrs.Value(registry.AttributeMovementSpeed)
	} else {
		speed = m.paceBase()
		if m.TicksFrozen > 0 && !m.underfootAir {
			speed += rules.FreezeSpeedAmount(m.TicksFrozen)
		}
		if m.DrinkingPotion() {
			speed += witchDrinkSpeed
		}
		if !m.isCube() && m.is(TypeZombie) && m.IsBaby() {
			speed *= 1.5
		}
		if m.Type == TypePiglin && m.IsBaby() {
			speed += speed * float64(float32(0.2))
		}
	}
	if m.Type == TypeRavager {
		speed += m.ravager.pace - ravagerWalkPace
	}
	if m.Type == TypeZombifiedPiglin && !m.IsBaby() && m.anger.ticks > 0 {
		speed += 0.05
	}
	if m.Type == TypeEnderman && m.TargetID != 0 && m.attrs == nil {
		speed += float64(float32(0.15))
	}
	speed += m.striderColdPace()
	if mapPaced {
		return math.Max(0, mapValue+speed*m.effectFactor())
	}
	return m.effectSpeed(speed)
}

func (m *Mob) pathSpeed() float64 {
	speed := m.Pace() * m.nav.speedFactor
	if m.Type == TypeTurtle {
		speed = m.turtleMoveSpeed(speed)
	}
	return speed
}

func (m *Mob) stepHeight() float64 {
	if m.SulfurCubeFilled() {
		return 0
	}
	if m.attrs != nil {
		return float64(float32(m.attrs.Value(registry.AttributeStepHeight)))
	}
	return m.defaultAttribute(registry.AttributeStepHeight)
}

func (m *Mob) Hostile() bool { return m.kind().hostile && m.Type != TypeCamelHusk }

func (m *Mob) EyeHeight() float64 { return m.poseEyeHeight() * m.attrScale() }

func (m *Mob) poseEyeHeight() float64 {
	if IsCamel(m.Type) && m.CamelSitting() {
		if m.IsBaby() {
			return camelBabySittingEye
		}
		return camelSittingEye
	}
	if m.IsBaby() && m.kind().babyEye > 0 {
		return m.kind().babyEye * m.poseScale()
	}
	if m.snifferDigging() {
		return snifferDigEye
	}
	return m.kind().eyeHeight * m.scale() * m.poseScale()
}

func (m *Mob) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	if m.Type == TypeShulker {
		return m.shulkerBox().Corners()
	}
	hw := m.BbWidth() / 2
	return m.X - hw, m.Y, m.Z - hw, m.X + hw, m.Y + m.BbHeight(), m.Z + hw
}

func (m *Mob) BlastBoxHits(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	if m.Type == TypeShulker {
		bMinX, bMinY, bMinZ, bMaxX, bMaxY, bMaxZ := m.shulkerBox().Corners()
		return minX < bMaxX && maxX > bMinX && minY < bMaxY && maxY > bMinY && minZ < bMaxZ && maxZ > bMinZ
	}
	hw := m.BbWidth() / 2
	if !(minX < m.X+hw && maxX > m.X-hw && minZ < m.Z+hw && maxZ > m.Z-hw) {
		return false
	}
	return minY < m.Y+m.BbHeight() && maxY > m.Y
}

func (m *Mob) EyePosition() (x, y, z float64) {
	return m.X, m.Y + m.EyeHeight(), m.Z
}

func (m *Mob) armoured(amount float64) float64 {
	return m.armouredBy(amount, 0)
}

func (m *Mob) armouredBy(amount, effectiveness float64) float64 {
	if m.attrs != nil {
		points := m.attrs.Value(registry.AttributeArmor)
		if points <= 0 {
			return amount
		}
		return rules.DamageAfterArmourEffective(amount, points, m.attrs.Value(registry.AttributeArmorToughness), effectiveness)
	}
	points := m.baseArmor()
	if m.Type == TypeMagmaCube {
		points = float64(3 * m.Size)
	}
	var toughness float64
	piece := func(stack protocol.ItemStack, slot string) {
		for _, mod := range rules.EquipmentModifiers(stack, slot) {
			switch mod.Attribute {
			case registry.AttributeArmor:
				points += mod.Amount
			case registry.AttributeArmorToughness:
				toughness += mod.Amount
			}
		}
	}
	for i, slot := range ArmorSlotNames {
		piece(m.Worn[i], slot)
	}
	// Wolf armour soaks a blow whole before armour, in wolfArmorTakes.
	if IsEquine(m.Type) || IsNautilus(m.Type) {
		piece(m.Body, "body")
	}
	if points <= 0 {
		return amount
	}
	return rules.DamageAfterArmourEffective(amount, points, toughness, effectiveness)
}

func (m *Mob) afterResistance(amount float64, damageType registry.DamageType) float64 {
	amount = m.afterProtection(amount, damageType)
	if m.Type == TypeWitch && damageType.InTag(registry.DamageTypeTagIDWitchResistantTo) {
		amount *= witchMagicFactor
	}
	return amount
}

func (m *Mob) enchPieces() []rules.EnchPiece {
	pieces := make([]rules.EnchPiece, 0, len(m.Worn)+2)
	for i, name := range ArmorSlotNames {
		pieces = append(pieces, rules.EnchPiece{Stack: m.Worn[i], Slot: name})
	}
	return append(pieces,
		rules.EnchPiece{Stack: m.MainHand, Slot: "mainhand"},
		rules.EnchPiece{Stack: m.OffHand, Slot: "offhand"})
}

func (m *Mob) afterProtection(amount float64, damageType registry.DamageType) float64 {
	amount = rules.Resist(m.effects.All(), damageType, amount)
	if amount <= 0 || rules.ProtectionBypassed(damageType) {
		return amount
	}
	ctx := &rules.EnchContext{DamageType: damageType, Direct: true, Victim: m.TypeID()}
	if protection := rules.DamageProtection(m.enchPieces(), ctx, nil); protection > 0 {
		amount = rules.DamageAfterEnchantmentProtection(amount, protection)
	}
	return amount
}

func (m *Mob) HurtByBlast(amount float64, kx, ky, kz float64, damageType registry.DamageType, creative bool) {
	m.HurtByCausedBlast(amount, kx, ky, kz, damageType, HurtSource{Creative: creative})
}

func (m *Mob) HurtByCausedBlast(amount float64, kx, ky, kz float64, damageType registry.DamageType, cause HurtSource) {
	m.noteWardenHurt(cause.ID, false)
	if hurt := m.plainHurtBy(amount, damageType, cause); hurt.BodyHurt {
		m.noteLastDamage(damageType)
	}
	m.PushByBlast(kx, ky, kz)
}

func (m *Mob) PushByBlast(kx, ky, kz float64) {
	if m.wardenUnderground() {
		return
	}
	m.VX += kx
	m.VY += ky
	m.VZ += kz
	m.Impulse = true
}

func (m *Mob) Push(x, y, z float64) {
	if m.creaking.frozen {
		return
	}
	m.VX += x
	m.VY += y
	m.VZ += z
	m.Impulse = true
}

func (m *Mob) HurtByWorld(amount float64, damageType registry.DamageType) HurtResult {
	if m.dodgesProjectile(damageType, false) {
		return HurtResult{}
	}
	if amount == 0 {
		if !m.openWindow(damageType) {
			return HurtResult{}
		}
		return m.hurtBodyResult(false)
	}
	hurt := m.plainHurt(amount, damageType, false)
	if hurt.BodyHurt {
		m.noteLastDamage(damageType)
	}
	return hurt
}

func (m *Mob) openWindow(damageType registry.DamageType) bool {
	if m.Dead || m.InvulnerableTo(damageType, false) ||
		rules.FireImmune(m.effects.All(), damageType) || m.InvulnTicks > hurtCooldown {
		return false
	}
	m.lastHurt = 0
	m.InvulnTicks = invulnerableTime
	m.HurtTime = 10
	m.InLove = 0
	return true
}

func (m *Mob) HurtByPlayerThorns(amount float64, damageType registry.DamageType, cause HurtSource, fromX, fromZ float64) HurtResult {
	m.noteWardenHurt(cause.ID, true)
	hurt := m.plainHurtBy(amount, damageType, cause)
	if hurt.BodyHurt && !hurt.Softened {
		m.knockback(knockbackStrength, fromX-m.X, fromZ-m.Z)
	}
	if hurt.BodyHurt {
		m.hurtByPlayer = true
		m.notePlayerHit()
		m.playerMemoryTicks = playerMemoryTicks
		m.playerCreditID = cause.ID
		m.noteLastDamage(damageType)
		m.blowAttacker = cause.ID
	}
	return hurt
}

func (m *Mob) knockback(power, xd, zd float64) {
	if m.Type == TypeEnderDragon {
		return
	}
	if m.creaking.frozen {
		return
	}
	power *= 1 - m.KnockbackResistance()
	if power <= 0 {
		return
	}
	for xd*xd+zd*zd < 1.0e-5 {
		xd = (m.Rand.Float64() - m.Rand.Float64()) * 0.01
		zd = (m.Rand.Float64() - m.Rand.Float64()) * 0.01
	}
	horizontal := math.Hypot(xd, zd)
	m.VX = m.VX/2 - xd/horizontal*power
	m.VZ = m.VZ/2 - zd/horizontal*power
	if m.OnGround {
		m.VY = math.Min(0.4, m.VY/2+power)
	}
	m.Impulse = true
}

func (m *Mob) HurtByFall(amount float64, damageType registry.DamageType, fromX, fromZ float64) bool {
	return m.HurtByFallFrom(amount, damageType, fromX, fromZ, nil)
}

func (m *Mob) HurtByFallFrom(amount float64, damageType registry.DamageType, fromX, fromZ float64, from *HitSource) bool {
	if m.Dead || amount <= 0 {
		return false
	}
	if m.sulfurBlocked(damageType) {
		m.hitKnockback(from, fromX-m.X, fromZ-m.Z, amount)
		return false
	}

	hurt := m.plainHurt(amount, damageType, false)
	if !hurt.BodyHurt {
		return false
	}
	m.noteLastDamage(damageType)
	if hurt.Softened {
		return false
	}
	m.knockback(knockbackStrength, fromX-m.X, fromZ-m.Z)
	return true
}

func (m *Mob) HurtByFirework(amount float64, damageType registry.DamageType, cause HurtSource, fromX, fromZ float64, from *HitSource) HurtResult {
	return m.hurtVia(amount, damageType, cause, uuid.Nil, fromX-m.X, fromZ-m.Z, from)
}

func (m *Mob) HurtByCommand(amount float64, damageType registry.DamageType, cause HurtSource, direct uuid.UUID, fromX, fromZ float64, from *HitSource) HurtResult {
	if cause.ID != 0 {
		return m.hurtVia(amount, damageType, cause, direct, fromX-m.X, fromZ-m.Z, from)
	}
	hurt := m.HurtByWorld(amount, damageType)
	if hurt.BodyHurt && !hurt.Softened && !damageType.InTag(registry.DamageTypeTagIDNoKnockback) {
		m.knockback(knockbackStrength, fromX-m.X, fromZ-m.Z)
	}
	return hurt
}

func (m *Mob) hurtVia(amount float64, damageType registry.DamageType, cause HurtSource, direct uuid.UUID, knX, knZ float64, source *HitSource) (hurt HurtResult) {
	if m.dodgesProjectile(damageType, cause.Creative) {
		return HurtResult{}
	}
	if m.dragon != nil {
		before := m.Health
		defer func() { m.dragonSittingDamage(before) }()
		defer dragonHurtResult(m.dragonAccepts(amount), &hurt)
	}

	m.noteWardenHurt(cause.ID, false)
	if m.Dead {
		return HurtResult{}
	}
	if m.Type == TypeAllay && cause.Player && m.allayLikes(cause.ID) {
		return HurtResult{}
	}
	if m.Type == TypeBreeze && source != nil && source.Type == TypeBreeze {
		return HurtResult{}
	}
	if source != nil && m.witherSpares(source.Type) {
		return HurtResult{}
	}
	if m.sulfurBlocked(damageType) {
		m.sulfurHurtHook(damageType)
		if !damageType.InTag(registry.DamageTypeTagIDNoKnockback) {
			m.hitKnockback(source, knX, knZ, amount)
		}
		return HurtResult{Accepted: true, Softened: true}
	}
	mayLand, soft := m.throughWindow(amount, damageType, cause.Creative, true, cause.Player, hurtContext{causeID: cause.ID, direct: direct})
	if mayLand == 0 && soft {
		return HurtResult{}
	}
	if mayLand > 0 && !m.wolfArmorTakes(mayLand, damageType) {
		if !rules.ArmourBypassed(damageType) {
			mayLand = m.armoured(mayLand)
		}
		m.loseHealth(m.absorb(m.afterResistance(mayLand, damageType)))
	}
	m.NoActionTicks = 0
	m.resetAmbientSoundTime()
	if cause.Player {
		m.hurtByPlayer = true
		m.notePlayerHit()
		m.playerMemoryTicks = playerMemoryTicks
		m.playerCreditID = cause.ID
	} else {
		m.hurtByPlayer = false
	}
	m.hurtByMelee = false
	m.rememberHurtAttacker(damageType, cause.livingID(), cause.UUID)
	m.noteReinforcement(cause.ID)
	m.noteLastDamage(damageType)
	m.blowAttacker = cause.ID
	hurt = m.hurtBodyResult(soft)
	if m.Health == 0 {
		m.dies(damageType, soft)
	}
	if soft {
		return hurt
	}
	if !damageType.InTag(registry.DamageTypeTagIDNoKnockback) {
		m.hitKnockback(source, knX, knZ, amount)
	}
	return hurt
}

func (m *Mob) cell() Waypoint {
	return Waypoint{int32(math.Floor(m.X)), int32(math.Floor(m.Y)), int32(math.Floor(m.Z))}
}

func (m *Mob) tempts(stack protocol.ItemStack) bool {
	if stack.Empty() {
		return false
	}
	if m.Type == TypeSulfurCube && m.IsBaby() {
		return registry.Item(stack.ItemID).InTag(registry.ItemTagIDSulfurCubeFood)
	}
	if tag := m.kind().temptTag; tag != nil {
		if tag == &registry.ItemTagIDHappyGhastTemptItems && m.is(TypeHappyGhast) && (m.IsBaby() || !m.Body.Empty()) {
			tag = &registry.ItemTagIDHappyGhastFood
		}
		return registry.Item(stack.ItemID).InTag(*tag)
	}
	return slices.Contains(m.kind().tempting, registry.Item(stack.ItemID))
}

func (m *Mob) nearestPlayerWithin(t *tickView, within float64, seen bool) *Player {
	return m.nearestPlayerMatching(t, within, seen, nil)
}

func (m *Mob) nearestPlayerMatching(t *tickView, within float64, seen bool, accept func(*Player) bool) *Player {
	var nearest *Player
	best := math.Inf(1)
	for i := range t.players {
		p := &t.players[i]
		if accept != nil && !accept(p) {
			continue
		}
		d := Dist2(m.X, m.Y+m.BbHeight()*0.85, m.Z, p.X, p.Y, p.Z)
		if d >= best || !m.noticesPlayer(t, p, within, seen) {
			continue
		}
		best = d
		nearest = p
	}
	return nearest
}

func (m *Mob) noticesPlayer(t *tickView, p *Player, within float64, seen bool) bool {
	if p.Spectator || p.Dead {
		return false
	}
	if m.distanceToPlayer(p) > max(within*visibilityPercent(m, p), minVisibilityDistance) {
		return false
	}
	return !seen || m.seesTarget(t.w, p)
}

func (m *Mob) nearestTemptingPlayerWithin(t *tickView, within float64) *Player {
	var nearest *Player
	best := math.Inf(1)
	for i := range t.players {
		p := &t.players[i]
		if !m.tempts(p.HeldItem) && !m.tempts(p.OffHandItem) {
			continue
		}
		d := Dist2(m.X, m.Y, m.Z, p.X, p.Y, p.Z)
		if d < best && m.noticesPlayer(t, p, within, false) {
			best = d
			nearest = p
		}
	}
	return nearest
}

func Dist2(x0, y0, z0, x1, y1, z1 float64) float64 {
	dx, dy, dz := x1-x0, y1-y0, z1-z0
	return dx*dx + dy*dy + dz*dz
}

func yawToward(dx, dz float64) float64 {
	return math.Atan2(-dx, dz) * 180 / math.Pi
}

func pitchToward(dx, dy, dz float64) float64 {
	return -math.Atan2(dy, math.Hypot(dx, dz)) * 180 / math.Pi
}

func turnToward(current, target float32, step float64) float32 {
	delta := float64(target - current)
	delta = math.Mod(delta+540, 360) - 180
	if math.Abs(delta) <= step {
		return target
	}
	return current + float32(math.Copysign(step, delta))
}

func (m *Mob) InvulnerableTo(damageType registry.DamageType, creative bool) bool {
	if m.wardenImmune(damageType) {
		return true
	}
	if damageType.InTag(registry.DamageTypeTagIDIsFire) && m.kind().fireImmune && !m.reflected {
		return true
	}
	if damageType.InTag(registry.DamageTypeTagIDIsFall) && m.fallDamageImmune() {
		return true
	}
	if m.creaking.bound && !rules.InvulnerabilityBypassed(damageType) {
		return true
	}
	if m.Type == TypeWither && m.witherRefuses(damageType) {
		return true
	}
	if m.SulfurCubeFilled() && damageType.InTag(registry.DamageTypeTagIDSulfurCubeWithBlockImmuneTo) {
		return true
	}
	return m.Invulnerable && !creative && !rules.InvulnerabilityBypassed(damageType)
}

func (m *Mob) throughWindow(amount float64, damageType registry.DamageType, creative, entityBehind, byPlayer bool, ctx hurtContext) (mayLand float64, soft bool) {
	if m.ArmadilloScared() {
		amount = max(0, (amount-1)/2)
	}
	if m.Type == TypeArmadillo {
		defer func() { m.armadilloHurt(mayLand, damageType, entityBehind) }()
	}
	if m.Type == TypePanda {
		m.pandaSetFlag(pandaFlagSit, false)
	}

	if m.dragon != nil {
		if amount = m.dragonHurt(amount, damageType, byPlayer); amount == 0 {
			return 0, true
		}
	}
	m.sulfurHurtHook(damageType)
	if m.creakingShields(damageType, entityBehind, byPlayer) || m.InvulnerableTo(damageType, creative) {
		return 0, true
	}
	m.noteWitherHurt()
	m.noteSilverfishHurt(entityBehind, damageType)
	m.noteAxolotlHurt(amount, entityBehind)
	m.SetMetadataResting(false)
	if m.Type == TypeWolf || m.Type == TypeParrot {
		m.Tamable.OrderedToSit = false
	}
	if rules.FireImmune(m.effects.All(), damageType) {
		return 0, true
	}
	if damageType.InTag(registry.DamageTypeTagIDIsFreezing) && m.inTag(registry.EntityTypeTagIDFreezeHurtsExtraTypes) {
		amount *= 5
	}
	if damageType.InTag(registry.DamageTypeTagIDDamagesHelmet) && !m.Worn[wornHead].Empty() {
		amount *= 0.75
	}
	inWindow := m.InvulnTicks > hurtCooldown && !damageType.InTag(registry.DamageTypeTagIDBypassesCooldown)
	var window float64
	if inWindow {
		if amount <= m.lastHurt {
			return 0, true
		}
		window = m.lastHurt
	}
	mayLand = amount - window
	if m.Gate != nil && m.Gate.Listening() {
		var ok bool
		if mayLand, ok = m.askHurt(mayLand, damageType, ctx); !ok {
			return 0, true
		}
		amount = mayLand + window
	}
	m.lastHurt = amount
	m.InLove = 0
	if inWindow {
		return mayLand, true
	}
	m.InvulnTicks = invulnerableTime
	m.HurtTime = 10
	return mayLand, false
}

func (m *Mob) TakeDamage(amount float64, source Player) bool {
	return m.TakeDamageExtra(amount, source, 0).Accepted
}

func (m *Mob) TakeDamageExtra(amount float64, source Player, extraKnockback float64) HurtResult {
	return m.TakeDamageTypedExtra(amount, rules.DamageTypePlayerAttack, source, extraKnockback)
}

func (m *Mob) TakeDamageTypedExtra(amount float64, damageType registry.DamageType, source Player, extraKnockback float64) HurtResult {
	return m.takeAttack(amount, damageType, source, extraKnockback, true)
}

func (m *Mob) TakeStabDamage(amount float64, damageType registry.DamageType, source Player) HurtResult {
	return m.takeAttack(amount, damageType, source, 0, false)
}

func (m *Mob) takeAttack(amount float64, damageType registry.DamageType, source Player, extraKnockback float64,
	defaultKnockback bool) (hurt HurtResult) {
	if m.dragon != nil {
		before := m.Health
		defer func() { m.dragonSittingDamage(before) }()
		defer dragonHurtResult(m.dragonAccepts(amount), &hurt)
	}

	m.noteWardenHurt(source.EntityID, true)
	if m.Dead || amount <= 0 {
		return HurtResult{}
	}
	from := PlayerHitSource(source)
	if m.sulfurBlocked(damageType) {
		if defaultKnockback {
			m.hitKnockback(&from, source.X-m.X, source.Z-m.Z, amount)
		}
		return HurtResult{Accepted: true, Softened: true}
	}
	mayLand, softened := m.throughWindow(amount, damageType, source.Creative, true, true, hurtContext{causeID: source.EntityID, effectiveness: source.ArmourEffectiveness})
	if mayLand == 0 {
		return HurtResult{}
	}
	if !m.wolfArmorTakes(mayLand, damageType) {
		armoured := mayLand
		if !rules.ArmourBypassed(damageType) {
			armoured = m.armouredBy(mayLand, source.ArmourEffectiveness)
		}
		m.BlowResisted = armoured - rules.Resist(m.effects.All(), damageType, armoured)
		reduced := m.afterResistance(armoured, damageType)
		left := m.absorb(reduced)
		m.BlowAbsorbed = reduced - left
		m.loseHealth(left)
	}
	m.hurtByPlayer = true
	m.notePlayerHit()
	m.hurtByMelee = true
	m.playerMemoryTicks = playerMemoryTicks
	m.playerCreditID = source.EntityID
	m.credit.note(source.EntityID, source.UUID)
	m.resetAmbientSoundTime()
	m.rememberHurtAttacker(damageType, source.EntityID, source.UUID)
	m.noteReinforcement(source.EntityID)
	m.NoActionTicks = 0
	m.noteLastDamage(damageType)
	m.blowAttacker = source.EntityID
	hurt = m.hurtBodyResult(softened)
	if m.Health == 0 {
		m.dies(damageType, softened)
	}
	if softened {
		if extraKnockback > 0 {
			m.knockbackFacing(source.Yaw, extraKnockback)
		}
		return hurt
	}
	if defaultKnockback {
		m.hitKnockback(&from, source.X-m.X, source.Z-m.Z, amount)
	}
	if extraKnockback > 0 {
		m.knockbackFacing(source.Yaw, extraKnockback)
	}
	return hurt
}

func (m *Mob) knockbackFacing(yaw, power float64) {
	ux, uz := rules.KnockbackFacing(yaw)
	m.knockback(power, -ux, -uz)
}

func (m *Mob) KnockbackAlong(yaw, power float64) {
	m.knockbackFacing(yaw, power)
}

const killDamage = 3.4e38

func (m *Mob) Kill() {
	if m.Type == TypeEnderDragon {
		m.gone, m.discarded = true, true
		return
	}
	if m.Dead {
		return
	}
	m.InvulnTicks = 0
	if hurt := m.plainHurt(killDamage, rules.DamageTypeGenericKill, false); hurt.BodyHurt {
		m.noteLastDamage(rules.DamageTypeGenericKill)
	}
}

func (m *Mob) KillAndReport(w World) []MobEvent {
	m.Kill()
	if !m.Dead || m.deathTold {
		return nil
	}
	events := m.queuedStep(m.reinforcementStep(w, nil))
	events = m.reportDeath(events, w, nil, nil, false)
	return append(events, m.endSeats()...)
}

func (m *Mob) Alive() bool { return !m.Dead && !m.gone && m.Health > 0 }

func (m *Mob) Discard() { m.discarded = true }

func (m *Mob) HurtByPlayer() bool { return m.hurtByPlayer }

func (m *Mob) HurtByMelee() bool { return m.hurtByMelee }

func (m *Mob) AttackerID() int32 { return m.retaliate }

func (m *Mob) LastAttackerID() int32 {
	if m.Age-m.lastAttackerAge > 100 {
		return 0
	}
	return m.lastAttackerID
}

func (m *Mob) BlowAttackerID() int32 { return m.blowAttacker }

func (m *Mob) NoteBlowDirect(entityType string) { m.blowDirect = entityType }

func (m *Mob) BlowDirectType() string { return m.blowDirect }

func (m *Mob) PlayerKillCredit() bool { return m.playerMemoryTicks > 0 }

func (m *Mob) LastHurtByPlayer() bool {
	return m.playerMemoryTicks > 0 && m.retaliate != 0 && m.retaliate == m.playerCreditID
}

func (m *Mob) PlayerCreditID() int32 { return m.playerCreditID }

func (m *Mob) plainHurt(amount float64, damageType registry.DamageType, creative bool) HurtResult {
	return m.plainHurtBy(amount, damageType, HurtSource{Creative: creative})
}

func (m *Mob) plainHurtBy(amount float64, damageType registry.DamageType, cause HurtSource) (hurt HurtResult) {
	if m.dragon != nil {
		before := m.Health
		defer func() { m.dragonSittingDamage(before) }()
		defer dragonHurtResult(m.dragonAccepts(amount), &hurt)
	}

	if m.Dead || amount <= 0 {
		return HurtResult{}
	}
	if m.sulfurBlocked(damageType) {
		m.sulfurHurtHook(damageType)
		if !damageType.InTag(registry.DamageTypeTagIDNoKnockback) {
			m.hitKnockback(nil, 0, 0, amount)
		}
		return HurtResult{Accepted: true, Softened: true}
	}
	if !cause.Living {
		m.endermanHurtRoll(damageType, cause.Creative)
	}
	mayLand, soft := m.throughWindow(amount, damageType, cause.Creative, cause.Living, false, hurtContext{causeID: cause.ID})
	if mayLand == 0 {
		return HurtResult{}
	}
	if !rules.ArmourBypassed(damageType) {
		mayLand = m.armoured(mayLand)
	}
	mayLand = m.afterResistance(mayLand, damageType)
	crack := m.golemCrackLevel()
	if !m.wolfArmorTakes(mayLand, damageType) {
		m.loseHealth(m.absorb(mayLand))
	}
	m.golemCracked = m.golemCracked || m.golemCrackLevel() != crack
	m.hurtByPlayer = false
	m.hurtByMelee = false
	m.NoActionTicks = 0
	m.resetAmbientSoundTime()
	m.rememberHurtAttacker(damageType, cause.livingID(), cause.UUID)
	hurt = m.hurtBodyResult(soft)
	if m.Health == 0 {
		m.dies(damageType, soft)
	}
	return hurt
}

func (m *Mob) noteLastDamage(damageType registry.DamageType) {
	m.WakeSleeper()
	m.noteHurtType(damageType)
	m.lastDamageType = damageType
	m.blowDirect = ""
	m.lastDamageStamp = m.Age
	m.blowAttacker = 0
	m.noteReinforcement(0)
	m.rollInfested()
}

func (m *Mob) LastDamageType() registry.DamageType {
	if m.Age-m.lastDamageStamp > lastDamageExpiry {
		return 0
	}
	return m.lastDamageType
}

func (m *Mob) HurtByMob(amount float64, source *Mob) bool {
	return m.HurtByMobOwned(amount, source, 0).Accepted
}

func (m *Mob) HurtByMobOwned(amount float64, source *Mob, ownerID int32) HurtResult {
	return m.hurtByMob(amount, rules.DamageTypeMobAttack, source, ownerID, uuid.Nil, nil)
}

func (m *Mob) HurtByRam(amount float64, source *Mob) HurtResult {
	return m.hurtByMob(amount, rules.DamageTypeMobAttackNoAggro, source, 0, uuid.Nil, nil)
}

func (m *Mob) HurtByMobAs(amount float64, damageType registry.DamageType, source *Mob) HurtResult {
	return m.hurtByMob(amount, damageType, source, 0, uuid.Nil, nil)
}

func (m *Mob) HurtByMobVia(amount float64, damageType registry.DamageType, source *Mob, direct uuid.UUID, fromX, fromZ float64) HurtResult {
	return m.hurtByMob(amount, damageType, source, 0, direct, &[2]float64{fromX, fromZ})
}

func (m *Mob) hurtByMob(amount float64, damageType registry.DamageType, source *Mob, ownerID int32, direct uuid.UUID, push *[2]float64) (hurt HurtResult) {
	if m.dragon != nil {
		defer dragonHurtResult(m.dragonAccepts(amount), &hurt)
	}
	m.noteWardenHurt(source.ID, true)
	if m.Dead || amount <= 0 || m.Type == TypeBreeze && source.Type == TypeBreeze || m.witherSpares(source.Type) {
		return HurtResult{}
	}
	from := source.HitSource()
	pushFrom := func() (float64, float64) {
		if push != nil {
			return push[0], push[1]
		}
		return source.X, source.Z
	}
	if m.sulfurBlocked(damageType) {
		fromX, fromZ := pushFrom()
		m.hitKnockback(&from, fromX-m.X, fromZ-m.Z, amount)
		return HurtResult{Accepted: true, Softened: true}
	}
	mayLand, soft := m.throughWindow(amount, damageType, false, true, false, hurtContext{causeID: source.ID, direct: direct})
	if mayLand == 0 {
		return HurtResult{}
	}
	if !m.wolfArmorTakes(mayLand, damageType) {
		if !rules.ArmourBypassed(damageType) {
			mayLand = m.armoured(mayLand)
		}
		m.loseHealth(m.absorb(m.afterResistance(mayLand, damageType)))
	}
	m.hurtByPlayer = false
	m.hurtByMelee = false
	if source.Type == TypeWolf && source.Tamable.Tame {
		m.playerMemoryTicks, m.playerCreditID = 0, 0
		if source.Tamable.Owner != uuid.Nil {
			m.playerMemoryTicks, m.playerCreditID = playerMemoryTicks, ownerID
		}
	}
	if m.rememberHurtAttacker(damageType, source.ID, source.UUID) {
		m.noteReinforcement(source.ID)
	}
	m.NoActionTicks = 0
	m.noteLastDamage(damageType)
	m.blowAttacker = source.ID
	hurt = m.hurtBodyResult(soft)
	if m.Health == 0 {
		m.dies(damageType, soft)
	}
	if soft {
		return hurt
	}
	fromX, fromZ := pushFrom()
	m.hitKnockback(&from, fromX-m.X, fromZ-m.Z, amount)
	return hurt
}

func (m *Mob) HurtByArrow(amount, flightVX, flightVZ, punch float64, shooter HurtSource) HurtResult {
	return m.HurtByArrowFrom(amount, flightVX, flightVZ, punch, shooter, nil)
}

func (m *Mob) HurtByArrowFrom(amount, flightVX, flightVZ, punch float64, shooter HurtSource, from *HitSource) HurtResult {
	return m.hurtByShot(amount, flightVX, flightVZ, punch, shooter, rules.DamageTypeArrow, from)
}

func (m *Mob) HurtByTrident(amount, flightVX, flightVZ, punch float64, shooter HurtSource) HurtResult {
	return m.HurtByTridentFrom(amount, flightVX, flightVZ, punch, shooter, nil)
}

func (m *Mob) HurtByTridentFrom(amount, flightVX, flightVZ, punch float64, shooter HurtSource, from *HitSource) HurtResult {
	return m.hurtByShot(amount, flightVX, flightVZ, punch, shooter, rules.DamageTypeTrident, from)
}

func (m *Mob) hurtByShot(amount, flightVX, flightVZ, punch float64, shooter HurtSource, damageType registry.DamageType, from *HitSource) (hurt HurtResult) {
	if m.DragonSitting() {
		return HurtResult{}
	}
	if m.dragon != nil {
		before := m.Health
		defer func() { m.dragonSittingDamage(before) }()
		defer dragonHurtResult(m.dragonAccepts(amount), &hurt)
	}

	m.noteWardenHurt(shooter.ID, false)
	m.enderman.dodged = false
	if m.Dead || amount <= 0 {
		return HurtResult{}
	}
	if m.ShulkerClosed() || m.witherDeflects() {
		return HurtResult{}
	}
	if from != nil && m.witherSpares(from.Type) {
		return HurtResult{}
	}
	if m.dodgesProjectile(damageType, shooter.Creative) {
		return HurtResult{}
	}
	if m.sulfurBlocked(damageType) {
		m.hitKnockback(from, -flightVX, -flightVZ, amount)
		return HurtResult{Accepted: true, Softened: true}
	}
	mayLand, soft := m.throughWindow(amount, damageType, shooter.Creative, true, shooter.Player, hurtContext{causeID: shooter.ID})
	if mayLand == 0 {
		return HurtResult{}
	}
	if !m.wolfArmorTakes(mayLand, damageType) {
		m.loseHealth(m.absorb(m.afterResistance(m.armoured(mayLand), damageType)))
	}
	m.NoActionTicks = 0
	m.resetAmbientSoundTime()
	if shooter.Player {
		m.hurtByPlayer = true
		m.notePlayerHit()
		m.playerMemoryTicks = playerMemoryTicks
		m.playerCreditID = shooter.ID
	} else {
		m.hurtByPlayer = false
	}
	m.hurtByMelee = false
	m.rememberHurtAttacker(damageType, shooter.livingID(), shooter.UUID)
	m.noteReinforcement(shooter.ID)
	m.noteLastDamage(damageType)
	m.blowAttacker = shooter.ID
	hurt = m.hurtBodyResult(soft)
	if m.Health == 0 {
		m.dies(damageType, soft)
	}
	if !soft {
		m.hitKnockback(from, -flightVX, -flightVZ, amount)
	}
	if hurt.Accepted {
		m.arrowPunch(flightVX, flightVZ, punch)
	}
	return hurt
}

func (m *Mob) arrowPunch(flightVX, flightVZ, punch float64) {
	vx, vy, vz := rules.ArrowPunch(flightVX, flightVZ, punch, math.Max(0, 1-m.KnockbackResistance()))
	if vx == 0 && vy == 0 && vz == 0 {
		return
	}
	m.VX += vx
	m.VY += vy
	m.VZ += vz
	m.Impulse = true
}

func (m *Mob) HurtByThrown(amount, flightVX, flightVZ float64, thrower HurtSource, from *HitSource) HurtResult {
	return m.hurtVia(amount, rules.DamageTypeThrown, thrower, uuid.Nil, -flightVX, -flightVZ, from)
}

func (m *Mob) HurtByWindCharge(amount, flightVX, flightVZ float64, thrower HurtSource, from *HitSource) HurtResult {
	if m.DragonSitting() {
		return HurtResult{}
	}
	if m.witherDeflects() {
		return HurtResult{}
	}
	return m.hurtVia(amount, rules.DamageTypeWindCharge, thrower, uuid.Nil, -flightVX, -flightVZ, from)
}

func (m *Mob) HurtByProjectile(amount float64, damageType registry.DamageType, flightVX, flightVZ float64, shooter HurtSource, from *HitSource) HurtResult {
	return m.hurtVia(amount, damageType, shooter, uuid.Nil, -flightVX, -flightVZ, from)
}

func (m *Mob) lavaContact(w World, scan *contactScan, events []MobEvent) []MobEvent {
	if m.kind().fireImmune {
		return events
	}
	if m.InLava() || m.touches(w, scan, contactLavaCauldron) {
		livingLavaContact(w, m.mobBox(), m.InLava(), func(ticks int, x, y, z int32) {
			m.IgniteForTicksBy(ticks, CombustSource{HasBlock: true, X: x, Y: y, Z: z})
		}, func(amount float64, typ registry.DamageType) { events = m.burnBite(amount, typ, events) })
	}
	return events
}

func (m *Mob) powderSnowFlakes(w World, players []Player, events []MobEvent) []MobEvent {
	vx, vz := m.VX, m.VZ
	if p := m.controllingPlayer(players); p != nil {
		vx, vz = p.KnownVX, p.KnownVZ
	}
	if vx == 0 && vz == 0 {
		return events
	}
	feet := m.cell()
	if !rules.IsPowderSnow(w.BlockAt(feet.X, feet.Y, feet.Z)) {
		return events
	}
	m.mobBox().insideCells(func(x, y, z int32) {
		if !rules.IsPowderSnow(w.BlockAt(x, y, z)) || m.Rand.Intn(2) == 0 {
			return
		}
		sx := float64(m.Rand.Float32()*2-1) * 0.083333336
		sz := float64(m.Rand.Float32()*2-1) * 0.083333336
		events = append(events, MobEvent{Mob: m, Kind: MobSparkled, Status: protocol.ParticleSnowflake,
			X: m.X, Y: float64(y + 1), Z: m.Z, VX: sx, VY: 0.05, VZ: sz, Alternative: true})
	})
	return events
}

func (m *Mob) controllingPlayer(players []Player) *Player {
	if m.Horse.RiderID == 0 || !m.Steered() {
		return nil
	}
	for i := range players {
		if players[i].EntityID == m.Horse.RiderID {
			return &players[i]
		}
	}
	return nil
}

func (m *Mob) powderSnowContact(w World, scan *contactScan, events []MobEvent) []MobEvent {
	if m.FireTicks <= 0 || !m.touches(w, scan, contactPowderSnow) {
		return events
	}
	var cells [][3]int32
	m.mobBox().insideCells(func(x, y, z int32) {
		if rules.IsPowderSnow(w.BlockAt(x, y, z)) {
			cells = append(cells, [3]int32{x, y, z})
		}
	})
	if len(cells) == 0 {
		return events
	}
	if m.OnFire() {
		events = append(events, MobEvent{Mob: m, Kind: MobExtinguished})
	}
	m.SetMetadataFireTicks(0)
	for _, c := range cells {
		events = append(events, MobEvent{Mob: m, Kind: MobMeltedSnow,
			X: float64(c[0]), Y: float64(c[1]), Z: float64(c[2])})
	}
	return events
}

func (m *Mob) cauldronContact(w World, scan *contactScan, events []MobEvent) []MobEvent {
	if m.FireTicks <= 0 || !m.touches(w, scan, contactLayeredCauldron) {
		return events
	}
	var cells [][3]int32
	m.mobBox().insideCells(func(x, y, z int32) {
		if rules.IsLayeredCauldron(w.BlockAt(x, y, z)) {
			cells = append(cells, [3]int32{x, y, z})
		}
	})
	if len(cells) == 0 {
		return events
	}
	if m.OnFire() {
		events = append(events, MobEvent{Mob: m, Kind: MobExtinguished})
	}
	m.SetMetadataFireTicks(0)
	for _, c := range cells {
		events = append(events, MobEvent{Mob: m, Kind: MobDousedCauldron,
			X: float64(c[0]), Y: float64(c[1]), Z: float64(c[2])})
	}
	return events
}

func (m *Mob) witherRoseContact(w World, scan *contactScan, events []MobEvent) []MobEvent {
	livingWitherRoseContact(w, m.mobBox(), scan, m.InvulnerableTo, func(in effect.Instance) {
		if change, added := m.AddEffect(in); added {
			events = append(events, MobEvent{Mob: m, Kind: MobEffectChanged, EffectChange: change})
		}
	})
	return events
}

func (m *Mob) cropContact(w World, scan *contactScan, events []MobEvent) []MobEvent {
	if m.Type != TypeRavager || !w.MobGriefing() || !m.touches(w, scan, contactCrop) {
		return events
	}
	m.mobBox().insideCells(func(x, y, z int32) {
		if rules.IsTrampledCrop(w.BlockAt(x, y, z)) {
			events = append(events, MobEvent{Mob: m, Kind: MobBrokeBlock, X: float64(x), Y: float64(y), Z: float64(z)})
		}
	})
	return events
}

func (m *Mob) eyeblossomContact(w World, scan *contactScan, events []MobEvent) []MobEvent {
	if m.Type != TypeBee {
		return events
	}
	difficulty := w.Difficulty()
	_, hasPoison := m.effects.Get(mobEffectPoison)
	if hasPoison || difficulty == rules.DifficultyPeaceful || !m.touches(w, scan, contactEyeblossom) {
		return events
	}
	var in effect.Instance
	var ok bool
	m.mobBox().insideCells(func(x, y, z int32) {
		state := w.BlockAt(x, y, z)
		if !ok && registry.BlockOf(state) == registry.BlockOpenEyeblossom {
			in, ok = rules.EyeblossomPoison(difficulty, state, hasPoison)
		}
	})
	if !ok {
		return events
	}
	if change, added := m.AddEffect(in); added {
		events = append(events, MobEvent{Mob: m, Kind: MobEffectChanged, EffectChange: change})
	}
	return events
}

func (m *Mob) fireContact(w World, scan *contactScan, events []MobEvent) []MobEvent {
	if m.kind().fireImmune || !m.touches(w, scan, contactFire) {
		return events
	}
	fire := m.FireTicks
	livingFireContact(w, m.mobBox(), &fire, func(ticks int, x, y, z int32) {
		m.SetMetadataFireTicks(fire)
		m.IgniteForTicksBy(ticks, CombustSource{HasBlock: true, X: x, Y: y, Z: z})
		fire = m.FireTicks
	}, func(amount float64, typ registry.DamageType) {
		m.SetMetadataFireTicks(fire)
		events = m.burnBite(amount, typ, events)
		fire = m.FireTicks
	})
	m.SetMetadataFireTicks(fire)
	return events
}

func (m *Mob) SteppingCarefully() bool { return m.Crouching }

func (m *Mob) stepOnBlock(w World, events []MobEvent) []MobEvent {
	if !m.OnGround {
		return events
	}
	x, y, z, state := rules.OnPosCell(w, m.X, m.Y, m.Z, m.BbWidth()/2)
	livingHotFloorContact(state, m.SteppingCarefully(), m.enchPieces, func(amount float64, typ registry.DamageType) {
		events = m.burnBite(amount, typ, events)
	})
	kind := MobSteppedOnSculk
	switch b := registry.BlockOf(state); {
	case b == registry.BlockSculkSensor || b == registry.BlockCalibratedSculkSensor:
		if m.Type == TypeWarden {
			return events
		}
	case rules.IsRedstoneOre(state) && !registry.StateLit(state):
		if m.SteppingCarefully() {
			return events
		}
		kind = MobSteppedOnRedstoneOre
	default:
		return events
	}
	return append(events, MobEvent{Mob: m, Kind: kind, X: float64(x), Y: float64(y), Z: float64(z)})
}

func (m *Mob) burnBite(amount float64, damageType registry.DamageType, events []MobEvent) []MobEvent {
	if hurt := m.plainHurt(amount, damageType, false); hurt.BodyHurt {
		m.noteLastDamage(damageType)
		if !hurt.Softened {
			events = append(events, MobEvent{Mob: m, Kind: MobBurned, DamageType: damageType})
		}
	}
	return events
}

func (m *Mob) cactusContact(w World, scan *contactScan, events []MobEvent) []MobEvent {
	livingCactusContact(w, m.mobBox(), scan, func(amount float64, typ registry.DamageType) {
		events = m.burnBite(amount, typ, events)
	})
	return events
}

func (m *Mob) berryBushContact(w World, scan *contactScan, seated bool, dx, dz float64, events []MobEvent) []MobEvent {
	if seated || m.Type == TypeFox || m.Type == TypeBee {
		return events
	}
	livingBerryBushContact(w, m.mobBox(), scan, dx, dz, func(amount float64, typ registry.DamageType) {
		events = m.burnBite(amount, typ, events)
	})
	return events
}

func (m *Mob) fireStep(events []MobEvent) []MobEvent {
	if m.FireTicks == 0 {
		return events
	}
	fire := m.FireTicks
	livingFireTick(&fire, m.kind().fireImmune, m.InLava(), func(amount float64, typ registry.DamageType) {
		events = m.burnBite(amount, typ, events)
		fire = m.FireTicks
	})
	m.SetMetadataFireTicks(fire)
	return events
}

func (m *Mob) douseStep(w World, events []MobEvent) []MobEvent {
	if m.FireTicks <= 0 || (!m.InWater() && !m.inRain(w)) {
		return events
	}
	m.SetMetadataFireTicks(0)
	return append(events, MobEvent{Mob: m, Kind: MobExtinguished})
}

func (m *Mob) wallStep(w World, events []MobEvent) []MobEvent {
	if m.Type == TypeVex {
		return events
	}
	if !rules.EyesInWall(w, m.X, m.Y, m.Z, m.BbWidth(), m.EyeHeight()) {
		return events
	}
	if hurt := m.plainHurt(1, rules.DamageTypeInWall, false); hurt.BodyHurt {
		m.noteLastDamage(rules.DamageTypeInWall)
		if !hurt.Softened {
			events = append(events, MobEvent{Mob: m, Kind: MobBurned, DamageType: rules.DamageTypeInWall})
		}
	}
	return events
}

func (m *Mob) voidStep(w World, events []MobEvent) []MobEvent {
	if m.Y >= float64(w.MinY()-64) {
		return events
	}
	return m.burnBite(rules.VoidDamage, rules.DamageTypeOutOfWorld, events)
}

func (m *Mob) Tick(w World, players []Player) []MobEvent {
	return m.tick(w, players, nil)
}

func (m *Mob) tick(w World, players []Player, others []*Mob) []MobEvent {
	return m.tickInto(nil, new(tickView), w, players, others)
}

func (m *Mob) tickInto(out []MobEvent, tick *tickView, w World, players []Player, others []*Mob) []MobEvent {
	if m.Dead {
		return m.deathStep(out, w, players, others)
	}
	m.learnHurtRefs(players, others)
	if m.discarded {
		m.gone = true
		return append(out, MobEvent{Mob: m, Kind: MobVanished})
	}
	if m.gone {
		return out
	}
	if m.Health <= 0 && m.Type != TypeEnderDragon {
		return m.deathStep(out, w, players, others)
	}
	if !m.ticked {
		m.ticked = true
		m.applyLoadedScale(w)
	}
	if m.RidesVehicle {
		m.VX, m.VY, m.VZ = 0, 0, 0
	}

	if m.Type == TypeSulfurCube {
		m.sulfurStep()
	}
	if m.Type == TypeZombieVillager && m.cureStep(w) && m.mayConvert(TypeVillager) {
		return m.converted(out, TypeVillager)
	}

	if !m.NoAI {
		into := m.freezeConversionStep()
		if into == NoMobType {
			into = m.hoglinConversionStep(w)
		}
		if into != NoMobType && m.mayConvert(into) {
			return m.converted(out, into)
		}
	}

	if m.dragon != nil {
		return m.dragonTick(w, players, others, out)
	}
	m.Age++
	startX, startY, startZ := m.X, m.Y, m.Z
	if m.motion.set {
		m.motion.speed = [3]float64{m.X - m.motion.last[0], m.Y - m.motion.last[1], m.Z - m.motion.last[2]}
	}
	m.motion.last, m.motion.set = [3]float64{m.X, m.Y, m.Z}, true
	out = m.forcedAgeStep(out)
	grewUp := false
	if ageableAnimal(m.Type) || m.Type == TypeVillager || m.Type == TypeSulfurCube {
		switch {
		case m.BabyAge < 0 && !m.AgeLocked && m.Type != TypeSkeletonHorse && m.Type != TypeZombieHorse:
			oldWidth, oldHeight := m.BbWidth(), m.BbHeight()
			m.SetMetadataBabyAge(m.BabyAge + 1)
			if m.BabyAge == 0 {
				m.ageBoundaryReached()
				m.refreshDimensions(w, oldWidth, oldHeight)
				m.syncFlyingGoals()
				grewUp = true
			}
		case m.BabyAge > 0:
			m.SetMetadataBabyAge(m.BabyAge - 1)
		}
		if m.BabyAge != 0 {
			m.InLove = 0
		}
		if m.InLove > 0 {
			m.InLove--
		}
	}
	out = m.ageLockStep(out)
	if m.playerMemoryTicks > 0 {
		m.playerMemoryTicks--
	}
	events := out
	*tick = tickView{w: w, players: players, others: others, push: m.push, prey: m.prey, preyKnown: m.preyKnown, villagers: m.villagers, villagersKnown: m.villagersKnown, stands: m.stands, corpses: m.corpses, events: tick.events[:0]}
	scan := &tick.contacts
	if grewUp && m.Type == TypeTurtle {
		events = append(events, MobEvent{Mob: m, Kind: MobGrewUp})
	}
	events, diedInBaseTick := m.baseTick(w, scan, players, events)
	if into := m.waterConversionStep(); into != NoMobType && m.mayConvert(into) {
		return m.converted(events, into)
	}
	if m.Type == TypeTadpole && m.tadpoleAgeStep() && m.mayConvert(TypeFrog) {
		return append(events, MobEvent{Mob: m, Kind: MobConverted, Into: TypeFrog})
	}
	switch m.Type {
	case TypeWitch:
		events = m.witchStep(w, players, others, events)
	case TypeWanderingTrader:
		events = m.traderUseStep(events)
	}

	m.walk.speed = 0
	m.jump = false
	if m.Type == TypeChicken && !m.IsBaby() && !m.ChickenJockey {
		m.EggTimer--
		if m.EggTimer <= 0 {
			events = append(events, MobEvent{Mob: m, Kind: MobLaidEgg})
			m.EggTimer = eggIntervalMin + m.Rand.Intn(eggIntervalMax-eggIntervalMin+1)
		}
	}
	if m.Type == TypeTurtle && m.LayingEgg && m.layEggCounter >= 1 && m.layEggCounter%5 == 0 {
		if at := m.cell(); isSandAt(w, at.X, at.Y-1, at.Z) {
			events = append(events, MobEvent{Mob: m, Kind: MobDugSand, X: float64(at.X), Y: float64(at.Y - 1), Z: float64(at.Z)},
				MobEvent{Mob: m, Kind: MobEntityAction})
		}
	}
	if m.Type == TypeCreeper || m.Type == TypeSulfurCube {
		var exploded bool
		events, exploded = m.fuseStep(w, events)
		if exploded {
			return events
		}
	}

	if IsEquine(m.Type) {
		m.horseStep(w)
	}
	if m.Type == TypeFox {
		events = m.foxStep(w, events)
	}
	wardenHeld := m.Type == TypeWarden && m.wardenStep(tick)
	if m.isPiglin() && !m.NoAI {
		if into := m.piglinStep(tick); into != NoMobType {
			return m.converted(append(events, tick.events...), into)
		}
	}
	if m.HasAnger() {
		m.angerStep(tick)
	}
	if m.Type == TypeZombifiedPiglin {
		m.piglinAlertStep(tick)
	}
	if m.hoglinKind() {
		m.hoglinStep(tick)
	}
	if m.IsBlaze() {
		m.blazeStep(tick)
	}
	if m.IsWither() {
		m.witherStep(tick)
		tick.events = append(tick.events, MobEvent{Mob: m, Kind: MobWitherBar})
	}
	if m.IsCreaking() {
		m.creakingStep(tick)
	}
	if m.Type == TypePolarBear && m.polar.warn > 0 {
		m.polar.warn--
	}
	if m.OfferFlowerTicks > 0 {
		m.OfferFlowerTicks--
	}
	m.animalAIStep(tick)
	if IsNautilus(m.Type) {
		m.nautilusStep(tick)
	}
	if IsCamel(m.Type) {
		m.camelStep(tick)
	}
	m.zeroSmallVelocity()
	seated := m.RidesVehicle
	steered := (IsEquine(m.Type) || m.Type == TypeStrider || m.Type == TypeHappyGhast || IsNautilus(m.Type)) && m.Steered()
	if steered {
		m.VX, m.VY, m.VZ = 0, 0, 0
	}
	m.noAIStep(tick)
	if wardenHeld && !m.NoAI && !seated {
		m.stopSeeking()
		events = m.step(w, scan, events)
	}
	if !m.NoAI && !steered && !wardenHeld {
		m.brainStep(tick)
		lookHeld := false
		if !m.goalsStandAside() {
			lookHeld = m.ai.run(m, tick)
		}
		if m.Type == TypeHappyGhast {
			m.happyGhastHomeStep()
		}
		if m.Type == TypeBreeze {
			m.breezeStep(tick)
		}
		m.felineStance()
		if m.isPiglin() || m.hoglinKind() {
			m.SetMetadataAggressive(m.TargetID != 0)
		}
		if m.Type == TypeEvoker || m.Type == TypeIllusioner {
			m.evokerStep()
		}
		rearing := IsEquine(m.Type) && (m.Horse.Standing > 0 || m.Horse.Eating) || m.ravagerImmobile() || m.camelRefusesToMove() || m.ArmadilloScared() || m.Type == TypePanda && !m.pandaCanAct()
		if !seated {
			if !rearing {
				m.moveControl(w)
				if m.Type == TypeRabbit {
					m.rabbitMoveStep(tick)
				}
			}
			if m.Type == TypeDrowned {
				m.drownedMoveStep(tick)
			}
			if m.isCube() && m.cubeMoveStep() && m.Size > 0 {
				tick.events = append(tick.events, MobEvent{Mob: m, Kind: MobJumped, Pitch: m.cubeSoundPitch(m.Rand)})
			}
		}
		m.lookControlTick(lookHeld)
		if !seated {
			if m.walksByStep() {
				fromX, fromY, fromZ := m.X, m.Y, m.Z
				events = m.step(w, scan, events)
				events = m.stepSoundStep(w, m.X-fromX, m.Y-fromY, m.Z-fromZ, events)
			} else if m.is(TypeSquid) {
				tick.events = m.squidMoveStep(tick)
			} else if m.IsFish() {
				tick.events = append(tick.events, m.fishMoveStep(tick)...)
			} else if m.IsGuardian() {
				events = append(events, m.guardianMoveStep(tick)...)
			} else if m.Type == TypeVex {
				m.vexMoveStep(tick)
			} else if m.Type == TypeParrot {
				events = m.parrotMoveStep(tick, events)
			} else if m.kind().flying {
				m.flyMoveStep(tick)
			} else if m.Type == TypeBat {
				tick.events = append(tick.events, m.batMoveStep(tick)...)
			} else if m.Type == TypePhantom {
				tick.events = append(tick.events, m.phantomMoveStep(tick)...)
			}
			if m.Type == TypeRabbit {
				m.rabbitAfterStep(tick)
			}
			for _, p := range m.cubeTouches(w, players) {
				pitch := (m.Rand.Float32()-m.Rand.Float32())*0.2 + 1
				tick.events = append(tick.events, MobEvent{Mob: m, Kind: MobAttackedPlayer, Damage: m.cubeAttackDamage(), Player: p, Touch: true, Pitch: pitch})
			}
		} else {
			m.seatedTravel()
		}
	}
	if m.IsShulker() {
		m.shulkerStep(tick)
		seated = m.RidesVehicle
	}
	tick.events = m.dolphinStep(w, tick.events)
	tick.events = m.flapStep(w, seated, startX, startY, startZ, tick.events)
	if m.Type == TypeSulfurCube && !seated {
		tick.events = m.sulfurTouches(players, tick.events)
	}
	if !seated && m.isCube() {
		if m.OnGround && !m.cube.wasOnGround {
			pitch := ((m.Rand.Float32()-m.Rand.Float32())*0.2 + 1) / 0.8
			tick.events = append(tick.events, MobEvent{Mob: m, Kind: MobSquished, Pitch: pitch})
		}
		m.cube.wasOnGround = m.OnGround
	}
	events = m.berryBushContact(w, scan, seated, m.X-startX, m.Z-startZ, events)
	events = m.bubbleColumnContact(w, scan, startX, startY, startZ, events)
	events = m.pushStep(w, players, others, events)
	m.bodyRotationStep(startX, startZ)
	if !seated {
		if m.is(TypeSpider) {
			m.SetMetadataClimbing(m.horizontalCollision)
		}
	}

	m.idleStep(w)
	if m.Type == TypeHappyGhast {
		m.happyGhastStep(w, players)
	}
	if m.Type == TypeStrider {
		m.floatStrider(w)
	}
	if (m.Type == TypeStrider || m.Type == TypePig) && m.Horse.Controlled() {
		m.itemSteeringBoostStep()
	}
	if m.kind().burnsInDaylight {
		tick.events = m.burnStep(w, scan, tick.events)
	}
	tick.events = m.ownGolemStep(w, tick.events)
	tick.events = m.golemCrackStep(tick.events)
	if m.Type == TypeWolf {
		tick.events = m.wolfWetStep(w, tick.events)
		tick.events = m.wolfArmorStep(tick.events)
	}
	tick.events = m.ambientStep(w, players, tick.events)
	if m.despawnStep(w, players) || m.traderDespawnStep() {
		m.gone = true
		return append(append(out, tick.events...), MobEvent{Mob: m, Kind: MobVanished})
	}
	events = append(events, tick.events...)

	if m.Type == TypeVex {
		m.SetMetadataNoGravity(true)
	}
	return m.reportDeath(events, w, players, others, !diedInBaseTick)
}

func (m *Mob) deathStep(events []MobEvent, w World, players []Player, others []*Mob) []MobEvent {
	m.TickTimers()
	if !m.Dead {
		m.Dead, m.deathTold = true, true
		return append(events, MobEvent{Mob: m, Kind: MobDying})
	}
	if m.deathTold {
		return events
	}
	events = m.queuedStep(m.reinforcementStep(w, events))
	return m.reportDeath(events, w, players, others, false)
}

func (m *Mob) reportDeath(events []MobEvent, w World, players []Player, others []*Mob, afterTick bool) []MobEvent {
	if !m.Dead || m.deathTold {
		return events
	}
	m.deathTold = true
	if m.Type == TypeVillager {
		m.tellWitnesses(w, players, others)
	}
	events = m.deathLeashDrop(append(events, MobEvent{Mob: m, Kind: MobDied, AfterTickDeath: afterTick}))
	return m.golemCrackStep(events)
}

func (m *Mob) converted(events []MobEvent, into MobType) []MobEvent {
	m.gone = true
	return append(events, MobEvent{Mob: m, Kind: MobConverted, Into: into})
}

func (m *Mob) ambientStep(w World, players []Player, events []MobEvent) []MobEvent {
	if !m.Alive() || m.kind().sounds.Ambient == registry.SoundNone || m.PlayingDead() {
		return events
	}
	if m.moanStep() && !m.Silent && (!m.isPiglin() || m.piglinIdle()) {
		moan := MobEvent{Mob: m, Kind: MobMoaned}
		if m.Type == TypeFox {
			m.foxScreech(w, players, &moan)
		}
		events = append(events, moan)
	}
	return events
}

func (m *Mob) moanStep() bool {
	roll := m.Rand.Intn(ambientDie)
	fired := roll < m.ambientTimer
	m.ambientTimer++
	if !fired {
		return false
	}
	m.ambientTimer = -m.ambientSoundInterval()
	if m.Type == TypeBat && m.Resting && m.Rand.Intn(4) != 0 {
		return false
	}
	return true
}

func (m *Mob) ambientSoundInterval() int {
	i := m.kind().ambientInterval
	if i <= 0 {
		i = mobAmbientInterval
	}
	if m.Type == TypeHappyGhast && (m.Horse.Rider != uuid.Nil || len(m.Passengers) > 0 || len(m.Horse.ExtraRiderIDs) > 0) {
		i *= 6
	}
	return i
}

func (m *Mob) resetAmbientSoundTime() { m.ambientTimer = -m.ambientSoundInterval() }

func (m *Mob) TradeUpdatedVoice(valid bool) (event registry.Sound, ok bool) {
	if m.ambientTimer <= -m.ambientSoundInterval()+20 {
		return registry.SoundNone, false
	}
	m.resetAmbientSoundTime()
	sounds := merchantVoices[m.Type]
	if valid {
		return sounds.yes, true
	}
	return sounds.no, true
}

var merchantVoices = [registry.EntityTypeCount]struct{ yes, no registry.Sound }{
	TypeVillager:        {registry.SoundEntityVillagerYes, registry.SoundEntityVillagerNo},
	TypeWanderingTrader: {registry.SoundEntityWanderingTraderYes, registry.SoundEntityWanderingTraderNo},
}

func (m *Mob) TradeNotified() { m.resetAmbientSoundTime() }

func (m *Mob) VoicePitch() float32 {
	if m.is(TypeHappyGhast) {
		return 1.0
	}
	pitch := (m.Rand.Float32()-m.Rand.Float32())*0.2 + 1.0
	if m.IsBaby() {
		pitch += 0.5
		if m.Type == TypeZombieVillager {
			pitch += 0.5
		}
	}
	if m.Type == TypeBat {
		pitch *= 0.95
	}
	return pitch
}

func (m *Mob) AmbientVoice() (event registry.Sound, volume, pitch float32) {
	if m.Type == TypeParrot {
		return m.parrotAmbient(), m.SoundVolume(), m.VoicePitch()
	}
	if m.Type == TypeWolf {
		return m.wolfAmbient(), m.SoundVolume(), m.VoicePitch()
	}
	if m.Type == TypeCat {
		return m.catAmbient(), m.SoundVolume(), m.VoicePitch()
	}
	if m.Type == TypeVillager {
		if m.Sleeping {
			return registry.SoundNone, 0, 0
		}
		if m.Trading {
			return registry.SoundEntityVillagerTrade, m.SoundVolume(), m.VoicePitch()
		}
	}
	if m.Type == TypeWanderingTrader && m.Trading {
		return registry.SoundEntityWanderingTraderTrade, m.SoundVolume(), m.VoicePitch()
	}
	if m.Type == TypeAllay && m.AllayHolding() {
		return registry.SoundEntityAllayAmbientWithItem, m.SoundVolume(), m.VoicePitch()
	}
	if m.Type == TypeSkeletonHorse && m.EyeInWater() {
		return registry.SoundEntitySkeletonHorseAmbientWater, m.SoundVolume(), m.VoicePitch()
	}
	return m.Sounds().Ambient, m.SoundVolume(), m.VoicePitch()
}

const (
	ambientDie         = 1000
	mobAmbientInterval = 80
)

func (m *Mob) noAIStep(t *tickView) {
	switch m.Type {
	case TypeRavager:
		m.ravagerStep(t)
	case TypeVillager:
		m.villagerGossipStep(t)
	case TypeGlowSquid:
		m.glowSquidStep()
	case TypeVex:
		m.vexLifeStep(t)
	case TypeBee:
		m.beeAIStep(t)
	case TypeAllay:
		m.allayCooldownStep()
	}
}

func (m *Mob) animalAIStep(t *tickView) {
	if m.Type == TypePanda {
		m.pandaTick(t)
	}
	if m.Type == TypeCat {
		m.catTick(t)
	}
	if m.NoAI {
		if m.Type == TypePufferfish && m.Alive() {
			t.events = m.pufferStings(t, t.events)
		}
		return
	}
	switch m.Type {
	case TypeBee:
		m.beeStep(t)
	case TypeArmadillo:
		m.armadilloStep(t)
	case TypeSniffer:
		m.snifferStep(t)
	case TypeParrot:
		m.parrotStep(t)
	case TypeAllay:
		m.allayStep(t)
	}
}

func (m *Mob) loseHealth(dmg float64) {
	if dmg <= 0 {
		return
	}
	m.startHurt(dmg)
	m.SetMetadataHealth(math.Max(0, m.Health-dmg))
	m.damagedEvent = true
}

func (m *Mob) TakeDamagedEvent() bool {
	d := m.damagedEvent
	m.damagedEvent = false
	return d
}

type TargetWhy struct {
	ID  int32
	Why TargetReasonKind
}

type TargetReasonKind uint8

const (
	TargetByHurt TargetReasonKind = iota + 1
	TargetByOwnerHurt
	TargetByOwnerAttack
	TargetByDefend
)

func (m *Mob) setTargetBy(id int32, why TargetReasonKind) {
	m.SetMetadataTargetID(id)
	m.TargetWhy = TargetWhy{ID: id, Why: why}
}
