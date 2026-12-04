package entity

import "github.com/golem-mc/golem/registry"

type tracking struct {
	rangeChunks    int
	updateInterval int
}

var mobTracking = [registry.EntityTypeCount]tracking{
	TypeEnderDragon:    {rangeChunks: 10, updateInterval: 3},
	TypeCow:            {rangeChunks: 10, updateInterval: 3},
	TypeMooshroom:      {rangeChunks: 10, updateInterval: 3},
	TypePig:            {rangeChunks: 10, updateInterval: 3},
	TypeSheep:          {rangeChunks: 10, updateInterval: 3},
	TypeChicken:        {rangeChunks: 10, updateInterval: 3},
	TypeTurtle:         {rangeChunks: 10, updateInterval: 3},
	TypeHappyGhast:     {rangeChunks: 10, updateInterval: 3},
	TypeBat:            {rangeChunks: 5, updateInterval: 3},
	TypeHorse:          {rangeChunks: 10, updateInterval: 3},
	TypeDonkey:         {rangeChunks: 10, updateInterval: 3},
	TypeMule:           {rangeChunks: 8, updateInterval: 3},
	TypeLlama:          {rangeChunks: 10, updateInterval: 3},
	TypeTraderLlama:    {rangeChunks: 10, updateInterval: 3},
	TypeSkeletonHorse:  {rangeChunks: 10, updateInterval: 3},
	TypeZombieHorse:    {rangeChunks: 10, updateInterval: 3},
	TypeZombie:         {rangeChunks: 8, updateInterval: 3},
	TypeSpider:         {rangeChunks: 8, updateInterval: 3},
	TypeCreeper:        {rangeChunks: 8, updateInterval: 3},
	TypeEnderman:       {rangeChunks: 8, updateInterval: 3},
	TypeWitch:          {rangeChunks: 8, updateInterval: 3},
	TypeSkeleton:       {rangeChunks: 8, updateInterval: 3},
	TypeHusk:           {rangeChunks: 8, updateInterval: 3},
	TypeStray:          {rangeChunks: 8, updateInterval: 3},
	TypeBogged:         {rangeChunks: 8, updateInterval: 3},
	TypeParched:        {rangeChunks: 8, updateInterval: 3},
	TypeWitherSkeleton: {rangeChunks: 8, updateInterval: 3},
	TypeCaveSpider:     {rangeChunks: 8, updateInterval: 3},
	TypeDrowned:        {rangeChunks: 8, updateInterval: 3},
	TypeVillager:       {rangeChunks: 10, updateInterval: 3},
	TypeZombieVillager: {rangeChunks: 8, updateInterval: 3},
	TypeSlime:          {rangeChunks: 10, updateInterval: 3},
	TypeMagmaCube:      {rangeChunks: 8, updateInterval: 3},
	TypePhantom:        {rangeChunks: 8, updateInterval: 3},
	TypeEndermite:      {rangeChunks: 8, updateInterval: 3},
	TypeSilverfish:     {rangeChunks: 8, updateInterval: 3},
	TypeRabbit:         {rangeChunks: 8, updateInterval: 3},
	TypeFox:            {rangeChunks: 8, updateInterval: 3},

	TypePolarBear: {rangeChunks: 10, updateInterval: 3},

	TypeZombifiedPiglin: {rangeChunks: 8, updateInterval: 3},
	TypeCat:             {rangeChunks: 8, updateInterval: 3},
	TypeOcelot:          {rangeChunks: 10, updateInterval: 3},
	TypeWanderingTrader: {rangeChunks: 10, updateInterval: 3},
	TypeGoat:            {rangeChunks: 10, updateInterval: 3},
	TypeWolf:            {rangeChunks: 10, updateInterval: 3},
	TypeIronGolem:       {rangeChunks: 10, updateInterval: 3},
	TypeGlowSquid:       {rangeChunks: 10, updateInterval: 3},
	TypeSquid:           {rangeChunks: 8, updateInterval: 3},
	TypeSnowGolem:       {rangeChunks: 8, updateInterval: 3},
}

const (
	defaultTrackingRange    = 5
	defaultUpdateInterval   = 3
	itemTrackingRangeChunks = 6
	itemUpdateIntervalTicks = 20
)

const (
	TNTTrackingRange  = 10
	TNTUpdateInterval = 10
)

const (
	FireworkTrackingRange  = 4
	FireworkUpdateInterval = 10
)

func MobTrackingRange(t MobType) int {
	if uint32(t) < uint32(len(mobTracking)) && mobTracking[t].updateInterval != 0 {
		k := mobTracking[t]
		return k.rangeChunks
	}
	return defaultTrackingRange
}

func MobUpdateInterval(t MobType) int {
	if uint32(t) < uint32(len(mobTracking)) && mobTracking[t].updateInterval != 0 {
		k := mobTracking[t]
		return k.updateInterval
	}
	return defaultUpdateInterval
}

func SpectatableType(name string) bool {
	return name != "minecraft:marker"
}

const ItemTrackingRange = itemTrackingRangeChunks

const ItemUpdateInterval = itemUpdateIntervalTicks

const (
	PlayerTrackingRange  = 32
	PlayerUpdateInterval = 2
)

const (
	FallingBlockTrackingRange  = 10
	FallingBlockUpdateInterval = 20
)

const PaintingTrackingRange = 10

const (
	ArmorStandTrackingRange = 10
	ArmorStandInterval      = 3
)

const ItemFrameTrackingRange = 10
