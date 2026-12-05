package entity

import (
	"iter"
	"math"
	"math/bits"
	"math/rand"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type testWorld struct {
	inBorder func(x, z int32) bool
	blocks   *blockGrid
	hives    map[[3]int32]int
	staysIn  bool
	rain     bool
	noDrops  bool
	dryBiome bool
	burn     bool
	cram     *int32
	sky      uint8
	block    uint8
	diff     uint8
	diffUp   bool
	fastLava bool
	nether   bool
	darken   int
	bright   bool
	dark     bool
	shaded   map[[3]int32]uint8
}

func newTestWorld() testWorld {
	return testWorld{
		blocks: &blockGrid{},
		shaded: make(map[[3]int32]uint8),
		darken: 11,
	}
}

func (w testWorld) BlockAt(x, y, z int32) uint16 { return w.blocks.at(x, y, z) }

func (w testWorld) BlocksIn(x0, y0, z0, x1, y1, z1 int32, buf []uint16) []uint16 {
	buf = buf[:0]
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				buf = append(buf, w.blocks.at(x, y, z))
			}
		}
	}
	return buf
}

// Read through the fake's BlockAt so overrides apply to bulk reads too.
func blocksVia(at func(x, y, z int32) uint16, x0, y0, z0, x1, y1, z1 int32, buf []uint16) []uint16 {
	buf = buf[:0]
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				buf = append(buf, at(x, y, z))
			}
		}
	}
	return buf
}

func (w testWorld) DimensionName() string { return "minecraft:overworld" }
func (w testWorld) MinY() int32           { return -64 }

func (w testWorld) MaxY() int32 { return 320 }

func (w testWorld) Height() int32 { return 384 }

func (w testWorld) set(x, y, z int32, state uint16) {
	w.blocks.set(x, y, z, state)
}

type blockGrid struct {
	lo       [3]int32
	n        [3]int32
	sections []*gridSection
	far      map[[3]int32]*gridSection
}

type gridSection struct {
	states [4096]uint16
	// Track even explicit air cells so the rain and cell scans share the same bounds.
	placed [64]uint64
}

const maxGridSections = 1 << 20

func cellIndex(x, y, z int32) int { return int(y&15)<<8 | int(z&15)<<4 | int(x&15) }

func (g *blockGrid) section(sx, sy, sz int32) *gridSection {
	ix, iy, iz := sx-g.lo[0], sy-g.lo[1], sz-g.lo[2]
	if uint32(ix) < uint32(g.n[0]) && uint32(iy) < uint32(g.n[1]) && uint32(iz) < uint32(g.n[2]) {
		return g.sections[(ix*g.n[1]+iy)*g.n[2]+iz]
	}
	if g.far == nil {
		return nil
	}
	return g.far[[3]int32{sx, sy, sz}]
}

func (g *blockGrid) at(x, y, z int32) uint16 {
	if g == nil {
		return 0
	}
	if s := g.section(x>>4, y>>4, z>>4); s != nil {
		return s.states[cellIndex(x, y, z)]
	}
	return 0
}

func (g *blockGrid) set(x, y, z int32, state uint16) {
	s := g.sectionFor(x>>4, y>>4, z>>4)
	i := cellIndex(x, y, z)
	s.states[i] = state
	s.placed[i>>6] |= 1 << (i & 63)
}

func (g *blockGrid) unset(x, y, z int32) {
	if s := g.section(x>>4, y>>4, z>>4); s != nil {
		i := cellIndex(x, y, z)
		s.states[i] = 0
		s.placed[i>>6] &^= 1 << (i & 63)
	}
}

func (g *blockGrid) sectionFor(sx, sy, sz int32) *gridSection {
	if s := g.section(sx, sy, sz); s != nil {
		return s
	}
	key := [3]int32{sx, sy, sz}
	lo, hi := key, key
	if g.n[0] > 0 {
		for a := range 3 {
			lo[a] = min(lo[a], g.lo[a])
			hi[a] = max(hi[a], g.lo[a]+g.n[a]-1)
		}
	}
	n := [3]int32{hi[0] - lo[0] + 1, hi[1] - lo[1] + 1, hi[2] - lo[2] + 1}
	if int64(n[0])*int64(n[1])*int64(n[2]) > maxGridSections {
		s := &gridSection{}
		if g.far == nil {
			g.far = make(map[[3]int32]*gridSection)
		}
		g.far[key] = s
		return s
	}
	if n != g.n {
		g.regrid(lo, n)
	}
	s := &gridSection{}
	g.sections[((sx-g.lo[0])*g.n[1]+sy-g.lo[1])*g.n[2]+sz-g.lo[2]] = s
	return s
}

func (g *blockGrid) regrid(lo, n [3]int32) {
	old := *g
	g.lo, g.n = lo, n
	g.sections = make([]*gridSection, n[0]*n[1]*n[2])
	for ix := range old.n[0] {
		for iy := range old.n[1] {
			for iz := range old.n[2] {
				s := old.sections[(ix*old.n[1]+iy)*old.n[2]+iz]
				g.sections[((ix+old.lo[0]-lo[0])*n[1]+iy+old.lo[1]-lo[1])*n[2]+iz+old.lo[2]-lo[2]] = s
			}
		}
	}
}

func (g *blockGrid) cells() iter.Seq[[3]int32] {
	return func(yield func([3]int32) bool) {
		if g == nil {
			return
		}
		walk := func(sx, sy, sz int32, s *gridSection) bool {
			for wi := range s.placed {
				for word := s.placed[wi]; word != 0; word &= word - 1 {
					i := int32(wi<<6 + bits.TrailingZeros64(word))
					if !yield([3]int32{sx<<4 | i&15, sy<<4 | i>>8, sz<<4 | i>>4&15}) {
						return false
					}
				}
			}
			return true
		}
		for ix := range g.n[0] {
			for iy := range g.n[1] {
				for iz := range g.n[2] {
					s := g.sections[(ix*g.n[1]+iy)*g.n[2]+iz]
					if s != nil && !walk(g.lo[0]+ix, g.lo[1]+iy, g.lo[2]+iz, s) {
						return
					}
				}
			}
		}
		for key, s := range g.far {
			if !walk(key[0], key[1], key[2], s) {
				return
			}
		}
	}
}

func (w testWorld) SkyLightAt(x, y, z int32) uint8 {
	if v, ok := w.shaded[[3]int32{x, y, z}]; ok {
		return v
	}
	return w.sky
}

func (w testWorld) shade(x, y, z int32, v uint8) {
	if w.shaded == nil {
		w.shaded = make(map[[3]int32]uint8)
	}
	w.shaded[[3]int32{x, y, z}] = v
}

func (w testWorld) InBorder(x, z int32) bool { return w.inBorder == nil || w.inBorder(x, z) }

func (w testWorld) MaxLocalRawLightAt(x, y, z int32) uint8 {
	sky := max(int(w.SkyLightAt(x, y, z))-w.darken, 0)
	if int(w.block) > sky {
		return w.block
	}
	return uint8(sky)
}

func (w testWorld) BrightOutside() bool { return w.bright }

func (w testWorld) DarkOutside() bool { return w.dark }

func (w testWorld) IsThundering() bool { return false }

func (w testWorld) ClockTime(string) (worldAge, total int64, ok bool) { return 0, 0, false }

func (w testWorld) EnvironmentFloat(string, float64, float64, float64) float32 { return 0 }

func (testWorld) EnvironmentColor(string, float64, float64, float64) registry.EnvColor {
	return registry.EnvColor{}
}

func (w testWorld) LootReads() world.LootReads { return nil }

func (w testWorld) AmbientLight() float32 { return 0 }

func (w testWorld) BoolRule(id world.GameRuleIndex) bool {
	return id != world.RuleUniversalAnger && (id != world.RuleEntityDrops || !w.noDrops)
}

func (w testWorld) IsRaining() bool { return w.rain }

func (w testWorld) BeesStayInHive(x, y, z int32) bool { return w.staysIn }

func (w testWorld) BeehiveOccupants(x, y, z int32) (int, bool) {
	n, ok := w.hives[[3]int32{x, y, z}]
	return n, ok
}

func (w testWorld) BeehiveCells(x, y, z, r int32) [][3]int32 {
	var out [][3]int32
	for c := range w.hives {
		if dx, dy, dz := c[0]-x, c[1]-y, c[2]-z; dx*dx+dy*dy+dz*dz <= r*r {
			out = append(out, c)
		}
	}
	return out
}

func (w testWorld) RainingAt(x, y, z int32) bool {
	if !w.rain || w.dryBiome {
		return false
	}
	for pos := range w.blocks.cells() {
		if pos[0] == x && pos[2] == z && pos[1] > y {
			return false
		}
	}
	return true
}

func (w testWorld) MonstersBurn(_, _, _ float64) bool { return w.burn }

func (w testWorld) PiglinsZombify(_, _, _ float64) bool { return !w.nether }

func (w testWorld) CatGiftChance(x, y, z float64) float32 { return 0 }

func (w testWorld) Difficulty() uint8 {
	if !w.diffUp {
		return 1
	}
	return w.diff
}

func (w testWorld) FastLava() bool { return w.fastLava }

func (w testWorld) SnowGolemMelts(x, y, z int32) bool { return false }

func (w testWorld) SnowLayerSurvives(x, y, z int32) bool { return false }
func (w testWorld) IsAirAt(x, y, z int32) bool           { return false }
func (w testWorld) MobGriefing() bool                    { return false }

// Enable the stub's cell walk for turtle egg searches.
func (w testWorld) TurtleEggsIn(x0, y0, z0, x1, y1, z1 int32) bool { return true }

func (w testWorld) Survives(x, y, z int32, state uint16) bool { return true }

func (w testWorld) MaxEntityCramming() int32 {
	if w.cram != nil {
		return *w.cram
	}
	return 24
}

func (w testWorld) SeaLevel() int32 { return 63 }

func (w testWorld) MotionBlockingHeight(x, z int32) int32 { return w.MinY() - 1 }

func (w testWorld) MovingPistonBoxes(x, y, z int32) []world.CollisionBox { return nil }
func (w testWorld) ShulkerBoxBoxes(state uint16, x, y, z int32) []world.CollisionBox {
	return world.CollisionBoxes(state)
}
func (w testWorld) PlacementSurvives(uint16, int32, int32, int32) bool { return true }

func defaultState(t testing.TB, name string) uint16 {
	t.Helper()
	state, ok := registry.FindState(name, nil)
	if !ok {
		t.Fatalf("the block registry has no %s", name)
	}
	return state
}

func closeEnough(got, want float64) bool {
	return math.Abs(got-want) < 1e-9
}

func TestAnItemFallsWithGravityAndDragAndComesToRestOnASolidBlock(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	w.set(3, 60, -7, stone)

	it := &Item{X: 3.5, Y: 62.5, Z: -6.5}
	it.Step(w, nil)
	if !closeEnough(it.VY, (0-gravity)*drag) {
		t.Errorf("vy after one step = %v, want %v", it.VY, (0-gravity)*drag)
	}
	if !closeEnough(it.Y, 62.5-gravity) {
		t.Errorf("y after one step = %v, want %v (the fall at the speed gravity gave it)", it.Y, 62.5-gravity)
	}
	it.Step(w, nil)
	vyOne := (0 - gravity) * drag
	if !closeEnough(it.VY, (vyOne-gravity)*drag) {
		t.Errorf("vy after two steps = %v, want %v", it.VY, (vyOne-gravity)*drag)
	}
	if !closeEnough(it.Y, 62.5-gravity+(vyOne-gravity)) {
		t.Errorf("y after two steps = %v, want %v",
			it.Y, 62.5-gravity+(vyOne-gravity))
	}

	ticks := 2
	for !it.OnGround {
		it.Step(w, nil)
		ticks++
		if ticks > 1000 {
			t.Fatalf("the item did not come to rest in %d ticks", ticks)
		}
	}
	if !closeEnough(it.Y, 61+halfSize) {
		t.Errorf("resting y = %v, want %v (a half box above the floor)", it.Y, 61+halfSize)
	}
	if it.Age != ticks {
		t.Errorf("age = %d ticks, want %d", it.Age, ticks)
	}

	settled := false
	for i := range 8 {
		it.Step(w, nil)
		if !closeEnough(it.Y, 61+halfSize) {
			t.Errorf("resting y after %d more ticks = %v, want %v (an item at rest does not move)", i+1, it.Y, 61+halfSize)
		}
		if !it.OnGround {
			t.Errorf("a resting item is off the ground on tick %d of the rest cycle", i+1)
		}
		if it.VY == 0 {
			settled = true
		}
		if it.VY < -0.13 {
			t.Errorf("resting vy after %d more ticks = %v, want the fall spent every fourth tick", i+1, it.VY)
		}
	}
	if !settled {
		t.Error("no tick of the rest cycle spent the gathered fall, want the move's velocity back to nothing")
	}
}

func TestAnItemABlockCoversIsPushedOutTowardsTheNearestFreeSide(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	sand := defaultState(t, "minecraft:sand")
	w := newTestWorld()
	w.set(10, 40, 10, stone)

	it := &Item{X: 10.5, Y: 41 + halfSize, Z: 10.5, OnGround: true}
	it.Step(w, nil)
	if !it.OnGround || !closeEnough(it.Y, 41+halfSize) {
		t.Fatal("a resting item is not supported on the solid block it lies on")
	}

	w.set(10, 41, 10, sand)
	it.Rand = rand.New(rand.NewSource(9))
	it.Step(w, nil)

	if it.VZ >= 0 {
		t.Errorf("vz after the tick buried = %v, want it pushing north", it.VZ)
	}
	if it.VZ <= -0.3 {
		t.Errorf("vz after the tick buried = %v, want no more than the push's third of a block", it.VZ)
	}
	if !closeEnough(it.VX, 0) {
		t.Errorf("vx after the tick buried = %v, want three quarters of nothing", it.VX)
	}
	if !it.OnGround {
		t.Error("the buried push left the item off the ground, want the flag the raw move keeps")
	}
	if it.Z >= 10.5 {
		t.Errorf("z after the tick buried = %v, want the body under way north of where it lay", it.Z)
	}

	for i := 0; i < 20 && it.insideSolid(w); i++ {
		it.Step(w, nil)
	}
	if it.insideSolid(w) {
		t.Errorf("the item is still inside the sand after twenty ticks, at (%v, %v, %v)", it.X, it.Y, it.Z)
	}
}

func TestAnItemDespawnsAtTheDespawnAge(t *testing.T) {
	w := newTestWorld()
	it := &Item{Age: despawnTicks - 1}
	if it.ShouldDespawn() {
		t.Error("an item one tick short of the despawn age despawns, want it still alive")
	}
	it.Step(w, nil)
	if it.Age != despawnTicks {
		t.Fatalf("age = %d, want %d", it.Age, despawnTicks)
	}
	if !it.ShouldDespawn() {
		t.Error("an item at the despawn age does not despawn, want its time up")
	}
	it.Step(w, nil)
	if !it.ShouldDespawn() {
		t.Error("an item past the despawn age does not despawn, want its time to stay up")
	}
}

func TestAnItemsPickupDelayRunsOutBeforeAnyoneMayHaveIt(t *testing.T) {
	w := newTestWorld()
	it := &Item{PickupDelay: ThrownPickupDelay}
	if it.PickupDue() {
		t.Fatal("a thrown item's pickup has already run out, want the two-second wait")
	}
	for range ThrownPickupDelay - 1 {
		it.Step(w, nil)
		if it.PickupDue() {
			t.Fatal("the pickup delay ran out early, want it holding until the last tick")
		}
	}
	it.Step(w, nil)
	if !it.PickupDue() {
		t.Error("the pickup delay has not run out, want the item ready on the tick it ends")
	}
	it.Step(w, nil)
	if !it.PickupDue() {
		t.Error("a due pickup went back to waiting, want the delay to stay spent")
	}
}

func TestAnItemDroppedIntoStillWaterFloatsBackUpOutOfIt(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	water := defaultState(t, "minecraft:water")
	w := newTestWorld()
	w.set(0, 62, 0, stone)
	w.set(0, 63, 0, water)

	it := &Item{X: 0.5, Y: 63 + halfSize, Z: 0.5, Health: 5}
	it.Step(w, nil)
	if !closeEnough(it.VY, fluidRise*drag) {
		t.Errorf("vy after one tick in water = %v, want %v (the rise through the air's drag)", it.VY, fluidRise*drag)
	}
	if !closeEnough(it.Y, 63+halfSize+fluidRise) {
		t.Errorf("y after one tick in water = %v, want %v (carried by the rise)", it.Y, 63+halfSize+fluidRise)
	}

	high := it.Y
	for range 250 {
		it.Step(w, nil)
		if it.Y > high {
			high = it.Y
		}
	}
	if high < 63.75 {
		t.Errorf("the highest of the last 250 ticks = %v, want the bob up at the surface the water's drift carries it to", high)
	}
}

func TestAnItemInLavaIsDestroyedInTwoTicks(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	lava := defaultState(t, "minecraft:lava")
	w := newTestWorld()
	w.set(0, 62, 0, stone)
	w.set(0, 63, 0, lava)

	it := &Item{X: 0.5, Y: 63 + halfSize, Z: 0.5, Health: 5}
	events := it.Step(w, nil)
	if it.Health != 1 {
		t.Errorf("health after one tick in lava = %d, want 1 (four of the five spent)", it.Health)
	}
	if it.FireTicks != fireTicksLava {
		t.Errorf("fire after one tick in lava = %d, want %d (the fifteen-second burn lit)", it.FireTicks, fireTicksLava)
	}
	if it.Dead {
		t.Fatal("the item is dead after one tick of lava, want it holding on with one point left")
	}
	for _, ev := range events {
		if ev.Kind == ItemDestroyed {
			t.Error("the first tick of lava destroyed the item, want it surviving to the second")
		}
	}
	if len(events) != 1 || events[0].Kind != ItemHurt {
		t.Errorf("the first tick of lava played %v, want only the hurt event (the burn sound waits for the death or the tenth tick)", events)
	}

	events = it.Step(w, nil)
	if !it.Dead {
		t.Fatal("the item survived two ticks of lava, want it burned up")
	}
	var destroyed, burned bool
	for _, ev := range events {
		switch ev.Kind {
		case ItemDestroyed:
			destroyed = true
		case ItemBurned:
			burned = true
		}
	}
	if !destroyed {
		t.Error("the item's death by lava carried no destruction, want the body taken out of the world")
	}
	if !burned {
		t.Error("the item's death by lava played no burn, want the fizz vanilla plays for it")
	}
}

func mergePair(t testing.TB, item string, aCount, bCount, aDelay, bDelay, aAge, bAge int, floor int32) (a, b *Item, neighbours func(*Item) []*Item) {
	t.Helper()
	id, ok := registry.ItemID(item)
	if !ok {
		t.Fatalf("the item registry has no %s", item)
	}
	stack := func(count int) protocol.ItemStack {
		return protocol.ItemStack{ItemID: id, Count: int32(count)}
	}
	a = &Item{ID: 4, Stack: stack(aCount), X: 3.5, Y: float64(floor) + 1 + halfSize, Z: -6.5,
		OnGround: true, PickupDelay: aDelay, Age: aAge, Health: 5}
	b = &Item{ID: 8, Stack: stack(bCount), X: 3.6, Y: float64(floor) + 1 + halfSize, Z: -6.5,
		OnGround: true, PickupDelay: bDelay, Age: bAge, Health: 5}
	return a, b, func(*Item) []*Item { return []*Item{a, b} }
}

func TestAMergeTakesTheSmallerStackIntoTheLarger(t *testing.T) {
	w := newTestWorld()
	w.set(3, 60, -7, defaultState(t, "minecraft:stone"))

	a, b, neighbours := mergePair(t, "minecraft:dirt", 2, 5, 10, 40, 100, 7, 60)
	a.tickCount = 39
	a.Step(w, neighbours)

	if !a.Dead || a.Stack.Count != 0 {
		t.Errorf("the smaller stack holds %+v dead=%v, want it emptied into its neighbour", a.Stack, a.Dead)
	}
	if b.Stack.Count != 7 {
		t.Errorf("the survivor holds %d, want the five and the two taken in", b.Stack.Count)
	}
	if b.PickupDelay != 40 {
		t.Errorf("the survivor's pickup delay = %d, want the longer of the two waits", b.PickupDelay)
	}
	if b.Age != 7 {
		t.Errorf("the survivor's age = %d, want the younger of the two ages", b.Age)
	}
	if b.X != 3.6 {
		t.Errorf("the survivor lies at x=%v, want its own 3.6 and not the taken-in body's 3.5", b.X)
	}
	if !b.TakeMerge() {
		t.Error("the survivor left no merge mark, want the server owed the stack's metadata update")
	}
	if b.TakeMerge() {
		t.Error("the survivor's merge mark survived being taken, want one packet per merge")
	}
}

func TestAnEnchantedStackDoesNotMergeWithAPlainOne(t *testing.T) {
	sharpness, ok := registry.EnchantmentID("minecraft:sharpness")
	if !ok {
		t.Fatal("the enchantment registry has no sharpness")
	}
	diamond, ok := registry.ItemID("minecraft:diamond")
	if !ok {
		t.Fatal("the item registry has no diamond")
	}
	plain := protocol.ItemStack{ItemID: diamond, Count: 2}
	enchanted := protocol.ItemStack{ItemID: diamond, Count: 2,
		Enchantments: map[int32]int32{sharpness: 5}}
	if areMergable(plain, enchanted) || areMergable(enchanted, plain) {
		t.Error("a plain stack merged with an enchanted one")
	}
	if !areMergable(enchanted, enchanted) {
		t.Error("two enchanted stacks refused to merge")
	}
	book, ok := registry.ItemID("minecraft:enchanted_book")
	if !ok {
		t.Fatal("the item registry has no enchanted_book")
	}
	plainBook := protocol.ItemStack{ItemID: book, Count: 1}
	stored := protocol.ItemStack{ItemID: book, Count: 1,
		StoredEnchantments: map[int32]int32{sharpness: 3}}
	if areMergable(plainBook, stored) {
		t.Error("a plain book merged with a written one")
	}
}

func TestRainPutsOutABurningItemOnlyWhereItLands(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	cases := []struct {
		name string
		dry  bool
		roof bool
		want int
	}{
		{"open sky", false, false, -1},
		{"under a roof", false, true, 100},
		{"dry biome", true, false, 100},
	}
	for _, c := range cases {
		w := newTestWorld()
		w.rain, w.dryBiome = true, c.dry
		if c.roof {
			w.set(0, 66, 0, stone)
		}
		it := &Item{X: 0.5, Y: 64 + halfSize, Z: 0.5, Health: 5, FireTicks: 100}
		it.insideEffects(w, new([]ItemEvent))
		if it.FireTicks != c.want {
			t.Errorf("%s: fire after rain = %d, want %d", c.name, it.FireTicks, c.want)
		}
	}
}

func TestAnItemOnAnIceEdgeSlidesOnTheIce(t *testing.T) {
	for _, tc := range []struct {
		block string
		drag  float64
	}{{"minecraft:ice", 0.98}, {"minecraft:stone", 0.6}} {
		w := newTestWorld()
		floor := defaultState(t, tc.block)
		for z := int32(8); z <= 14; z++ {
			w.set(10, 40, z, floor)
		}
		it := &Item{X: 11.05, Y: 41 + halfSize, Z: 10.5, VZ: 0.2, OnGround: true}
		it.Step(w, nil)
		want := 0.2 * float64(float32(0.98)) * tc.drag
		if math.Abs(it.VZ-want) > 1e-4 {
			t.Errorf("%s: vz = %v, want %v", tc.block, it.VZ, want)
		}
	}
}

func TestAnItemOnSlimeLosesMostOfItsSlide(t *testing.T) {
	vz := func(block string) float64 {
		w := newTestWorld()
		floor := defaultState(t, block)
		for z := int32(8); z <= 14; z++ {
			w.set(10, 40, z, floor)
		}
		it := &Item{X: 10.5, Y: 41 + halfSize, Z: 10.5, VZ: 0.2, OnGround: true}
		it.Step(w, nil)
		return it.VZ
	}
	slime, stone := vz("minecraft:slime_block"), vz("minecraft:stone")
	if !(slime > 0 && slime < 0.6*stone) {
		t.Errorf("vz on slime = %v, on stone = %v; want slime under 0.6 of stone's", slime, stone)
	}
}

func (w testWorld) InBorderBox(minX, minZ, maxX, maxZ float64) bool {
	return w.InBorder(int32(math.Floor(minX)), int32(math.Floor(minZ))) && w.InBorder(int32(math.Floor(maxX-1e-5)), int32(math.Floor(maxZ-1e-5)))
}

func (w testWorld) BorderEdges() (minX, minZ, maxX, maxZ float64, ok bool) { return }

func (w testWorld) NoLeavesHeight(x, z int32) int32 {
	return (spawnTestWorld{testWorld: w}).NoLeavesHeight(x, z)
}

func (w testWorld) PrecipitatesAt(x, y, z int32) bool { return w.RainingAt(x, y, z) }

func (w testWorld) InClouds(x, y, z, height float64) bool { return false }
