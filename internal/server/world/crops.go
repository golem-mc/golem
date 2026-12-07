package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

var snowyDirtTable = blocksNamed("minecraft:grass_block", "minecraft:mycelium", "minecraft:podzol")

func IsSnowyDirt(b registry.Block) bool { return snowyDirtTable[b] }

var grownCrops = map[registry.Block]int{
	registry.BlockWheat:     7,
	registry.BlockCarrots:   7,
	registry.BlockPotatoes:  7,
	registry.BlockBeetroots: 3,
}

var cropMaxAge = func() *[registry.BlockCount]int8 {
	t := new([registry.BlockCount]int8)
	for b, age := range grownCrops {
		t[b] = int8(age)
	}
	return t
}()

var dirtState = registry.BlockStates["minecraft:dirt"]

var airBlocks = registry.BlocksOf(func(b registry.Block) bool {
	return b == registry.BlockAir || b == registry.BlockCaveAir || b == registry.BlockVoidAir
})

func IsAirState(state uint16) bool { return airBlocks[registry.BlockOf(state)] }

func IsKnownAirState(state uint16) bool {
	return int(state) < registry.StateCount && airBlocks[registry.BlockOf(state)]
}

func rawLightAt(r BlockReader, x, y, z int32) int {
	if region, ok := r.(*decorRegion); ok && region.g == nil {
		sky := region.featuresSkyLight(x, y, z)
		if replay := region.src.decor().lightReplay; sky == 0 && replay != nil {
			region.bindProtos(ChunkPos{X: x >> 4, Z: z >> 4})
			if region.lightAtLeast13(x, y, z, func(x, z int32) bool { return replay[ChunkPos{X: x >> 4, Z: z >> 4}].lit }) {
				return 15
			}
		}
		return sky
	}
	w, ok := r.(*World)
	if !ok {
		return 0
	}
	return int(w.rawBrightnessAt(x, y, z, 0))
}

// --- The spreading dirt family ---

func snowyDirtCanStayAlive(w *World, x, y, z int32) bool {
	above := w.BlockAt(x, y+1, z)
	if int(above) >= registry.StateCount {
		return true
	}
	if registry.BlockOf(above) == registry.BlockSnow {
		layers, ok := registry.StateInt(above, registry.PropLayers)
		return ok && layers == 1
	}
	if fs := fluidHolding(above); fs.amount >= 8 {
		return false
	}
	return !coveredFromAbove(w.BlockAt(x, y, z), above)
}

func coveredFromAbove(state, above uint16) bool {
	return registry.LightFacesSeal(state, registry.LightUp, above) || registry.LightDampening(above) >= 15
}

func (p *Physics) nyliumTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if coveredFromAbove(state, p.w.BlockAt(x, y+1, z)) {
		p.setShaped(x, y, z, registry.BlockNetherrack.DefaultState(), changes)
	}
}

func isSnowySetting(state uint16) bool {
	return stateInTag(state, registry.TagIDSnow)
}

func snowyDirtShapeUpdate(state uint16, toward int, neighbor uint16) uint16 {
	if toward != dirUp {
		return state
	}
	next, _ := registry.WithBool(state, registry.PropSnowy, isSnowySetting(neighbor))
	return next
}

func (p *Physics) spreadTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if !snowyDirtCanStayAlive(p.w, x, y, z) {
		if dirt, ok := p.veto(HookFade, x, y, z, dirtState, [3]int32{}); ok {
			p.setShaped(x, y, z, dirt, changes)
		}
		return
	}
	if p.w.MaxLocalRawLightAt(x, y+1, z) < 9 {
		return
	}
	for range 4 {
		tx := x + int32(p.rng.Intn(3)) - 1
		ty := y + int32(p.rng.Intn(5)) - 3
		tz := z + int32(p.rng.Intn(3)) - 1
		if p.w.BlockAt(tx, ty, tz) != dirtState {
			continue
		}
		if !snowyDirtCanStayAlive(p.w, tx, ty, tz) {
			continue
		}
		if fs := fluidHolding(p.w.BlockAt(tx, ty+1, tz)); fs.kind == fluidWater {
			continue
		}
		spread, ok := registry.WithBool(registry.BlockOf(state).DefaultState(), registry.PropSnowy,
			isSnowySetting(p.w.BlockAt(tx, ty+1, tz)))
		if !ok {
			continue
		}
		if spread, ok = p.veto(HookSpread, tx, ty, tz, spread, [3]int32{x, y, z}); !ok {
			continue
		}
		p.setShaped(tx, ty, tz, spread, changes)
	}
}

// --- Farmland ---

const (
	farmlandTickDelay = 1
	dirtPathTickDelay = 1
	caneTickDelay     = 1
	cactusTickDelay   = 1
)

func (w *World) FarmlandSurvives(x, y, z int32) bool {
	return farmlandCanSurvive(w, x, y, z)
}

func farmlandCanSurvive(w *World, x, y, z int32) bool {
	above := w.BlockAt(x, y+1, z)
	if collisionSolid(above) {
		return stateInTag(above, registry.TagIDMaintainsFarmland)
	}
	return true
}

const dirtPathTickEvent = 1<<5 | 1<<6 | 1<<7 | 6

const farmlandTickEvent = 1<<5 | 1<<6 | 1<<7 | 7

func (p *Physics) scheduleSoil(t scheduledTick) {
	if t.block == registry.BlockDirtPath {
		t.event = dirtPathTickEvent
		p.scheduleBookedTick(p.dirtPathBooked, t)
		return
	}
	t.event = farmlandTickEvent
	p.scheduleBookedTick(p.farmlandBooked, t)
}

func (w *World) DirtPathSurvives(x, y, z int32) bool {
	return dirtPathCanSurvive(w, x, y, z)
}

func dirtPathCanSurvive(w *World, x, y, z int32) bool {
	above := w.BlockAt(x, y+1, z)
	if !collisionSolid(above) {
		return true
	}
	return registry.BlockOf(above).InGroup(registry.GroupFenceGate)
}

func (p *Physics) farmlandSurvivalScheduled(x, y, z int32, changes *[]BlockChange) {
	if farmlandCanSurvive(p.w, x, y, z) {
		return
	}
	p.turnSoilToDirt(x, y, z, changes, &p.effects)
}

func (p *Physics) farmlandTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	moisture, ok := farmlandMoistureOf(state)
	if !ok {
		return
	}
	if p.farmlandNearWater(x, y, z) || p.w.RainingAt(x, y+1, z) {
		if moisture < 7 {
			p.setFarmlandMoisture(x, y, z, 7, changes)
		}
		return
	}
	if moisture > 0 {
		p.setFarmlandMoisture(x, y, z, moisture-1, changes)
		return
	}
	if !farmlandAboveMaintains(p.w, x, y, z) {
		if _, ok := p.veto(HookFade, x, y, z, dirtState, [3]int32{}); ok {
			p.turnSoilToDirt(x, y, z, changes, &p.randomEffects)
		}
	}
}

func farmlandAboveMaintains(w *World, x, y, z int32) bool {
	return stateInTag(w.BlockAt(x, y+1, z), registry.TagIDMaintainsFarmland)
}

func (p *Physics) farmlandNearWater(x, y, z int32) bool {
	for dy := int32(0); dy <= 1; dy++ {
		for dx := int32(-4); dx <= 4; dx++ {
			for dz := int32(-4); dz <= 4; dz++ {
				if fs := fluidHolding(p.w.BlockAt(x+dx, y+dy, z+dz)); fs.kind == fluidWater {
					return true
				}
			}
		}
	}
	return false
}

func farmlandMoistureOf(state uint16) (int, bool) {
	if int(state) >= registry.StateCount || registry.BlockOf(state) != registry.BlockFarmland {
		return 0, false
	}
	return registry.StateInt(state, registry.PropMoisture)
}

func (p *Physics) setFarmlandMoisture(x, y, z int32, moisture int, changes *[]BlockChange) {
	if next, ok := registry.WithInt(p.w.BlockAt(x, y, z), registry.PropMoisture, moisture); ok {
		if next, ok = p.veto(HookMoisture, x, y, z, next, [3]int32{}); ok {
			p.setClientShaped(x, y, z, next, changes)
		}
	}
}

func (p *Physics) turnSoilToDirt(x, y, z int32, changes *[]BlockChange, effects *[]Effect) {
	old := p.w.BlockAt(x, y, z)
	n := len(*changes)
	p.setBeforeShapes(x, y, z, dirtState, changes)
	if len(*changes) == n {
		return
	}
	(*changes)[n].PushUp = CollisionTop(dirtState) - CollisionTop(old)
	p.shapeUpdateNeighbors(x, y, z, changes)
	if effects != nil {
		*effects = append(*effects, Effect{GameEvent: gameEventBlockChange, GameEventAffected: dirtState, X: x, Y: y, Z: z})
	}
}

func (p *Physics) FarmlandFallenOn(x, y, z int32, fallDistance float64) []BlockChange {
	p.mu.Lock()
	defer p.mu.Unlock()
	if registry.BlockOf(p.w.BlockAt(x, y, z)) != registry.BlockFarmland {
		return nil
	}
	if !(p.rng.Float64() < fallDistance-0.5) {
		return nil
	}
	var changes []BlockChange
	p.turnSoilToDirt(x, y, z, &changes, nil)
	return changes
}

// --- Crops ---

func cropCanSurvive(w BlockReader, x, y, z int32) bool {
	if rawLightAt(w, x, y, z) < 8 {
		return false
	}
	return farmlandBelow(w, x, y, z)
}

func farmlandBelow(w BlockReader, x, y, z int32) bool {
	return registry.BlockOf(w.BlockAt(x, y-1, z)) == registry.BlockFarmland
}

func (p *Physics) cropTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	b := registry.BlockOf(state)
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok || age >= int(cropMaxAge[b]) {
		return
	}
	if b == registry.BlockBeetroots && p.rng.Intn(3) == 0 {
		return
	}
	p.cropGrowthStep(x, y, z, state, age, changes)
}

func (p *Physics) cropGrowthStep(x, y, z int32, state uint16, age int, changes *[]BlockChange) {
	if !p.cropGrowthRoll(x, y, z, registry.BlockOf(state)) {
		return
	}
	if next, ok := registry.WithInt(state, registry.PropAge, age+1); ok {
		if next, ok = p.veto(HookGrow, x, y, z, next, [3]int32{}); !ok {
			return
		}
		p.setClientShaped(x, y, z, next, changes)
	}
}

func (p *Physics) cropGrowthRoll(x, y, z int32, crop registry.Block) bool {
	if rawLightAt(p.w, x, y, z) < 9 {
		return false
	}
	speed := p.cropGrowthSpeed(x, y, z, crop)
	return p.rng.Intn(int(float32(25.0)/speed)+1) == 0
}

func (p *Physics) cropGrowthSpeed(x, y, z int32, crop registry.Block) float32 {
	speed := float32(1)
	for dz := int32(-1); dz <= 1; dz++ {
		for dx := int32(-1); dx <= 1; dx++ {
			bonus := float32(0)
			ground := p.w.BlockAt(x+dx, y-1, z+dz)
			if stateInTag(ground, registry.TagIDGrowsCrops) {
				bonus = 1
				if moisture, ok := registry.StateInt(ground, registry.PropMoisture); ok && moisture > 0 {
					bonus = 3
				}
			}
			if dx != 0 || dz != 0 {
				bonus /= 4
			}
			speed += bonus
		}
	}
	isCrop := func(dx, dz int32) bool {
		s := p.w.BlockAt(x+dx, y, z+dz)
		return int(s) < registry.StateCount && registry.BlockOf(s) == crop
	}
	switch {
	case (isCrop(-1, 0) || isCrop(1, 0)) && (isCrop(0, -1) || isCrop(0, 1)):
		speed /= 2
	case isCrop(-1, -1) || isCrop(1, -1) || isCrop(1, 1) || isCrop(-1, 1):
		speed /= 2
	}
	return speed
}

func (p *Physics) torchflowerCropTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok || p.rng.Intn(3) == 0 {
		return
	}
	if !p.cropGrowthRoll(x, y, z, registry.BlockTorchflowerCrop) {
		return
	}
	next := registry.BlockTorchflower.DefaultState()
	if age+1 < 2 {
		var found bool
		if next, found = registry.WithInt(registry.BlockTorchflowerCrop.DefaultState(), registry.PropAge, 1); !found {
			return
		}
	}
	if next, ok = p.veto(HookGrow, x, y, z, next, [3]int32{}); ok {
		p.setClientShaped(x, y, z, next, changes)
	}
}

func (p *Physics) pitcherCropTick(x, y, z int32, changes *[]BlockChange) {
	state := p.w.BlockAt(x, y, z)
	if _, ok := registry.StateInt(state, registry.PropAge); !ok {
		return
	}
	if p.rng.Intn(int(float32(25.0)/p.cropGrowthSpeed(x, y, z, registry.BlockPitcherCrop))+1) != 0 {
		return
	}
	p.growPitcherCrop(x, y, z, state, changes)
}

func (p *Physics) stemTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok {
		return
	}
	if age >= 7 {
		p.stemFruit(x, y, z, registry.BlockOf(state), changes)
		return
	}
	p.cropGrowthStep(x, y, z, state, age, changes)
}

func attachedStemShape(state uint16, from [3]int32, changed uint16) (uint16, bool) {
	if directionOf(from) != registry.StateFacing(state) {
		return 0, false
	}
	fruit, stem := registry.BlockPumpkin, registry.BlockPumpkinStem
	if registry.BlockOf(state) == registry.BlockAttachedMelonStem {
		fruit, stem = registry.BlockMelon, registry.BlockMelonStem
	}
	if registry.BlockOf(changed) == fruit {
		return 0, false
	}
	return registry.WithInt(stem.DefaultState(), registry.PropAge, 7)
}

// --- Sugar cane ---

func caneCanSurvive(w BlockReader, x, y, z int32) bool {
	below := w.BlockAt(x, y-1, z)
	if registry.BlockOf(below) == registry.BlockSugarCane {
		return true
	}
	if !stateInTag(below, registry.TagIDSupportsSugarCane) {
		return false
	}
	for _, d := range horizontal4 {
		near := w.BlockAt(x+d[0], y-1, z+d[1])
		if fs := fluidHolding(near); fs.kind == fluidWater {
			return true
		}
		if stateInTag(near, registry.TagIDSupportsSugarCaneAdjacently) {
			return true
		}
	}
	return false
}

func (p *Physics) caneTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if !p.airAt(x, y+1, z) {
		return
	}
	height := int32(1)
	for p.blockIs(x, y-height, z, registry.BlockSugarCane) {
		height++
	}
	if height >= 3 {
		return
	}
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok {
		return
	}
	if age == 15 {
		defaultState := registry.BlockSugarCane.DefaultState()
		grown, ok := p.veto(HookGrow, x, y+1, z, defaultState, [3]int32{x, y, z})
		if !ok {
			return
		}
		p.setShaped(x, y+1, z, grown, changes)
		p.writeBlockShaped(x, y, z, defaultState, changes)
		return
	}
	if next, found := registry.WithInt(state, registry.PropAge, age+1); found {
		p.writeBlockShaped(x, y, z, next, changes)
	}
}

func (p *Physics) caneSurvivalScheduled(x, y, z int32, changes *[]BlockChange) {
	if caneCanSurvive(p.w, x, y, z) {
		return
	}
	state := p.w.BlockAt(x, y, z)
	p.setShaped(x, y, z, airState, changes)
	p.effects = append(p.effects, destroyBlockEffect(state, nil, x, y, z))
}

// --- Cactus ---

func cactusCanSurvive(w BlockReader, x, y, z int32) bool {
	for _, d := range horizontal4 {
		near := w.BlockAt(x+d[0], y, z+d[1])
		if collisionSolid(near) {
			return false
		}
		if fs := fluidHolding(near); fs.kind == fluidLava {
			return false
		}
	}
	below := w.BlockAt(x, y-1, z)
	if registry.BlockOf(below) != registry.BlockCactus && !stateInTag(below, registry.TagIDSupportsCactus) {
		return false
	}
	if liquidBlock(w.BlockAt(x, y+1, z)) {
		return false
	}
	return true
}

func (p *Physics) cactusTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if !p.airAt(x, y+1, z) {
		return
	}
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok {
		return
	}
	height := int32(1)
	for p.blockIs(x, y-height, z, registry.BlockCactus) {
		height++
		if height == 3 && age == 15 {
			return
		}
	}
	switch age {
	case 8:
		if cactusCanSurvive(p.w, x, y+1, z) {
			chance := 0.1
			if height >= 3 {
				chance = 0.25
			}
			if p.rng.Float64() <= chance {
				if flower, ok := p.veto(HookGrow, x, y+1, z, registry.BlockCactusFlower.DefaultState(), [3]int32{x, y, z}); ok {
					p.setShaped(x, y+1, z, flower, changes)
				}
			}
		}
	case 15:
		if height < 3 {
			defaultState := registry.BlockCactus.DefaultState()
			grown, ok := p.veto(HookGrow, x, y+1, z, defaultState, [3]int32{x, y, z})
			if !ok {
				return
			}
			p.setShaped(x, y+1, z, grown, changes)
			p.writeBlockShaped(x, y, z, defaultState, changes)
		}
		return
	}
	if age < 15 {
		if next, found := registry.WithInt(state, registry.PropAge, age+1); found {
			p.writeBlockShaped(x, y, z, next, changes)
		}
	}
}

func (p *Physics) cactusSurvivalScheduled(x, y, z int32, changes *[]BlockChange) {
	if cactusCanSurvive(p.w, x, y, z) {
		return
	}
	state := p.w.BlockAt(x, y, z)
	p.setShaped(x, y, z, airState, changes)
	p.effects = append(p.effects, destroyBlockEffect(state, nil, x, y, z))
}

// --- Placement ---

func (w *World) PlacementSurvives(state uint16, x, y, z int32) bool {
	return placementSurvives(w, state, x, y, z)
}

func placementSurvives(w BlockReader, state uint16, x, y, z int32) bool {
	switch registry.BlockOf(state) {
	case registry.BlockSugarCane:
		return caneCanSurvive(w, x, y, z)
	case registry.BlockCactus:
		return cactusCanSurvive(w, x, y, z)
	case registry.BlockSoulFire:
		return blocklogic.SoulFireBase(w.BlockAt(x, y-1, z))
	case registry.BlockScaffolding:
		return scaffoldingDistance(w, x, y, z) < scaffoldingStabilityMax
	}
	return canSurvive(w, x, y, z, state)
}

// --- Small reads ---
