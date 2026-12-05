package world

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	worldMinY    = -64
	worldHeight  = 384
	sectionCount = worldHeight / sectionSize
	SeaLevel     = 63
	GroundLevel  = 64

	flatSeaLevel = -63

	airState   = 0
	stoneState = 1

	lightSections = sectionCount + 2
	lightArrayLen = 2048
)

type ChunkPos struct {
	X, Z int32
}

type World struct {
	// journal and journaling are guarded by mu; see JournalStart.
	journal          []journalEntry
	journaling       bool
	limit            *Border
	dir              string
	oldVersionLogged *atomic.Bool
	savedVersion     string
	gen              Generator
	debug            atomic.Bool
	fixture          *GenerationFixture
	level            *LevelData
	lootFill         LootFill
	// a cell it writes, and ConductorAt and ShulkerBoxBoxes read it lock-free
	shulkerLidsOpen sync.Map
	lootReads       LootReads
	signResolver    SignResolver
	bookResolver    BookResolver
	// mu; pendingBookCount lets the tick skip the lock when it is empty.
	pendingBooks     []posKey
	pendingBookCount atomic.Int32
	sittingCats      SittingCats
	storage          string
	savedStarts      savedStartCache
	border           borderSaved

	dim             dimensionShape
	dimName         string
	levelDat        bool
	skyLight        envLayers
	environment     map[string]envLayers
	tickEnvironment [envCount]envLayers
	testTimelines   atomic.Pointer[[]registry.EnvTimeline]
	envSeq          atomic.Uint64
	envCache        atomic.Pointer[envSnapshot]
	spawnOwner      *World

	// mu guards the chunk map; its read lock covers reads of a chunk's blocks
	mu      sync.RWMutex
	chunks  map[ChunkPos]*loadedChunk
	packets chunkPacketRetention
	// Block counts in w.chunks, updated under mu. Touch reads the comparator
	touchBlocks      int
	comparatorBlocks atomic.Int64
	portalBlocks     atomic.Int64
	// tick without any walks nothing. Guarded by mu.
	tickingChunks map[ChunkPos]struct{}
	// reads one with no lock. Unload and load change a slot under mu for
	near      [nearSlots * nearSlots]atomic.Pointer[loadedChunk]
	chunkSet  atomic.Uint64
	forcedGen atomic.Uint64
	// forced is the chunks /forceload keeps loaded, guarded by mu.
	forced  *forcedChunks
	tickets chunkTickets
	// by mu.
	blockEntityOrder    blockEntityList
	nextEntityTickOrder uint64
	// blockEntityTicks, in the same order. Guarded by mu (TickingBlockEntities).
	tickingBlockEntities blockEntityList
	// listener or is a catalyst, in the same order. Guarded by mu.
	sculkBlockEntities blockEntityList
	// readers skip them. Guarded by mu.
	removedInLists int

	changed         SectionChanges
	lightChanged    LightChanges
	lightColumnTops map[[2]int32]int32
	lightColumns    [][2]int32

	// under mu; Physics.Tick drains them to wake comparators. The wake is
	containerChanges []containerChange
	// containerChangeSeen is reused by takeContainerChanges under mu.
	containerChangeSeen   map[uint64]int
	containerChangesSpare []containerChange

	// spring flows on the chunk's first tick. Guarded by mu.
	pendingGenerated []posKey

	// and loaded ticks before ticking; tickSource is its save view. Guarded by mu.
	pendingLoaded  []loadedTick
	unloadedChunks []ChunkPos
	// unloadsPending is true while unloadedChunks is non-empty; set under mu,
	unloadsPending atomic.Bool
	// unloadsPending so a booking can skip the lock.
	loadedTicksPending atomic.Bool
	tickSource         func(ChunkPos) chunkTicks

	chunkWriteGate      atomic.Pointer[func()]
	chunkGenerationGate atomic.Pointer[func(ChunkPos)]
	chunkHooks          atomic.Pointer[ChunkHooks]
	entityWriteFault    atomic.Pointer[error]
	entityWriteGate     atomic.Pointer[func()]
	regionMu            sync.Mutex
	lodestones          lodestoneCache
	regions             *regionCache
	entityRegions       *regionCache
	entityWrites        entityWrites
	// SetSaveFormat before the first region file opens and guarded by regionMu
	saveFormat saveFormat

	onLowDiskSpace func()
	freeSpace      func(dir string) (uint64, error)

	// tick and read for Update Time. It is separate from mu so the tick does
	timeMu   sync.Mutex
	worldAge atomic.Int64
	// pluginGen is a plugin world's terrain spec, guarded by timeMu.
	pluginGen PluginGenSpec

	timeSource *World

	ruleSource *World

	zoomSeed int64

	diceMu sync.Mutex
	dice   *rand.Rand

	// (clocks.go), guarded by timeMu, read from data/minecraft/world_clocks.dat
	clocks []clock

	rules        *ruleValues
	ownRules     bool
	feedbackOff  atomic.Uint32
	spawnEnemies atomic.Bool
	// guarded by timeMu. Each dimension keeps its own latched flag.
	spawnWorlds []*World

	// guarded by timeWorld().timeMu, which also guards the flags: each world
	sky     skyLevels
	raining atomic.Bool

	exec     *executors
	relights relightLane
	// and install with no lock held, for tests to change the world in that gap.
	relightComputed func()
	// install with no lock held, for tests to change the world in that gap.
	joinComputed func(ChunkPos)
	// discarded on unload instead of saved. Guarded by mu; see
	dropUntouched bool
}

type containerChange struct {
	pos  posKey
	tick int64
}

type loadedChunk struct {
	// pos and chunk are fixed at insert, so BlockAt reads them with no lock.
	pos   ChunkPos
	chunk *Chunk
	// under the read lock. It is lowered under the read lock only while it
	users atomic.Int32
	// structureBounds caches saved piece or full bounds per structure, guarded by mu.
	structureBounds map[structureBoundsKey][]structureBox
	// structureRefs caches the structure ids the chunk references, guarded by
	structureRefs     []string
	structureRefsRead bool
	fresh             bool
	dirtyGen          atomic.Uint64
	containerGen      atomic.Uint64
	// chunk's blocks without a lock per block. The first ask computes it and a
	surface  atomic.Pointer[[16][16]int32]
	motion   *[16][16]int32
	saveMu   sync.Mutex
	savedGen atomic.Uint64
}

const nearSlots = 64

func nearIndex(pos ChunkPos) int {
	return int(pos.X&(nearSlots-1))*nearSlots + int(pos.Z&(nearSlots-1))
}

// nearAt is pos's chunk if its near slot holds it, else nil. It takes no lock.
func (w *World) nearAt(pos ChunkPos) *loadedChunk {
	if l := w.near[nearIndex(pos)].Load(); l != nil && l.pos == pos {
		return l
	}
	return nil
}

// loadedAt is w.chunks[pos], through the near cache. The caller holds w.mu.
func (w *World) loadedAt(pos ChunkPos) (*loadedChunk, bool) {
	if l := w.nearAt(pos); l != nil {
		return l, true
	}
	l, ok := w.chunks[pos]
	return l, ok
}

// dropNear clears pos's near slot if it holds l. The caller holds w.mu for
func (w *World) dropNear(pos ChunkPos, l *loadedChunk) {
	w.near[nearIndex(pos)].CompareAndSwap(l, nil)
}

const unloadedGen = uint64(1) << 63

func (l *loadedChunk) markDirty() bool {
	return l.dirtyGen.Add(1) < unloadedGen
}

func NewWorld(dir string, gen Generator) (*World, error) {
	return newWorld(dir, gen, DimensionName, dimensionShapes[DimensionName], true)
}

func newWorld(dir string, gen Generator, name string, shape dimensionShape, levelDat bool) (*World, error) {
	return newWorldIn(dir, DimensionDir(dir, name), gen, name, shape, levelDat)
}

var oldVersionFlags sync.Map

func oldVersionFlag(dir string) *atomic.Bool {
	f, _ := oldVersionFlags.LoadOrStore(dir, new(atomic.Bool))
	return f.(*atomic.Bool)
}

func newWorldIn(dir, storage string, gen Generator, name string, shape dimensionShape, levelDat bool) (*World, error) {
	level := defaultLevel("")
	if levelDat {
		loaded, err := LoadLevel(dir)
		if err != nil {
			return nil, err
		}
		level = loaded
	}
	savedVersion := readSavedVersion(dir, level)
	w := &World{
		savedVersion:     savedVersion,
		dir:              dir,
		oldVersionLogged: oldVersionFlag(dir),
		gen:              gen,
		level:            level,
		storage:          storage,
		dim:              shape,
		dimName:          name,
		levelDat:         levelDat,
		chunks:           make(map[ChunkPos]*loadedChunk),
		exec:             newExecutors(),
		clocks:           defaultClocks(),
		saveFormat:       defaultSaveFormat,
		dice:             rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())),
	}
	w.worldAge.Store(level.WorldAge)
	w.setEnvironment(registry.EnvDimensionDefaults(shape.typ))
	w.loadForcedChunks()
	w.regions = newRegionCache(func(rx, rz int32) (*regionFile, error) {
		return openRegion(regionFilePath(w.storage, rx, rz), w.saveFormat)
	})
	w.entityRegions = newRegionCache(func(rx, rz int32) (*regionFile, error) {
		return openRegion(entitiesRegionFilePath(w.storage, rx, rz), w.saveFormat)
	})
	if levelDat {
		w.clocks = loadClocks(dir, level)
		w.rules = loadGameRules(dir, level)
		w.refreshFeedbackRules()
		loadWeather(dir, level)
	}
	w.refreshSpawnEnemies()
	w.prepareWeather()
	if g, ok := gen.(seedSource); ok {
		w.settleSeed(g)
	}
	if g, ok := gen.(*OverworldGenerator); ok {
		g.structures.readStart = func(id string, cx, cz int32) nbt.Compound {
			c, err := w.loadChunk(ChunkPos{cx, cz})
			if err != nil {
				slog.Warn("could not read saved structure start", "x", cx, "z", cz, "error", err)
			}
			if c == nil {
				return nil
			}
			structures, _ := nbt.Get[nbt.Compound](c.carriedRoot, "structures")
			starts, _ := nbt.Get[nbt.Compound](structures, "starts")
			start, _ := nbt.Get[nbt.Compound](starts, id)
			return start
		}
	}
	if g, ok := gen.(ProtoGenerator); ok {
		g.OpenProtos(filepath.Join(w.storage, "proto"))
	}
	if overworld, ok := gen.(*OverworldGenerator); ok && levelDat {
		w.initOverworld(overworld)
	}
	if flat, ok := gen.(*FlatGenerator); ok && levelDat && !w.level.existed {
		w.settleCreation(SpawnPos{X: 0, Y: flat.spawnY(), Z: 0})
	}
	if _, ok := gen.(*DebugGenerator); ok {
		w.SetDebug()
		if levelDat && !w.level.existed {
			w.settleCreation(DebugSpawn)
		}
	}
	return w, nil
}

func (w *World) DimensionName() string {
	return w.dimName
}

func (w *World) Existed() bool {
	return w.level.existed
}

func (w *World) IsFlat() bool {
	return isFlatGenerator(w.gen)
}

func (w *World) IsDebug() bool { return w.debug.Load() }

func (w *World) SetDebug() { w.debug.Store(true) }

func isFlatGenerator(gen Generator) bool {
	switch g := gen.(type) {
	case *FlatGenerator:
		return true
	case *OverworldGenerator:
		return g.Flat() != nil
	}
	return false
}

func (w *World) SeaLevel() int32 {
	return w.gen.SeaLevel()
}

func (w *World) ChunkLoadedAt(x, z int32) bool {
	return w.ChunkLoaded(ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))})
}

func (w *World) LoadedAt(x, y, z int32) bool {
	return w.inBuildHeight(y) && w.ChunkLoadedAt(x, z)
}

func (w *World) SpawnPoint() (x, y, z int32, guarded bool) {
	owner := w
	if w.spawnOwner != nil {
		owner = w.spawnOwner
	}
	sp, dim := owner.SpawnIn()
	return sp.X, sp.Y, sp.Z, w.dimName == dim
}

func (w *World) FollowSpawnOf(owner *World) { w.spawnOwner = owner }

func (w *World) SpawnDimension() string {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.level.spawnDimension()
}

func (w *World) Spawn() SpawnPos {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.level.Spawn
}

const ticksPerDay = 24000

func (w *World) timeWorld() *World {
	if w.timeSource != nil {
		return w.timeSource
	}
	return w
}

func (w *World) Time() (worldAge, dayTime int64) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.level.WorldAge, w.clock(OverworldClock).total
}

func (w *World) SetTimeSource(overworld *World) {
	w.timeSource = overworld
	w.envCache.Store(nil)
	overworld.timeMu.Lock()
	overworld.spawnWorlds = append(overworld.spawnWorlds, w)
	if !w.ownRules {
		w.spawnEnemies.Store(overworld.spawnEnemies.Load())
	}
	overworld.envSeq.Add(1)
	overworld.timeMu.Unlock()
	w.prepareWeather()
}

// latched spawn-enemies gate. Lock order: a plugin world's timeMu before the
func (w *World) SetOwnLevel(overworld *World) {
	w.ruleSource = overworld
	if !w.ownRules {
		overworld.timeMu.Lock()
		overworld.spawnWorlds = append(overworld.spawnWorlds, w)
		w.spawnEnemies.Store(overworld.spawnEnemies.Load())
		overworld.timeMu.Unlock()
	}
}

func (w *World) ruleOf(id GameRuleIndex) bool {
	if w.ruleSource != nil && !w.ownRules {
		return w.ruleSource.BoolRule(id)
	}
	return w.ruleBool(id)
}

func (w *World) SetWorldAge(age int64) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.setWorldAge(age)
}

func (w *World) setWorldAge(age int64) {
	w.level.WorldAge = age
	w.worldAge.Store(age)
}

func (w *World) Acquire(pos ChunkPos) (*Chunk, []ChunkPos) {
	if c := w.holdLoaded(pos); c != nil {
		return c, nil
	}
	c, motion, fresh := w.readyChunk(pos)
	return w.insertChunk(pos, c, motion, fresh)
}

func (w *World) HoldIfLoaded(pos ChunkPos) *Chunk { return w.holdLoaded(pos) }

// read lock alone, else nil.
func (w *World) holdLoaded(pos ChunkPos) *Chunk {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.holdLocked(pos)
}

// holdLocked holds the chunk at pos if loaded, else nil. The caller holds w.mu,
func (w *World) holdLocked(pos ChunkPos) *Chunk {
	loaded, ok := w.chunks[pos]
	if !ok {
		return nil
	}
	loaded.users.Add(1)
	return loaded.chunk
}

// world lock so chunks prepare in parallel without holding readers up.
func (w *World) readyChunk(pos ChunkPos) (*Chunk, *[16][16]int32, bool) {
	c, err := w.loadChunk(pos)
	if old, ok := errors.AsType[*unsupportedVersionError](err); ok {
		if !w.oldVersionLogged.Swap(true) {
			slog.Warn("world has chunks this server cannot upgrade (saved before Minecraft 1.16.5), "+
				"they are served empty and left unchanged on disk",
				"world", w.dir, "world_version", w.savedVersion, "dimension", w.dimName, "chunk", pos, "data_version", old.version)
		}
		c = newChunk(pos.X, pos.Z)
		w.encodeChunk(c)
	} else if err != nil {
		slog.Warn("could not load chunk, generating instead; changes to it will not be saved",
			"x", pos.X, "z", pos.Z, "error", err)
	}
	fresh := c == nil
	if fresh {
		if gate := w.chunkGenerationGate.Load(); gate != nil {
			(*gate)(pos)
		}
		if c = w.fromFixture(pos); c == nil {
			c = newChunk(pos.X, pos.Z)
			c.generationWorld = w
			w.gen.Generate(c)
			c.generationWorld = nil
		}
		w.encodeChunk(c)
	}
	if !c.lightCorrect {
		w.lightAlone(c)
	}
	return c, w.primeMotion(c), fresh
}

// The crossing is computed under the read lock into copies (newLightJoin); the
func (w *World) insertChunk(pos ChunkPos, c *Chunk, motion *[16][16]int32, fresh bool) (*Chunk, []ChunkPos) {
	lock := heldLock{mu: &w.mu}
	defer lock.unlock()
	for range relightTries {
		lock.rlock()
		if held := w.holdLocked(pos); held != nil {
			return held, nil
		}
		j := w.newLightJoin(pos, c)
		lock.unlock()
		if w.joinComputed != nil {
			w.joinComputed(pos)
		}

		lock.lock()
		if held := w.holdLocked(pos); held != nil {
			return held, nil
		}
		if j.current(w) {
			j.install(w)
			w.putChunk(pos, c, motion, fresh)
			return c, j.changed
		}
		lock.unlock()
	}
	lock.lock()
	if held := w.holdLocked(pos); held != nil {
		return held, nil
	}
	// neighbours' arrays with no lock.
	j := w.newLightJoin(pos, c)
	j.install(w)
	w.putChunk(pos, c, motion, fresh)
	return c, j.changed
}

// heldLock tracks the lock a goroutine holds on mu so that a deferred unlock
type heldLock struct {
	mu    *sync.RWMutex
	read  bool
	write bool
}

func (l *heldLock) rlock() { l.mu.RLock(); l.read = true }

func (l *heldLock) lock() { l.mu.Lock(); l.write = true }

// unlock releases whichever lock is held, if any.
func (l *heldLock) unlock() {
	switch {
	case l.read:
		l.mu.RUnlock()
	case l.write:
		l.mu.Unlock()
	}
	l.read, l.write = false, false
}

// putChunk adds c at pos, held once. The caller holds w.mu for writing and has
func (w *World) putChunk(pos ChunkPos, c *Chunk, motion *[16][16]int32, fresh bool) {
	loaded := &loadedChunk{pos: pos, chunk: c, motion: motion, fresh: fresh}
	if fresh && !w.dropUntouched || c.rewriteOnLoad {
		loaded.markDirty()
	}
	loaded.users.Add(1)
	w.queueGeneratedTicks(c)
	w.queueLoadedTicks(c)
	c.rebuildRandomTickSections()
	w.chunks[pos] = loaded
	w.lodestones.drop(pos)
	touches, comparators, crossings := c.redstoneBlockCounts()
	if crossings != 0 {
		w.portalBlocks.Add(int64(crossings))
	}
	w.touchBlocks += touches
	if comparators != 0 {
		w.comparatorBlocks.Add(int64(comparators))
	}
	w.chunkSet.Add(1)
	w.syncTickingChunk(pos, c)
	// the chunk with no lock, so its writes must store atomically.
	c.shared = true
	w.near[nearIndex(pos)].Store(loaded)
	w.appendBlockEntityOrder(c.blockEntities()...)
	w.queueLecternBooks(c)
	if h := w.chunkHooks.Load(); h != nil && h.Load != nil {
		h.Load(pos, c, fresh)
	}
}

func (w *World) AcquireAsync(pos ChunkPos) <-chan *Chunk {
	if c := w.holdLoaded(pos); c != nil {
		ch := make(chan *Chunk, 1)
		ch <- c
		return ch
	}
	done := make(chan *Chunk, 1)
	w.exec.submitChunk(func() {
		w.prepareChunk(pos, done)
	})
	return done
}

func (w *World) AcquireMany(pos []ChunkPos) <-chan *Chunk {
	chans := make([]<-chan *Chunk, len(pos))
	for i, p := range pos {
		chans[i] = w.AcquireAsync(p)
	}
	out := make(chan *Chunk, len(pos))
	go func() {
		defer close(out)
		for _, ch := range chans {
			out <- <-ch
		}
	}()
	return out
}

// insert, light. Only the insert takes the write lock (readyChunk,
func (w *World) prepareChunk(pos ChunkPos, done chan *Chunk) {
	if c := w.holdLoaded(pos); c != nil {
		done <- c
		return
	}

	c, motion, fresh := w.readyChunk(pos)
	c, _ = w.insertChunk(pos, c, motion, fresh)
	done <- c
}

func (w *World) Release(pos ChunkPos) { w.release(pos, nil) }

func (w *World) ReleaseWait(pos ChunkPos, done *sync.WaitGroup) { w.release(pos, done) }

func (w *World) release(pos ChunkPos, done *sync.WaitGroup) {
	if w.dropHold(pos) {
		return
	}
	w.mu.Lock()
	loaded, ok := w.chunks[pos]
	if !ok {
		w.mu.Unlock()
		return
	}
	if loaded.users.Add(-1) > 0 {
		w.mu.Unlock()
		return
	}
	// A near-cache Touch can mark the chunk even while mu is held.
	gen := loaded.dirtyGen.Load()
	if gen == loaded.savedGen.Load() && loaded.dirtyGen.CompareAndSwap(gen, unloadedGen) {
		w.removeChunk(pos, loaded)
		w.mu.Unlock()
		w.forgetChunkPacket(loaded.chunk)
		return
	}
	chunk := loaded.chunk
	w.mu.Unlock()
	save := func() {
		w.unloadSaved(pos, chunk, gen)
	}
	w.exec.submitIOTracked(done, save)
}

// dropHold is a release's fast path: under the read lock, drop one hold of a
func (w *World) dropHold(pos ChunkPos) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.loadedAt(pos)
	if !ok {
		return true
	}
	for {
		n := loaded.users.Load()
		if n <= 1 {
			return false
		}
		if loaded.users.CompareAndSwap(n, n-1) {
			return true
		}
	}
}

// missed (a click, or a dispense's give-back, under a block entity's lock)
func (w *World) unloadSaved(pos ChunkPos, chunk *Chunk, gen uint64) {
	for range saveTries {
		w.mu.RLock()
		l, ok := w.chunks[pos]
		w.mu.RUnlock()
		if !ok || l.chunk != chunk {
			return
		}
		if _, err := w.saveLoaded(pos, l, gen); err != nil {
			slog.Error("could not save chunk, keeping it in memory",
				"x", pos.X, "z", pos.Z, "error", err)
			w.reportSaveFailure()
			return
		}
		w.mu.Lock()
		l, ok = w.chunks[pos]
		if !ok || l.chunk != chunk || l.users.Load() > 0 {
			w.mu.Unlock()
			return
		}
		if l.dirtyGen.CompareAndSwap(gen, unloadedGen) {
			w.removeChunk(pos, l)
			w.mu.Unlock()
			w.forgetChunkPacket(chunk)
			return
		}
		gen = l.dirtyGen.Load()
		w.mu.Unlock()
	}
}

// removeChunk drops a chunk from the loaded world. The caller holds mu.
func (w *World) removeChunk(pos ChunkPos, loaded *loadedChunk) {
	w.removeChunkBlockEntities(loaded.chunk)
	w.dropChunkTicks(pos)
	w.dropNear(pos, loaded)
	delete(w.chunks, pos)
	touches, comparators, crossings := loaded.chunk.redstoneBlockCounts()
	if crossings != 0 {
		w.portalBlocks.Add(-int64(crossings))
	}
	w.touchBlocks -= touches
	if comparators != 0 {
		w.comparatorBlocks.Add(-int64(comparators))
	}
	w.chunkSet.Add(1)
	delete(w.tickingChunks, pos)
	w.chunkUnloaded(pos, loaded.chunk)
}

func (c *Chunk) redstoneBlockCounts() (touches, comparators, crossings int) {
	for i := range c.sections {
		touches += int(c.sections[i].touches.Load())
		comparators += int(c.sections[i].comparators)
		crossings += int(c.sections[i].crossings)
	}
	return touches, comparators, crossings
}

var isCrossingBlock = registry.BlocksOf(func(b registry.Block) bool {
	return b == registry.BlockNetherPortal || b == registry.BlockEndPortal || b == registry.BlockEndGateway
})

func (w *World) HasPortalBlocks() bool { return w.portalBlocks.Load() != 0 }

func (w *World) LoadedChunks() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return len(w.chunks)
}

func (w *World) ChunkLoaded(pos ChunkPos) bool {
	if w.nearAt(pos) != nil {
		return true
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	_, ok := w.chunks[pos]
	return ok
}

func (w *World) FreshlyGenerated(pos ChunkPos) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	return ok && loaded.fresh
}

func (w *World) MarkDirty(pos ChunkPos) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if loaded, ok := w.chunks[pos]; ok {
		loaded.markDirty()
	}
}

func (w *World) ChunkDirty(pos ChunkPos) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	return ok && loaded.dirtyGen.Load() > loaded.savedGen.Load()
}

func (w *World) ForcedGeneration() uint64 { return w.forcedGen.Load() }

func (w *World) ChunkSetVersion() uint64 { return w.chunkSet.Load() }

func (w *World) LoadedChunkPositions() []ChunkPos {
	return w.AppendLoadedChunkPositions([]ChunkPos{})
}

func (w *World) AppendLoadedChunkPositions(dst []ChunkPos) []ChunkPos {
	w.mu.RLock()
	defer w.mu.RUnlock()
	dst = slices.Grow(dst, len(w.chunks))
	for pos := range w.chunks {
		dst = append(dst, pos)
	}
	return dst
}

func (w *World) ChunkLightReady(pos ChunkPos) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.loadedAt(pos)
	if !ok {
		return false
	}
	return loaded.chunk.lightCorrect
}

func (w *World) FlushSaves() {
	w.exec.waitIO()
	w.logEntityWriteRetries()
}

func (w *World) DrainSaves() {
	w.exec.drainIO()
	w.logEntityWriteRetries()
}

func (w *World) SetBlock(x, y, z int32, state uint16) bool {
	_, ok := w.SwapBlock(x, y, z, state)
	return ok
}

func (w *World) inBuildHeight(y int32) bool {
	return contains(y) && y >= w.dim.minY && y < w.dim.minY+w.dim.height
}

// under the same lock as the write.
func (w *World) SwapBlock(x, y, z int32, state uint16) (old uint16, changed bool) {
	if w.IsDebug() || !w.inBuildHeight(y) {
		return 0, false
	}
	pos := ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))}
	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return 0, false
	}
	old = loaded.chunk.BlockAt(x&15, y, z&15)
	if old == state {
		return old, false
	}
	loaded.chunk.SetBlock(x&15, y, z&15, state)
	w.updateRedstoneBlockCounts(old, state)
	if w.journaling {
		w.journal = append(w.journal, journalEntry{x, y, z, old, state})
	}
	if be := loaded.chunk.blockEntity(x, y, z); be != nil {
		be.StateWritten()
	}
	if old != airState && shulkerBoxBlocks[registry.BlockOf(old)] {
		w.shulkerLidsOpen.Delete([3]int32{x, y, z})
	}
	w.updateMotion(loaded, x&15, y, z&15, state)
	w.updateSurface(loaded, x&15, y, z&15, state)
	w.afterWrite(loaded)
	return old, true
}

type journalEntry struct {
	x, y, z  int32
	old, new uint16
}

func (w *World) JournalStart() {
	w.mu.Lock()
	w.journaling, w.journal = true, w.journal[:0]
	w.mu.Unlock()
}

func (w *World) JournalStop() (cells [][3]int32, olds, news []uint16) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.journaling = false
	for _, e := range w.journal {
		cells = append(cells, [3]int32{e.x, e.y, e.z})
		olds = append(olds, e.old)
		news = append(news, e.new)
	}
	w.journal = w.journal[:0]
	return cells, olds, news
}

// SetBlock and SetBlocks; the caller holds w.mu.
func (w *World) afterWrite(loaded *loadedChunk) {
	loaded.chunk.stale = true
	loaded.chunk.writes++
	loaded.containerGen.Add(1)
	loaded.markDirty()
}

// w.mu.
func (w *World) updateMotion(loaded *loadedChunk, lx, y, lz int32, state uint16) {
	if loaded.motion == nil || !contains(y) {
		return
	}
	h := &loaded.motion[lx][lz]
	switch {
	case y < *h:
	case motionBlockingByState[state]:
		*h = y
	case y == *h:
		*h = w.motionHeightFrom(loaded.chunk, lx, lz, y-1)
	}
}

// it, air over the surface walks down to the next block. The caller holds w.mu.
func (w *World) updateSurface(loaded *loadedChunk, lx, y, lz int32, state uint16) {
	s := loaded.surface.Load()
	if s == nil || !contains(y) {
		return
	}
	h := &s[lx][lz]
	cur := atomic.LoadInt32(h)
	switch {
	case state != airState && y > cur:
		atomic.StoreInt32(h, y)
	case state == airState && y == cur:
		// One store of the final height: a lock-free reader never sees the
		next := w.dim.minY - 1
		for y--; y >= worldMinY; y-- {
			if loaded.chunk.BlockAt(lx, y, lz) != airState {
				next = y
				break
			}
		}
		atomic.StoreInt32(h, next)
	}
}

// explosion's crater): one write-lock hold and one stale and dirty mark per
func (w *World) SetBlocks(changes []BlockChange) []BlockChange {
	if len(changes) == 0 || w.IsDebug() {
		return nil
	}
	var applied []BlockChange
	var touchedBuf [16]*loadedChunk
	touched := touchedBuf[:0]
	var seen map[*loadedChunk]struct{}
	var lastPos ChunkPos
	var lastLoaded *loadedChunk
	var lastTouched bool
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, ch := range changes {
		if !w.inBuildHeight(ch.Y) {
			continue
		}
		pos := ChunkPos{X: ch.X >> 4, Z: ch.Z >> 4}
		var loaded *loadedChunk
		if lastLoaded != nil && pos == lastPos {
			loaded = lastLoaded
		} else {
			var ok bool
			loaded, ok = w.chunks[pos]
			if !ok {
				continue
			}
			lastPos = pos
			lastLoaded = loaded
			lastTouched = false
		}
		lx, lz := ch.X&15, ch.Z&15
		old := loaded.chunk.BlockAt(lx, ch.Y, lz)
		if old == ch.State {
			continue
		}
		if applied == nil {
			applied = make([]BlockChange, 0, len(changes)-i)
		}
		applied = append(applied, BlockChange{X: ch.X, Y: ch.Y, Z: ch.Z, State: old})
		if !lastTouched {
			if seen != nil {
				if _, ok := seen[loaded]; !ok {
					seen[loaded] = struct{}{}
					touched = append(touched, loaded)
				}
			} else if !slices.Contains(touched, loaded) {
				if len(touched) == len(touchedBuf) {
					seen = make(map[*loadedChunk]struct{}, len(touched)*2)
					for _, t := range touched {
						seen[t] = struct{}{}
					}
					seen[loaded] = struct{}{}
				}
				touched = append(touched, loaded)
			}
			lastTouched = true
		}
		loaded.chunk.SetBlock(lx, ch.Y, lz, ch.State)
		w.updateRedstoneBlockCounts(old, ch.State)
		if be := loaded.chunk.blockEntity(ch.X, ch.Y, ch.Z); be != nil {
			be.StateWritten()
		}
		if old != airState && shulkerBoxBlocks[registry.BlockOf(old)] {
			w.shulkerLidsOpen.Delete([3]int32{ch.X, ch.Y, ch.Z})
		}
		w.updateMotion(loaded, lx, ch.Y, lz, ch.State)
		w.updateSurface(loaded, lx, ch.Y, lz, ch.State)
	}
	for _, loaded := range touched {
		w.afterWrite(loaded)
	}
	return applied
}

func (w *World) updateRedstoneBlockCounts(old, state uint16) {
	oldBlock, block := registry.BlockOf(old), registry.BlockOf(state)
	if oldBlock == block {
		return
	}
	before, after := isTouchBlock[oldBlock], isTouchBlock[block]
	switch {
	case after && !before:
		w.touchBlocks++
	case before && !after:
		w.touchBlocks--
	}
	switch {
	case isCrossingBlock[block] && !isCrossingBlock[oldBlock]:
		w.portalBlocks.Add(1)
	case isCrossingBlock[oldBlock] && !isCrossingBlock[block]:
		w.portalBlocks.Add(-1)
	}
	switch {
	case block == registry.BlockComparator:
		w.comparatorBlocks.Add(1)
	case oldBlock == registry.BlockComparator:
		w.comparatorBlocks.Add(-1)
	}
}

func (w *World) Touch(x, y, z int32) {
	w.touchContainers([3]int32{x, y, z}, nil)
}

func (w *World) TouchContainerPair(first, second [3]int32) {
	w.touchContainers(first, &second)
}

func (w *World) touchContainers(first [3]int32, second *[3]int32) {
	pos := ChunkPos{X: first[0] >> 4, Z: first[2] >> 4}
	if w.comparatorBlocks.Load() == 0 {
		w.touchContainerChunk(pos)
		if second != nil {
			other := ChunkPos{X: second[0] >> 4, Z: second[2] >> 4}
			if other != pos {
				w.touchContainerChunk(other)
			}
		}
		return
	}
	tick := w.timeWorld().worldAge.Load()
	w.mu.Lock()
	defer w.mu.Unlock()
	wake := w.comparatorBlocks.Load() != 0
	w.touchContainerAt(first, pos, tick, wake)
	if second != nil {
		w.touchContainerAt(*second, ChunkPos{X: second[0] >> 4, Z: second[2] >> 4}, tick, wake)
	}
}

func (w *World) touchContainerChunk(pos ChunkPos) {
	if loaded := w.nearAt(pos); loaded != nil && loaded.markDirty() {
		return
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if loaded := w.chunks[pos]; loaded != nil {
		loaded.markDirty()
	}
}

// touchContainerAt requires w.mu for writing.
func (w *World) touchContainerAt(at [3]int32, pos ChunkPos, tick int64, wake bool) {
	if loaded, ok := w.loadedAt(pos); ok {
		loaded.markDirty()
		if wake {
			w.containerChanges = append(w.containerChanges, containerChange{pos: at, tick: tick})
		}
	}
}

func packPos(p posKey) uint64 {
	return uint64(p[0]&0x3FFFFFF)<<38 | uint64(p[2]&0x3FFFFFF)<<12 | uint64(p[1]&0xFFF)
}

func (w *World) takeContainerChanges() []containerChange {
	w.mu.Lock()
	defer w.mu.Unlock()
	changes := w.containerChanges
	w.containerChanges, w.containerChangesSpare = w.containerChangesSpare[:0], changes
	if w.comparatorBlocks.Load() == 0 {
		return nil
	}
	changes = w.filterContainerChanges(changes)
	if len(changes) < 2 {
		return changes
	}
	seen := w.containerChangeSeen
	if seen == nil {
		seen = make(map[uint64]int, len(changes))
		w.containerChangeSeen = seen
	}
	clear(seen)
	unique := changes[:0]
	for _, c := range changes {
		key := packPos(c.pos)
		if i, ok := seen[key]; ok {
			if c.tick < unique[i].tick {
				unique[i].tick = c.tick
			}
			continue
		}
		seen[key] = len(unique)
		unique = append(unique, c)
	}
	return unique
}

// The caller holds w.mu.
func (w *World) filterContainerChanges(changes []containerChange) []containerChange {
	kept := changes[:0]
	for _, c := range changes {
		if w.comparatorNear(c.pos) {
			kept = append(kept, c)
		}
	}
	return kept
}

// holds a comparator in pos's section. The caller holds w.mu.
func (w *World) comparatorNear(pos posKey) bool {
	if !contains(pos[1]) {
		return false
	}
	si := (pos[1] - worldMinY) / sectionSize
	for cx := (pos[0] - 3) >> 4; cx <= (pos[0]+3)>>4; cx++ {
		for cz := (pos[2] - 3) >> 4; cz <= (pos[2]+3)>>4; cz++ {
			if l, ok := w.loadedAt(ChunkPos{X: cx, Z: cz}); ok && l.chunk.sections[si].comparators != 0 {
				return true
			}
		}
	}
	return false
}

func (w *World) QueuePlacementTicks(positions [][3]int32) {
	if len(positions) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pendingGenerated = append(w.pendingGenerated, positions...)
}

func (w *World) takePendingGenerated() []posKey {
	w.mu.Lock()
	defer w.mu.Unlock()
	ticks := w.pendingGenerated
	w.pendingGenerated = nil
	return ticks
}

// world's queue in world coordinates. The caller holds w.mu.
func (w *World) queueGeneratedTicks(c *Chunk) {
	for _, p := range c.pendingGenerated {
		w.pendingGenerated = append(w.pendingGenerated, posKey{c.x*sectionSize + p[0], p[1], c.z*sectionSize + p[2]})
	}
}

func (w *World) Relight(x, z int32) []LightChange {
	return w.relightArea(x, z, x, z)
}

func (w *World) LightMarkedIn(minX, minZ, maxX, maxZ int32) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.lightDirtyIn(addClamped(minX, -lightRadius), addClamped(minZ, -lightRadius),
		addClamped(maxX, lightRadius), addClamped(maxZ, lightRadius), false)
}

// radius) with no lock: a relight takes tens of milliseconds, and under the
func (w *World) relightArea(minX, minZ, maxX, maxZ int32) []LightChange {
	wipeMinX, wipeMinZ := addClamped(minX, -lightRadius), addClamped(minZ, -lightRadius)
	wipeMaxX, wipeMaxZ := addClamped(maxX, lightRadius), addClamped(maxZ, lightRadius)
	lock := heldLock{mu: &w.mu}
	defer lock.unlock()
	for try := 0; ; try++ {
		locked := try == relightTries
		if locked {
			lock.lock()
		} else {
			lock.rlock()
		}
		if !w.lightDirtyIn(wipeMinX, wipeMinZ, wipeMaxX, wipeMaxZ, false) {
			return nil
		}
		cells, incremental := w.dirtyCells(wipeMinX, wipeMinZ, wipeMaxX, wipeMaxZ)
		var shadow *lightShadow
		if incremental {
			cMinX, cMinZ, cMaxX, cMaxZ := cellsBox(cells)
			shadow = w.newLightShadow(
				min(addClamped(cMinX, -lightRadius-1), wipeMinX), min(addClamped(cMinZ, -lightRadius-1), wipeMinZ),
				max(addClamped(cMaxX, lightRadius+1), wipeMaxX), max(addClamped(cMaxZ, lightRadius+1), wipeMaxZ))
		} else {
			shadow = w.newLightShadow(addClamped(wipeMinX, -lightRadius), addClamped(wipeMinZ, -lightRadius),
				addClamped(wipeMaxX, lightRadius), addClamped(wipeMaxZ, lightRadius))
		}
		if !locked {
			lock.unlock()
		}

		if incremental {
			shadow.w.relightCells(cells)
		} else {
			shadow.w.relightBox(wipeMinX, wipeMinZ, wipeMaxX, wipeMaxZ)
		}
		var changed []LightChange
		if !locked {
			if w.relightComputed != nil {
				w.relightComputed()
			}
			lock.lock()
		}
		installed := locked || shadow.current(w)
		if installed {
			if incremental {
				w.lightDirtyIn(wipeMinX, wipeMinZ, wipeMaxX, wipeMaxZ, true)
			} else {
				w.lightDirtyIn(minX, minZ, maxX, maxZ, true)
			}
			changed = shadow.install()
		}
		lock.unlock()
		shadow.release(installed)
		if installed {
			return changed
		}
	}
}

// marks if clear. The caller holds w.mu.
func (w *World) lightDirtyIn(minX, minZ, maxX, maxZ int32, clear bool) bool {
	dirty := false
	for cx := floorDiv(minX, sectionSize); cx <= floorDiv(maxX, sectionSize); cx++ {
		for cz := floorDiv(minZ, sectionSize); cz <= floorDiv(maxZ, sectionSize); cz++ {
			loaded, ok := w.chunks[ChunkPos{cx, cz}]
			if !ok {
				continue
			}
			c := loaded.chunk
			lx0, lx1 := max(minX-cx*16, 0), min(maxX-cx*16, 15)
			lz0, lz1 := max(minZ-cz*16, 0), min(maxZ-cz*16, 15)
			mask := uint16(0xFFFF<<lz0) & uint16(0xFFFF>>(15-lz1))
			cleared := false
			for lx := lx0; lx <= lx1; lx++ {
				if c.lightDirty[lx]&mask == 0 {
					continue
				}
				if !clear {
					return true
				}
				dirty, cleared = true, true
				c.lightDirty[lx] &^= mask
			}
			if cleared {
				c.dropLightCells(lx0, lx1, lz0, lz1)
			}
		}
	}
	return dirty
}

func (w *World) RelightAsync(x, z int32) <-chan []LightChange {
	return w.RelightAreaAsync(x, z, x, z)
}

// A near-cache hit takes no lock: the slot, the section's array and its word
func (w *World) BlockAt(x, y, z int32) uint16 {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	if loaded := w.nearAt(pos); loaded != nil {
		return loaded.chunk.sharedBlockAt(x&15, y, z&15)
	}
	if chunk := w.sharedChunkOnNearMiss(pos); chunk != nil {
		return chunk.sharedBlockAt(x&15, y, z&15)
	}
	return airState
}

// sharedChunkAt returns pos's loaded chunk for lock-free sharedBlockAt reads,
func (w *World) sharedChunkAt(pos ChunkPos) *Chunk {
	if loaded := w.nearAt(pos); loaded != nil {
		return loaded.chunk
	}
	return w.sharedChunkOnNearMiss(pos)
}

func (w *World) sharedChunkOnNearMiss(pos ChunkPos) *Chunk {
	w.mu.RLock()
	loaded, ok := w.chunks[pos]
	if !ok {
		w.mu.RUnlock()
		return nil
	}
	if slot := &w.near[nearIndex(pos)]; slot.Load() != loaded {
		slot.Store(loaded)
	}
	w.mu.RUnlock()
	return loaded.chunk
}

// blockReader reads blocks under one hold of the read lock with a last-chunk
type blockReader struct {
	w      *World
	pos    ChunkPos
	loaded *loadedChunk
}

// readBlocks takes the read lock; the caller must call done.
func (w *World) readBlocks() blockReader {
	w.mu.RLock()
	return blockReader{w: w}
}

func (r *blockReader) done() { r.w.mu.RUnlock() }

// at is World.BlockAt without its own lock.
func (r *blockReader) at(x, y, z int32) uint16 {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	if r.loaded == nil || r.pos != pos {
		loaded, ok := r.w.loadedAt(pos)
		if !ok {
			return airState
		}
		r.pos, r.loaded = pos, loaded
	}
	return r.loaded.chunk.BlockAt(x&15, y, z&15)
}

// conductor is World.ConductorAt without its own block-state lock.
func (r *blockReader) conductor(x, y, z int32) bool {
	return r.w.conductorState(x, y, z, r.at(x, y, z))
}

type SmallBlockBuffer [32]uint16

func (w *World) SmallBlocksIn(x0, y0, z0, x1, y1, z1 int32) (buf SmallBlockBuffer, ok bool) {
	nx, ny, nz := int(x1-x0+1), int(y1-y0+1), int(z1-z0+1)
	if nx*ny*nz > len(buf) {
		return buf, false
	}
	w.BlocksIn(x0, y0, z0, x1, y1, z1, buf[:])
	return buf, true
}

// the box under one read-lock hold, resolving each chunk and section once.
func (w *World) BlocksIn(x0, y0, z0, x1, y1, z1 int32, buf []uint16) []uint16 {
	buf = buf[:0]
	if x1 < x0 || y1 < y0 || z1 < z0 {
		return buf
	}
	ny, nz := int(y1-y0+1), int(z1-z0+1)
	buf = slices.Grow(buf, int(x1-x0+1)*ny*nz)[:int(x1-x0+1)*ny*nz]
	w.mu.RLock()
	defer w.mu.RUnlock()
	for cx := x0 >> 4; cx <= x1>>4; cx++ {
		loX, hiX := max(x0, cx<<4), min(x1, cx<<4|15)
		for cz := z0 >> 4; cz <= z1>>4; cz++ {
			loZ, hiZ := max(z0, cz<<4), min(z1, cz<<4|15)
			width := int(hiZ - loZ + 1)
			loaded, _ := w.loadedAt(ChunkPos{X: cx, Z: cz})
			for dy := 0; dy < ny; {
				y := y0 + int32(dy)
				height := min(16-int(y&15), ny-dy)
				fill := uint16(airState)
				var words *blockWords
				if ly := uint32(y - worldMinY); loaded != nil && ly < worldHeight {
					s := &loaded.chunk.sections[ly>>4]
					fill, words = s.fill, s.blocks.Load()
				}
				for dx := range int(hiX - loX + 1) {
					column := ((int(loX-x0)+dx)*ny+dy)*nz + int(loZ-z0)
					if words == nil {
						for range height {
							row := buf[column : column+width]
							for z := range row {
								row[z] = fill
							}
							column += nz
						}
					} else {
						cell := int(y&15<<8|(loZ&15)<<4|loX&15) + dx
						for range height {
							row := buf[column : column+width]
							for z := range row {
								row[z] = words.get(cell + z*16)
							}
							column += nz
							cell += 256
						}
					}
				}
				dy += height
			}
		}
	}
	return buf
}

func (w *World) BiomeAt(x, y, z int32) string {
	return w.Biome(x, y, z).Name()
}

func (w *World) Biome(x, y, z int32) registry.Biome { return w.biome(x, y, z, nil) }

func (w *World) biome(x, y, z int32, origin *loadedChunk) registry.Biome {
	minQY, maxQY := w.MinY()>>2, (w.MinY()+w.Height()-1)>>2
	if b, ok := w.loadedZoomBiome(x, y, z, minQY, maxQY, origin); ok {
		return b
	}
	qx, qy, qz := levelgen.ZoomedQuart(w.timeWorld().zoomSeed, x, y, z)
	qy = min(max(qy, minQY), maxQY)
	if b := w.NoiseBiome(qx*4, qy*4, qz*4); b != registry.NoBiome {
		return b
	}
	sampler, ok := w.gen.(BiomeSampler)
	if !ok {
		return registry.NoBiome
	}
	b, _ := registry.BiomeByName(sampler.NewBiomeProbe()(qx, qy, qz))
	return b
}

func (w *World) loadedZoomBiome(x, y, z, minQY, maxQY int32, origin *loadedChunk) (registry.Biome, bool) {
	px, py, pz := levelgen.ZoomParent(x, y, z)
	low, high := min(max(py, minQY), maxQY), min(max(py+1, minQY), maxQY)
	var grid *biomeSnapshot
	if px>>2 == (px+1)>>2 && pz>>2 == (pz+1)>>2 && low>>2 == high>>2 {
		loaded := w.spawnBiomeChunk(ChunkPos{X: px >> 2, Z: pz >> 2}, origin)
		if loaded == nil {
			return registry.NoBiome, false
		}
		grid = w.rawBiomeGrid(&loaded.chunk.sections[(low*4-worldMinY)/16])
		if grid.cells == nil {
			return registry.Biome(grid.uniform), true
		}
		if b, ok := grid.cornersAgree(px&3, low, pz&3, high, nil); ok {
			return registry.Biome(b), true
		}
	}
	qx, qy, qz := levelgen.ZoomedQuart(w.timeWorld().zoomSeed, x, y, z)
	qy = min(max(qy, minQY), maxQY)
	if grid == nil {
		loaded := w.spawnBiomeChunk(ChunkPos{X: qx >> 2, Z: qz >> 2}, origin)
		if loaded == nil {
			return registry.NoBiome, false
		}
		grid = w.rawBiomeGrid(&loaded.chunk.sections[(qy*4-worldMinY)/16])
	}
	b := registry.Biome(grid.at(qx&3, qy, qz&3))
	if b == registry.NoBiome {
		for i := range 4 {
			if w.spawnBiomeChunk(ChunkPos{X: (px + int32(i>>1)) >> 2, Z: (pz + int32(i&1)) >> 2}, origin) == nil {
				return b, false
			}
		}
	}
	return b, true
}

func (w *World) spawnBiomeChunk(pos ChunkPos, origin *loadedChunk) *loadedChunk {
	if origin != nil && pos == origin.pos {
		return origin
	}
	return w.biomeChunk(pos)
}

func (w *World) NoiseBiome(x, y, z int32) registry.Biome {
	pos := ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))}
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return registry.NoBiome
	}
	return registry.Biome(loaded.chunk.BiomeAt(x&15, y, z&15))
}

func (w *World) FortressAt(x, y, z int32) (inBounds, inPiece bool) {
	if g, ok := w.gen.(interface {
		FortressAt(x, y, z int32) (bool, bool)
	}); ok {
		return g.FortressAt(x, y, z)
	}
	return false, false
}

func (w *World) InhabitedTime(x, z int32) int64 {
	pos := ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))}
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return 0
	}
	return loaded.chunk.inhabitedTime
}

func (w *World) InhabitTime(pos []ChunkPos) {
	if len(pos) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, p := range pos {
		if loaded, ok := w.chunks[p]; ok {
			loaded.chunk.inhabitedTime++
		}
	}
}

func (w *World) SetDropUntouchedChunks(drop bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dropUntouched = drop
}

// computed per chunk on first ask with one hold rather than a lock per block,
func (w *World) SurfaceHeight(x, z int32) int32 {
	empty := w.dim.minY - 1
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	lx, lz := x&15, z&15
	if l := w.nearAt(pos); l != nil {
		if s := l.surface.Load(); s != nil {
			return atomic.LoadInt32(&s[lx][lz])
		}
	}

	// The scan reads the whole chunk, so it runs under the read lock and the
	for range surfaceTries {
		w.mu.RLock()
		loaded, ok := w.chunks[pos]
		if !ok {
			w.mu.RUnlock()
			return empty
		}
		if s := loaded.surface.Load(); s != nil {
			h := atomic.LoadInt32(&s[lx][lz])
			w.mu.RUnlock()
			return h
		}
		writes := loaded.chunk.writes
		surface := scanSurface(loaded.chunk, empty)
		w.mu.RUnlock()

		w.mu.Lock()
		if cur, ok := w.chunks[pos]; ok && cur == loaded && loaded.surface.Load() == nil && loaded.chunk.writes == writes {
			loaded.surface.Store(surface)
		}
		w.mu.Unlock()
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return empty
	}
	s := loaded.surface.Load()
	if s == nil {
		s = scanSurface(loaded.chunk, empty)
		loaded.surface.Store(s)
	}
	return atomic.LoadInt32(&s[lx][lz])
}

// surfaceTries bounds SurfaceHeight's scans under the read lock.
const surfaceTries = 3

func scanSurface(c *Chunk, empty int32) *[16][16]int32 {
	surface := new([16][16]int32)
	var found [16][16]bool
	for lx := range surface {
		for lz := range surface[lx] {
			surface[lx][lz] = empty
		}
	}
	left := 16 * 16
	for i := len(c.sections) - 1; i >= 0 && left > 0; i-- {
		if c.sections[i].isUniform(airState) {
			continue
		}
		bottom := worldMinY + int32(i)*sectionSize
		for lx := range int32(16) {
			for lz := range int32(16) {
				if found[lx][lz] {
					continue
				}
				for y := bottom + sectionSize - 1; y >= bottom; y-- {
					if c.BlockAt(lx, y, lz) != airState {
						surface[lx][lz], found[lx][lz] = y, true
						left--
						break
					}
				}
			}
		}
	}
	return surface
}

func (w *World) Save() {
	w.logEntityWriteRetries()
	if w.levelDat {
		if compound := w.syncLevelData(); compound == nil {
			slog.Error("could not save level.dat", "error", "level data has no compound to write")
		} else if err := writeLevelCompound(w.dir, compound); err != nil {
			slog.Error("could not save level.dat", "error", err)
		} else {
			w.timeMu.Lock()
			w.level.existed = true
			w.timeMu.Unlock()
		}

		if err := w.saveGameRules(); err != nil {
			slog.Error("could not save game_rules.dat", "error", err)
		}
		if err := w.saveClocks(); err != nil {
			slog.Error("could not save world_clocks.dat", "error", err)
		}
		if err := w.saveWeather(); err != nil {
			slog.Error("could not save weather.dat", "error", err)
		}
		if err := w.ensureWorldGen(); err != nil {
			slog.Error("could not save world_gen_settings.dat", "error", err)
		}
	}

	if w.ownRules {
		if err := w.saveGameRules(); err != nil {
			slog.Error("could not save game_rules.dat", "dimension", w.dimName, "error", err)
		}
	}

	if w.ruleSource != nil {
		w.SavePluginMeta()
	}
	w.saveForcedChunks()

	w.mu.Lock()
	type saving struct {
		loaded *loadedChunk
		gen    uint64
	}
	dirty := make(map[ChunkPos]saving, len(w.chunks))
	for pos, loaded := range w.chunks {
		if gen := loaded.dirtyGen.Load(); gen > loaded.savedGen.Load() {
			dirty[pos] = saving{loaded, gen}
		}
	}
	w.mu.Unlock()

	saved := 0
	for pos, pending := range dirty {
		// saveLoaded shares the chunk's save lock and generation with unload
		written, err := w.saveLoaded(pos, pending.loaded, pending.gen)
		if err != nil {
			slog.Error("could not save chunk", "x", pos.X, "z", pos.Z, "error", err)
			w.reportSaveFailure()
			continue
		}
		if written {
			saved++
		}
	}
	if saved > 0 {
		slog.Info("saved chunks", "chunks", saved)
	}
}

func (w *World) Close() error {
	if w.exec != nil {
		w.exec.stop()
	}
	entityErr := w.retryEntityWrites()
	if g, ok := w.gen.(ProtoGenerator); ok {
		g.FlushProtos()
	}
	w.regionMu.Lock()
	defer w.regionMu.Unlock()
	err := errors.Join(entityErr, w.regions.close(), w.entityRegions.close())
	w.regions = nil
	w.entityRegions = nil
	return err
}

func (w *World) RegionFileCounts() (chunks, entities int) {
	w.regionMu.Lock()
	defer w.regionMu.Unlock()
	return w.regions.len(), w.entityRegions.len()
}

func (w *World) loadChunk(pos ChunkPos) (*Chunk, error) {
	var chunk *Chunk
	_, err := w.withChunkRoot(pos, false, func(root nbt.Compound) (err error) {
		dropOldBlendingData(root, w.dimName)
		if chunk, err = decodeChunkNBT(root); err == nil && chunk != nil {
			chunk.rewriteOnLoad, err = w.moveChunkEntities(pos, root)
			if chunk.rewriteOnLoad {
				chunk.carriedEntities = nbt.List{}
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if chunk != nil {
		w.encodeChunk(chunk)
	}
	return chunk, nil
}

func (w *World) withChunkRoot(pos ChunkPos, peek bool, read func(root nbt.Compound) error) (found bool, err error) {
	rx, rz := regionCoords(pos)
	path := regionFilePath(w.storage, rx, rz)
	if _, err := os.Stat(path); err != nil {
		if peek && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		return false, nil
	}
	open, readRecord := w.region, (*regionFile).readChunk
	if peek {
		open, readRecord = w.peekRegion, (*regionFile).peekChunk
	}
	rf, err := open(rx, rz)
	if err != nil {
		return false, err
	}
	defer w.releaseRegion(rf)
	index := regionIndex(pos.X, pos.Z)
	data, err := readRecord(rf, pos)
	if err != nil {
		return false, err
	}
	if data == nil {
		return false, nil
	}
	root, err := decodeRoot(data)
	if err == nil {
		relocateChunkRoot(root, pos)
		err = read(root)
	}
	if err != nil {
		if !peek {
			rf.markUnreadable(index)
		}
		return false, fmt.Errorf("chunk (%d,%d): %w", pos.X, pos.Z, err)
	}
	return true, nil
}

func decodeRoot(data []byte) (nbt.Compound, error) {
	_, tag, err := nbt.DecodeOrderedFields(data, "block_entities", "Entities")
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	root, ok := nbt.CompoundView(tag)
	if !ok {
		return nil, fmt.Errorf("root is a %s, want a compound", tag.Type())
	}
	return root, nil
}

var saveBuffers = sync.Pool{New: func() any { return new([]byte) }}

const saveTries = 8

// already written. Holding the chunk's save lock across encode and write
func (w *World) saveLoaded(pos ChunkPos, l *loadedChunk, gen uint64) (bool, error) {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	if gen <= l.savedGen.Load() {
		return false, nil
	}
	if l.fresh {
		if err := w.saveGeneratedEntities(pos, l.chunk); err != nil {
			return false, err
		}
	}
	written, err := w.saveChunk(pos, l.chunk)
	if err != nil {
		return written, err
	}
	l.savedGen.Store(gen)
	return written, nil
}

func (w *World) TakeGeneratedEntities(pos ChunkPos) []nbt.Compound {
	w.mu.Lock()
	loaded := w.chunks[pos]
	if loaded != nil && len(loaded.chunk.generatedEntities) > 0 {
		tags := loaded.chunk.generatedEntities
		loaded.chunk.generatedEntities = nil
		w.mu.Unlock()
		return tags
	}
	w.mu.Unlock()
	if eg, ok := w.gen.(EntityGenerator); ok {
		return eg.GeneratedEntities(pos)
	}
	return nil
}

func (w *World) saveGeneratedEntities(pos ChunkPos, c *Chunk) error {
	w.mu.RLock()
	generated := c.generatedEntities
	w.mu.RUnlock()
	if len(generated) == 0 {
		if eg, ok := w.gen.(EntityGenerator); ok {
			generated = eg.GeneratedEntities(pos)
		}
	}
	if len(generated) == 0 {
		return nil
	}
	if _, has, err := w.LoadChunkEntities(pos); err != nil {
		return err
	} else if !has {
		tags := make([]nbt.Tag, len(generated))
		for i, c := range generated {
			tags[i] = c
		}
		if err := w.SaveChunkEntities(pos, tags); err != nil {
			return err
		}
	}
	w.mu.Lock()
	c.generatedEntities = nil
	w.mu.Unlock()
	return nil
}

// Block entities are read in two phases because of the lock order (entity
func (w *World) saveChunk(pos ChunkPos, c *Chunk) (bool, error) {
	gameTime, _ := w.Time()
	c.lastUpdate = gameTime
	for range saveTries {
		ticks := w.ticksOfChunk(pos)
		w.mu.RLock()
		own := c.blockEntities()
		w.mu.RUnlock()
		live := encodeBlockEntities(own)

		w.mu.RLock()
		if !slices.Equal(c.blockEntities(), own) {
			w.mu.RUnlock()
			continue
		}
		root, err := encodeChunkNBTWith(c, live, ticks)
		if err != nil {
			w.mu.RUnlock()
			return false, fmt.Errorf("encode chunk (%d,%d): %w", pos.X, pos.Z, err)
		}
		root = w.clipChunkNBT(root)
		buf := saveBuffers.Get().(*[]byte)
		data, err := nbt.AppendEncode((*buf)[:0], "", root)
		w.mu.RUnlock()
		if err != nil {
			saveBuffers.Put(buf)
			return false, fmt.Errorf("serialize chunk (%d,%d): %w", pos.X, pos.Z, err)
		}
		if gate := w.chunkWriteGate.Load(); gate != nil {
			(*gate)()
		}
		rx, rz := regionCoords(pos)
		rf, err := w.region(rx, rz)
		if err != nil {
			saveBuffers.Put(buf)
			return false, err
		}
		err = rf.writeChunk(pos, data)
		w.releaseRegion(rf)
		if err == nil {
			w.lodestones.drop(pos)
		}
		*buf = data
		saveBuffers.Put(buf)
		return err == nil, skipUnreadable(err, "chunk", pos)
	}
	return false, fmt.Errorf("chunk (%d,%d) kept changing while it was saved", pos.X, pos.Z)
}

// done, so the caller drops its copy rather than retrying. Deliberately unlike
func skipUnreadable(err error, what string, pos ChunkPos) error {
	if errors.Is(err, errUnreadable) {
		slog.Error("not saving a "+what+" whose stored data could not be read",
			"x", pos.X, "z", pos.Z, "error", err)
		return nil
	}
	return err
}

func (w *World) region(rx, rz int32) (*regionFile, error) {
	w.regionMu.Lock()
	defer w.regionMu.Unlock()
	return w.regions.get(rx, rz)
}

func (w *World) peekRegion(rx, rz int32) (*regionFile, error) {
	w.regionMu.Lock()
	defer w.regionMu.Unlock()
	return w.regions.getWith(rx, rz, func(rx, rz int32) (*regionFile, error) {
		return peekRegion(regionFilePath(w.storage, rx, rz), w.saveFormat)
	})
}

func (w *World) releaseRegion(rf *regionFile) {
	w.regionMu.Lock()
	defer w.regionMu.Unlock()
	w.regions.release(rf)
}

func (w *World) SetChunkGenerationGate(gate func(ChunkPos)) {
	if gate == nil {
		w.chunkGenerationGate.Store(nil)
	} else {
		w.chunkGenerationGate.Store(&gate)
	}
}

// writes, with no lock held; nil removes it. It lets a test hold a save open.
func (w *World) SetChunkWriteGate(gate func()) {
	if gate == nil {
		w.chunkWriteGate.Store(nil)
		return
	}
	w.chunkWriteGate.Store(&gate)
}

func (w *World) SetSaveFormat(compression string, sync bool) error {
	format, err := parseSaveFormat(compression, sync)
	if err != nil {
		return err
	}
	w.regionMu.Lock()
	w.saveFormat = format
	w.regionMu.Unlock()
	return nil
}

func (w *World) SeedDice(seed int64) {
	w.diceMu.Lock()
	defer w.diceMu.Unlock()
	w.dice = rand.New(rand.NewPCG(uint64(seed), 0))
}

func (w *World) rollN(n int) int {
	w.diceMu.Lock()
	defer w.diceMu.Unlock()
	return w.dice.IntN(n)
}

func relocateChunkRoot(root nbt.Compound, pos ChunkPos) {
	holder := root
	if level, ok := nbt.Get[nbt.Compound](root, "Level"); ok {
		holder = level
	}
	x, _ := nbt.IntField(holder, "xPos")
	z, _ := nbt.IntField(holder, "zPos")
	if x == pos.X && z == pos.Z {
		return
	}
	slog.Error("chunk file is in the wrong location; relocating",
		"expected", pos, "got", ChunkPos{x, z})
	holder["xPos"] = nbt.Int(pos.X)
	holder["zPos"] = nbt.Int(pos.Z)
}

func readSavedVersion(dir string, level *LevelData) string {
	raw := level.raw
	if !level.existed {
		raw = nil
		for _, name := range []string{levelDatFile, levelDatBackupFile} {
			if tag, err := readLevelFile(dir, name); err == nil {
				raw = tag
				break
			}
		}
	}
	v, _ := nbt.Get[nbt.Compound](raw, "Version")
	name, _ := nbt.Get[nbt.String](v, "Name")
	return string(name)
}
