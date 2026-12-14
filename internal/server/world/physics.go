package world

import (
	"cmp"
	"fmt"
	"log/slog"
	"math/rand"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	waterTickDelay = 5
	lavaTickDelay  = 30
	lavaFastDelay  = 10
	fallTickDelay  = 2
	dragonEggDelay = 5

	fallingLevel = 8

	maxBlockTicksPerTick = 65536
	maxFluidTicksPerTick = 65536
)

var updateShapeOrder = [6][3]int32{
	{-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 0, 1}, {0, -1, 0}, {0, 1, 0},
}

const (
	tickPriorityExtremelyHigh = -3
	tickPriorityVeryHigh      = -2
	tickPriorityHigh          = -1
	tickPriorityNormal        = 0
	tickPriorityEvent         = 4
	tickPriorityFinalize      = 5
)

type fluidKind = blocklogic.FluidKind

const (
	fluidNone  = blocklogic.FluidNone
	fluidWater = blocklogic.FluidWater
	fluidLava  = blocklogic.FluidLava
)

type fluidBehaviour struct {
	kind              fluidKind
	dropOff           int
	slopeFindDistance int
	conversionRule    GameRuleIndex
}

var fluidBehaviours = [3]fluidBehaviour{
	fluidWater: {kind: fluidWater, dropOff: 1, slopeFindDistance: 4, conversionRule: RuleWaterSourceConversion},
	fluidLava:  {kind: fluidLava, dropOff: 2, slopeFindDistance: 2, conversionRule: RuleLavaSourceConversion},
}

type fluidState struct {
	kind    fluidKind
	amount  int
	falling bool
}

func (fs fluidState) isSource() bool {
	return fs.kind != fluidNone && fs.amount >= 8 && !fs.falling
}

var (
	waterByLevel = fluidLevels("minecraft:water")
	lavaByLevel  = fluidLevels("minecraft:lava")

	obsidianState    = registry.BlockStates["minecraft:obsidian"]
	cobblestoneState = registry.BlockStates["minecraft:cobblestone"]
	basaltState      = registry.BlockStates["minecraft:basalt"]
	soulSoilState    = registry.BlockStates["minecraft:soul_soil"]
	blueIceState     = registry.BlockStates["minecraft:blue_ice"]
)

func fluidLevels(name string) [16]uint16 {
	var levels [16]uint16
	for _, s := range registry.AllStates[name] {
		props := registry.ParseStateProps(s.Props)
		level, err := strconv.Atoi(props["level"])
		if err == nil && level >= 0 && level < len(levels) {
			levels[level] = s.ID
		}
	}
	return levels
}

func fluidStateOf(kind fluidKind, level int) fluidState {
	return fluidState{kind: kind, amount: blocklogic.FluidAmount(level), falling: level >= fallingLevel}
}

func (fs fluidState) legacyLevel() int {
	if fs.isSource() {
		return 0
	}
	level := max(8-fs.amount, 0)
	if fs.falling {
		level += 8
	}
	return level
}

func (fs fluidState) createLegacy() uint16 {
	if fs.kind == fluidNone {
		return airState
	}
	return fluidStateAt(fs.kind, fs.legacyLevel())
}

func fluidStateAt(kind fluidKind, level int) uint16 {
	if kind == fluidWater {
		return waterByLevel[level]
	}
	return lavaByLevel[level]
}

func fluidHolding(state uint16) fluidState {
	f := blocklogic.FluidOf(state)
	if f.Kind == fluidNone {
		return fluidState{}
	}
	return fluidStateOf(f.Kind, int(f.Level))
}

func liquidBlock(state uint16) bool {
	switch registry.BlockOf(state) {
	case registry.BlockWater, registry.BlockLava, registry.BlockBubbleColumn:
		return true
	}
	return false
}

func fluidContainer(state uint16) bool {
	return int(state) < len(fluidHoldFlags) && fluidHoldFlags[state]&holdsContainer != 0
}

func canHoldSpecific(state uint16, fs fluidState) bool {
	if int(state) >= len(fluidHoldFlags) {
		return true
	}
	flags := fluidHoldFlags[state]
	return flags&holdsContainer == 0 || flags&holdsNoWater == 0 && fs.kind == fluidWater && fs.isSource()
}

var tagWashedAwayByFluids = registry.BlockTagOf("minecraft:washed_away_by_fluids")

const (
	holdsContainer uint8 = 1 << iota
	holdsAny
	holdsNoWater
)

var fluidHoldFlags = buildFluidHoldFlags(registry.CurrentBlockTags())

var fluidHoldCache atomic.Pointer[fluidHoldTable]

type fluidHoldTable struct {
	tags  *registry.BlockTagLookup
	flags *[registry.StateCount]uint8
}

func buildFluidHoldFlags(tags *registry.BlockTagLookup) *[registry.StateCount]uint8 {
	t := new([registry.StateCount]uint8)
	for id := range t {
		state := uint16(id)
		b := registry.BlockOf(state)
		if blocklogic.IsLiquidBlockContainer(b) {
			t[id] = holdsContainer | holdsAny
			if blocklogic.IsWaterPlant(b) {
				t[id] |= holdsNoWater
			}
		} else if tags.InTag(b, tagWashedAwayByFluids) {
			t[id] = holdsAny
		}
	}
	return t
}

func currentFluidHoldFlags() *[registry.StateCount]uint8 {
	tags := registry.CurrentBlockTags()
	t := fluidHoldCache.Load()
	if t == nil || t.tags != tags {
		t = &fluidHoldTable{tags: tags, flags: buildFluidHoldFlags(tags)}
		fluidHoldCache.Store(t)
	}
	return t.flags
}

func canHoldAny(state uint16) bool {
	return int(state) < registry.StateCount && currentFluidHoldFlags()[state]&holdsAny != 0
}

var horizontal4 = [4][2]int32{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}

var gravityBlock = func() *[registry.BlockCount]bool {
	t := new([registry.BlockCount]bool)
	for name := range registry.GravityBlocks {
		if b, ok := registry.BlockByName(name); ok {
			t[b] = true
		}
	}
	t[registry.BlockScaffolding] = false
	return t
}()

var concreteForPowder = func() (twins [registry.BlockCount]registry.Block) {
	for b := range registry.Block(registry.BlockCount) {
		if c, ok := b.Concrete(); ok {
			twins[b] = c
		}
	}
	return twins
}()

type TrailParticle struct {
	X, Y, Z                   float64
	TargetX, TargetY, TargetZ float64
	Color, Duration           int32
}

const (
	GameEventBlockOpen  = registry.GameEventBlockOpen
	GameEventBlockClose = registry.GameEventBlockClose

	GameEventBlockActivate   = registry.GameEventBlockActivate
	GameEventBlockDeactivate = registry.GameEventBlockDeactivate
	GameEventBlockAttach     = registry.GameEventBlockAttach
	GameEventBlockDetach     = registry.GameEventBlockDetach
	GameEventNoteBlockPlay   = registry.GameEventNoteBlockPlay
)

func activateGameEvent(on bool) registry.GameEvent {
	if on {
		return GameEventBlockActivate
	}
	return GameEventBlockDeactivate
}

func doorGameEvent(open bool) registry.GameEvent {
	if open {
		return GameEventBlockOpen
	}
	return GameEventBlockClose
}

type ParticleBurst struct {
	ID                        int32
	X, Y, Z                   float64
	SpreadX, SpreadY, SpreadZ float32
	Speed                     float32
	Count                     int32
}

type Effect struct {
	CustomSound    string
	SoundID        registry.Sound
	LevelEvent     int
	LevelEventData int32
	BreakDrop      uint16
	RemovedEntity  uint16
	BreakTag       nbt.Compound
	PotLoot        *[1]protocol.ItemStack
	X, Y, Z        int32
	Volume, Pitch  float32
	SoundCategory  int32
	ExcludeUser    bool
	BreakColumn    *[2]uint16

	Trail *TrailParticle

	HasBlockAction   bool
	BlockAction      uint8
	BlockActionData  uint8
	BlockActionBlock int32

	Particles *ParticleBurst

	Vibration *VibrationParticle

	GameEvent registry.GameEvent

	GameEventAffected uint16

	GameEventByUser bool

	GameEventSource *EventSource

	// Delivered after Physics.mu is released.
	ListenerEvent *Vibration

	Shriek         *ShriekRequest
	ShriekResponse *ShriekResponse

	PistonPush *PistonPush
}

type VibrationParticle struct {
	X, Y, Z             float64
	DestX, DestY, DestZ int32
	ArrivalTicks        int
}

type BlockChange struct {
	X, Y, Z  int32
	State    uint16
	Reshaped bool
	Silent   bool
	PushUp   float64
}

func physicsChange(x, y, z int32, old, state uint16) BlockChange {
	return BlockChange{X: x, Y: y, Z: z, State: state,
		Reshaped: !slices.Equal(CollisionBoxes(old), CollisionBoxes(state))}
}

type FallingSpawn struct {
	X, Y, Z        int32
	State          uint16
	HurtEntities   bool
	FallHurtAmount float64
	FallHurtMax    int
}

type blockKey struct{ x, y, z int32 }

type scheduledTick struct {
	pos      blockKey
	due      int64
	priority int
	seq      int64
	event    uint8
	fluid    fluidType
	block    registry.Block
	fall     bool
}

type tickKind uint8

const (
	blockTickKind tickKind = iota
	fluidTickKind
	pistonEventKind
	pistonLandingKind
	tickKinds
)

func (t scheduledTick) kind() tickKind {
	if t.fluid != 0 {
		return fluidTickKind
	}
	switch t.priority {
	case tickPriorityEvent:
		return pistonEventKind
	case tickPriorityFinalize:
		return pistonLandingKind
	}
	return blockTickKind
}

func (t *scheduledTick) before(other *scheduledTick) bool {
	if t.due != other.due {
		return t.due < other.due
	}
	return t.beforeDue(other)
}

func (t *scheduledTick) beforeDue(other *scheduledTick) bool {
	if t.priority != other.priority {
		return t.priority < other.priority
	}
	return t.seq < other.seq
}

type tickQueue []scheduledTick

func (q tickQueue) less(i, j int) bool {
	return q[i].before(&q[j])
}

func (q *tickQueue) push(t scheduledTick) {
	*q = append(*q, t)
	q.up(len(*q) - 1)
}

func (q *tickQueue) pop() scheduledTick {
	h := *q
	n := len(h) - 1
	h[0], h[n] = h[n], h[0]
	h.down(0, n)
	t := h[n]
	*q = h[:n]
	return t
}

func (q tickQueue) init() {
	for i := len(q)/2 - 1; i >= 0; i-- {
		q.down(i, len(q))
	}
}

func (q tickQueue) up(j int) {
	for {
		i := (j - 1) / 2
		if i == j || !q.less(j, i) {
			break
		}
		q[i], q[j] = q[j], q[i]
		j = i
	}
}

func (q tickQueue) down(i, n int) {
	for {
		j1 := 2*i + 1
		if j1 >= n || j1 < 0 {
			break
		}
		j := j1
		if j2 := j1 + 1; j2 < n && q.less(j2, j1) {
			j = j2
		}
		if !q.less(j, i) {
			break
		}
		q[i], q[j] = q[j], q[i]
		i = j
	}
}

type Physics struct {
	FillPistonPot LootFill

	debugNeighbor atomic.Pointer[func(x, y, z int32)]
	debugWire     atomic.Pointer[func(x, y, z int32, orientation int32)]

	spareChanges        []BlockChange
	spareEffects        []Effect
	pushes, sparePushes []PistonPush
	pushOwner           *Effect
	// mu guards everything below.
	// Lock order: Physics.mu before a block entity's lock.
	mu sync.Mutex
	// Shape flags are inherited by nested shape writes under mu.
	skipWireShape, silentShapes        bool
	templateShapes, templateShapeFinal bool
	templateShapePos                   blockKey
	maxChain, chainCount, chainDepth   int
	chainLogged                        bool
	w                                  *World
	now                                int64
	seq                                int64
	randomTickKeys                     []uint64
	queues                             [tickKinds]tickQueue
	ready                              [fluidTickKind + 1]dueTickQueue
	chunkIdx                           [tickKinds]tickIndex
	blockBooked                        map[blockBook]bool
	fluidBooked                        map[fluidBook]struct{}
	finalizeSeq                        map[blockKey]int64
	// Reused per pass; only collected[nextCollected:] is still to run.
	collected     []scheduledTick
	nextCollected int
	willTick      map[blockBook]struct{}
	cancelled     map[int64]struct{}
	tickFilter    func(ChunkPos) bool
	parked        map[ChunkPos][]scheduledTick
	releaseDue    bool

	touchLeaves []blockKey

	fallBooked map[blockKey]bool

	survivalBooked map[blockKey]bool

	ghastBooked map[blockKey]bool

	tadpoleHatches   []TadpoleHatch
	rideCells        [][3]int32
	frogspawnBooked  map[blockKey]bool
	snifferHatches   []SnifferHatch
	snifferEggBooked map[blockKey]bool

	cauldronBooked map[blockKey]bool

	leafBooked        map[blockKey]bool
	dirtPathBooked    map[blockKey]bool
	farmlandBooked    map[blockKey]bool
	scaffoldingBooked map[blockKey]bool

	redstoneBooked map[blockKey]bool

	coralBooked map[blockKey]bool

	sculkBooked map[blockKey]bool

	catalysts map[blockKey][]chargeCursor
	blooms    []blockKey

	rodBooked map[blockKey]bool

	listeners map[blockKey]*vibrationListener

	pendingEvent map[blockKey]uint8

	eventDelay int64

	handlingTick bool

	torchToggles map[blockKey][]int64

	rng *rand.Rand

	vineRule VineSpreadRule

	fastLava bool

	wireShouldSignal bool

	toucher Toucher

	railCarts RailCartSource

	entityOutput EntityAnalogOutput

	spreader FireSpreader

	hooks         BlockHooks
	boneMealActor uuid.UUID

	copperChestViewers CopperChestViewers

	shulkerLids   map[[3]int32]*shulkerLid
	shulkerShoves []ShulkerShove

	// Drained via takeWake under mu so callers never clear each other's.
	effects      []Effect
	wakePrimes   []TNTPrime
	physicsAsked map[[6]int32]bool

	rides   [][3]int32
	rideSet map[[3]int32]struct{}

	randomEffects []Effect

	dispenses []Dispense

	ghastlings    []GhastlingSpawn
	turtleHatches []TurtleHatch
	portalTicks   []PortalTick

	commandRuns []CommandRun

	structureTriggers []StructureTrigger

	testBlocksTriggered map[blockKey]bool
}

type Dispense struct {
	X, Y, Z int32
	Dir     int
	Aim     *[3]float64
}

func (p *Physics) TakeDispenses() []Dispense {
	out := p.dispenses
	p.dispenses = nil
	return out
}

type CommandRun struct {
	X, Y, Z int32
}

func (p *Physics) TakeCommandRuns() []CommandRun {
	out := p.commandRuns
	p.commandRuns = nil
	return out
}

func (p *Physics) TakeRandomEffects() []Effect {
	out := p.randomEffects
	p.randomEffects = nil
	return out
}

func NewPhysics(w *World) *Physics {
	p := &Physics{
		w:                   w,
		maxChain:            DefaultMaxChainedNeighborUpdates,
		blockBooked:         make(map[blockBook]bool),
		fluidBooked:         make(map[fluidBook]struct{}),
		finalizeSeq:         make(map[blockKey]int64),
		cancelled:           make(map[int64]struct{}),
		rideSet:             make(map[[3]int32]struct{}),
		testBlocksTriggered: make(map[blockKey]bool),
		fallBooked:          make(map[blockKey]bool),
		ghastBooked:         make(map[blockKey]bool),
		frogspawnBooked:     make(map[blockKey]bool),
		snifferEggBooked:    make(map[blockKey]bool),
		cauldronBooked:      make(map[blockKey]bool),
		eventDelay:          1,
		leafBooked:          make(map[blockKey]bool),
		scaffoldingBooked:   make(map[blockKey]bool),
		dirtPathBooked:      make(map[blockKey]bool),
		farmlandBooked:      make(map[blockKey]bool),
		coralBooked:         make(map[blockKey]bool),
		redstoneBooked:      make(map[blockKey]bool),
		sculkBooked:         make(map[blockKey]bool),
		catalysts:           make(map[blockKey][]chargeCursor),
		rodBooked:           make(map[blockKey]bool),
		listeners:           make(map[blockKey]*vibrationListener),
		survivalBooked:      make(map[blockKey]bool),
		pendingEvent:        make(map[blockKey]uint8),
		torchToggles:        make(map[blockKey][]int64),
		rng:                 rand.New(rand.NewSource(w.SeedValue())),
		fastLava:            w.FastLava(),
		wireShouldSignal:    true,
	}
	w.mu.Lock()
	w.tickSource = p.chunkTicks
	w.mu.Unlock()
	return p
}

// Runs under p.mu.
func (p *Physics) takeWake() ([]Effect, []TNTPrime) {
	effects, primes := p.effects, p.wakePrimes
	p.effects, p.wakePrimes = nil, nil
	p.physicsAsked = nil
	return effects, primes
}

func (p *Physics) NotifyChanged(x, y, z int32, oldState uint16) ([]BlockChange, []Effect, []TNTPrime) {
	return p.notifyChanged(x, y, z, oldState, false)
}

func (p *Physics) NotifyPlaced(x, y, z int32, oldState uint16) ([]BlockChange, []Effect, []TNTPrime) {
	return p.notifyChanged(x, y, z, oldState, true)
}

func (p *Physics) NotifyPlacedHooks(x, y, z int32, oldState uint16) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	newState := p.w.BlockAt(x, y, z)
	if oldState == newState {
		return nil, nil, nil
	}
	var changes []BlockChange
	p.redstoneOnPlace(x, y, z, oldState, &changes)
	p.physicsAsked = nil
	p.shapePass(x, y, z, oldState, newState, &changes)
	asked := p.physicsAsked
	effects, primes := p.takeWake()
	p.physicsAsked = asked
	return changes, effects, primes
}

func (p *Physics) NotifyPlacedWake(x, y, z int32, oldState uint16) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	newState := p.w.BlockAt(x, y, z)
	var changes []BlockChange
	if registry.BlockOf(oldState) != registry.BlockOf(newState) {
		p.redstoneAfterRemoval(x, y, z, oldState, false, true, &changes)
		p.containerRemoved(x, y, z, oldState, newState)
	}
	p.updateAsNeighbor(x, y, z, &changes, true, oldState, newState, [3]int32{})
	p.wakeAround(x, y, z, newState, newState, &changes, wakeWithShapePass)
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) notifyChanged(x, y, z int32, oldState uint16, handNew bool) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	newState := p.w.BlockAt(x, y, z)
	if oldState == newState {
		return nil, nil, nil
	}
	var changes []BlockChange
	p.redstoneAfterRemoval(x, y, z, oldState, false, false, &changes)
	p.containerRemoved(x, y, z, oldState, newState)
	p.redstoneOnPlace(x, y, z, oldState, &changes)
	p.physicsAsked = nil
	if handNew {
		p.updateAsNeighbor(x, y, z, &changes, true, oldState, newState, [3]int32{})
		p.wakeNeighbors(x, y, z, newState, newState, &changes, wakeWithShapePass)
	} else {
		p.neighborUpdate(x, y, z, oldState, newState, &changes, wakeWithShapePass)
	}
	p.blockAnalogOutputChanged(x, y, z)
	p.shapePass(x, y, z, oldState, newState, &changes)
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) shapePass(x, y, z int32, oldState, newState uint16, changes *[]BlockChange) {
	p.wireSlopeChanges(x, y, z, oldState, changes)
	p.shapeUpdateNeighbors(x, y, z, changes)
	p.wireSlopeChanges(x, y, z, newState, changes)
}

func (p *Physics) wakeAround(x, y, z int32, old, changed uint16, changes *[]BlockChange, mode neighborUpdateMode) {
	p.wakeNeighbors(x, y, z, old, changed, changes, mode)
	p.blockAnalogOutputChanged(x, y, z)
}

func (p *Physics) NotifyNeighbours(x, y, z int32, oldState uint16) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var changes []BlockChange
	p.wakeAround(x, y, z, oldState, p.w.BlockAt(x, y, z), &changes, combinedUpdate)
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) ShapeUpdateNeighbors(x, y, z int32) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var changes []BlockChange
	p.effects, p.wakePrimes = nil, nil
	p.physicsAsked = nil
	p.shapeUpdateNeighbors(x, y, z, &changes)
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) SurvivalShapeUpdates(x, y, z int32) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var changes []BlockChange
	p.effects, p.wakePrimes = nil, nil
	for _, d := range updateShapeOrder {
		nx, ny, nz := x+d[0], y+d[1], z+d[2]
		state := p.w.BlockAt(nx, ny, nz)
		if railBlocks[registry.BlockOf(state)] {
			continue
		}
		if survivalOf[state].watch != 0 {
			p.supportCheck(nx, ny, nz, state, blocklogic.Opposite(directionOf(d)), &changes)
		}
	}
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) PlacementShapeUpdates(x, y, z int32, input uint16) {
	p.mu.Lock()
	defer p.mu.Unlock()
	block := registry.BlockOf(p.w.BlockAt(x, y, z))
	var changes []BlockChange
	if block == registry.BlockCactus || block == registry.BlockSugarCane {
		p.updateAsNeighbor(x, y, z, &changes, true, input, input, [3]int32{})
		return
	}
	if registry.StatePowered(input) || !isObserver[block] {
		return
	}
	for _, d := range updateShapeOrder {
		p.shapeUpdate(x, y, z, [3]int32{-d[0], -d[1], -d[2]}, &changes)
	}
}

// Runs under p.mu.
func (p *Physics) chunkTicksNow(x, z int32) bool {
	return p.tickFilter == nil || p.tickFilter(ChunkPos{X: x >> 4, Z: z >> 4})
}

func (p *Physics) park(t scheduledTick) {
	if p.parked == nil {
		p.parked = make(map[ChunkPos][]scheduledTick)
	}
	cp := ChunkPos{X: t.pos.x >> 4, Z: t.pos.z >> 4}
	p.parked[cp] = append(p.parked[cp], t)
}

func (p *Physics) releaseParked() {
	for cp, ts := range p.parked {
		if p.tickFilter != nil && !p.tickFilter(cp) {
			continue
		}
		for _, t := range ts {
			p.pushTick(t)
		}
		delete(p.parked, cp)
	}
}

// Caller must not keep changes, effects, or any PistonPush they point at.
func (p *Physics) RecycleTickResults(changes []BlockChange, effects []Effect) {
	p.mu.Lock()
	if p.pushOwner != nil && len(effects) > 0 && &effects[0] == p.pushOwner {
		p.sparePushes, p.pushes, p.pushOwner = p.pushes[:0], nil, nil
	}
	clear(effects)
	p.spareChanges, p.spareEffects = changes[:0], effects[:0]
	p.mu.Unlock()
}

// Pass changed=true when the filter can newly admit a chunk so its parked ticks resume.
func (p *Physics) SetTickFilter(ticks func(ChunkPos) bool, changed bool) {
	p.mu.Lock()
	p.tickFilter = ticks
	p.releaseDue = p.releaseDue || changed || ticks == nil
	p.mu.Unlock()
}

func (p *Physics) Tick(gameTime int64) ([]BlockChange, []FallingSpawn, []TNTPrime, []Effect) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = gameTime
	p.eventDelay = 0
	p.pushes, p.pushOwner = nil, nil
	p.adoptLoadedTicks()
	p.handlingTick = true
	changes := p.spareChanges[:0]
	p.spareChanges = nil
	if p.effects == nil {
		p.effects = p.spareEffects[:0]
	}
	p.spareEffects = nil
	var falls []FallingSpawn
	var primes []TNTPrime

	for _, c := range p.w.takeContainerChanges() {
		p.analogOutputChanged(c.pos[0], c.pos[1], c.pos[2], c.tick)
	}

	for _, pos := range p.w.takePendingGenerated() {
		s := p.w.BlockAt(pos[0], pos[1], pos[2])
		fs := fluidHolding(s)
		if _, booked := p.fluidBooked[fluidBook{blockKey{pos[0], pos[1], pos[2]}, fluidTypeOf(fs)}]; booked && fs.kind != fluidNone {
			continue
		}
		if fs.kind != fluidNone && fluidContainer(s) {
			p.fluidTick(pos[0], pos[1], pos[2], s, fs, &changes)
			p.scheduleFluid(pos[0], pos[1], pos[2])
		} else if fs.kind != fluidNone {
			p.scheduleFluidAt(pos[0], pos[1], pos[2], fs, p.now, tickPriorityNormal)
		} else if isEyeblossom(s) || registry.BlockOf(s) == registry.BlockSugarCane {
			p.schedule(pos[0], pos[1], pos[2], p.now)
		}
	}

	p.sculkSpreaderTicks(&changes)
	p.shulkerLidTicks(&changes)

	if p.releaseDue {
		p.releaseParked()
		p.releaseDue = false
	}
	p.runScheduledTicks(&changes, &falls, &primes)
	p.handlingTick = false
	p.eventDelay = 1
	p.vibrationTicks(&changes)
	p.pistonPushes()
	effects, wakePrimes := p.takeWake()
	if len(p.pushes) == 0 {
		if p.sparePushes == nil {
			p.sparePushes = p.pushes[:0]
		}
		p.pushes = nil
	} else {
		p.pushOwner = &effects[0]
	}
	primes = append(primes, wakePrimes...)
	return changes, falls, primes, effects
}

func (p *Physics) schedule(x, y, z int32, due int64) {
	p.schedulePriority(x, y, z, due, tickPriorityNormal)
}

func (p *Physics) scheduleFluid(x, y, z int32) {
	if fs := fluidHolding(p.w.BlockAt(x, y, z)); fs.kind != fluidNone {
		p.bookFluid(x, y, z, fs)
	}
}

func (p *Physics) scheduleFluidAt(x, y, z int32, fs fluidState, due int64, priority int) {
	p.bookTick(scheduledTick{pos: blockKey{x, y, z}, fluid: fluidTypeOf(fs), due: due, priority: priority})
}

func (p *Physics) bookFluid(x, y, z int32, fs fluidState) {
	p.scheduleFluidAt(x, y, z, fs, p.now+p.tickDelayOf(fs.kind), tickPriorityNormal)
}

func (p *Physics) schedulePriority(x, y, z int32, due int64, priority int) {
	block := registry.BlockOf(p.w.BlockAt(x, y, z))
	p.bookTick(scheduledTick{pos: blockKey{x, y, z}, block: block, due: due, priority: priority})
}

// Runs under p.mu.
func (p *Physics) bookTick(t scheduledTick) {
	x, z := t.pos.x, t.pos.z
	p.adoptTicks(p.w.prepareTick(x, z, false, t.priority != tickPriorityFinalize || t.fluid != 0))
	if p.insertTick(t) {
		p.w.touchContainerChunk(ChunkPos{X: x >> 4, Z: z >> 4})
	}
}

func (p *Physics) dropTickIndex(kind tickKind) {
	if p.chunkIdx[kind].scanned {
		p.chunkIdx[kind] = tickIndex{}
	}
}

func (p *Physics) hasDueTick(kind tickKind) bool {
	queue := p.queues[kind]
	return len(queue) != 0 && queue[0].due <= p.now ||
		kind <= fluidTickKind && len(p.ready[kind].heads) != 0
}

func (p *Physics) popDueTick(kind tickKind, cur ChunkPos, hasCur bool) scheduledTick {
	if kind <= fluidTickKind {
		pending, ready := &p.queues[kind], &p.ready[kind]
		if !ready.active && ((*pending)[0].due < p.now || (*pending)[0].seq < 0) {
			p.dropTickIndex(kind)
			ready.start(pending, p.now)
		}
		if ready.active {
			return ready.pop(cur, hasCur)
		}
	}
	return p.popTick(kind)
}

func (p *Physics) popTick(kind tickKind) scheduledTick {
	p.dropTickIndex(kind)
	return p.queues[kind].pop()
}

func (p *Physics) pushTick(t scheduledTick) {
	kind := t.kind()
	p.dropTickIndex(kind)
	p.queues[kind].push(t)
}

type blockBook struct {
	pos   blockKey
	block registry.Block
}

func (p *Physics) filterQueuedTicks(drop func(scheduledTick) bool) {
	for kind, queue := range p.queues {
		kept := slices.DeleteFunc(queue, drop)
		if len(kept) != len(queue) {
			p.dropTickIndex(tickKind(kind))
			p.queues[kind] = kept
			kept.init()
		}
	}
}

// Runs under p.mu.
func (p *Physics) insertTick(t scheduledTick) bool {
	if t.fluid != 0 {
		book := fluidBook{t.pos, t.fluid}
		if _, ok := p.fluidBooked[book]; ok {
			return false
		}
		p.fluidBooked[book] = struct{}{}
	} else if t.priority == tickPriorityFinalize {
		if _, ok := p.finalizeSeq[t.pos]; ok {
			return false
		}
		p.seq++
		t.seq = p.seq
		p.finalizeSeq[t.pos] = t.seq
		p.pushTick(t)
		return true
	} else {
		book := blockBook{t.pos, t.block}
		if p.blockBooked[book] {
			return false
		}
		p.blockBooked[book] = true
	}
	if t.seq >= 0 {
		p.seq++
		t.seq = p.seq
	}
	p.pushTick(t)
	return true
}

type BlockTicks []scheduledTick

func (p *Physics) BlockTicksIn(loX, loY, loZ, hiX, hiY, hiZ int32) BlockTicks {
	p.mu.Lock()
	var out BlockTicks
	for t := range p.allTicks {
		if t.kind() != blockTickKind || !tickInBox(t, loX, loY, loZ, hiX, hiY, hiZ) {
			continue
		}
		out = append(out, t)
	}
	p.mu.Unlock()
	slices.SortFunc(out, func(a, b scheduledTick) int {
		return cmp.Or(cmp.Compare(a.due, b.due), cmp.Compare(a.priority, b.priority), cmp.Compare(a.seq, b.seq))
	})
	return out
}

// Clearing a test area also drops queued fluid ticks, which vanilla keeps.
func (p *Physics) ClearTicksIn(loX, loY, loZ, hiX, hiY, hiZ int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	drop := func(t scheduledTick) bool {
		return p.dropTickIn(t, loX, loY, loZ, hiX, hiY, hiZ)
	}
	for cp, ts := range p.parked {
		p.parked[cp] = slices.DeleteFunc(ts, drop)
	}
	p.filterQueuedTicks(drop)
	remaining := p.collected[p.nextCollected:]
	kept := slices.DeleteFunc(remaining, func(t scheduledTick) bool {
		if !tickInBox(t, loX, loY, loZ, hiX, hiY, hiZ) {
			return false
		}
		delete(p.willTick, blockBook{t.pos, t.block})
		return true
	})
	p.collected = p.collected[:p.nextCollected+len(kept)]
}

func (p *Physics) dropTickIn(t scheduledTick, loX, loY, loZ, hiX, hiY, hiZ int32) bool {
	if p.tickCancelled(t) {
		delete(p.cancelled, t.seq)
		return true
	}
	if (t.priority != tickPriorityFinalize || t.fluid != 0) &&
		tickInBox(t, loX, loY, loZ, hiX, hiY, hiZ) {
		p.forgetBooking(t)
		return true
	}
	return false
}

func tickInBox(t scheduledTick, loX, loY, loZ, hiX, hiY, hiZ int32) bool {
	return t.pos.x >= loX && t.pos.x <= hiX && t.pos.y >= loY && t.pos.y <= hiY && t.pos.z >= loZ && t.pos.z <= hiZ
}

// Runs under p.mu.
func (p *Physics) allTicks(yield func(scheduledTick) bool) {
	for _, t := range p.collected[p.nextCollected:] {
		if !yield(t) {
			return
		}
	}
	for _, queue := range p.queues {
		for _, t := range queue {
			if !yield(t) {
				return
			}
		}
	}
	for _, ts := range p.parked {
		for _, t := range ts {
			if !yield(t) {
				return
			}
		}
	}
}

func (p *Physics) ScheduleBlockTicks(ticks BlockTicks, offX, offY, offZ int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, t := range ticks {
		t.pos.x += offX
		t.pos.y += offY
		t.pos.z += offZ
		t.seq = 0
		if t.event == 0 {
			p.bookTick(t)
		} else {
			p.adoptBlockTick(t)
		}
	}
}

func (p *Physics) schedulePistonEvent(x, y, z int32, dir int8, typ uint8) {
	p.discardUnloadedTicks(p.w.takeUnloads())
	key := blockKey{x, y, z}
	event := (typ + 1) | uint8(dir)<<2
	if p.pendingEvent[key] == event {
		return
	}
	p.pendingEvent[key] = event
	p.seq++
	p.pushTick(scheduledTick{
		pos: key, due: p.now + p.eventDelay, priority: tickPriorityEvent, seq: p.seq, event: event,
	})
}

func (p *Physics) schedulePistonFinalize(x, y, z int32, due int64) {
	p.bookTick(scheduledTick{pos: blockKey{x, y, z}, block: registry.BlockMovingPiston, due: due, priority: tickPriorityFinalize})
}

func (p *Physics) cancelPistonFinalize(x, y, z int32) {
	key := blockKey{x, y, z}
	if seq, ok := p.finalizeSeq[key]; ok {
		delete(p.finalizeSeq, key)
		p.cancelled[seq] = struct{}{}
	}
}

func (p *Physics) tickCancelled(t scheduledTick) bool {
	if t.priority != tickPriorityFinalize || t.fluid != 0 {
		return false
	}
	_, ok := p.cancelled[t.seq]
	return ok
}

// Runs under p.mu.
func (p *Physics) hasBlockTick(pos blockKey, block registry.Block) bool {
	p.adoptTicks(p.w.prepareTick(pos.x, pos.z, false, true))
	return p.blockBooked[blockBook{pos, block}]
}

func (p *Physics) setBeforeShapes(x, y, z int32, state uint16, changes *[]BlockChange) bool {
	old, ok := p.setPlaced(x, y, z, state, changes)
	if !ok {
		return false
	}
	p.wakeNeighbors(x, y, z, old, state, changes, wakeWithShapePass)
	return true
}

func (p *Physics) setPlaced(x, y, z int32, state uint16, changes *[]BlockChange) (uint16, bool) {
	old, ok := p.w.SwapBlock(x, y, z, state)
	if !ok {
		return old, false
	}
	*changes = append(*changes, physicsChange(x, y, z, old, state))
	p.updateAsNeighbor(x, y, z, changes, true, old, state, [3]int32{})
	return old, true
}

func (p *Physics) setPlacedShaped(x, y, z int32, state uint16, changes *[]BlockChange) {
	if _, ok := p.setPlaced(x, y, z, state, changes); ok {
		p.shapeUpdateNeighbors(x, y, z, changes)
	}
}

func (p *Physics) setShaped(x, y, z int32, state uint16, changes *[]BlockChange) {
	if p.setBeforeShapes(x, y, z, state, changes) {
		p.shapeUpdateNeighbors(x, y, z, changes)
	}
}

func (p *Physics) writeBlock(x, y, z int32, state uint16) {
	p.w.SetBlock(x, y, z, state)
}

func (p *Physics) writeBlockShaped(x, y, z int32, state uint16, changes *[]BlockChange) {
	if p.w.SetBlock(x, y, z, state) {
		p.shapeUpdateNeighbors(x, y, z, changes)
	}
}

func (p *Physics) setClient(x, y, z int32, state uint16, changes *[]BlockChange) (uint16, bool) {
	old, ok := p.w.SwapBlock(x, y, z, state)
	if !ok {
		return old, false
	}
	*changes = append(*changes, physicsChange(x, y, z, old, state))
	return old, true
}

func (p *Physics) setClientShaped(x, y, z int32, state uint16, changes *[]BlockChange) bool {
	if _, changed := p.setClient(x, y, z, state, changes); !changed {
		return false
	}
	p.shapeUpdateNeighbors(x, y, z, changes)
	return true
}

func (p *Physics) setClientMoved(x, y, z int32, state uint16, changes *[]BlockChange) {
	old, ok := p.w.SwapBlock(x, y, z, state)
	if !ok {
		return
	}
	*changes = append(*changes, physicsChange(x, y, z, old, state))
}

func (p *Physics) setMoved(x, y, z int32, state uint16, changes *[]BlockChange) {
	old, ok := p.w.SwapBlock(x, y, z, state)
	if !ok {
		return
	}
	*changes = append(*changes, physicsChange(x, y, z, old, state))
	p.neighborUpdate(x, y, z, old, state, changes, wakeWithShapePass)
}

const DefaultMaxChainedNeighborUpdates = 1000000

func (p *Physics) SetMaxChainedNeighborUpdates(n int) {
	p.mu.Lock()
	p.maxChain = n
	p.mu.Unlock()
}

// A multi-neighbour update counts once in vanilla and once per neighbour here.
func (p *Physics) chainStart(x, y, z int32) bool {
	if p.maxChain >= 0 && p.chainCount >= p.maxChain {
		p.chainSkip(x, y, z)
		return false
	}
	p.chainCount++
	p.chainDepth++
	return true
}

func (p *Physics) chainSkip(x, y, z int32) {
	p.chainCount++
	if !p.chainLogged {
		p.chainLogged = true
		slog.Error(fmt.Sprintf("Too many chained neighbor updates. Skipping the rest. First skipped position: %d, %d, %d", x, y, z))
	}
	p.chainReset()
}

func (p *Physics) chainHold() { p.chainDepth++ }

func (p *Physics) chainEnd() {
	p.chainDepth--
	p.chainReset()
}

func (p *Physics) chainReset() {
	if p.chainDepth == 0 {
		p.chainCount, p.chainLogged = 0, false
	}
}

func (p *Physics) neighborUpdate(x, y, z int32, old, changed uint16, changes *[]BlockChange, mode neighborUpdateMode) {
	p.chainHold()
	p.updateAsNeighbor(x, y, z, changes, true, old, changed, [3]int32{})
	p.wakeNeighbors(x, y, z, old, changed, changes, mode)
	p.chainEnd()
}

func (p *Physics) wakeNeighbors(x, y, z int32, old, changed uint16, changes *[]BlockChange, mode neighborUpdateMode) {
	p.wakeNeighborsInOrder(x, y, z, old, changed, changes, mode, [6]int{dirDown, dirUp, dirWest, dirEast, dirNorth, dirSouth})
}

func (p *Physics) wakeNeighborsInOrder(x, y, z int32, old, changed uint16, changes *[]BlockChange, mode neighborUpdateMode, order [6]int) {
	if mode == wakeWithShapePass && p.templateSuppressesShapePass(x, y, z) {
		mode = combinedUpdate
	}
	p.chainHold()
	listens := p.listens(HookPhysics)
	debugNeighbor := p.debugNeighbor.Load()
	for _, dir := range order {
		d := dirDelta[dir]
		nx, ny, nz := x+d[0], y+d[1], z+d[2]
		if debugNeighbor != nil {
			(*debugNeighbor)(nx, ny, nz)
		}
		if listens && p.physicsVetoed(nx, ny, nz, [3]int32{x, y, z}) {
			continue
		}
		p.updateAsNeighborParts(nx, ny, nz, changes, false, old, changed, dirDelta[blocklogic.Opposite(dir)], mode)
	}
	p.chainEnd()
}

type BlockReader interface {
	BlockAt(x, y, z int32) uint16
}

func ConcretePowderTouchesLiquid(w BlockReader, x, y, z int32) bool {
	below := w.BlockAt(x, y-1, z)
	if HoldsWater(w.BlockAt(x, y, z)) && HoldsWater(below) &&
		!registry.FaceSturdy(below, dirUp, registry.SupportFull) {
		return true
	}
	for _, d := range [5]int{dirUp, dirNorth, dirSouth, dirWest, dirEast} {
		delta := dirDelta[d]
		state := w.BlockAt(x+delta[0], y+delta[1], z+delta[2])
		if HoldsWater(state) && !registry.FaceSturdy(state, blocklogic.Opposite(d), registry.SupportFull) {
			return true
		}
	}
	return false
}

func (p *Physics) updateAsNeighbor(x, y, z int32, changes *[]BlockChange, placed bool, old, changed uint16, from [3]int32) {
	p.updateAsNeighborParts(x, y, z, changes, placed, old, changed, from, combinedUpdate)
}

type neighborUpdateMode uint8

const (
	combinedUpdate neighborUpdateMode = iota
	wakeWithShapePass
	shapeUpdateOnly
)

func (p *Physics) updateAsNeighborParts(x, y, z int32, changes *[]BlockChange, placed bool, old, changed uint16, from [3]int32, mode neighborUpdateMode) {
	if !p.chainStart(x, y, z) {
		return
	}
	p.updateAsNeighborBody(x, y, z, changes, placed, old, changed, from, mode)
	p.chainEnd()
}

func (p *Physics) updateAsNeighborBody(x, y, z int32, changes *[]BlockChange, placed bool, old, changed uint16, from [3]int32, mode neighborUpdateMode) {
	neighbors := mode != shapeUpdateOnly
	state := p.w.BlockAt(x, y, z)
	if state == airState {
		return
	}
	fs := fluidHolding(state)
	if fs.kind != fluidNone && !fluidContainer(state) {
		p.bubbleWaterChanged(x, y, z, state)
		if fs.kind == fluidLava && !p.shouldSpreadLiquid(x, y, z, fs, changes) {
			return
		}
		p.bookFluid(x, y, z, fs)
		return
	}
	block := registry.BlockOf(state)
	if fs.kind == fluidNone && !currentBlockUpdateDispatch().neighbor[block] {
		return
	}
	if s := survivalOf[state]; s.watch != 0 && (!placed || s.tick != 0) {
		toward := anyDirection
		if from != ([3]int32{}) {
			toward = directionOf(from)
		}
		if p.supportCheck(x, y, z, state, toward, changes) {
			return
		}
	}
	if fs.kind != fluidNone && block != registry.BlockTallSeagrass {
		if !placed || (block != registry.BlockSeagrass && block != registry.BlockSeaPickle) ||
			canSurvive(p.w, x, y, z, state) {
			p.bookFluid(x, y, z, fs)
		}
	}
	if placed && block == registry.BlockFrogspawn && registry.BlockOf(old) != block {
		p.scheduleFrogspawn(x, y, z)
	}
	if placed && block == registry.BlockSnifferEgg && registry.BlockOf(old) != block {
		p.scheduleSnifferEgg(x, y, z)
	}
	if isDoublePlantHalf(block, state) {
		return
	}
	if (placed || neighbors) && p.spongeChanged(x, y, z, block, placed, old, changes) {
		return
	}
	if block == registry.BlockFire {
		if placed {
			if !p.fireCanSurvive(x, y, z) {
				p.setShaped(x, y, z, airState, changes)
			}
			p.scheduleFire(x, y, z)
			return
		}
		if !p.fireCanSurvive(x, y, z) {
			p.setShaped(x, y, z, airState, changes)
			return
		}
		if rebuilt := p.fireStateFor(x, y, z, fireAgeOf(state)); rebuilt != state {
			p.setShaped(x, y, z, rebuilt, changes)
		}
		p.scheduleFire(x, y, z)
		return
	}
	if block == registry.BlockSoulFire {
		if !blocklogic.SoulFireBase(p.w.BlockAt(x, y-1, z)) {
			p.setShaped(x, y, z, airState, changes)
		}
		return
	}
	if hugeMushroomBlocks[block] {
		if !placed && from != ([3]int32{}) {
			if next := hugeMushroomShapeUpdate(state, directionOf(from), changed); next != state {
				p.setClientShaped(x, y, z, next, changes)
			}
		}
		return
	}
	if block.IsLeaves() {
		if !placed && mode == combinedUpdate {
			p.leafShapeUpdate(x, y, z, state, changed)
		}
		return
	}
	if isLivingCoral(block) {
		p.scheduleCoralDie(x, y, z, state)
		return
	}
	if block == registry.BlockBigDripleaf && !placed && from == [3]int32{0, 1, 0} &&
		registry.BlockOf(changed) == registry.BlockBigDripleaf {
		p.setShaped(x, y, z, bigDripleafShapeUpdate(state, dirUp, changed), changes)
		return
	}
	if block == registry.BlockScaffolding {
		p.scheduleScaffolding(x, y, z, p.now+scaffoldingTickDelay)
		return
	}
	if gravityBlock[block] {
		if concrete := concreteForPowder[block]; concrete != registry.BlockAir && ConcretePowderTouchesLiquid(p.w, x, y, z) {
			if made, ok := p.veto(HookForm, x, y, z, concrete.DefaultState(), [3]int32{}); ok {
				p.setShaped(x, y, z, made, changes)
			}
			return
		}
		if p.fallsInto(x, y, z) {
			p.schedule(x, y, z, p.now+fallDelay(block))
		}
		return
	}
	if block == registry.BlockSugarCane {
		if !caneCanSurvive(p.w, x, y, z) {
			p.schedule(x, y, z, p.now+caneTickDelay)
		}
		return
	}
	if block == registry.BlockCactus {
		if !cactusCanSurvive(p.w, x, y, z) {
			p.schedule(x, y, z, p.now+cactusTickDelay)
		}
		return
	}
	if block == registry.BlockAttachedMelonStem || block == registry.BlockAttachedPumpkinStem {
		if !placed && from != ([3]int32{}) {
			if next, ok := attachedStemShape(state, from, changed); ok {
				p.setShaped(x, y, z, next, changes)
			}
		}
		return
	}
	if (block == registry.BlockFarmland || block == registry.BlockDirtPath) && (placed || from == [3]int32{0, 1, 0}) {
		p.soilShapeUpdate(x, y, z, block)
		return
	}
	if block == registry.BlockFrostedIce {
		if placed {
			p.schedule(x, y, z, p.now+frostedIcePlaceDelay(p.rng))
			return
		}
		if neighbors && registry.BlockOf(old) == registry.BlockFrostedIce && p.frostedIceFewerNeighboursThan(x, y, z, frostedIceNeighboursToMelt) {
			p.meltIce(x, y, z, state, changes, &p.effects)
		}
		return
	}
	if snowyDirtTable[block] && !placed {
		if from != ([3]int32{}) {
			if next := snowyDirtShapeUpdate(state, directionOf(from), changed); next != state {
				p.setShaped(x, y, z, next, changes)
			}
		}
		return
	}
	if railBlocks[block] && (placed || neighbors) {
		p.railBlockUpdate(x, y, z, state, placed, old, changes)
		return
	}
	if neighbors {
		if s := survivalOf[state]; s.kind == surviveVine || s.kind == surviveMultiface {
			state = p.w.BlockAt(x, y, z)
		}
		p.redstoneNeighborChanged(x, y, z, state, changes, placed, false)
	}
}

func (p *Physics) templateSuppressesShapePass(x, y, z int32) bool {
	return p.templateShapes && p.templateShapeFinal && p.templateShapePos == (blockKey{x, y, z})
}

func (p *Physics) shapeUpdateNeighbors(x, y, z int32, changes *[]BlockChange) {
	if p.templateSuppressesShapePass(x, y, z) {
		return
	}
	p.chainHold()
	defer p.chainEnd()
	if p.skipWireShape || p.silentShapes {
		for _, d := range updateShapeOrder {
			p.flaggedShapeUpdate(x+d[0], y+d[1], z+d[2], d, changes)
		}
		return
	}
	for _, d := range updateShapeOrder {
		p.shapeUpdate(x+d[0], y+d[1], z+d[2], d, changes)
	}
}

func (p *Physics) fallsInto(x, y, z int32) bool {
	switch minY := p.w.MinY(); {
	case y < minY:
		return false
	case y == minY:
		return true
	}
	return registry.CanFallThrough(p.w.BlockAt(x, y-1, z))
}

func (p *Physics) fallTick(x, y, z int32, state uint16, changes *[]BlockChange, falls *[]FallingSpawn) {
	if !p.fallsInto(x, y, z) {
		return
	}
	p.fallSpawn(x, y, z, state, changes, falls)
}

func (p *Physics) fallSpawn(x, y, z int32, state uint16, changes *[]BlockChange, falls *[]FallingSpawn) {
	carried := state
	if dry, ok := registry.WithBool(state, registry.PropWaterlogged, false); ok && dry != state {
		carried = dry
		p.setShaped(x, y, z, waterByLevel[0], changes)
	} else {
		p.setShaped(x, y, z, airState, changes)
	}
	*falls = append(*falls, FallingSpawn{X: x, Y: y, Z: z, State: carried})
}

func (p *Physics) behaviourOf(kind fluidKind) fluidBehaviour {
	b := fluidBehaviours[kind]
	if kind == fluidLava && p.fastLava {
		b.dropOff = 1
		b.slopeFindDistance = 4
	}
	return b
}

func (p *Physics) tickDelayOf(kind fluidKind) int64 {
	if kind == fluidLava && p.fastLava {
		return lavaFastDelay
	}
	if kind == fluidLava {
		return lavaTickDelay
	}
	return waterTickDelay
}

func (fs fluidState) fluidHeight(w BlockReader, x, y, z int32) float64 {
	if fluidHolding(w.BlockAt(x, y+1, z)).kind == fs.kind {
		return 1
	}
	return float64(fs.amount) / 9
}

func faceOf(dx, dz int32) (int, bool) {
	switch {
	case dx > 0:
		return 0, true
	case dx < 0:
		return 0, false
	case dz > 0:
		return 2, true
	default:
		return 2, false
	}
}

func passWall(srcState uint16, axis int, positive bool, dstState uint16) bool {
	dst := collisionOf(dstState)
	if dst.fullCube {
		return false
	}
	src := dst
	if srcState != dstState {
		src = collisionOf(srcState)
	}
	if src.fullCube {
		return false
	}
	if len(src.boxes) == 0 {
		return len(dst.boxes) == 0 || !dst.faceOccludes(axis, !positive)
	}
	if len(dst.boxes) == 0 {
		return !src.faceOccludes(axis, positive)
	}
	return !cachedFaceOccludes(srcState, dstState, axis, positive)
}

func canMaybePassThrough(kind fluidKind, srcState uint16, axis int, positive bool, dstState uint16, dstFS fluidState) bool {
	if dstFS.kind == kind && dstFS.isSource() {
		return false
	}
	if !canHoldAny(dstState) {
		return false
	}
	return passWall(srcState, axis, positive, dstState)
}

func canReplaceWith(w BlockReader, held fluidState, x, y, z int32, incoming fluidKind, down bool) bool {
	switch held.kind {
	case fluidNone:
		return true
	case fluidWater:
		return down && incoming != fluidWater
	case fluidLava:
		return held.fluidHeight(w, x, y, z) >= 0.44444445 && incoming == fluidWater
	}
	return false
}

type fluidSpreadReader interface {
	BlockReader
	BoolRule(GameRuleIndex) bool
}

func newLiquidAt(w fluidSpreadReader, x, y, z int32, state uint16, b fluidBehaviour) fluidState {
	return liquidFromSides(w, x, y, z, state, b, true)
}

func liquidFromSides(w fluidSpreadReader, x, y, z int32, state uint16, b fluidBehaviour, checkFeeder bool) fluidState {
	kind := b.kind
	sources, highest := 0, 0
	for _, d := range horizontal4 {
		nx, nz := x+d[0], z+d[1]
		ns := w.BlockAt(nx, y, nz)
		nfs := fluidHolding(ns)
		if nfs.kind != kind {
			continue
		}
		axis, positive := faceOf(d[0], d[1])
		if !passWall(state, axis, positive, ns) {
			continue
		}
		if nfs.amount > highest {
			highest = nfs.amount
		}
		if nfs.isSource() {
			sources++
			if sources == 2 {
				break
			}
		}
	}
	if sources >= 2 && w.BoolRule(b.conversionRule) && supportsFluidSource(w.BlockAt(x, y-1, z), kind) {
		return fluidState{kind: kind, amount: 8}
	}
	if checkFeeder && hasFeederAbove(w, x, y, z, state, kind) {
		return fluidState{kind: kind, amount: 8, falling: true}
	}
	amount := highest - b.dropOff
	if amount <= 0 {
		return fluidState{}
	}
	return fluidState{kind: kind, amount: amount}
}

func hasFeederAbove(w BlockReader, x, y, z int32, state uint16, kind fluidKind) bool {
	if y >= worldMinY+worldHeight {
		return false
	}
	aboveState := w.BlockAt(x, y+1, z)
	return fluidHolding(aboveState).kind == kind && passWall(state, 1, true, aboveState)
}

func supportsFluidSource(state uint16, kind fluidKind) bool {
	if collisionSolid(state) {
		return true
	}
	f := blocklogic.FluidOf(state)
	return f.Kind == kind && f.IsSource()
}

func downwardLiquidAt(w fluidSpreadReader, x, y, z int32, originState, destinationState uint16, b fluidBehaviour) fluidState {
	if fluidHolding(originState).kind != b.kind {
		return newLiquidAt(w, x, y, z, destinationState, b)
	}
	return liquidWithFeederAbove(w, x, y, z, destinationState, w.BlockAt(x, y-1, z), b)
}

func liquidWithFeederAbove(w fluidSpreadReader, x, y, z int32, state, belowState uint16, b fluidBehaviour) fluidState {
	if supportsFluidSource(belowState, b.kind) && w.BoolRule(b.conversionRule) &&
		hasTwoHorizontalSources(w, x, y, z, state, b.kind) {
		return fluidState{kind: b.kind, amount: 8}
	}
	return fluidState{kind: b.kind, amount: 8, falling: true}
}

func hasTwoHorizontalSources(w BlockReader, x, y, z int32, state uint16, kind fluidKind) bool {
	sources, misses := 0, 0
	for _, d := range horizontal4 {
		ns := w.BlockAt(x+d[0], y, z+d[1])
		nfs := fluidHolding(ns)
		if nfs.kind == kind && nfs.isSource() {
			axis, positive := faceOf(d[0], d[1])
			if passWall(state, axis, positive, ns) {
				sources++
				if sources == 2 {
					return true
				}
				continue
			}
		}
		misses++
		if misses == 3 {
			return false
		}
	}
	return false
}

func (p *Physics) spread(x, y, z int32, state uint16, fs fluidState, changes *[]BlockChange) {
	if fs.kind == fluidNone {
		return
	}
	p.spreadWithBelow(x, y, z, state, p.w.BlockAt(x, y-1, z), fs, changes)
}

func (p *Physics) spreadWithBelow(x, y, z int32, state, belowState uint16, fs fluidState, changes *[]BlockChange) {
	bx, by, bz := x, y-1, z
	belowFS := fluidHolding(belowState)
	if (belowFS.kind != fs.kind || fluidHolding(state).kind != fs.kind) &&
		canMaybePassThrough(fs.kind, state, 1, false, belowState, belowFS) {
		newBelow := downwardLiquidAt(p.w, bx, by, bz, state, belowState, p.behaviourOf(fs.kind))
		if canReplaceWith(p.w, belowFS, bx, by, bz, newBelow.kind, true) &&
			canHoldSpecific(belowState, newBelow) {
			p.spreadTo(bx, by, bz, belowState, newBelow, [3]int32{x, y, z}, changes)
			if pourSurroundedBySources(p.w, x, y, z, fs.kind) {
				p.spreadToSides(x, y, z, state, fs, changes)
			}
			return
		}
	}
	if !fs.isSource() && isWaterHole(state, belowState, fluidState{kind: fs.kind, amount: 8, falling: true}, nil) {
		return
	}
	p.spreadToSides(x, y, z, state, fs, changes)
}

func isWaterHole(topState, belowState uint16, flowing fluidState, holdFlags *[registry.StateCount]uint8) bool {
	if !passWall(topState, 1, false, belowState) {
		return false
	}
	if fluidHolding(belowState).kind == flowing.kind {
		return true
	}
	if holdFlags == nil {
		holdFlags = currentFluidHoldFlags()
	}
	return int(belowState) < len(holdFlags) && holdFlags[belowState]&holdsAny != 0 && canHoldSpecific(belowState, flowing)
}

const spreadReach = 6

const spreadSide = 2*spreadReach + 1

type spreadContext struct {
	w             fluidSpreadReader
	world         *World
	holdFlags     *[registry.StateCount]uint8
	topWords      [4]*blockWords
	belowWords    [4]*blockWords
	topFill       [4]uint16
	belowFill     [4]uint16
	cx0, cz0      int32
	topYOff       int
	belowYOff     int
	y             int32
	ox, oz        int32
	kind          fluidKind
	flowingType   fluidState
	lastState     uint16
	lastHoleTop   uint16
	lastHoleBelow uint16
	lastFlags     uint8
	lastHoleFlags uint8
	chunksLoaded  uint8
	states        [spreadSide * spreadSide]uint16
	flags         [spreadSide * spreadSide]uint8
}

var spreadOffsets = func() (t [spreadSide * spreadSide][2]int8) {
	for i := range t {
		t[i] = [2]int8{int8(i % spreadSide), int8(i / spreadSide)}
	}
	return
}()

func (c *spreadContext) init(w fluidSpreadReader, x, y, z int32, kind fluidKind, holdFlags *[registry.StateCount]uint8) {
	c.w = w
	c.world, _ = w.(*World)
	c.y = y
	c.ox = x
	c.oz = z
	c.cx0 = (x - spreadReach) >> 4
	c.cz0 = (z - spreadReach) >> 4
	c.topYOff = int(uint32(y-worldMinY)&15) << 8
	c.belowYOff = int(uint32(y-1-worldMinY)&15) << 8
	c.kind = kind
	c.flowingType = fluidState{kind: kind, amount: 8, falling: true}
	c.holdFlags = holdFlags
}

func (c *spreadContext) loadChunk(q uint, cx, cz int32) {
	ch := c.world.sharedChunkAt(ChunkPos{X: cx, Z: cz})
	if ch == nil {
		return
	}
	c.chunksLoaded |= 1 << q
	c.topFill[q] = airState
	c.belowFill[q] = airState
	if ly := uint32(c.y - worldMinY); ly < worldHeight {
		s := &ch.sections[ly>>4]
		c.topWords[q] = s.blocks.Load()
		c.topFill[q] = s.fill
	}
	if ly := uint32(c.y - 1 - worldMinY); ly < worldHeight {
		s := &ch.sections[ly>>4]
		c.belowWords[q] = s.blocks.Load()
		c.belowFill[q] = s.fill
	}
}

func (c *spreadContext) quadrant(x, z int32) uint {
	return uint((x>>4-c.cx0)|(z>>4-c.cz0)<<1) & 3
}

const (
	cellEnterable uint8 = 1 << iota
	cellEmptyShape
	cellFullShape
	cellKnown
	cellHoleKnown
	cellHole
	cellAirBelow
)

func (c *spreadContext) cellFlags(state uint16) uint8 {
	var flags uint8
	fs := fluidHolding(state)
	if (fs.kind != c.kind || !fs.isSource()) && int(state) < len(c.holdFlags) && c.holdFlags[state]&holdsAny != 0 && canHoldSpecific(state, c.flowingType) {
		flags |= cellEnterable
	}
	shape := collisionOf(state)
	if len(shape.boxes) == 0 {
		flags |= cellEmptyShape
	}
	if shape.fullCube {
		flags |= cellFullShape
	}
	return flags
}

func (c *spreadContext) load(i int) {
	off := spreadOffsets[i]
	x := c.ox + int32(off[0]) - spreadReach
	z := c.oz + int32(off[1]) - spreadReach
	var state uint16
	if c.world != nil {
		q := c.quadrant(x, z)
		if c.chunksLoaded>>q&1 == 0 {
			c.loadChunk(q, x>>4, z>>4)
		}
		if b := c.topWords[q]; b != nil {
			state = b.load(c.topYOff | int(z&15)<<4 | int(x&15))
		} else if c.chunksLoaded&(1<<q) != 0 {
			state = c.topFill[q]
		} else {
			state = c.w.BlockAt(x, c.y, z)
		}
	} else {
		state = c.w.BlockAt(x, c.y, z)
	}
	c.seed(i, state)
}

func (c *spreadContext) seed(i int, state uint16) {
	c.states[i] = state
	if c.lastFlags&cellKnown != 0 && state == c.lastState {
		c.flags[i] = c.lastFlags
		return
	}
	flags := c.cellFlags(state) | cellKnown
	c.lastState = state
	c.lastFlags = flags
	c.flags[i] = flags
}

func (c *spreadContext) holeAt(i int) bool {
	if c.flags[i]&cellHoleKnown == 0 {
		off := spreadOffsets[i]
		x := c.ox + int32(off[0]) - spreadReach
		z := c.oz + int32(off[1]) - spreadReach
		top := c.states[i]
		var below uint16
		q := c.quadrant(x, z)
		if c.world != nil && c.chunksLoaded>>q&1 == 0 {
			c.loadChunk(q, x>>4, z>>4)
		}
		if c.chunksLoaded>>q&1 != 0 {
			if b := c.belowWords[q]; b != nil {
				below = b.load(c.belowYOff | int(z&15)<<4 | int(x&15))
			} else {
				below = c.belowFill[q]
			}
			if below == airState {
				c.flags[i] |= cellAirBelow
			}
		} else {
			below = c.w.BlockAt(x, c.y-1, z)
		}
		var holeFlags uint8
		if c.lastHoleFlags&cellHoleKnown != 0 && top == c.lastHoleTop && below == c.lastHoleBelow {
			holeFlags = c.lastHoleFlags
		} else {
			holeFlags = cellHoleKnown
			if isWaterHole(top, below, c.flowingType, c.holdFlags) {
				holeFlags |= cellHole
			}
			c.lastHoleTop = top
			c.lastHoleBelow = below
			c.lastHoleFlags = holeFlags
		}
		c.flags[i] |= holeFlags
	}
	return c.flags[i]&cellHole != 0
}

func (p *Physics) spreadToSides(x, y, z int32, state uint16, fs fluidState, changes *[]BlockChange) {
	flows, winners := fluidSideFlows(p.w, x, y, z, state, fs, p.behaviourOf(fs.kind))
	for i, d := range horizontal4 {
		if !winners[i] {
			continue
		}
		tx, tz := x+d[0], z+d[1]
		p.spreadTo(tx, y, tz, p.w.BlockAt(tx, y, tz), flows[i], [3]int32{x, y, z}, changes)
	}
}

func fluidSideFlows(w fluidSpreadReader, x, y, z int32, state uint16, fs fluidState, b fluidBehaviour) (flows [4]fluidState, winners [4]bool) {
	gate := fs.amount - b.dropOff
	if fs.falling {
		gate = 7
	}
	if gate <= 0 {
		return flows, winners
	}
	holdFlags := currentFluidHoldFlags()
	var sides [4]struct {
		into, held               fluidState
		state                    uint16
		eligible, hole, airFloor bool
	}
	anyDiffers := false
	eligible := 0
	var eligibleMask uint8
	var conversionRead, converts bool
	for i, d := range horizontal4 {
		tx, tz := x+d[0], z+d[1]
		tState := w.BlockAt(tx, y, tz)
		if int(tState) >= len(holdFlags) {
			continue
		}
		flags := holdFlags[tState]
		if flags&holdsAny == 0 {
			continue
		}
		container := flags&holdsContainer != 0
		if container && (fs.kind != fluidWater || flags&holdsNoWater != 0) {
			continue
		}
		tFS := fluidHolding(tState)
		if tFS.kind == fs.kind && tFS.isSource() {
			continue
		}
		axis, positive := faceOf(d[0], d[1])
		if !passWall(state, axis, positive, tState) {
			continue
		}
		side := &sides[i]
		if container {
			if !conversionRead {
				converts = w.BoolRule(b.conversionRule)
				conversionRead = true
			}
			if !converts ||
				!supportsFluidSource(w.BlockAt(tx, y-1, tz), fluidWater) ||
				!hasTwoHorizontalSources(w, tx, y, tz, tState, fluidWater) {
				continue
			}
			side.into = fluidState{kind: fluidWater, amount: 8}
		}
		side.state = tState
		side.held = tFS
		side.eligible = true
		eligible++
		eligibleMask |= 1 << i
		anyDiffers = anyDiffers || tFS.kind != fs.kind
	}
	if !anyDiffers {
		return flows, winners
	}
	hasHole := false
	anyAirFloor := false
	var c *spreadContext
	if eligible > 1 {
		var ctx spreadContext
		c = &ctx
		c.init(w, x, y, z, fs.kind, holdFlags)
		for i := range horizontal4 {
			side := &sides[i]
			if !side.eligible {
				continue
			}
			ci := spreadCenter + spreadStep[i]
			c.seed(ci, side.state)
			side.hole = c.holeAt(ci)
			side.airFloor = c.flags[ci]&cellAirBelow != 0
			hasHole = hasHole || side.hole
			anyAirFloor = anyAirFloor || side.airFloor
		}
	}
	if !hasHole && eligible > 1 {
		winMask, _ := c.slopeWinners(eligibleMask, b.slopeFindDistance)
		for i := range horizontal4 {
			winners[i] = winMask&(1<<i) != 0
		}
	} else {
		for i := range horizontal4 {
			side := &sides[i]
			winners[i] = side.eligible && (!hasHole || side.hole)
		}
	}
	originFeeds := false
	if fs.kind == fluidLava || anyAirFloor {
		held := fluidHolding(state)
		originFeeds = held.kind == fs.kind && held.amount == 8 && w.BlockAt(x, y, z) == state
	}
	for i, d := range horizontal4 {
		if !winners[i] {
			continue
		}
		side := &sides[i]
		if side.held.kind == fs.kind {
			winners[i] = false
			continue
		}
		tx, tz := x+d[0], z+d[1]
		if side.into.kind == fluidNone {
			shortcut := originFeeds && side.airFloor
			if !shortcut && originFeeds && fs.kind == fluidLava {
				if !conversionRead {
					converts = w.BoolRule(b.conversionRule)
					conversionRead = true
				}
				shortcut = !converts
			}
			if shortcut {
				side.into = fluidState{kind: fs.kind, amount: 8 - b.dropOff}
				if hasFeederAbove(w, tx, y, tz, side.state, fs.kind) {
					side.into = fluidState{kind: fs.kind, amount: 8, falling: true}
				}
			} else {
				side.into = newLiquidAt(w, tx, y, tz, side.state, b)
			}
		}
		winners[i] = canReplaceWith(w, side.held, tx, y, tz, side.into.kind, false)
		flows[i] = side.into
	}
	return flows, winners
}

var spreadStep = [4]int{-spreadSide, 1, spreadSide, -1}

const spreadCenter = spreadReach*spreadSide + spreadReach

func (c *spreadContext) slopeWinners(eligibleMask uint8, reach int) (uint8, int) {
	var level [spreadSide * spreadSide]uint8
	var mask [spreadSide * spreadSide]uint8
	var bufA, bufB [spreadSide * spreadSide]uint8

	level[spreadCenter] = 1

	curr := bufA[:0]
	for i := range horizontal4 {
		if eligibleMask&(1<<i) == 0 {
			continue
		}
		ci := spreadCenter + spreadStep[i]
		level[ci] = 1
		mask[ci] = 1 << i
		curr = append(curr, uint8(ci))
	}
	next := bufB[:0]

	for pass := 1; pass <= reach && len(curr) > 0; pass++ {
		passLevel := uint8(pass)
		nextLevel := uint8(pass + 1)
		var winMask uint8
		next = next[:0]

		for _, u8 := range curr {
			mu := mask[u8]
			if winMask != 0 && mu&^winMask == 0 {
				continue
			}
			u := int(u8)
			flags := c.flags[u]
			for d, step := range spreadStep {
				n := u + step
				lv := level[n]
				if lv != 0 && (lv <= passLevel || winMask != 0 || mu&^mask[n] == 0) {
					continue
				}
				nf := c.flags[n]
				if nf&cellKnown == 0 {
					c.load(n)
					nf = c.flags[n]
				}
				if nf&cellEnterable == 0 || (flags|nf)&cellFullShape != 0 {
					continue
				}
				if flags&nf&cellEmptyShape == 0 {
					axis, positive := faceOf(horizontal4[d][0], horizontal4[d][1])
					var occludes bool
					switch {
					case flags&cellEmptyShape != 0:
						occludes = collisionOf(c.states[n]).faceOccludes(axis, !positive)
					case nf&cellEmptyShape != 0:
						occludes = collisionOf(c.states[u]).faceOccludes(axis, positive)
					default:
						occludes = cachedFaceOccludes(c.states[u], c.states[n], axis, positive)
					}
					if occludes {
						continue
					}
				}
				if nf&cellHoleKnown == 0 {
					c.holeAt(n)
					nf = c.flags[n]
				}
				if nf&cellHole != 0 {
					winMask |= mu
					if winMask == eligibleMask {
						return winMask, pass
					}
					break
				}
				if winMask == 0 {
					if pass < reach {
						if lv == 0 {
							level[n] = nextLevel
							next = append(next, uint8(n))
						}
						mask[n] |= mu
					} else {
						level[n] = passLevel
					}
				}
			}
		}
		if winMask != 0 {
			return winMask, pass
		}
		curr, next = next, curr
	}
	return eligibleMask, 1000
}

func pourSurroundedBySources(w BlockReader, x, y, z int32, kind fluidKind) bool {
	sources, misses := 0, 0
	for _, d := range horizontal4 {
		f := blocklogic.FluidOf(w.BlockAt(x+d[0], y, z+d[1]))
		if f.Kind == kind && f.IsSource() {
			sources++
			if sources == 3 {
				return true
			}
		} else {
			misses++
			if misses == 2 {
				return false
			}
		}
	}
	return false
}

func (p *Physics) spreadTo(x, y, z int32, state uint16, target fluidState, from [3]int32, changes *[]BlockChange) {
	if p.listens(HookFromTo) {
		d := HookDecision{Kind: HookFromTo, X: x, Y: y, Z: z, Old: state, From: from}
		if p.ask(&d) {
			return
		}
	}
	if target.kind == fluidLava && fluidHolding(state).kind == fluidWater {
		if blocklogic.FluidOf(state).Pure {
			stone, ok := p.veto(HookForm, x, y, z, stoneState, from)
			if !ok {
				return
			}
			p.setShaped(x, y, z, stone, changes)
		}
		p.effects = append(p.effects, Effect{LevelEvent: 1501, X: x, Y: y, Z: z})
		return
	}
	if fluidContainer(state) {
		if target.kind == fluidWater && target.isSource() {
			if !registry.StateBool(state, registry.PropWaterlogged) {
				if flooded, sound, ok := blocklogic.PlaceWater(state); ok {
					p.setShaped(x, y, z, flooded, changes)
					p.scheduleFluid(x, y, z)
					if sound != registry.SoundNone {
						effect := Effect{SoundID: sound, X: x, Y: y, Z: z, Volume: 1, Pitch: 1}
						if registry.StateLit(state) {
							effect.GameEvent = gameEventBlockChange
						}
						p.effects = append(p.effects, effect)
					}
				}
			}
		}
		return
	}
	if state != airState {
		switch target.kind {
		case fluidWater:
			var tag nbt.Compound
			if registry.PistonHasBlockEntityBlocks[registry.BlockOf(state)] {
				tag, _ = p.w.BlockEntityTag(x, y, z)
			}
			p.effects = append(p.effects, Effect{BreakDrop: state, BreakTag: tag, X: x, Y: y, Z: z})
		case fluidLava:
			p.effects = append(p.effects, Effect{LevelEvent: 1501, X: x, Y: y, Z: z})
		}
	}
	p.setShaped(x, y, z, target.createLegacy(), changes)
}

func (p *Physics) shouldSpreadLiquid(x, y, z int32, fs fluidState, changes *[]BlockChange) bool {
	checkedFloor := false
	for _, d := range [5][3]int32{{0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}} {
		ns := p.w.BlockAt(x+d[0], y+d[1], z+d[2])
		if fluidHolding(ns).kind == fluidWater {
			made := cobblestoneState
			if fs.isSource() {
				made = obsidianState
			}
			return p.lavaHardens(x, y, z, made, [3]int32{x + d[0], y + d[1], z + d[2]}, changes)
		}
		if ns == blueIceState && !checkedFloor {
			if p.w.BlockAt(x, y-1, z) == soulSoilState {
				return p.lavaHardens(x, y, z, basaltState, [3]int32{x + d[0], y + d[1], z + d[2]}, changes)
			}
			checkedFloor = true
		}
	}
	return true
}

func scheduledLiquidAt(w fluidSpreadReader, x, y, z int32, state uint16, falling bool, b fluidBehaviour) (fluidState, uint16, bool) {
	if falling {
		if hasFeederAbove(w, x, y, z, state, b.kind) {
			below := w.BlockAt(x, y-1, z)
			return liquidWithFeederAbove(w, x, y, z, state, below, b), below, true
		}
		return liquidFromSides(w, x, y, z, state, b, false), 0, false
	}
	return newLiquidAt(w, x, y, z, state, b), 0, false
}

func (p *Physics) fluidTick(x, y, z int32, state uint16, fs fluidState, changes *[]BlockChange) {
	if !fs.isSource() {
		newFS, below, sampledBelow := scheduledLiquidAt(p.w, x, y, z, state, fs.falling, p.behaviourOf(fs.kind))
		if newFS.kind == fluidNone {
			p.setShaped(x, y, z, airState, changes)
			return
		}
		if newFS != fs {
			p.setShaped(x, y, z, newFS.createLegacy(), changes)
			state = p.w.BlockAt(x, y, z)
		} else if sampledBelow {
			p.spreadWithBelow(x, y, z, state, below, fs, changes)
			return
		}
		fs = newFS
	}
	p.spread(x, y, z, state, fs, changes)
}

func (p *Physics) lavaHardens(x, y, z int32, made uint16, from [3]int32, changes *[]BlockChange) bool {
	state, ok := p.veto(HookForm, x, y, z, made, from)
	if !ok {
		return true
	}
	p.setShaped(x, y, z, state, changes)
	p.effects = append(p.effects, Effect{LevelEvent: 1501, X: x, Y: y, Z: z})
	return false
}

func (p *Physics) soilShapeUpdate(x, y, z int32, block registry.Block) {
	if block == registry.BlockFarmland {
		if !farmlandCanSurvive(p.w, x, y, z) {
			p.scheduleSoil(scheduledTick{pos: blockKey{x, y, z}, block: block, due: p.now + farmlandTickDelay})
		}
	} else if !dirtPathCanSurvive(p.w, x, y, z) {
		p.scheduleSoil(scheduledTick{pos: blockKey{x, y, z}, block: block, due: p.now + dirtPathTickDelay})
	}
}

func fallDelay(block registry.Block) int64 {
	if block == registry.BlockDragonEgg {
		return dragonEggDelay
	}
	return fallTickDelay
}
