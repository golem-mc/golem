package entity

import (
	"math"
	"math/rand"
	"slices"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

type SpawnWorld interface {
	World

	BlockLightAt(x, y, z int32) uint8

	IsThundering() bool

	Biome(x, y, z int32) registry.Biome
	NoiseBiome(x, y, z int32) registry.Biome

	SurfaceHeight(x, z int32) int32

	HasCeiling() bool

	MonsterSpawnLight() (blockLimit, lightMin, lightMax int)

	MinY() int32

	Height() int32

	ChunkLoadedAt(x, z int32) bool

	SpawnPoint() (x, y, z int32, guarded bool)

	SkyDarken() int

	SeedValue() int64

	MoonPhase() int

	SeaLevel() int32

	DimensionName() string
}

type ChunkPos struct {
	X, Z int32
}

type SpawnPlayer struct {
	EntityID      int32
	X, Y, Z       float64
	Spectator     bool
	Width, Height float64
	Dead          bool
}

type SpawnCounts struct {
	Global    int
	PerPlayer map[int32]int
}

type SpawnRequest struct {
	Type       MobType
	X, Y, Z    float64
	Yaw        float32
	Group      *SpawnGroup
	Persistent bool
	Region     Dice
}

const (
	spawnMagicNumber        = 17 * 17
	spawnMinDistanceSq      = 576.0
	waterAmbientDespawnDist = 64
	monsterDespawnDistanceI = 128
	spawnClusterSize        = 4
)

func SpawnableBelow(state uint16, t MobType) bool {
	if _, _, ok := registry.BlockStateName(state); !ok {
		return false
	}
	b := registry.BlockOf(state)
	if b == registry.BlockWater || b == registry.BlockLava {
		return false
	}
	if valid, overridden := validSpawnOverride(b, t); overridden {
		return valid
	}
	if !registry.FaceSturdy(state, 1, registry.SupportFull) {
		return false
	}
	return registry.LightEmission(state) < 14
}

func validSpawnOverride(b registry.Block, t MobType) (valid, overridden bool) {
	switch b {
	case registry.BlockBedrock, registry.BlockGlass, registry.BlockTintedGlass, registry.BlockBarrier,
		registry.BlockMovingPiston, registry.BlockChorusFlower, registry.BlockScaffolding:
		return false, true
	case registry.BlockSoulSand, registry.BlockCarvedPumpkin, registry.BlockJackOLantern,
		registry.BlockRedstoneLamp, registry.BlockMud:
		return true, true
	case registry.BlockIce, registry.BlockFrostedIce:
		return t == registry.EntityTypePolarBear, true
	case registry.BlockMagmaBlock:
		return kindOf(t).fireImmune, true
	}
	switch {
	case leavesNamedBlocks[b]:
		return t == TypeOcelot || t == TypeParrot, true
	case spawnRefusedBlocks[b]:
		return false, true
	}
	return false, false
}

var leavesNamedBlocks = registry.BlocksInGroup(registry.GroupLeaves)

var spawnRefusedBlocks = registry.BlocksOf(func(b registry.Block) bool {
	return b.InGroup(registry.GroupStainedGlass) || b.InGroup(registry.GroupTrapdoor) ||
		b.InGroup(registry.GroupGrateVariant) || b == registry.BlockCopperGrate
})

var batsSpawnableOn = registry.BlockTagOf("minecraft:bats_spawnable_on")

func emptySpawnBlock(t MobType, state uint16) bool {
	return emptySpawnCell(t, state, true)
}

func emptySpawnCell(t MobType, state uint16, fluid bool) bool {
	if int(state) >= registry.StateCount {
		return true
	}
	if registry.CollisionShapeFull(state) || registry.IsRedstoneSignalSourceState(state) ||
		fluid && blocklogic.FluidOf(state).Kind != blocklogic.FluidNone {
		return false
	}
	return !registry.BlockOf(state).IsPreventMobSpawningInside() && !spawnBlockDangerous(t, state)
}

var defaultSpawnImmuneTag = registry.BlockTagOf("minecraft:default_immune_to")

var spawnImmuneTags = func() [registry.EntityTypeCount]registry.BlockTagID {
	var tags [registry.EntityTypeCount]registry.BlockTagID
	for i := range tags {
		tags[i] = defaultSpawnImmuneTag
	}
	tags[TypeFox] = registry.BlockTagOf("minecraft:fox_immune_to")
	tags[TypePolarBear] = registry.BlockTagOf("minecraft:polar_bear_immune_to")
	tags[TypeSnowGolem] = registry.BlockTagOf("minecraft:snow_golem_immune_to")
	tags[TypeStray] = registry.BlockTagOf("minecraft:stray_immune_to")
	tags[TypeWitherSkeleton] = registry.BlockTagOf("minecraft:wither_skeleton_immune_to")
	return tags
}()

func spawnBlockDangerous(t MobType, state uint16) bool {
	b := registry.BlockOf(state)
	burning := registry.IsBurningBlock(state)
	switch b {
	case registry.BlockWitherRose, registry.BlockSweetBerryBush, registry.BlockCactus, registry.BlockPowderSnow:
	default:
		if !burning {
			return false
		}
	}
	tag := defaultSpawnImmuneTag
	if uint32(t) < uint32(len(spawnImmuneTags)) {
		tag = spawnImmuneTags[t]
	}
	if b.InTag(tag) {
		return false
	}
	return !burning || !kindOf(t).fireImmune
}

func originalSpawnPositionOk(w SpawnWorld, t MobType, x, y, z int32) bool {
	if t == TypeStrider {
		return rules.IsLava(w.BlockAt(x, y, z))
	}
	return unrestrictedPlacement(t) || spawnPositionOk(w, t, x, y, z)
}

func unrestrictedPlacement(t MobType) bool {
	return t == TypeFox || t == TypePanda
}

func spawnPositionOk(w SpawnWorld, t MobType, x, y, z int32) bool {
	if !w.InBorder(x, z) {
		return false
	}
	if !SpawnableBelow(w.BlockAt(x, y-1, z), t) {
		return false
	}
	return emptySpawnBlock(t, w.BlockAt(x, y, z)) && emptySpawnBlock(t, w.BlockAt(x, y+1, z))
}

func RaidSpawnSpotOk(below, at, above uint16) bool {
	return SpawnableBelow(below, TypeRavager) && emptySpawnBlock(TypeRavager, at) && emptySpawnBlock(TypeRavager, above) ||
		registry.BlockOf(below) == registry.BlockSnow && world.IsAirState(at)
}

func skyDarkenForSpawn(w SpawnWorld) int {
	if w.IsThundering() {
		return 10
	}
	return w.SkyDarken()
}

func isDarkEnoughToSpawn(w SpawnWorld, x, y, z int32, rng Dice) bool {
	if int32(w.SkyLightAt(x, y, z)) > rng.NextIntN(32) {
		return false
	}
	blockLimit, lightMin, lightMax := w.MonsterSpawnLight()
	if blockLimit < 15 && int(w.BlockLightAt(x, y, z)) > blockLimit {
		return false
	}
	bright := int(w.SkyLightAt(x, y, z)) - skyDarkenForSpawn(w)
	if b := int(w.BlockLightAt(x, y, z)); b > bright {
		bright = b
	}
	if lightMin < lightMax {
		return int32(bright) <= int32(lightMin)+rng.NextIntN(int32(lightMax-lightMin+1))
	}
	return bright <= lightMin
}

const slimeChunkSalt = 987234911

var surfaceSlimeBiomes = [registry.BiomeCount]bool{
	registry.BiomeSwamp:         true,
	registry.BiomeMangroveSwamp: true,
}

func isSurfaceSlimeBiome(b registry.Biome) bool {
	return b >= 0 && b < registry.BiomeCount && surfaceSlimeBiomes[b]
}

var surfaceSlimeChance = [8]float32{0.5, 0.375, 0.25, 0.125, 0, 0.125, 0.25, 0.375}

type legacyRandom struct{ seed int64 }

func newLegacyRandom(seed int64) *legacyRandom {
	return &legacyRandom{seed: (seed ^ 0x5DEECE66D) & (1<<48 - 1)}
}

func (r *legacyRandom) next(bits uint) int32 {
	r.seed = (r.seed*0x5DEECE66D + 0xB) & (1<<48 - 1)
	return int32(uint64(r.seed) >> (48 - bits))
}

func (r *legacyRandom) nextFloat() float32 { return float32(r.next(24)) / (1 << 24) }

func (r *legacyRandom) nextInt(n int32) int32 { return r.next(31) % n }

func seedSlimeChunk(cx, cz int32, seed int64) *legacyRandom {
	stirred := seed +
		int64(cx*cx*4987142) +
		int64(cx*5947611) +
		int64(cz*cz)*4392871 +
		int64(cz*389711)
	return newLegacyRandom(stirred ^ slimeChunkSalt)
}

func slimeSpawnRules(w SpawnWorld, rng Dice, x, y, z int32) bool {
	if isSurfaceSlimeBiome(w.Biome(x, y, z)) && y > 50 && y < 70 {
		if rng.NextFloat() < surfaceSlimeChance[w.MoonPhase()] &&
			int32(w.MaxLocalRawLightAt(x, y, z)) <= rng.NextIntN(8) {
			return SpawnableBelow(w.BlockAt(x, y-1, z), registry.EntityTypeSlime)
		}
	}
	isSlimeChunk := seedSlimeChunk(x>>4, z>>4, w.SeedValue()).nextInt(10) == 0
	return rng.NextIntN(10) == 0 && isSlimeChunk && y < 40 && SpawnableBelow(w.BlockAt(x, y-1, z), registry.EntityTypeSlime)
}

func boxCollidesBlocks(w SpawnWorld, t MobType, x, y, z float64) bool {
	k := kindOf(t)
	width, height := k.width, k.height
	if k.spawnScale > 0 {
		width, height = width*k.spawnScale, height*k.spawnScale
	}
	minX := int32(math.Floor(x - width/2))
	maxX := int32(math.Floor(x + width/2))
	minY := int32(math.Floor(y))
	maxY := int32(math.Floor(y + height))
	minZ := int32(math.Floor(z - width/2))
	maxZ := int32(math.Floor(z + width/2))
	for cx := minX; cx <= maxX; cx++ {
		for cy := minY; cy <= maxY; cy++ {
			for cz := minZ; cz <= maxZ; cz++ {
				if blockExtent(w.BlockAt(cx, cy, cz)) > 0 {
					return true
				}
			}
		}
	}
	return false
}

func boxInLiquid(w SpawnWorld, t MobType, x, y, z float64) bool {
	k := kindOf(t)
	minX := int32(math.Floor(x - k.width/2))
	maxX := int32(math.Floor(x + k.width/2))
	minY := int32(math.Floor(y))
	maxY := int32(math.Floor(y + k.height))
	minZ := int32(math.Floor(z - k.width/2))
	maxZ := int32(math.Floor(z + k.width/2))
	for cx := minX; cx <= maxX; cx++ {
		for cy := minY; cy <= maxY; cy++ {
			for cz := minZ; cz <= maxZ; cz++ {
				if state := w.BlockAt(cx, cy, cz); world.HoldsFluid(state) {
					return true
				}
			}
		}
	}
	return false
}

type SpawnBody struct {
	MinX, MinY, MinZ float64
	MaxX, MaxY, MaxZ float64
}

func boxOverlapsBody(bodies []SpawnBody, box SpawnBody) bool {
	for i := range bodies {
		if bodies[i].overlaps(&box) {
			return true
		}
	}
	return false
}

func (b *SpawnBody) overlaps(box *SpawnBody) bool {
	return b.MinX < box.MaxX && b.MaxX > box.MinX &&
		b.MinY < box.MaxY && b.MaxY > box.MinY &&
		b.MinZ < box.MaxZ && b.MaxZ > box.MinZ
}

func (b SpawnBody) aabb() AABB {
	return NewAABB(b.MinX, b.MinY, b.MinZ, b.MaxX, b.MaxY, b.MaxZ)
}

type SpawnBodies struct {
	Build func(dst []SpawnBody) []SpawnBody
	list  []SpawnBody
	grid  BoxGrid
	built bool
}

func NewSpawnBodies(bodies []SpawnBody) *SpawnBodies {
	b := &SpawnBodies{}
	b.Reset(func(dst []SpawnBody) []SpawnBody { return append(dst, bodies...) })
	return b
}

func (b *SpawnBodies) Reset(build func(dst []SpawnBody) []SpawnBody) {
	b.Build, b.built = build, false
	b.list = b.list[:0]
}

func (b *SpawnBodies) ensure() {
	if b.built {
		return
	}
	b.built = true
	if b.Build != nil {
		b.list = b.Build(b.list[:0])
	}
	b.grid.Reset()
	for i := range b.list {
		b.grid.Add(int32(i), b.list[i].aabb())
	}
}

func (b *SpawnBodies) Overlaps(box SpawnBody) bool {
	if b == nil {
		return false
	}
	b.ensure()
	return b.grid.First(box.aabb(), func(i int32) bool { return b.list[i].overlaps(&box) }) >= 0
}

func (b *SpawnBodies) Add(box SpawnBody) {
	b.ensure()
	b.grid.Add(int32(len(b.list)), box.aabb())
	b.list = append(b.list, box)
}

func spawnBox(t MobType, x, y, z float64) SpawnBody {
	k := kindOf(t)
	return SpawnBody{
		MinX: x - k.width/2, MinY: y, MinZ: z - k.width/2,
		MaxX: x + k.width/2, MaxY: y + k.height, MaxZ: z + k.width/2,
	}
}

var axolotlGround = registry.BlockTagOf("minecraft:axolotls_spawnable_on")

type SpawnCategory = registry.MobCategory

const (
	CategoryMonster          = registry.MobCategoryMonster
	CategoryCreature         = registry.MobCategoryCreature
	CategoryWaterCreature    = registry.MobCategoryWaterCreature
	CategoryUndergroundWater = registry.MobCategoryUndergroundWaterCreature
	CategoryAmbient          = registry.MobCategoryAmbient
	CategoryWaterAmbient     = registry.MobCategoryWaterAmbient
	CategoryAxolotls         = registry.MobCategoryAxolotls

	SpawnCategoryCount = int(registry.MobCategoryCount)
)

func spawnListsOf(c SpawnCategory) *[registry.BiomeCount][]spawnData {
	switch c {
	case CategoryMonster:
		return &biomeMonsterSpawns
	case CategoryCreature:
		return &biomeCreatureSpawns
	case CategoryWaterCreature:
		return &biomeWaterSpawns
	case CategoryUndergroundWater:
		return &biomeUndergroundWaterSpawns
	case CategoryAmbient:
		return &biomeAmbientSpawns
	case CategoryWaterAmbient:
		return &biomeWaterAmbientSpawns
	case CategoryAxolotls:
		return &biomeAxolotlSpawns
	}
	return nil
}

type spawnData struct {
	mob                MobType
	weight             int
	minCount, maxCount int
}

type spawnCost struct {
	mob    MobType
	charge float64
	budget float64
}

func spawnCostAt(biome registry.Biome, t MobType) (spawnCost, bool) {
	return currentBiomeSpawns().costAt(biome, t)
}

func HasSpawnCost(t MobType) bool {
	return t >= 0 && t < registry.EntityTypeCount && currentBiomeSpawns().spawnCostTypes[t]
}

func SpawnChargeOf(biome registry.Biome, t MobType) (float64, bool) {
	c, ok := spawnCostAt(biome, t)
	return c.charge, ok
}

type SpawnPotential []spawnCharge

type spawnCharge struct {
	x, y, z int32
	charge  float64
}

func (p *SpawnPotential) Add(x, y, z int32, charge float64) {
	if charge != 0 {
		*p = append(*p, spawnCharge{x, y, z, charge})
	}
}

func (p SpawnPotential) EnergyChange(x, y, z int32, charge float64) float64 {
	if charge == 0 {
		return 0
	}
	var sum float64
	for _, c := range p {
		dx, dy, dz := float64(x-c.x), float64(y-c.y), float64(z-c.z)
		d := dx*dx + dy*dy + dz*dz
		if d == 0 {
			return math.Inf(1)
		}
		sum += c.charge / math.Sqrt(d)
	}
	return charge * sum
}

func pickSpawnData(w SpawnWorld, rng *rand.Rand, x, y, z int32, category SpawnCategory) *spawnData {
	biome := w.Biome(x, y, z)
	if category == CategoryWaterAmbient && biome.InTag(registry.BiomeTagIDReduceWaterAmbientSpawns) && rng.Float32() < 0.98 {
		return nil
	}
	return pickFromList(spawnListAt(w, x, y, z, category, biome), GoDice{rng})
}

var fortressEnemies = []spawnData{
	{TypeBlaze, 10, 2, 3},
	{TypeZombifiedPiglin, 5, 4, 4},
	{TypeWitherSkeleton, 8, 5, 5},
	{TypeSkeleton, 2, 5, 5},
	{TypeMagmaCube, 3, 4, 4},
}

type fortressWorld interface {
	FortressAt(x, y, z int32) (inBounds, inPiece bool)
}

func spawnListAt(w SpawnWorld, x, y, z int32, category SpawnCategory, biome registry.Biome) []spawnData {
	c := naturalSpawnContext{w: w}
	return c.listAt(x, y, z, category, biome).entries
}

func spawnListFor(category SpawnCategory, biome registry.Biome) []spawnData {
	if biome < 0 || biome >= registry.BiomeCount {
		return nil
	}
	return currentBiomeSpawns().lists[category][biome].entries
}

func canSpawnMobAt(w SpawnWorld, x, y, z int32, category SpawnCategory, data *spawnData) bool {
	return slices.Contains(spawnListAt(w, x, y, z, category, w.Biome(x, y, z)), *data)
}

func pickFromList(list []spawnData, rng Dice) *spawnData {
	total := 0
	for i := range list {
		total += list[i].weight
	}
	if total <= 0 {
		return nil
	}
	roll := int(rng.NextIntN(int32(total)))
	for i := range list {
		roll -= list[i].weight
		if roll < 0 {
			return &list[i]
		}
	}
	return nil
}

func MonsterKind(t MobType) bool { return kindOf(t).hostile }

func babyDropsLoot(t MobType) bool {
	switch t {
	case TypeHoglin, TypeZombieHorse, TypeZombieNautilus, TypeSulfurCube, TypeCamelHusk:
		return false
	}
	return MonsterKind(t)
}

func Enemy(t MobType) bool { return kindOf(t).enemy(t) }

func FallKindOf(t MobType) rules.FallKind {
	if MonsterClassKind(t) {
		return rules.FallHostile
	}
	return rules.FallGeneric
}

func (k *kind) enemy(t MobType) bool {
	return k.hostile && t != TypeZombieHorse && t != TypeZombieNautilus && t != TypeSulfurCube && t != TypeCamelHusk
}

func GoneInPeaceful(t MobType) bool { return kindOf(t).goneInPeaceful() }

func (k *kind) goneInPeaceful() bool { return k.hostile && !k.livesInPeaceful }

func MonsterClassKind(t MobType) bool { return kindOf(t).monsterClass(t) }

func (k *kind) monsterClass(t MobType) bool {
	switch t {
	case TypeSlime, TypeMagmaCube, TypePhantom, TypeGhast, TypeShulker, TypeHoglin:
		return false
	}
	return k.enemy(t)
}

func CreatureKind(t MobType) bool {
	k := lookupKind(t)
	return k != nil && !k.hostile && !k.water && !k.ambient && !golemKind(t) && t != TypeVillager && t != TypeNautilus && !AxolotlKind(t)
}

func WaterCreatureKind(t MobType) bool {
	return t == TypeSquid || t == TypeNautilus || t == TypeDolphin
}

func AxolotlKind(t MobType) bool { return t == TypeAxolotl }

func UndergroundWaterKind(t MobType) bool { return t == TypeGlowSquid }

func WaterAmbientKind(t MobType) bool { return FishKind(t) }

func AmbientKind(t MobType) bool { return kindOf(t).ambient }

func SpawnCategoryOf(t MobType) (SpawnCategory, bool) {
	c := t.Category()
	return c, c != registry.MobCategoryMisc
}

func KnownMobKind(t MobType) bool {
	return lookupKind(t) != nil
}

func SpawnableKind(t MobType) bool {
	return lookupKind(t) != nil
}

func nearestSpawnPlayer(players []SpawnPlayer, x, y, z float64) *SpawnPlayer {
	var nearest *SpawnPlayer
	best := math.MaxFloat64
	for i := range players {
		p := &players[i]
		if p.Spectator {
			continue
		}
		if d := Dist2(x, y, z, p.X, p.Y, p.Z); d < best {
			best = d
			nearest = p
		}
	}
	return nearest
}

func (p *SpawnPlayer) CloseForSpawning(pos ChunkPos) bool {
	if p.Spectator {
		return false
	}
	dx, dz := float64(pos.X*16+8)-p.X, float64(pos.Z*16+8)-p.Z
	return dx*dx+dz*dz < 128*128
}

const creatureSpawnProbability float32 = 0.1

var biomeCreatureProbabilities = [registry.BiomeCount]float32{
	registry.BiomeBadlands:       0.03,
	registry.BiomeErodedBadlands: 0.03,
	registry.BiomeWoodedBadlands: 0.04,
	registry.BiomeSnowyPlains:    0.07,
	registry.BiomeIceSpikes:      0.07,
}

func SpawnOriginalMobs(w SpawnWorld, spawn, region Dice, pos ChunkPos, sink func(SpawnRequest)) {
	w = undarkenedWorld{w}
	xo, zo := pos.X*16, pos.Z*16
	table := currentBiomeSpawns()
	top := w.MinY() + w.Height() - 1
	biome := w.Biome(xo, top, zo)
	chance := creatureSpawnProbability
	if noise := w.NoiseBiome(xo, top, zo); noise >= 0 && noise < registry.BiomeCount {
		chance = table.creatureProbabilities[noise]
	}
	var list []spawnData
	if biome >= 0 && biome < registry.BiomeCount {
		list = table.lists[CategoryCreature][biome].entries
	}
	if len(list) == 0 {
		return
	}
	for spawn.NextFloat() < chance {
		data := pickFromList(list, spawn)
		count := data.minCount
		if data.maxCount != data.minCount {
			count += int(spawn.NextIntN(int32(data.maxCount - data.minCount + 1)))
		}
		known := KnownMobKind(data.mob)
		group := NewSpawnGroup(region)
		x0 := xo + spawn.NextIntN(16)
		z0 := zo + spawn.NextIntN(16)
		x, z := x0, z0
		for range count {
			placed := false
			for attempts := 0; !placed && attempts < 4; attempts++ {
				if y, ok := groundStandY(w, data.mob, x, z); known && ok && originalSpawnPositionOk(w, data.mob, x, y, z) {
					fx, fz := clampedStand(data.mob, x, z, pos)
					if boxCollidesBlocks(w, data.mob, fx, float64(y), fz) ||
						!spawnRulesAt(w, region, data.mob, fx, float64(y), fz, CategoryCreature, false) {
						continue
					}
					// Roll yaw before checking obstruction so rejected spawns still spend the draw.
					yaw := spawn.NextFloat() * 360
					if validPositionAt(w, data.mob, fx, float64(y), fz, 0, nil) {
						sink(SpawnRequest{
							Type:   data.mob,
							X:      fx,
							Y:      float64(y),
							Z:      fz,
							Yaw:    yaw,
							Group:  group,
							Region: region,
						})
						placed = true
					}
				}
				x += spawn.NextIntN(5) - spawn.NextIntN(5) //nolint:staticcheck // SA4000: two rolls of one die, vanilla's own walk
				z += spawn.NextIntN(5) - spawn.NextIntN(5) //nolint:staticcheck // SA4000: two rolls of one die, vanilla's own walk
				for x < xo || x >= xo+16 || z < zo || z >= zo+16 {
					x = x0 + spawn.NextIntN(5) - spawn.NextIntN(5) //nolint:staticcheck // SA4000: two rolls of one die, vanilla's own walk
					z = z0 + spawn.NextIntN(5) - spawn.NextIntN(5) //nolint:staticcheck // SA4000: two rolls of one die, vanilla's own walk
				}
			}
		}
	}
}

func OriginalMobs(w SpawnWorld, seed int64, pos ChunkPos, nextID func() int32, difficulty func(x, z float64) rules.LocalDifficulty) []*Mob {
	var herd []*Mob
	cs := ChunkSeed(seed, pos)
	spawn, region := originalMobDice(seed, pos, w.HasCeiling())
	SpawnOriginalMobs(w, spawn, region, pos, func(r SpawnRequest) {
		m := NewMob(r.Type, nextID(), r.X, r.Y, r.Z, cs^int64(len(herd)+1))
		if m.Type == TypeStrider {
			m.MonsterJockeysDisabled = !w.BoolRule(world.RuleSpawnMobs) || !w.BoolRule(world.RuleSpawnMonsters)
		}
		m.Yaw = r.Yaw
		bx, by, bz := rules.BlockOf(r.X), rules.BlockOf(r.Y), rules.BlockOf(r.Z)
		local := difficulty(r.X, r.Z)
		ctx := rules.SpawnContext{
			Biome:          w.Biome(bx, by, bz),
			MoonBrightness: local.Moon,
			InStructure:    StructurePredicate(w, bx, by, bz),
		}
		m.FinalizeSpawnAt(r.Region, ctx, r.Group, local)
		herd = append(herd, m)
	})
	return herd
}

func originalMobDice(seed int64, pos ChunkPos, legacy bool) (spawn *levelgen.LegacyRandomSource, region levelgen.RandomSource) {
	spawn = levelgen.NewLegacyRandom(0)
	spawn.SetDecorationSeed(seed, pos.X*16, pos.Z*16)
	named := levelgen.NewXoroshiroNamedRandom
	if legacy {
		named = levelgen.NewLegacyNamedRandom
	}
	region = named(seed, "minecraft:worldgen_region_random").At(pos.X*16, 0, pos.Z*16)
	return spawn, region
}

func ChunkSeed(seed int64, pos ChunkPos) int64 {
	return seed + int64(pos.X)*341873128712 + int64(pos.Z)*132897987541
}

func groundStandY(w SpawnWorld, t MobType, x, z int32) (int32, bool) {
	var y int32
	if t == TypeParrot || t == TypeOcelot {
		y = w.MotionBlockingHeight(x, z) + 1
	} else {
		y = w.NoLeavesHeight(x, z) + 1
	}
	if w.HasCeiling() {
		for {
			y--
			if rules.IsAir(w.BlockAt(x, y, z)) {
				break
			}
		}
		for {
			y--
			if !rules.IsAir(w.BlockAt(x, y, z)) || y <= w.MinY() {
				break
			}
		}
		return y, true
	}
	if y <= w.MinY() {
		return 0, false
	}
	return y, true
}

func clampedStand(t MobType, x, z int32, pos ChunkPos) (fx, fz float64) {
	width := float64(float32(kindOf(t).width))
	xo, zo := float64(pos.X*16), float64(pos.Z*16)
	return min(max(float64(x), xo+width), xo+16-width),
		min(max(float64(z), zo+width), zo+16-width)
}

type SpawnPass struct {
	Counts   *SpawnCounts
	max      int
	category SpawnCategory
}

func NewSpawnPass(c SpawnCategory, counts *SpawnCounts, limit int) SpawnPass {
	if limit < 0 {
		limit = c.Max()
	}
	return SpawnPass{counts, limit, c}
}

func SpawnNaturally(w SpawnWorld, rng *rand.Rand, chunks []ChunkPos, players []SpawnPlayer,
	bodies *SpawnBodies, potential *SpawnPotential, passes []SpawnPass, spawnableChunkCount int, ticking func(ChunkPos) bool, sink func(SpawnRequest)) {
	if bodies == nil {
		bodies = &SpawnBodies{}
	}
	open := make([]SpawnPass, 0, len(passes))
	for _, p := range passes {
		if p.Counts.Global < spawnableChunkCount*p.max/spawnMagicNumber {
			open = append(open, p)
		}
	}
	if len(open) == 0 {
		return
	}
	spawn := readSpawnPoint(w)
	rng.Shuffle(len(chunks), func(i, j int) { chunks[i], chunks[j] = chunks[j], chunks[i] })
	c := naturalSpawnContext{w: w, ticking: ticking}
	concrete, _ := w.(*world.World)
	var held world.SpawnChunk
	for _, pos := range chunks {
		c.playersPrepared, c.query = false, false
		c.referencesRead = false
		acquired := false
		for _, p := range open {
			if c.localCapOpen(players, pos, p.Counts, p.max) {
				if concrete != nil && !acquired {
					acquired = true
					var ok bool
					held, ok = concrete.HoldSpawnChunk(world.ChunkPos{X: pos.X, Z: pos.Z})
					if ok {
						c.chunk = &held
						c.w = c.chunk
					}
				}
				c.spawnCategoryForChunk(spawn, rng, pos, players, bodies, potential, p.Counts, p.category, sink)
			}
		}
		if c.chunk != nil {
			c.chunk.Close()
			c.chunk = nil
		}
		c.w = w
	}
}

func localCapOpen(players []SpawnPlayer, pos ChunkPos, counts *SpawnCounts, categoryMax int) bool {
	for i := range players {
		if p := &players[i]; p.CloseForSpawning(pos) && counts.PerPlayer[p.EntityID] < categoryMax {
			return true
		}
	}
	return false
}

func spawnCategoryForChunk(w SpawnWorld, spawn spawnPoint, rng *rand.Rand, pos ChunkPos,
	players []SpawnPlayer, bodies *SpawnBodies, potential *SpawnPotential, counts *SpawnCounts, category SpawnCategory, sink func(SpawnRequest)) {
	c := naturalSpawnContext{w: w}
	c.spawnCategoryForChunk(spawn, rng, pos, players, bodies, potential, counts, category, sink)
}

func (c *naturalSpawnContext) spawnCategoryForChunk(spawn spawnPoint, rng *rand.Rand, pos ChunkPos,
	players []SpawnPlayer, bodies *SpawnBodies, potential *SpawnPotential, counts *SpawnCounts, category SpawnCategory, sink func(SpawnRequest)) {
	w := c.w
	bx := pos.X*16 + (rng.Int31() & 15)
	bz := pos.Z*16 + (rng.Int31() & 15)
	var minY, surface int32
	if c.chunk != nil && c.chunk.InOrigin(bx, bz) {
		minY = c.chunk.MinY()
		surface = c.chunk.OriginSurfaceHeight(bx&15, bz&15)
	} else {
		minY = w.MinY()
		surface = w.SurfaceHeight(bx, bz)
	}
	span := surface + 2 - minY
	if span <= 0 {
		return
	}
	y := minY + rng.Int31n(span)
	if y < minY+1 {
		return
	}
	if c.chunk != nil {
		if c.chunk.InitialSpawnBlocked(bx, y, bz) {
			return
		}
	} else if conductorAt(w, bx, y, bz) {
		return
	}
	if c.chunk != nil && !c.playersPrepared {
		c.playersPrepared = true
		c.preparePlayers(pos, players)
	}
	c.spawnCategoryForPosition(spawn, rng, pos, int32(y), bx, bz, players, bodies, potential, counts, category, sink)
}

func spawnCategoryForPosition(w SpawnWorld, spawn spawnPoint, rng *rand.Rand, pos ChunkPos, y int32, bx, bz int32,
	players []SpawnPlayer, bodies *SpawnBodies, potential *SpawnPotential, counts *SpawnCounts, category SpawnCategory, sink func(SpawnRequest)) {
	c := naturalSpawnContext{w: w}
	c.spawnCategoryForPosition(spawn, rng, pos, y, bx, bz, players, bodies, potential, counts, category, sink)
}

func (c *naturalSpawnContext) spawnCategoryForPosition(spawn spawnPoint, rng *rand.Rand, pos ChunkPos, y int32, bx, bz int32,
	players []SpawnPlayer, bodies *SpawnBodies, potential *SpawnPotential, counts *SpawnCounts, category SpawnCategory, sink func(SpawnRequest)) {
	w := c.w
	spawned := 0
	for range 3 {
		var group *SpawnGroup
		x0, z0 := bx, bz
		var data *spawnData
		var selected *spawnList
		var kind selectedSpawnKind
		discarded := false
		steps := int(math.Ceil(float64(rng.Float32()) * 4.0))
		for step := 0; step < steps; step++ {
			x0 += spawnWalkDie(rng) - spawnWalkDie(rng) //nolint:staticcheck // SA4000: two rolls of one die, as vanilla's is
			z0 += spawnWalkDie(rng) - spawnWalkDie(rng) //nolint:staticcheck // SA4000: two rolls of one die, as vanilla's is
			if discarded {
				continue
			}
			if c.chunk != nil {
				c.chunk.ResetSpawnStep()
			}
			dist, exists := c.playerDistance(players, float64(x0)+0.5, float64(y), float64(z0)+0.5)
			if !exists {
				continue
			}
			if !rightDistanceToPlayerAndSpawnPoint(w, c.ticking, pos, spawn, x0, y, z0, dist) {
				continue
			}
			initial := data == nil
			var biome registry.Biome
			if initial {
				biome = c.spawnBiome(category, x0, y, z0)
				if category == CategoryWaterAmbient && biome.InTag(registry.BiomeTagIDReduceWaterAmbientSpawns) && rng.Float32() < 0.98 {
					break
				}
				selected = c.listAt(x0, y, z0, category, biome)
				data = selected.pick(rng)
				if data == nil {
					break
				}
				steps = data.minCount + rng.Intn(1+data.maxCount-data.minCount)
				kind = selectedKind(data.mob)
				if c.query && (!kind.known || !kind.far && dist > kind.distanceSq && c.packOutOfRange(players, float64(x0)+0.5, float64(y), float64(z0)+0.5, steps-step-1, kind.distanceSq)) {
					discarded = true
					continue
				}
			}
			if !kind.known {
				continue
			}
			if !kind.far && dist > kind.distanceSq {
				continue
			}
			if !spawnTerrainPossible(w, data.mob, x0, y, z0, category) {
				continue
			}
			if !initial {
				biome = c.spawnBiome(category, x0, y, z0)
				list := c.listAt(x0, y, z0, category, biome)
				if list != selected && !slices.Contains(list.entries, *data) {
					continue
				}
			}
			if !spawnPlacementClear(w, GoDice{rng}, data.mob, float64(x0)+0.5, float64(y), float64(z0)+0.5, category) {
				continue
			}
			cost, costed := c.spawns().costAt(biome, data.mob)
			if costed && potential.EnergyChange(x0, y, z0, cost.charge) > cost.budget {
				continue
			}
			if !validPositionWithDespawn(w, data.mob, float64(x0)+0.5, float64(y), float64(z0)+0.5, dist, kind.distanceSq, bodies) {
				continue
			}
			if group == nil {
				group = NewNaturalSpawnGroup(GoDice{rng})
			}
			sink(SpawnRequest{
				Type:  data.mob,
				X:     float64(x0) + 0.5,
				Y:     float64(y),
				Z:     float64(z0) + 0.5,
				Yaw:   rng.Float32() * 360,
				Group: group,
			})
			if c.chunk != nil {
				c.chunk.ResetSpawnStep()
			}
			kind = selectedKind(data.mob)
			if c.query && !kind.known {
				discarded = true
			}
			if costed {
				potential.Add(x0, y, z0, cost.charge)
			}
			bodies.Add(spawnBox(data.mob, float64(x0)+0.5, float64(y), float64(z0)+0.5))
			counts.Global++
			if counts.PerPlayer == nil {
				counts.PerPlayer = make(map[int32]int)
			}
			landed := ChunkPos{X: x0 >> 4, Z: z0 >> 4}
			if c.query && landed == c.origin {
				for _, i := range c.closePlayers {
					counts.PerPlayer[players[i].EntityID]++
				}
			} else {
				for i := range players {
					if p := &players[i]; p.CloseForSpawning(landed) {
						counts.PerPlayer[p.EntityID]++
					}
				}
			}
			spawned++
			if spawned >= maxSpawnClusterSize(data.mob) {
				return
			}
			if data.mob == TypeTropicalFish && group.tropicalSolitary {
				break
			}
		}
	}
}

type spawnPoint struct {
	x, y, z int32
	guarded bool
}

func readSpawnPoint(w SpawnWorld) spawnPoint {
	x, y, z, guarded := w.SpawnPoint()
	return spawnPoint{x, y, z, guarded}
}

func rightDistanceToPlayerAndSpawnPoint(w SpawnWorld, ticking func(ChunkPos) bool, origin ChunkPos, spawn spawnPoint, x, y, z int32, distToPlayerSq float64) bool {
	if distToPlayerSq <= spawnMinDistanceSq {
		return false
	}
	if spawn.guarded {
		dx := float64(spawn.x) + 0.5 - (float64(x) + 0.5)
		dy := float64(spawn.y) + 0.5 - float64(y)
		dz := float64(spawn.z) + 0.5 - (float64(z) + 0.5)
		if dx*dx+dy*dy+dz*dz < spawnMinDistanceSq {
			return false
		}
	}
	if !w.ChunkLoadedAt(x, z) {
		return false
	}
	if land := (ChunkPos{X: x >> 4, Z: z >> 4}); ticking != nil && land != origin && !ticking(land) {
		return false
	}
	if s, ok := w.(*world.SpawnChunk); ok {
		return s.ChunkInBorder(world.ChunkPos{X: x >> 4, Z: z >> 4})
	}
	return chunkInBorder(w, x>>4, z>>4)
}

func chunkInBorder(w World, cx, cz int32) bool {
	return w.InBorder(cx*16, cz*16) && w.InBorder(cx*16+15, cz*16+15)
}

func ChunkInBorder(w World, pos ChunkPos) bool { return chunkInBorder(w, pos.X, pos.Z) }

func validSpawnPositionForType(w SpawnWorld, rng *rand.Rand, t MobType, x, y, z int32, distToPlayerSq float64, category SpawnCategory) bool {
	return validSpawnPositionAt(w, GoDice{rng}, t, float64(x)+0.5, float64(y), float64(z)+0.5, distToPlayerSq, category)
}

func validSpawnPositionAt(w SpawnWorld, rng Dice, t MobType, x, y, z float64, distToPlayerSq float64, category SpawnCategory) bool {
	if far := despawnDistanceOf(t); !canSpawnFarFromPlayer(t) && distToPlayerSq > far*far {
		return false
	}
	return spawnPlacementClear(w, rng, t, x, y, z, category)
}

func spawnPlacementClear(w SpawnWorld, rng Dice, t MobType, x, y, z float64, category SpawnCategory) bool {
	return spawnRulesAt(w, rng, t, x, y, z, category, true) && !boxCollidesBlocks(w, t, x, y, z)
}

func spawnRulesAt(w SpawnWorld, rng Dice, t MobType, x, y, z float64, category SpawnCategory, onGround bool) bool {
	bx, by, bz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	if t == TypeGuardian {
		if !rules.IsWater(w.BlockAt(bx, by, bz)) || conductorAt(w, bx, by+1, bz) {
			return false
		}
		return (rng.NextIntN(20) == 0 || !seesSkyBelowWater(w, bx, by, bz)) &&
			w.Difficulty() != rules.DifficultyPeaceful && rules.IsWater(w.BlockAt(bx, by-1, bz))
	}
	if t == TypeDrowned {
		return drownedSpawnOk(w, rng, bx, by, bz)
	}
	if t == TypeDolphin {
		return dolphinSpawnOk(w, bx, by, bz)
	}
	if IsNautilus(t) {
		return nautilusSpawnOk(w, bx, by, bz)
	}
	if t == TypeStrider {
		return striderSpawnOk(w, bx, by, bz)
	}
	if t == TypeOcelot {
		return (!onGround || spawnPositionOk(w, t, bx, by, bz)) && ocelotSpawnOk(w, rng, bx, by, bz)
	}
	switch category {
	case CategoryCreature:
		if onGround && !unrestrictedPlacement(t) && !spawnPositionOk(w, t, bx, by, bz) {
			return false
		}
		if t == TypeTurtle {
			if !turtleSpawnOk(w, bx, by, bz) {
				return false
			}
		} else if !creatureGroundSpawnOk(w, t, bx, by, bz) {
			return false
		}
	case CategoryAxolotls:
		if !rules.IsWater(w.BlockAt(bx, by, bz)) ||
			conductorAt(w, bx, by+1, bz) ||
			!registry.BlockOf(w.BlockAt(bx, by-1, bz)).InTag(axolotlGround) {
			return false
		}
	case CategoryWaterCreature, CategoryUndergroundWater, CategoryWaterAmbient:
		if t == TypeTropicalFish {
			if !tropicalFishSpawnPositionOK(w, bx, by, bz) {
				return false
			}
		} else if !squidSpawnPositionOk(w, category, bx, by, bz) {
			return false
		}
	case CategoryAmbient:
		if !spawnPositionOk(w, t, bx, by, bz) || !batSpawnOk(w, rng, bx, by, bz) {
			return false
		}
	default:
		if !spawnPositionOk(w, t, bx, by, bz) {
			return false
		}
		if w.Difficulty() == rules.DifficultyPeaceful && t != TypePiglin && t != TypeHoglin {
			return false
		}
		if t == TypePiglin || t == TypeHoglin {
			if registry.BlockOf(w.BlockAt(bx, by-1, bz)) == registry.BlockNetherWartBlock {
				return false
			}
		} else if t == registry.EntityTypeSlime {
			if !slimeSpawnRules(w, rng, bx, by, bz) {
				return false
			}
		} else if t == TypeGhast {
			if rng.NextIntN(20) != 0 {
				return false
			}
		} else if t == TypePillager {
			if w.BlockLightAt(bx, by, bz) > 8 {
				return false
			}
		} else if t == TypeBlaze {
		} else if t == TypeZombifiedPiglin {
			if registry.BlockOf(w.BlockAt(bx, by-1, bz)) == registry.BlockNetherWartBlock {
				return false
			}
		} else if t != TypeMagmaCube && t != TypeSilverfish && t != TypeSulfurCube && !isDarkEnoughToSpawn(w, bx, by, bz, rng) {
			return false
		}
		if !seesSkyForSpawn(w, t, bx, by, bz) {
			return false
		}
	}
	return true
}

func creatureGroundSpawnOk(w SpawnWorld, t MobType, x, y, z int32) bool {
	ground := registry.BlockGrassBlock
	if t == TypeMooshroom {
		ground = registry.BlockMycelium
	}
	if t == TypePolarBear && w.Biome(x, y, z).InTag(registry.BiomeTagIDPolarBearsSpawnOnAlternateBlocks) {
		if registry.BlockOf(w.BlockAt(x, y-1, z)) != registry.BlockIce {
			return false
		}
	} else if t == TypeGoat {
		if !registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(goatGround) {
			return false
		}
	} else if t == TypeRabbit {
		if !registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(rabbitGround) {
			return false
		}
	} else if t == TypeFox {
		if !registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(foxGround) {
			return false
		}
	} else if t == TypeArmadillo {
		if !registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(registry.TagIDArmadilloSpawnableOn) {
			return false
		}
	} else if t == TypeCamel {
		if !registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(registry.TagIDCamelsSpawnableOn) {
			return false
		}
	} else if t == TypeWolf {
		if !registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(wolfGround) {
			return false
		}
	} else if t == TypeFrog {
		if !registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(frogGround) {
			return false
		}
	} else if t == TypeParrot {
		if !registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(parrotGround) {
			return false
		}
	} else if registry.BlockOf(w.BlockAt(x, y-1, z)) != ground {
		return false
	}
	return rawBrightness(w, x, y, z) > 8
}

func batSpawnOk(w SpawnWorld, rng Dice, x, y, z int32) bool {
	if y >= w.SurfaceHeight(x, z)+1 {
		return false
	}
	if rng.NextIntN(2) == 0 {
		return false
	}
	if int32(w.MaxLocalRawLightAt(x, y, z)) > rng.NextIntN(4) {
		return false
	}
	return registry.BlockOf(w.BlockAt(x, y-1, z)).InTag(batsSpawnableOn)
}

func seesSkyForSpawn(w SpawnWorld, t MobType, x, y, z int32) bool {
	switch t {
	case TypeHusk, TypeParched, TypeCamelHusk:
		return w.SkyLightAt(x, y, z) >= 15
	case TypeStray:
		for registry.BlockOf(w.BlockAt(x, y+1, z)) == registry.BlockPowderSnow {
			y++
		}
		return w.SkyLightAt(x, y, z) >= 15
	}
	return true
}

func validPositionForMob(w SpawnWorld, t MobType, x, y, z int32, distToPlayerSq float64, bodies *SpawnBodies) bool {
	return validPositionAt(w, t, float64(x)+0.5, float64(y), float64(z)+0.5, distToPlayerSq, bodies)
}

type undarkenedWorld struct{ SpawnWorld }

func (u undarkenedWorld) MaxLocalRawLightAt(x, y, z int32) uint8 {
	return max(u.SkyLightAt(x, y, z), u.BlockLightAt(x, y, z))
}

func validPositionAt(w SpawnWorld, t MobType, x, y, z float64, distToPlayerSq float64, bodies *SpawnBodies) bool {
	far := despawnDistanceOf(t)
	return validPositionWithDespawn(w, t, x, y, z, distToPlayerSq, far*far, bodies)
}

func validPositionWithDespawn(w SpawnWorld, t MobType, x, y, z, distToPlayerSq, farSq float64, bodies *SpawnBodies) bool {
	if pathfinderMobSpawn(t) && (&Mob{Type: t}).walkTargetValue(w, Waypoint{int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))}) < 0 {
		return false
	}
	if distToPlayerSq > farSq && freshRemovesWhenFarAway(t) {
		return false
	}
	if !leavesLiquidOut(t) && boxInLiquid(w, t, x, y, z) {
		return false
	}
	if bodies.Overlaps(spawnBox(t, x, y, z)) {
		return false
	}
	return true
}

func pathfinderMobSpawn(t MobType) bool {
	switch t {
	case TypeSlime, TypeMagmaCube, TypePhantom, TypeGhast, TypeBat:
		return false
	}
	return true
}

func leavesLiquidOut(t MobType) bool {
	return t == TypeZombieNautilus || t == TypeGuardian || t == TypeElderGuardian || t == TypeDrowned || t == TypeStrider || AxolotlKind(t) || WaterCreatureKind(t) || UndergroundWaterKind(t) || WaterAmbientKind(t)
}

func maxSpawnClusterSize(t MobType) int {
	if IsEquine(t) {
		return 6
	}
	switch t {
	case TypeGhast:
		return 1
	case TypePillager:
		return 1
	case TypeWolf:
		return 8
	case TypeCod, TypeTropicalFish, TypePufferfish:
		return 8
	case TypeSalmon:
		return 5
	}
	return spawnClusterSize
}

func canSpawnFarFromPlayer(t MobType) bool {
	if t == TypePillager || t == TypeShulker {
		return true
	}
	c, ok := SpawnCategoryOf(t)
	return !ok || c == CategoryCreature
}

func freshRemovesWhenFarAway(t MobType) bool {
	return (&Mob{Type: t}).removeWhenFarAway()
}

func despawnDistanceOf(t MobType) float64 {
	if WaterAmbientKind(t) {
		return waterAmbientDespawnDist
	}
	return monsterDespawnDistanceI
}
