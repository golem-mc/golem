package entity

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/registry"
)

type VillagerData struct {
	Type, Profession string
	Level            int
	Finalized        bool
}

var (
	villagerTypes = []string{
		"minecraft:desert", "minecraft:jungle", "minecraft:plains", "minecraft:savanna",
		"minecraft:snow", "minecraft:swamp", "minecraft:taiga",
	}
	villagerProfessions = []string{
		"minecraft:none", "minecraft:armorer", "minecraft:butcher", "minecraft:cartographer",
		"minecraft:cleric", "minecraft:farmer", "minecraft:fisherman", "minecraft:fletcher",
		"minecraft:leatherworker", "minecraft:librarian", "minecraft:mason", "minecraft:nitwit",
		"minecraft:shepherd", "minecraft:toolsmith", "minecraft:weaponsmith",
	}
)

var villagerTypeOfBiome = map[registry.Biome]string{
	registry.BiomeBadlands:               "minecraft:desert",
	registry.BiomeDesert:                 "minecraft:desert",
	registry.BiomeErodedBadlands:         "minecraft:desert",
	registry.BiomeWoodedBadlands:         "minecraft:desert",
	registry.BiomeBambooJungle:           "minecraft:jungle",
	registry.BiomeJungle:                 "minecraft:jungle",
	registry.BiomeSparseJungle:           "minecraft:jungle",
	registry.BiomeSavannaPlateau:         "minecraft:savanna",
	registry.BiomeSavanna:                "minecraft:savanna",
	registry.BiomeWindsweptSavanna:       "minecraft:savanna",
	registry.BiomeDeepFrozenOcean:        "minecraft:snow",
	registry.BiomeFrozenOcean:            "minecraft:snow",
	registry.BiomeFrozenRiver:            "minecraft:snow",
	registry.BiomeIceSpikes:              "minecraft:snow",
	registry.BiomeSnowyBeach:             "minecraft:snow",
	registry.BiomeSnowyTaiga:             "minecraft:snow",
	registry.BiomeSnowyPlains:            "minecraft:snow",
	registry.BiomeGrove:                  "minecraft:snow",
	registry.BiomeSnowySlopes:            "minecraft:snow",
	registry.BiomeFrozenPeaks:            "minecraft:snow",
	registry.BiomeJaggedPeaks:            "minecraft:snow",
	registry.BiomeSwamp:                  "minecraft:swamp",
	registry.BiomeMangroveSwamp:          "minecraft:swamp",
	registry.BiomeOldGrowthSpruceTaiga:   "minecraft:taiga",
	registry.BiomeOldGrowthPineTaiga:     "minecraft:taiga",
	registry.BiomeWindsweptGravellyHills: "minecraft:taiga",
	registry.BiomeWindsweptHills:         "minecraft:taiga",
	registry.BiomeTaiga:                  "minecraft:taiga",
	registry.BiomeWindsweptForest:        "minecraft:taiga",
}

func VillagerTypeByBiome(biome registry.Biome) string {
	if t, ok := villagerTypeOfBiome[biome]; ok {
		return t
	}
	return "minecraft:plains"
}

func newZombieVillagerData(rng *rand.Rand) VillagerData {
	return VillagerData{
		Type:       "minecraft:plains",
		Profession: villagerProfessions[rng.Intn(len(villagerProfessions))],
		Level:      1,
	}
}

func (v VillagerData) IDs() (typ, profession int32, ok bool) {
	typ, profession = -1, -1
	for i, name := range villagerTypes {
		if name == v.Type {
			typ = int32(i)
		}
	}
	for i, name := range villagerProfessions {
		if name == v.Profession {
			profession = int32(i)
		}
	}
	return typ, profession, typ >= 0 && profession >= 0
}

const (
	villagerWalkPace  = 0.5
	villagerPanicPace = 0.75
)

func villagerGoals(m *Mob) []goalEntry {
	walk := func(slot memSlot, act villagerActivity, close, far int32, giveUp int64) goalEntry {
		return goalEntry{&poiWalkGoal{m: m, slot: slot, act: act, pace: villagerWalkPace, close: close, far: far, giveUp: giveUp}, priorityPoiWalk, GoalMove, goalAlternateTicks}
	}
	m.vb.doors = newInteractWithDoor(m)
	return []goalEntry{
		newFloatGoal(m),
		{&villagerPanicGoal{m: m}, priorityPanic, GoalMove, goalEveryTick},
		{&tradingPlayerGoal{m: m}, priorityPanic, GoalMove | GoalLook, goalEveryTick},
		{&villagerRaidGoal{m: m}, priorityPanic, GoalMove, goalEveryTick},
		{&potentialJobGoal{m: m}, priorityPoiWalk, GoalMove, goalAlternateTicks},
		walk(slotJob, actWork, 9, 100, 1200),
		walk(slotMeeting, actMeet, 6, 100, 200),
		walk(slotHome, actRest, 1, 150, 1200),
		{&sleepInBedGoal{m: m}, prioritySleep, GoalMove | GoalLook | GoalJump, goalAlternateTicks},
		{&giveGiftGoal{m: m, timeLeft: reducedTickDelay(giftFirstDelay)}, prioritySleep, GoalMove | GoalLook, goalEveryTick},
		{&workAtPoiGoal{m: m}, priorityWork, GoalMove | GoalLook, goalAlternateTicks},
		{m.vb.doors, 5, 0, goalEveryTick},
		{&farmGoal{m: m, action: FarmHarvest}, priorityPoiStrol, GoalMove | GoalLook, goalEveryTick},
		{&farmGoal{m: m, action: FarmBonemeal}, priorityPoiStrol, GoalMove | GoalLook, goalEveryTick},
		{&farmlandStrollGoal{m: m}, priorityPoiStrol, GoalMove, goalAlternateTicks},
		{&poiStrollGoal{m: m, poi: villagerPoi(m, slotJob, actWork), pace: 0.4, reach: navReach, maxDist: 4, cooldown: 180}, priorityPoiStrol, GoalMove, goalAlternateTicks},
		{&poiStrollGoal{m: m, poi: villagerPoi(m, slotJob, actWork), pace: 0.4, reach: navReach, maxDist: 10, cooldown: 80, toPoi: true}, priorityPoiStrol, GoalMove, goalAlternateTicks},
		{&poiStrollGoal{m: m, poi: villagerPoi(m, slotMeeting, actMeet), pace: 0.4, reach: navReach, maxDist: 40, cooldown: 180}, priorityPoiStrol, GoalMove, goalAlternateTicks},
		{&kidPlayGoal{m: m}, priorityPoiStrol, GoalMove | GoalLook | GoalJump, goalEveryTick},
		{&villagerFetchGoal{m: m}, priorityPoiStrol, GoalMove | GoalLook, goalAlternateTicks},
		{&villagerBreedGoal{m: m}, priorityPoiStrol, GoalMove | GoalLook, goalEveryTick},
		{&villagerChatGoal{m: m}, priorityPoiStrol, GoalMove | GoalLook, goalEveryTick},
		{&showTradesGoal{m: m}, priorityPoiStrol, GoalLook, goalEveryTick},
		{&jumpOnBedGoal{m: m}, priorityPoiStrol, GoalMove | GoalJump, goalEveryTick},
		{&homeSearchGoal{m: m}, priorityPoiStrol, GoalMove, goalAlternateTicks},
		{&lookWalkGoal{m: m}, priorityPoiStrol, GoalMove, goalEveryTick},
		{&restWanderGoal{m: m}, priorityStroll, GoalMove, goalEveryTick},
		{&randomStroll{m: m, pace: villagerWalkPace, blocked: func() bool {
			return m.vb.activity != actIdle
		}, pick: func(t *tickView) (Waypoint, bool) { return m.villageBoundPos(t, 10, 7) }}, priorityStroll, GoalMove, goalAlternateTicks},
		{&villagerLookGoal{m: m}, priorityLookAt, 0, goalEveryTick},
		{&villagerLookSink{m: m}, priorityLookAt, GoalLook, goalEveryTick},
	}
}

var villagerLevelXp = [...]int32{0, 10, 70, 150, 250}

const (
	villagerLevelUpRegen    = 200
	villagerTradeOrbBase    = 3
	villagerLevelUpOrbBonus = 5
)

func (m *Mob) RewardTrade(xp int32, rewardExp bool) (orb int, levelled bool, regen []effect.Change) {
	if m.Type == TypeWanderingTrader && !rewardExp {
		return 0, false, nil
	}
	orb = villagerTradeOrbBase + m.Rand.Intn(4)
	if m.Type == TypeWanderingTrader {
		return orb, false, nil
	}
	m.VillagerXp += xp
	if level := m.Villager.Level; level >= 1 && level < len(villagerLevelXp) && m.VillagerXp >= villagerLevelXp[level] {
		m.SetMetadataVillagerLevel(m.Villager.Level + 1)
		levelled = true
		if change, added := m.AddEffect(effect.New(mobEffectRegeneration, villagerLevelUpRegen, 0, false, true, true)); added {
			regen = []effect.Change{change}
		}
		orb += villagerLevelUpOrbBonus
	}
	if !rewardExp {
		orb = 0
	}
	return orb, levelled, regen
}
