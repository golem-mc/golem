package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"fmt"
	"github.com/golem-mc/golem/internal/server/effect"
	"log/slog"
	mrand "math/rand"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/codeofconduct"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/management"
	"github.com/golem-mc/golem/internal/server/metrics"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/resourcepack"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/scoreboard"
	"github.com/golem-mc/golem/internal/server/tickrate"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	handshakeTimeout = 10 * time.Second
	loginTimeout     = 30 * time.Second
)

type Server struct {
	lootGate       entityGate
	reachGate      entityGate
	pendingPrimes  []pendingPrime
	drainingPrimes bool
	// Online player slots are allocated and released under mu.
	freePlayerSlots      []int
	nextPlayerSlot       int
	playerSlotGeneration uint64
	// Take chatOrderMu before mu and each recipient's chatMu, with HTTP outside it.
	chatOrderMu    sync.Mutex
	chatKeys       chatsecurity.KeyProvider
	chatKeysCtx    context.Context
	chatKeysCancel context.CancelFunc

	openContainerWindows atomic.Int32

	blockLines blockLineCache

	viewers containerViewerIndex

	structures *world.TemplateStore

	gameTests gameTestTicker

	templateFiles *datapack.TemplateFiles
	Config        *config.Config

	resourcePack *resourcepack.Pack

	conduct codeofconduct.Texts
	favicon string // base64-encoded PNG prefixed with "data:image/png;base64,"

	queryConn *net.UDPConn

	// queryMu guards queryChallenges.
	queryMu         sync.Mutex
	queryChallenges *queryChallengeBook

	world *world.World

	sessionLock *world.SessionLock

	shutdownOnce sync.Once
	// Replace dimsList under dimsMu and keep published slices immutable.
	dimsList atomic.Pointer[[]*dimension]
	dimsMu   sync.Mutex
	players  *playerStore

	storages *world.CommandStorages

	entityData *world.CommandStorages

	bossBars *world.BossBars

	witherBars witherBars

	stopwatches *world.Stopwatches

	traderData *world.WanderingTraderData

	scheduled *world.TimerQueue

	funcs atomic.Pointer[loadedFunctions]

	loadPending atomic.Bool
	// Take packReloadMu before mu.
	packReloadMu sync.Mutex

	packTagsApplied bool

	packLootApplied bool

	packRecipesApplied bool

	packRecipes    registry.PackRecipes
	pluginRecipeMu sync.Mutex
	pluginRecipes  pluginRecipeLayer

	levelDir string

	packs *serverPacks

	packStems map[string]nbt.Compound

	scoreboard *scoreboard.Board

	collisionCache struct {
		sync.Mutex
		version uint64
		rules   map[string]entity.CollisionRule
	}
	pluginScoreboards atomic.Pointer[[]*scoreboard.Board]
	// destroyedMu guards destroyed and is a leaf lock.
	destroyedMu sync.Mutex
	destroyed   []goneMob
	// raidsMu guards raidNotes until the listeners can be called without it.
	raidNotes []raidNote
	// raidsMu guards raidGate.
	raidGate raidGateSnapshot

	randomSequences *world.RandomSequences

	maps *world.Maps

	privateKey *rsa.PrivateKey
	publicKey  []byte

	sessionServer string

	loginTimeout time.Duration

	spinStacks atomic.Uint64

	nextEntityID atomic.Int32

	keepAliveInterval atomic.Int64
	keepAliveTimeout  atomic.Int64

	idleTimeout atomic.Int32

	autoSaveTicks atomic.Int64

	lastSaveTick uint64

	emptyPause *tickrate.EmptyPause
	// savingMu guards savingOff and is held for an entire auto-save.
	savingMu sync.Mutex

	bgSave    saveGroup
	savingOff bool

	asyncAutoSave atomic.Bool

	entityWritesGated atomic.Bool

	timeSyncTicks uint64

	lastTimeSync uint64

	stopReq  chan struct{}
	stopOnce sync.Once

	mgmt      *management.Server
	mgmtBound chan struct{}
	mgmtAddr  string

	crashed atomic.Bool

	nextTickNanos atomic.Int64

	tickFault atomic.Pointer[func()]

	tickLockFault atomic.Pointer[func(*sync.Mutex)]
	// Only the tick goroutine touches tickLocks, with the innermost lock last.
	tickLocks []*sync.Mutex
	tickMu    sync.Mutex
	// mobsMu guards pendingExploder.
	pendingExploder *removedBody
	// Close stopping under mu before waiting for admitted joins.
	stopping chan struct{}
	joins    sync.WaitGroup
	// Departures hold leaveMu for reading before touching the world or player files.
	leaveMu      sync.RWMutex
	worldsClosed bool

	ticksRun atomic.Uint64

	gateways gatewayCooldowns

	tickEnded atomic.Pointer[chan struct{}]

	metrics       *metrics.Recorder
	debugSubsMask atomic.Uint32
	debugSync     *debugSyncState

	tickRate *tickrate.Manager

	// The spawn pass owns spawnRng, dropMu guards dropRng, and only the tick loop dispenses.
	seed      int64
	spawnRng  *mrand.Rand // owned by the spawn pass; tests use it only with the loop held
	envRng    *mrand.Rand // the environment step: fire ignition, respiration
	lootRng   *mrand.Rand // loot table rolls
	brushes   brushBook   // what the blocks being brushed have taken
	vaults    vaultBook   // the vaults' compounds being read and written
	infestRng *mrand.Rand // the infested effect's rolls on players
	popRng    *mrand.Rand // where popped items and orbs land and fly
	levelRng  *mrand.Rand // the rest of vanilla's level random: xp, anvils, shots
	soundRng  *mrand.Rand // sound pitches and volumes

	ominousLoot map[ominousLootKey][]protocol.ItemStack

	dropMu      sync.Mutex
	dropRng     *rules.JavaRandom // a broken container's spill
	dispenseRng *rules.JavaRandom // dispensers and droppers

	spawnDisabled atomic.Bool

	moveChecksOff bool

	maxPlayers           atomic.Int32
	motd                 atomic.Pointer[protocol.Text]
	spawnProtection      atomic.Int32
	acceptsTransfers     atomic.Bool
	hideOnlinePlayers    atomic.Bool
	enableStatus         atomic.Bool
	entityBroadcastRange atomic.Int32

	playerPairEpoch atomic.Uint64
	prevPass        struct {
		tick, epoch uint64
		ok          bool
	}

	allowFlight atomic.Bool

	enforceWhitelist atomic.Bool

	opLevel atomic.Int32

	viewDistance       atomic.Int32
	simulationDistance atomic.Int32

	defaultGameMode atomic.Int32

	forceGameMode atomic.Bool

	beforeAckHook func()

	carryPearlHook func()

	tickDone chan struct{}

	tickExited chan struct{}
	// backstopMu guards tickRunning and deadline updates and precedes mu.
	backstopMu  sync.RWMutex
	tickRunning bool
	// tickClockMu guards tickClock.
	tickClockMu sync.RWMutex
	tickClock   tickClock
	tickLog     *slog.Logger

	keepAliveNow func() time.Time

	lastPlayerInfo uint64

	spawnNow func() time.Time

	mu sync.RWMutex

	clients map[uuid.UUID]*client

	deferWakes atomic.Bool
	// wardenMu guards each client's wardenTracker and is a leaf lock.
	wardenMu sync.Mutex
	// configMu guards configClients.
	configMu      sync.Mutex
	configClients map[*client]struct{}
	// Assign joinCounter under mu in player-list order.
	joinCounter uint64

	// itemsMu guards items and follows mu when both are needed.
	itemsMu     sync.Mutex
	itemHasDead bool // guarded by itemsMu
	items       []*itemEntity
	itemCount   atomic.Int32
	itemOrder   uint64
	itemChunks  entity.ChunkIndex[*itemEntity]

	foxViewMobs []foxViewMob
	foxViewBuf  []entity.FoxItem
	foxView     map[*entity.Mob][]entity.FoxItem
	itemCols    *itemColumns

	itemColBuffer itemColumns
	// itemsMu guards deferItemSteps.
	deferItemSteps bool

	pickupSeam  func(itemID int32)
	relightsRun atomic.Int64

	relightWG world.RelightCompletion

	gatewayWG sync.WaitGroup

	chunkTakeSeam atomic.Pointer[func()]

	chunkBeat atomic.Pointer[chan struct{}]

	chunkStopSeam func()

	chunkSenderHold atomic.Pointer[chan struct{}]

	chunkSenders atomic.Int64

	chunkBatchSeam func()

	leaveWaitSeam func()

	// mu guards corpseExpirySeam.
	corpseExpirySeam func()

	// mu guards playerJoinBodiesSeam.
	playerJoinBodiesSeam func()

	blockEntityTickSeam func(*world.BlockEntity)

	minecartBoardSeam func()

	tntCartBlastSeam func(radius float64)

	gameEventSeam atomic.Pointer[func(event string, x, y, z float64, ctx rules.GameEventContext)]

	// mobsMu guards the herds and follows mu when both are needed.
	mobsMu        sync.Mutex
	mobProtection mobProtection

	colliderMaps [collisionPassCount]map[*world.World]entity.World

	waypointPass uint64

	waypointBuf     []waypointPlayer
	waypointChanged []int

	mobTickKnown map[uuid.UUID]bool

	mobTickForce bool

	mobInputs    mobTickInputs
	mobTickSends []mobSend

	tradeDraws map[*entity.Mob]*tradeDrawState

	tradeRollMu sync.Mutex
	// raidsMu guards the raids and raidState and precedes mobsMu and mu.
	raidsMu   sync.Mutex
	raidState raidState

	// arrowsMu guards arrows, thrown projectiles and clouds, after mu and before mobsMu.
	arrowsMu     sync.Mutex
	arrowHasDead bool // guarded by arrowsMu
	arrows       []*arrowEntity
	arrowChunks  entity.ChunkIndex[*arrowEntity]
	thrown       []*thrownEntity
	thrownChunks entity.ChunkIndex[*thrownEntity]
	clouds       []*cloudEntity
	cloudChunks  entity.ChunkIndex[*cloudEntity]

	fangs fangSet

	// bobbersMu guards bobbers and precedes mobsMu.
	bobbersMu    sync.Mutex
	bobbers      []*bobberEntity
	bobberChunks entity.ChunkIndex[*bobberEntity]

	// orbsMu guards orbs and follows mu when both are needed.
	orbsMu     sync.Mutex
	orbHasDead bool // guarded by orbsMu
	orbs       []*orbEntity
	orbChunks  entity.ChunkIndex[*orbEntity]

	// tntMu guards tnts and nests only inside mu.
	tntMu      sync.Mutex
	tntHasDead bool // guarded by tntMu
	tnts       []*tntEntity
	tntChunks  entity.ChunkIndex[*tntEntity]

	tntBlasts       tntBlastIndex
	tntBlastTargets []tntBlastTarget
	tntBlastHits    []rules.BlastHit

	blastMotionMu sync.Mutex
	blastMotions  []func()

	// Take boltMu alone.
	boltMu     sync.Mutex
	bolts      []*boltEntity
	boltChunks entity.ChunkIndex[*boltEntity]

	boltTickEffects boltEffects

	lightningOdds int

	// fireworksMu guards fireworks and follows mu when both are needed.
	fireworksMu     sync.Mutex
	fireworks       []*fireworkEntity
	fireworkChunks  entity.ChunkIndex[*fireworkEntity]
	fireworkTargets []entity.ArrowTarget

	// boatsMu guards boats and nests only inside mu.
	boatsMu sync.Mutex

	boatScratch map[*world.World]*boatWorldBodies
	boats       []*boatEntity
	boatOrder   uint64 // appends to boats; guarded by boatsMu
	boatChunks  entity.ChunkIndex[*boatEntity]
	hullRoots   hullRoots

	hullMap      map[*world.World][]entity.AABB
	vehicleSpots []vehicleSpot

	cartPushScratch *cartPushes

	mannequinPushScratch *mannequinPushes
	mannequinStepScratch []*mannequinEntity

	crammers crammingCrowd

	mapHolders mapHolders

	// minecartsMu guards minecarts and follows mu and boatsMu when needed.
	minecartsMu    sync.Mutex
	minecarts      []*minecartEntity
	cartOrder      uint64 // appends to minecarts; guarded by minecartsMu
	minecartChunks entity.ChunkIndex[*minecartEntity]

	vehicleMarks map[uuid.UUID]markState
	vehicleGen   uint32
	cartCols     *cartColumns

	cartColsEmptyWorld atomic.Pointer[world.World]

	cartColBuffer        cartColumns
	hopperVehicleQueries int // tick goroutine only

	pickupCands map[*world.World]*pickupCands

	// fallingMu guards fallings and nests only inside mu.
	fallingMu      sync.Mutex
	fallingHasDead bool // guarded by fallingMu
	fallings       []*fallingEntity
	fallingChunks  entity.ChunkIndex[*fallingEntity]

	// paintingsMu guards paintings and is taken after mu and before framesMu.
	paintingsMu    sync.Mutex
	paintings      []*paintingEntity
	paintingChunks entity.ChunkIndex[*paintingEntity]
	// The painting and frame locks guard both hanging scratch slices.
	hangingScratchP []*paintingEntity
	hangingScratchF []*frameEntity

	// framesMu guards frames and their indexes, after mu and paintingsMu.
	framesMu    sync.Mutex
	frames      []*frameEntity
	frameChunks entity.ChunkIndex[*frameEntity]
	frameCells  map[frameCell][]*frameEntity
	frameOrder  uint64
	// framesMu guards mapFramesTick and mapFrameWorlds.
	mapFramesTick  uint64
	mapFrameWorlds map[*world.World]bool

	// knotsMu guards knots and follows mu and mobsMu when needed.
	knotsMu    sync.Mutex
	knots      []*knotEntity
	knotChunks entity.ChunkIndex[*knotEntity]

	// armorStandsMu guards armorStands and nests only inside mu.
	armorStandsMu sync.Mutex
	armorStands   []*armorStandEntity
	standChunks   entity.ChunkIndex[*armorStandEntity]
	standHasDead  bool // guarded by armorStandsMu

	// endCrystalsMu guards endCrystals.
	endCrystalsMu sync.Mutex
	endCrystals   []*endCrystalEntity
	crystalChunks entity.ChunkIndex[*endCrystalEntity]

	// mannequinsMu guards mannequins.
	mannequinsMu    sync.Mutex
	mannequins      []*mannequinEntity
	mannequinChunks entity.ChunkIndex[*mannequinEntity]

	// eyesMu guards eyes.
	eyesMu    sync.Mutex
	eyes      []*eyeEntity
	eyeChunks entity.ChunkIndex[*eyeEntity]

	eyeTargets entity.EyeTargets

	// fixturesMu guards fixtures.
	fixturesMu sync.Mutex
	fixtures   []*fixtureEntity
	// fixturesMu guards seatHosts.
	seatHosts map[uuid.UUID]*fixtureEntity
	// fixturesMu guards bodyMounts, whose order is boarding order.
	bodyMounts []*bodyMount
	seatOrder  seatOrder
	// Write both indexes under fixturesMu and mobsMu together, with immutable rider slices.
	bodyMountsByVehicle map[uuid.UUID]bodyMountGroup
	bodyMountsByRider   map[uuid.UUID]*bodyMount
	ridingBodies        atomic.Int32
	ridingItems         atomic.Int32
	fixtureChunks       entity.ChunkIndex[*fixtureEntity]

	pistonPopulated atomic.Uint32

	ops *opsStore

	bans *banStore

	whitelist *whitelistStore

	usercache *userCacheStore

	configPath string
	// settingsMu guards every runtime Config write and Config.Save.
	settingsMu sync.Mutex

	// sleepMu guards sleepStatus and follows mu when both are needed.
	sleepMu sync.Mutex

	// Take bedMu after lookMu and before sleepMu.
	bedMu sync.Mutex

	portalNotes portalNotes

	portalTripsDecided atomic.Int64

	// lidsMu guards lids and is a leaf lock.
	lidsMu sync.Mutex

	lids map[lidRecheck]int32

	golemOpen golemOpeners

	plugins         *pluginruntime.Runtime
	chunkEvents     chunkEventQueue
	pluginAdapter   *pluginHost
	pluginItemsOnce sync.Once
	pluginItemsVal  *pluginItems
	pluginCommands  pluginCommandRegistry
	pluginHelp      pluginHelp
}

type sleepCounts struct {
	active   int
	sleeping int
}

func New(cfg *config.Config, plugins ...plugin.Registration) (*Server, error) {
	return newServerWith(cfg, time.Now().UnixNano(), nil, plugins...)
}

var (
	testLevelType    string
	testNewGenerator func(levelSeed string) world.Generator
)

func newServer(cfg *config.Config, seed int64) (*Server, error) {
	return newServerWith(cfg, seed, nil)
}

func newServerWith(cfg *config.Config, seed int64, shared sharedNether, plugins ...plugin.Registration) (*Server, error) {
	slog.Info("Starting minecraft server version " + protocol.GameVersion)
	levelDir := cfg.LevelName
	if cfg.Universe != "" && cfg.Universe != "." {
		levelDir = filepath.Join(cfg.Universe, levelDir)
	}
	templateFiles := &datapack.TemplateFiles{WorldDir: levelDir}
	s := &Server{
		Config:          cfg,
		templateFiles:   templateFiles,
		players:         newPlayerStore(levelDir),
		levelDir:        levelDir,
		structures:      world.NewTemplateStore(templateFiles, dataVersion),
		clients:         make(map[uuid.UUID]*client),
		queryChallenges: newQueryChallengeBook(),
		storages:        world.NewCommandStorages(levelDir),
		entityData:      world.NewCommandStorages(filepath.Join(levelDir, "plugin_entity_data")),
		randomSequences: world.NewRandomSequences(levelDir),
		stopwatches:     world.NewStopwatches(levelDir),
		maps:            world.NewMaps(levelDir),
		timeSyncTicks:   defaultTimeSyncTicks,
		lids:            make(map[lidRecheck]int32),
		frameCells:      make(map[frameCell][]*frameEntity),
		frameChunks:     entity.NewRegionalChunkIndex[*frameEntity](),
		stopReq:         make(chan struct{}),
		mgmtBound:       make(chan struct{}),
		stopping:        make(chan struct{}),
		metrics:         metrics.NewRecorder(tickInterval),
		tickRate:        tickrate.New(),
	}
	s.relightWG.Handle = s.publishRelight
	s.maxPlayers.Store(int32(cfg.MaxPlayers))
	s.spawnProtection.Store(int32(cfg.SpawnProtection))
	motd := protocol.Text{Text: cfg.MOTD}
	s.motd.Store(&motd)
	s.loadPlugins(plugins)
	initialized := false
	defer func() {
		if !initialized {
			s.disablePlugins()
		}
	}()
	s.chatKeysCtx, s.chatKeysCancel = context.WithCancel(context.Background())
	s.chatKeys = chatsecurity.NewServiceKeys(s.chatKeysCtx, nil)
	pack, warnings := resourcepack.Resolve(cfg.ResourcePack, cfg.ResourcePackID,
		cfg.ResourcePackSHA1, cfg.LegacyResourcePackHash, cfg.ResourcePackPrompt, cfg.RequireResourcePack)
	for _, w := range warnings {
		slog.Warn(w)
	}
	s.resourcePack = pack
	if cfg.EnableCodeOfConduct {
		dir := cfg.CodeOfConductDir
		if dir == "" {
			dir = codeofconduct.DefaultDir
		}
		texts, err := codeofconduct.Load(dir)
		if err != nil {
			return nil, err
		}
		s.conduct = texts
	}
	mgmt, err := newManagement(s, cfg)
	if err != nil {
		return nil, err
	}
	s.mgmt = mgmt
	s.keepAliveInterval.Store(int64(defaultKeepAliveInterval))
	s.keepAliveTimeout.Store(int64(defaultKeepAliveTimeout))
	s.idleTimeout.Store(int32(cfg.PlayerIdleTimeout))
	s.autoSaveTicks.Store(int64(max(cfg.AutoSaveTicks, 0)))
	s.emptyPause = tickrate.NewEmptyPause(cfg.PauseWhenEmptySeconds)
	lock, err := world.Lock(levelDir)
	if err != nil {
		return nil, err
	}
	s.sessionLock = lock

	levelStart := time.Now()
	slog.Info("Preparing level \"" + cfg.LevelName + "\"")
	built := false
	defer func() {
		if !built {
			if err := s.sessionLock.Release(); err != nil {
				slog.Warn("could not release the world session lock", "error", err)
			}
		}
	}()
	if err := world.MigrateLayout(levelDir); err != nil {
		return nil, err
	}
	if err := world.MigrateLevelRecords(levelDir); err != nil {
		return nil, err
	}
	s.bossBars = world.NewBossBars(levelDir, command.ComponentDecodes)
	s.traderData = world.NewWanderingTraderData(levelDir)
	s.scheduled = world.NewTimerQueue(levelDir)
	if cfg.ForceUpgrade || cfg.RecreateRegionFiles {
		if err := world.UpgradeWorld(levelDir, world.UpgradeOptions{EraseCache: cfg.EraseCache, Recreate: cfg.RecreateRegionFiles}); err != nil {
			return nil, err
		}
	}
	s.scoreboard = s.newScoreboard(levelDir)
	levelSeed := cfg.LevelSeed
	if cfg.Demo {
		levelSeed = demoSeed
	}
	var gen world.Generator
	if override := s.earlyOverworldGenerator(levelSeed); override != nil {
		gen = override
	} else if testNewGenerator != nil && cfg.LevelType == testLevelType {
		gen = testNewGenerator(levelSeed)
	} else {
		gen = world.NewGenerator(levelDir, cfg.LevelType, levelSeed, cfg.GeneratorSettings)
		if og, ok := gen.(*world.OverworldGenerator); ok && !cfg.GenerateStructures && !cfg.Demo {
			og.DisableStructures()
		}
	}
	bonusChest := false
	if cfg.BonusChest {
		if g, ok := gen.(interface{ EnableBonusChest() }); ok {
			g.EnableBonusChest()
			bonusChest = true
		}
	}
	spawnStart := time.Now()
	loaded, err := world.NewWorld(levelDir, gen)
	if err != nil {
		return nil, err
	}
	s.world = loaded
	if v := cfg.LegacyAnnounceAchievements; v != "" {
		s.world.SetBoolRule(world.RuleShowAdvancementMsgs, strings.EqualFold(v, "true"))
	}
	if og, ok := gen.(*world.OverworldGenerator); ok {
		og.SetStructureMobFinalizer(s.structureMobFinalizer(world.DimensionName))
	}
	if err := s.openDataPacks(); err != nil {
		slog.Warn("Failed to load datapacks, can't proceed with server load. You can either fix your datapacks or reset to vanilla with --safeMode", "error", err)
		return nil, err
	}
	if og, ok := gen.(*world.OverworldGenerator); ok {
		og.RefreshBiomeClimates()
		if world.PackWorldgenActive() {
			og.ForgetGenerated()
		}
	}
	s.world.ReloadClocks()
	debugSetup := s.world.IsDebug() && !s.world.Existed()
	if debugSetup {
		s.world.SetupDebugLevel()
	}
	if err := s.makeDimensions(gen, shared); err != nil {
		return nil, err
	}
	s.seedDice(seed)
	if !s.world.Existed() {
		slog.Info("Selecting global world spawn...")
		if bonusChest {
			s.world.PlaceBonusChest(s.levelRng)
		}
	}
	forced := 0
	for _, d := range s.allDims() {
		forced += d.w.HoldForcedChunks()
	}
	slog.Info(fmt.Sprintf("Loading %d persistent chunks...", forced))
	slog.Info("Preparing spawn area: 100%")
	slog.Info(fmt.Sprintf("Time elapsed: %d ms", time.Since(spawnStart).Milliseconds()))

	favicon, err := loadFavicon(IconFile)
	if err != nil {
		slog.Warn("ignoring server icon", "error", err)
	} else if favicon != "" {
		s.favicon = favicon
		slog.Info("loaded server icon", "path", IconFile)
	}

	if cfg.OnlineMode {
		if err := s.generateKeyPair(); err != nil {
			return nil, err
		}
	} else {
		slog.Warn("online mode is off, players are not authenticated")
	}

	s.world.SetDefaultHardcore(cfg.Hardcore)
	s.allowFlight.Store(cfg.AllowFlight)
	s.acceptsTransfers.Store(cfg.AcceptsTransfers)
	s.hideOnlinePlayers.Store(cfg.HideOnlinePlayers)
	s.enableStatus.Store(cfg.EnableStatus)
	s.entityBroadcastRange.Store(int32(cfg.EntityBroadcastRangePercentage))
	demoWorld := cfg.Demo && !s.world.Existed()
	if demoWorld {
		s.setDefaultGameMode(0)
	} else {
		s.setDefaultGameMode(configGameMode(cfg.GameMode))
	}
	if debugSetup {
		s.setDefaultGameMode(3)
	}
	if demoWorld {
		s.world.SetLevelName(demoLevelName)
	} else if !s.world.Existed() {
		// Store the folder base name. Vanilla stores level-name verbatim.
		s.world.SetLevelName(filepath.Base(cfg.LevelName))
	}
	s.forceGameMode.Store(cfg.ForceGameMode)
	if demoWorld {
		s.world.SetDefaultDifficulty(2)
	} else {
		s.world.SetDefaultDifficulty(configDifficulty(cfg.Difficulty))
	}
	s.ops = newOpsStore(opsFile)
	s.opLevel.Store(int32(cfg.OpPermissionLevel))
	s.viewDistance.Store(int32(cfg.ViewDistance))
	s.simulationDistance.Store(int32(cfg.SimulationDistance))
	s.enforceWhitelist.Store(cfg.EnforceWhitelist)
	s.bans = newBanStore(bannedPlayersFile, bannedIPsFile)
	s.whitelist = newWhitelistStore(whitelistFile, cfg.WhiteList)
	s.usercache = newUserCacheStore(filepath.Join(cfg.Universe, usercacheFile))
	s.configPath = config.FileName
	slog.Info(fmt.Sprintf("Done (%.3fs)! For help, type \"help\"", time.Since(levelStart).Seconds()))
	built = true
	s.enablePlugins()
	initialized = true
	return s, nil
}

func (s *Server) generateKeyPair() error {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		return fmt.Errorf("generate key pair: %w", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return fmt.Errorf("encode public key: %w", err)
	}
	s.privateKey, s.publicKey = key, der
	return nil
}

func (s *Server) Listen() error {
	addr := s.Config.Addr()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()

	if err := s.listenManagement(); err != nil {
		return err
	}
	slog.Info("server started", "addr", addr, "version", protocol.GameVersion, "protocol", protocol.Version)
	s.startTick()
	go s.listenRcon()
	s.startQuery()
	s.mgmt.ServerStarted()

	watching := make(chan struct{})
	defer close(watching)
	go func() {
		select {
		case <-watching:
		case <-s.stopReq:
			listener.Close()
		}
	}()

	var delay time.Duration
	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				select {
				case <-s.stopReq:
					return nil
				default:
					return fmt.Errorf("accept: %w", err)
				}
			}
			if delay == 0 {
				delay = 5 * time.Millisecond
			} else if delay *= 2; delay > time.Second {
				delay = time.Second
			}
			slog.Error("accept failed, retrying", "error", err, "delay", delay)
			time.Sleep(delay)
			continue
		}
		delay = 0
		go s.HandleConnection(conn)
	}
}

func (s *Server) HandleConnection(conn net.Conn) {
	log := slog.With("remote", s.loggableAddr(conn.RemoteAddr()))
	c := &client{srv: s, conn: protocol.NewConn(conn), log: log, gone: make(chan struct{})}
	c.pendingAck.Store(-1)
	c.worldScope = worldScope{srv: s, in: c.dimension, by: c.Profile}
	c.conn.Trace = log
	defer c.conn.Close()

	if err := c.serve(); err != nil {
		if isDisconnect(err) {
			c.log.Debug("connection closed", "state", c.conn.State, "error", err)
		} else {
			c.log.Warn("connection failed", "state", c.conn.State, "error", err)
		}
	}
	c.leave()
	close(c.gone)
}

type respawnPos struct {
	pos    world.SpawnPos
	dim    string
	yaw    float32
	pitch  float32
	forced bool
}

type client struct {
	equipSentMu sync.Mutex
	equipSent   [8]protocol.ItemStack // what watchers last saw of the worn items

	onGroundNoBlocks bool

	compassProbe lodestoneProbe

	compassRead func()

	effectCause    effect.Cause
	statusProtocol int // handshake protocol for the server-list callback

	slot           int
	slotGeneration uint64
	srv            *Server
	conn           *protocol.Conn
	log            *slog.Logger
	worldScope

	profile player.Profile
	player  *player.Player

	lastHealth sentHealth

	pluginDisplayName       atomic.Pointer[protocol.Text]
	pluginCarried           pluginCarried
	pluginListName          atomic.Pointer[protocol.Text]
	pluginLocale            atomic.Pointer[string]
	pluginViewDistance      atomic.Int32
	pluginBrand             atomic.Pointer[string]
	pluginFirstPlayed       time.Time
	pluginConnectionMu      sync.Mutex
	pluginConnectionPhase   atomic.Int32
	pluginConnectionExposed atomic.Bool
	pluginConnecting        atomic.Bool
	pluginLoginBypass       uint8
	pluginDeparture         atomic.Pointer[pluginDeparture]
	pluginKickPending       atomic.Bool
	pluginQuitAt            atomic.Int64
	pluginMu                sync.Mutex
	pluginCookies           map[string][]pluginCookieRequest
	pluginPacks             map[uuid.UUID]bool
	pluginAttachments       []*pluginPermissionAttachment

	pluginReady atomic.Bool

	velocityDirty bool

	velocityFlushFirst bool

	transferred bool

	blockUseConsumed bool
	blockUseTool     usedStack

	denyBlockUse, denyItemUse bool

	defaultBlockUsed bool

	itemUsedOn bool

	// Only the packet handler stages changes to the used hand.
	itemUse *itemUseChange

	useSwing        useSwing
	interactAwarded bool

	dim atomic.Pointer[dimension]

	saved nbt.Compound

	// Initialize out before publishing the client in the player list.
	out *mailbox

	// Initialize keepAlive before publishing the client in the player list.
	keepAlive *keepAliveTicker
	// End configuration under configTickMu so its keep-alive cannot cross into play.
	configTickMu             sync.Mutex
	configTicking            bool
	configFinishSent         atomic.Bool
	waitingForSwitchToConfig atomic.Bool
	// End configuration under configPingMu so its ping cannot cross into play.
	configPingMu   sync.Mutex
	configPingOpen bool

	lastAction atomic.Int64

	rateTicks   int
	rateStarted bool
	rateAverage float64
	rateKicked  bool

	// configurationPacks is guarded by pluginConnectionMu, including its packet writes.
	configurationPacks resourcepack.Configuration

	conductPending bool

	language string

	announced atomic.Bool

	worldLeaveMu sync.Mutex
	inWorld      bool

	gone chan struct{}

	replacementMu sync.Mutex
	replacement   *replacementDecision

	leaving atomic.Bool

	// Hold saveMu across the departure's takes and save so a concurrent save cannot split them.
	saveMu sync.Mutex

	disconnectReason atomic.Pointer[protocol.Text]

	// Write joinSeq under s.mu. Selectors may read it after unlocking.
	joinSeq atomic.Uint64

	// Assign dimSeq under s.mu to preserve dimension player-list order.
	dimSeq atomic.Uint64

	loadTicks atomic.Int32

	// Server.wardenMu guards wardenTracker.
	wardenTracker rules.WardenSpawnTracker

	// combatMu guards combat and lastClimbable. Release it before sends or other locks.
	combatMu sync.Mutex

	combat rules.CombatTracker

	lastClimbable    [3]int32
	hasLastClimbable bool
	combatPending    atomic.Bool

	steps   rules.StepTracker
	crystal rules.CrystalStep

	wasInWater, waterSeen bool

	awaitingRespawn atomic.Bool

	deathKeeps atomic.Pointer[deathKeeps]
	bodyGone   atomic.Bool

	holdsDropped atomic.Bool

	deadHealthPending atomic.Bool

	chunkFillSent atomic.Bool

	moveKeys atomic.Uint32

	wonGame atomic.Bool

	viewDistance atomic.Int32
	skinParts    uint8
	leftHanded   bool

	chatMode atomic.Int32

	allowsListing atomic.Bool

	// Publish the immutable chatSession and read it on join under chatOrderMu.
	chatSession   *chatsecurity.Session
	chatDecoder   *chatsecurity.Decoder // connection goroutine only
	chatReady     bool                  // chatOrderMu; registered to queue chat behind the join snapshot
	chatRelayDone <-chan struct{}       // connection goroutine; last deferred relay before the next command

	chatSpam    spamThrottler
	commandSpam spamThrottler
	dropSpam    spamThrottler

	sentMapDecorations map[int32][]world.Decoration

	mapTicks int

	mapSteps map[int32]uint32

	mapDirty map[int32]mapRect

	// Hold chatMu from assigning the chat index through queueing its packet.
	nextChatIndex int32
	chatMu        sync.Mutex
	chatAcks      chatsecurity.Validator

	kicked atomic.Bool

	flying atomic.Bool

	horizontalCollision atomic.Bool

	bouncedAt atomic.Uint64

	priorDY atomic.Uint64

	fallFlying atomic.Bool

	fallFlyTicks int

	// spinMu guards spin.
	spinMu sync.Mutex
	spin   spinSession

	// Take eatMu and bowMu before lookMu, then bedMu, sleepMu, player, world and s.mu.
	lookMu sync.Mutex
	// lookMu guards useItem and useSpent.
	useItem  protocol.ItemStack
	useSpent bool

	portalIn       atomic.Int32
	portalCooldown atomic.Int32

	endTravel atomic.Bool

	// postMu guards postEffects and postSent.
	postMu      sync.Mutex
	postEffects []string
	postSent    bool

	portalPrev      player.Position
	portalPrevWorld *world.World
	portalPrevStale atomic.Bool

	takeXpDelay atomic.Int32

	xpSeed atomic.Int32

	recipeBook atomic.Pointer[inventory.RecipeBook]

	stats atomic.Pointer[player.Stats]

	advancements atomic.Pointer[advancement.Progress]
	// Hold advancementAnnounceMu through rewards and chat to order command and tick feedback.
	advancementAnnounceMu sync.Mutex

	privateScoreSamplers map[*scoreboard.Board]*scoreboard.Sampler
	scoreSampler         scoreboard.Sampler
	scoreResample        atomic.Bool

	scoreboardView     atomic.Pointer[scoreboard.Board]
	scoreboardSwitchMu sync.Mutex

	// Hold bookMu across a recipe book's read, copy and replacement.
	bookMu sync.Mutex

	// Take inventoryAdvancementMu before the player's lock.
	inventoryAdvancementMu sync.Mutex
	lastInventory          []protocol.ItemStack
	heldScratch            []int32
	changedScratch         []int32

	traveling atomic.Bool

	tp teleportWait

	// Take trackMu after s.mu and before the player's own lock.
	trackMu sync.Mutex

	// trackMu serializes tracked and movement updates.
	tracked trackedPosition

	movement movementSchedule

	// trackMu guards seenBy.
	seenBy clientSet

	trackIdx int

	// trackMu guards waypoints.
	waypoints watcherSet[waypointLink]

	waypointSeen waypointStamp

	mobWaypoints    map[uuid.UUID]*mobWaypointLink
	waypointsForgot atomic.Bool

	// trackMu guards sentFire, sentAir and sentFrozen.
	sentFire     bool
	sentAir      int
	sentFrozen   int
	sentArrows   int
	sentStingers int
	sentScore    int32
	shown        bodyShown
	effectsDirty atomic.Bool

	attackStrengthTicks atomic.Int32

	swing swingState

	lastAttackItem protocol.ItemStack

	pendingAck atomic.Int32

	// digState's lock guards dig across the connection and tick goroutines.
	dig digState

	demo demoState

	equipmentDue atomic.Bool

	// chunkMu orders chunk sends against dimension changes. Pacing replies use pacingMu alone.
	chunkTrigger atomic.Pointer[chan struct{}]
	chunkMu      sync.Mutex
	// chunkMu guards chunkClosed.
	chunkClosed bool
	chunkStop   func()
	chunkDone   chan struct{}

	chunkBacklog atomic.Int64
	chunkBooked  atomic.Bool

	loaded *chunkSet
	sent   *chunkSet
	// sentViewMu guards sentView and sentViewWorld and is a leaf lock.
	sentViewMu    sync.RWMutex
	sentView      *chunkSet
	sentViewWorld *world.World
	pendingHolds  []world.ChunkPos

	pendingGeneration  []world.ChunkPos
	pendingSend        []world.ChunkPos
	pendingPackets     map[world.ChunkPos]bool
	pendingPacketsPeak int
	pendingPacketsMark bool

	wakeBeforeBatch bool
	loadedWorld     *world.World
	center          world.ChunkPos
	radius          int32
	load            int32
	skipGen         bool

	generating map[world.ChunkPos]*world.ChunkRequest

	pacingMu sync.Mutex
	pacer    rules.ChunkPacer

	debugSubs   atomic.Uint32
	debugActive uint32

	permLevel atomic.Int32

	spawnPoint atomic.Pointer[respawnPos]

	camera atomic.Pointer[cameraFollow]

	sky atomic.Pointer[playerSky]

	compassTarget atomic.Pointer[compassTarget]

	abilities atomic.Pointer[pluginAbilities]
	hidden    atomic.Pointer[map[int32]struct{}]

	tracking trackingStamp

	pairing pairingStamp

	// The player's inventory lock guards container, including during save.
	container containerSession

	// eatMu guards eat.
	eatMu sync.Mutex
	eat   eatSession

	// brushMu guards brush.
	brushMu sync.Mutex
	brush   brushSession

	// bowMu guards bow.
	bowMu sync.Mutex
	bow   bowSession

	// Take shieldMu after eatMu and bowMu and before lookMu.
	shieldMu  sync.Mutex
	raise     raiseSession
	cooldowns map[string]int32

	// Take spearMu after shieldMu.
	spearMu sync.Mutex
	spear   spearCharge

	located locatedState

	ownMu  sync.Mutex
	ownRng *mrand.Rand

	// The boat lock keeps vehicle and the boat's passenger list in sync.
	vehicle atomic.Pointer[boatEntity]

	// The cart lock keeps minecart and the cart's passenger list in sync.
	minecart atomic.Pointer[minecartEntity]

	// mobsMu keeps mount and the mob's rider in sync.
	mount atomic.Pointer[mobEntity]
	// fixturesMu keeps cushion and its riders in sync.
	cushion atomic.Pointer[fixtureEntity]

	ridePrev    player.Position
	ridePrevSet bool

	vehicleOnJoin atomic.Pointer[nbt.Compound]
	pearlsOnJoin  atomic.Pointer[[]nbt.Compound]
}

func creativeClient(c *client) bool {
	return c != nil && c.player.GameMode() == protocol.GameModeCreative
}

func (c *client) handle() error {
	if err := c.conn.SetReadDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return err
	}

	if first, err := c.conn.Peek(1); err != nil {
		return fmt.Errorf("peek: %w", err)
	} else if first[0] == 0xFE && c.srv.enableStatus.Load() {
		return c.legacyPing()
	}

	packetID, data, err := c.conn.ReadPacket()
	if err != nil {
		return fmt.Errorf("read handshake: %w", err)
	}
	if packetID != protocol.IDHandshake {
		return fmt.Errorf("expected handshake, got packet 0x%02X", packetID)
	}

	handshake, err := protocol.ReadHandshake(data)
	if err != nil {
		return err
	}
	c.log.Debug("handshake",
		"protocol", handshake.ProtocolVersion,
		"addr", handshake.ServerAddress,
		"port", handshake.ServerPort,
		"nextState", handshake.NextState)

	switch handshake.NextState {
	case protocol.NextStateStatus:
		if !c.srv.enableStatus.Load() {
			c.log.Debug("status request ignored (enable-status=false)")
			return nil
		}
		c.conn.State = protocol.StateStatus
		c.statusProtocol = int(handshake.ProtocolVersion)
		return c.status()

	case protocol.NextStateLogin:
		c.conn.State = protocol.StateLogin
		return c.loginAndPlay(handshake)

	case protocol.NextStateTransfer:
		c.conn.State = protocol.StateLogin
		if !c.srv.acceptsTransfers.Load() {
			return c.rejectLoginComponent(protocol.Text{
				Translate: "multiplayer.disconnect.transfers_disabled",
			})
		}
		c.transferred = true
		return c.loginAndPlay(handshake)

	default:
		return fmt.Errorf("unknown next state %d", handshake.NextState)
	}
}

func (s *Server) nextEntity() int32 {
	return s.nextEntityID.Add(1)
}

func (s *Server) appendToLevel(c *client) {
	d := c.dimension()
	c.dimSeq.Store(d.listCounter.Add(1))
}

func (s *Server) appendToPlayerList(c *client) {
	s.joinCounter++
	c.joinSeq.Store(s.joinCounter)
}

// Duplicate logins kick after configuration. Vanilla kicks during login.
func (s *Server) addPlayer(c *client) ([]*client, error) {
	if s.shuttingDown() {
		return nil, errShutdownRefusal
	}
	if reason, refused := s.listRefusal(c.profile, c.remoteIP(), c.pluginLoginBypass); refused {
		return nil, &joinRefusal{reason: reason}
	}
	for {
		s.chatOrderMu.Lock()
		s.mu.Lock()
		old, taken := s.clients[c.player.UUID]
		if !taken {
			break
		}
		s.mu.Unlock()
		s.chatOrderMu.Unlock()

		// Release mu while the old connection saves and removes itself.
		if !old.pluginDuplicateKick(protocol.Text{Translate: "multiplayer.disconnect.duplicate_login"}) {
			return nil, &joinRefusal{reason: protocol.Text{Translate: "multiplayer.disconnect.duplicate_login"}}
		}
		select {
		case <-old.gone:
		case <-s.stopping:
			return nil, errShutdownRefusal
		}
	}
	defer s.chatOrderMu.Unlock()
	defer s.mu.Unlock()

	if s.shuttingDown() {
		return nil, errShutdownRefusal
	}

	if reason, refused := s.listRefusal(c.profile, c.remoteIP(), c.pluginLoginBypass); refused {
		return nil, &joinRefusal{reason: reason}
	}

	if len(s.clients) >= int(s.maxPlayers.Load()) && !s.ops.bypassesPlayerLimit(c.player.UUID) && !c.pluginRefusalBypassed(protocol.Text{Translate: "multiplayer.disconnect.server_full"}) {
		return nil, &joinRefusal{
			reason: protocol.Text{Translate: "multiplayer.disconnect.server_full"},
			text:   fmt.Sprintf("server is full (%d players)", len(s.clients)),
		}
	}

	s.assignPlayerSlot(c)
	c.restore()
	c.bodyGone.Store(c.player.Vitals().Dead)
	c.trackMu.Lock()
	v := c.player.Vitals()
	effects := c.player.Effects()
	c.shown.invisible = rules.InvisibleToOthers(v.GameMode, effects)
	c.shown.glowing = rules.Glowing(effects)
	c.trackMu.Unlock()

	others := make([]*client, 0, len(s.clients))
	var sameDim []*client
	for _, other := range s.clients {
		others = append(others, other)
		if other.dimension() == c.dimension() {
			visible := bodyVisibleTo(c, other)
			other.showPlayer(c.player, c.theWorld(), visible)
			if visible {
				sameDim = append(sameDim, other)
			}
		} else {
			other.send(protocol.IDPlayPlayerInfoUpdate, playerInfo(playerInfoEntry{player: c.player}))
		}
	}
	s.appendToPlayerList(c)
	s.appendToLevel(c)
	s.clients[c.player.UUID] = c
	s.playerPairEpoch.Add(1)
	c.chatReady = true
	// Record the newcomer pairings before unlocking so the tick cannot pair them again.
	c.trackMu.Lock()
	c.tracked = track(c.player.Position())
	c.seenBy.clear()
	for _, other := range sameDim {
		c.seenBy.add(other)
	}
	c.trackMu.Unlock()
	s.playerPairEpoch.Add(1)
	return others, nil
}

func (s *Server) removePlayer(c *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.clients[c.player.UUID] != c {
		return
	}
	delete(s.clients, c.player.UUID)
	s.playerPairEpoch.Add(1)
	s.freePlayerSlots = append(s.freePlayerSlots, c.slot)
	for _, other := range s.clients {
		if other.dimension() == c.dimension() {
			other.hidePlayer(c.player)
		} else {
			other.send(protocol.IDPlayPlayerInfoRemove, playerInfoRemove(c.player))
		}
	}
}

const shutdownDrainTimeout = 3 * time.Second

func (s *Server) Shutdown() {
	s.shutdownOnce.Do(s.shutdown)
}

func (s *Server) shutdown() {
	slog.Info("Stopping server") // vanilla: MinecraftServer.stopServer
	s.mgmt.ServerStopping()
	s.RequestStop()
	if s.chatKeysCancel != nil {
		s.chatKeysCancel()
	}
	s.mu.Lock()
	close(s.stopping)
	s.mu.Unlock()

	s.stopTick()
	s.disablePlugins()
	command.StopJfrOnExit(filepath.Dir(s.configPath))

	s.relightWG.Wait()

	s.stopQuery()

	s.joins.Wait()
	s.mu.RLock()
	connected := s.clientsLocked()
	s.mu.RUnlock()

	deadline := time.Now().Add(shutdownDrainTimeout)

	for _, d := range s.allDims() {
		for _, pos := range d.w.LoadedChunkPositions() {
			d.w.HoldIfLoaded(pos)
		}
	}

	senders := make(map[*client]chan struct{}, len(connected))
	for _, c := range connected {
		done := make(chan struct{})
		senders[c] = done
		go func() {
			defer close(done)
			c.closeChunkSender()
		}()
	}
	for _, done := range senders {
		select {
		case <-done:
		case <-time.After(time.Until(deadline)):
		}
	}

	for _, c := range connected {
		c.disconnectAfterDrain(protocol.Text{Translate: "multiplayer.disconnect.server_shutdown"})
	}
	var late []*client
	for _, c := range connected {
		select {
		case <-c.gone:
		case <-time.After(time.Until(deadline)):
			slog.Warn("closing a client that did not disconnect in time", "player", c.player.Name)
			c.conn.Close()
			late = append(late, c)
		}
	}
	lateDeadline := time.Now().Add(shutdownDrainTimeout)
	for _, c := range late {
		select {
		case <-senders[c]:
		case <-time.After(time.Until(lateDeadline)):
		}
		select {
		case <-c.gone:
		case <-time.After(time.Until(lateDeadline)):
			slog.Warn("a client did not finish leaving in time and is not saved", "player", c.player.Name)
		}
	}
	s.leaveMu.Lock()
	s.worldsClosed = true
	s.leaveMu.Unlock()

	s.mgmt.SaveStarted()
	s.saveMobs()

	for _, d := range s.allDims() {
		d.w.Save()
		if err := d.w.Close(); err != nil {
			slog.Error("closing world", "err", err)
		}
	}

	s.saveBorders()
	s.saveRaids()
	s.saveDragonFights()
	s.storages.Save()
	s.entityData.Save()
	s.maps.Save()
	s.randomSequences.Save()
	s.stopwatches.Save()
	s.traderData.Save()
	s.scheduled.Save()
	s.bossBars.Save()
	s.saveScoreboard()
	s.mgmt.SaveCompleted()

	if s.sessionLock != nil {
		if err := s.sessionLock.Release(); err != nil {
			slog.Warn("could not release the world session lock", "error", err)
		}
	}
	s.mgmt.Close()
}

func (s *Server) PlayerCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.clients)
}

func (s *Server) onlineProfiles() []player.Profile {
	clients := s.playerClients()
	profiles := make([]player.Profile, 0, len(clients))
	for _, c := range clients {
		profiles = append(profiles, c.player.Profile)
	}
	return profiles
}

// Packets can outlive the broadcast. Leave data immutable after queueing.
func (s *Server) broadcast(packetID int32, data []byte) {
	s.broadcastExcept(nil, packetID, data)
}

func (s *Server) broadcastExcept(except *client, packetID int32, data []byte) {
	s.mu.RLock()
	recipients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		if c != except {
			recipients = append(recipients, c)
		}
	}
	s.mu.RUnlock()

	sendToAll(nil, recipients, outbound{id: packetID, data: data})
}

func (s *Server) broadcastLevel(w *world.World, packetID int32, data []byte) {
	if d := s.dimensionOfWorld(w); d != nil && d.plugin {
		s.broadcastWorld(w, packetID, data)
		return
	}
	s.mu.RLock()
	recipients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		if d := c.dimension(); d == nil || !d.plugin {
			recipients = append(recipients, c)
		}
	}
	s.mu.RUnlock()
	sendToAll(nil, recipients, outbound{id: packetID, data: data})
}

// Packets can outlive the broadcast. Leave data immutable after queueing.
func (s *Server) broadcastWorld(w *world.World, packetID int32, data []byte) {
	s.broadcastWorldExcept(w, nil, packetID, data)
}

func (s *Server) broadcastWorldExcept(w *world.World, except *client, packetID int32, data []byte) {
	s.broadcastPacketsWorldExcept(w, except, []outbound{{id: packetID, data: data}})
}

func (s *Server) broadcastPacketsWorldExcept(w *world.World, except *client, packets []outbound) {
	s.broadcastBodyWorldExcept(w, except, packets, false)
}

func (s *Server) broadcastBodyWorldExcept(w *world.World, except *client, packets []outbound, onlyVisible bool) {
	s.mu.RLock()
	recipients := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		if c != except && c.theWorld() == w && (!onlyVisible || bodyVisibleTo(except, c)) {
			recipients = append(recipients, c)
		}
	}
	s.mu.RUnlock()

	sendPacketsToAll(w, recipients, packets)
}

// Packets can outlive the broadcast. Leave data immutable after queueing.
func (s *Server) broadcastNear(w *world.World, x, y, z, radius float64, packetID int32, data []byte) {
	s.broadcastNearExcept(w, nil, x, y, z, radius, packetID, data)
}

func (s *Server) broadcastNearExcept(w *world.World, except *client, x, y, z, radius float64, packetID int32, data []byte) {
	s.broadcastNearExceptOutbound(w, except, x, y, z, radius, outbound{id: packetID, data: data})
}

func (s *Server) broadcastNearExceptOutbound(w *world.World, except *client, x, y, z, radius float64, p outbound) {
	s.mu.RLock()
	var recipients []*client
	sq := radius * radius
	for _, c := range s.clients {
		if c == except || c.theWorld() != w {
			continue
		}
		p := c.player.Position()
		dx, dy, dz := p.X-x, p.Y-y, p.Z-z
		if dx*dx+dy*dy+dz*dz < sq {
			recipients = append(recipients, c)
		}
	}
	s.mu.RUnlock()

	sendToAll(w, recipients, p)
}

const levelEventRange = 64

func (s *Server) broadcastChunkExcept(w *world.World, except *client, pos world.ChunkPos, packetID int32, data []byte) {
	recipients := s.appendChunkRecipients(nil, w, except, pos)
	sendToAll(w, recipients, outbound{id: packetID, data: data})
}

func (s *Server) appendChunkRecipients(dst []*client, w *world.World, except *client, pos world.ChunkPos) []*client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clients {
		if c != except && c.theWorld() == w && c.tracks(w, pos) {
			dst = append(dst, c)
		}
	}
	return dst
}

func (s *Server) broadcastBlockUpdate(w *world.World, x, y, z int32, state uint16) {
	s.broadcastChunkExcept(w, nil, world.ChunkPos{X: x >> 4, Z: z >> 4}, protocol.IDPlayBlockUpdate, blockUpdate(x, y, z, state))
}

func (s *Server) broadcastBlockChunkExcept(w *world.World, except *client, x, z int32, packetID int32, data []byte) {
	s.broadcastChunkExcept(w, except, world.ChunkPos{X: x >> 4, Z: z >> 4}, packetID, data)
}

func (s *Server) broadcastLevelEvent(w *world.World, event, x, y, z, data int32) {
	s.broadcastLevelEventExcept(w, nil, event, x, y, z, data)
}

func (s *Server) broadcastLevelEventExcept(w *world.World, except *client, event, x, y, z, data int32) {
	if event == protocol.WorldEventJukeboxPlay || event == protocol.WorldEventJukeboxStop {
		s.allaysHearJukebox(w, x, y, z, event == protocol.WorldEventJukeboxPlay)
	}
	s.broadcastNearExcept(w, except, float64(x), float64(y), float64(z), levelEventRange,
		protocol.IDPlayWorldEvent, worldEvent(event, x, y, z, data))
}

func (s *Server) broadcastBlockEvent(w *world.World, x, y, z int32, data []byte) {
	s.broadcastNear(w, float64(x), float64(y), float64(z), levelEventRange, protocol.IDPlayBlockAction, data)
}

func (s *Server) broadcastSoundPacketExcept(w *world.World, except *client, payload []byte) {
	r := protocol.NewReader(payload)
	fixed := float32(-1)
	if r.ReadVarInt() == 0 { // an inline event: its name, then its range
		r.ReadString(32767)
		if r.ReadBool() {
			fixed = r.ReadF32()
		}
	}
	r.ReadVarInt() // category
	x, y, z := float64(r.ReadI32())/8, float64(r.ReadI32())/8, float64(r.ReadI32())/8
	volume := r.ReadF32()
	if r.Err() != nil {
		s.broadcastWorldExcept(w, except, protocol.IDPlaySoundEffect, payload)
		return
	}
	radius := soundRange(volume)
	if fixed >= 0 {
		radius = float64(fixed)
	}
	s.broadcastNearExcept(w, except, x, y, z, radius, protocol.IDPlaySoundEffect, payload)
}

func soundRange(volume float32) float64 {
	if volume > 1 {
		return 16 * float64(volume)
	}
	return 16
}

func soundHolderRange(sound protocol.SoundHolder, volume float32) float64 {
	if sound.Name != "" && sound.HasRange {
		return float64(sound.Range)
	}
	return soundRange(volume)
}

func (s *Server) broadcastVoice(w *world.World, kind entity.MobType, silent bool, x, y, z float64, sound protocol.SoundHolder, volume, pitch float32) {
	if sound.ID < 0 && sound.Name == "" || silent {
		return
	}
	s.broadcastNear(w, x, y, z, soundRange(volume), protocol.IDPlaySoundEffect,
		soundEffectHolderAt(sound, mobSoundCategory(kind), x, y, z, volume, pitch))
}

func (s *Server) broadcastVoiceID(w *world.World, kind entity.MobType, silent bool, x, y, z float64, sound registry.Sound, volume, pitch float32) {
	if sound == registry.SoundNone || silent {
		return
	}
	s.broadcastSoundID(w, sound, mobSoundCategory(kind), x, y, z, volume, pitch)
}

type pendingSound struct {
	w             *world.World
	sound         protocol.SoundHolder
	category      int32
	x, y, z       float64
	volume, pitch float32
}

func (s *Server) broadcastSoundHolder(w *world.World, sound protocol.SoundHolder, category int32, x, y, z float64, volume, pitch float32) {
	s.broadcastNear(w, x, y, z, soundHolderRange(sound, volume), protocol.IDPlaySoundEffect,
		soundEffectHolderAt(sound, category, x, y, z, volume, pitch))
}

func (s *Server) broadcastSoundID(w *world.World, sound registry.Sound, category int32, x, y, z float64, volume, pitch float32) {
	s.broadcastNear(w, x, y, z, soundRange(volume), protocol.IDPlaySoundEffect,
		soundEffectIDAt(sound, category, x, y, z, volume, pitch))
}

func (s *Server) broadcastSoundIDExcept(w *world.World, except *client, sound registry.Sound, category int32, x, y, z float64, volume, pitch float32) {
	s.broadcastNearExcept(w, except, x, y, z, soundRange(volume), protocol.IDPlaySoundEffect,
		soundEffectIDAt(sound, category, x, y, z, volume, pitch))
}

func (s *Server) broadcastLazySoundIDExcept(w *world.World, except *client, sound registry.Sound, category int32, x, y, z float64, volume, pitch float32) {
	s.broadcastNearExceptOutbound(w, except, x, y, z, soundRange(volume),
		outbound{id: protocol.IDPlaySoundEffect, data: soundEffectIDAt(sound, category, x, y, z, volume, pitch), lazy: true})
}

func (s *Server) playPending(snd pendingSound) {
	s.broadcastSoundHolder(snd.w, snd.sound, snd.category, snd.x, snd.y, snd.z, snd.volume, snd.pitch)
}

func (s *Server) broadcastEntitySoundID(w *world.World, except *client, entityID int32, sound registry.Sound, category int32, x, y, z float64, volume, pitch float32) {
	s.broadcastNearExcept(w, except, x, y, z, soundRange(volume), protocol.IDPlayEntitySoundEffect,
		entitySoundEffectID(sound, category, entityID, volume, pitch))
}

func (s *Server) broadcastLight(w *world.World, changed []world.LightChange) {
	for _, ch := range changed {
		pos := ch.Pos
		s.mu.RLock()
		var recipients []*client
		for _, c := range s.clients {
			if c.theWorld() == w && c.tracksOnBorder(w, pos) {
				recipients = append(recipients, c)
			}
		}
		s.mu.RUnlock()
		if len(recipients) == 0 {
			continue
		}
		payload := w.UpdateLightPacket(pos, ch.Sky, ch.Block)
		if payload == nil {
			continue
		}
		sendToAll(w, recipients, outbound{id: protocol.IDPlayUpdateLight, data: payload})
	}
}

func (s *Server) relightAsync(w *world.World, x, z int32) {
	s.relightAreaAsync(w, x, z, x, z)
}

func (s *Server) relightAreaAsync(w *world.World, minX, minZ, maxX, maxZ int32) {
	s.relightBoxesAsync(w, []changeBox{{minX, minZ, maxX, maxZ}})
}

func (s *Server) relightBoxesAsync(w *world.World, boxes []changeBox) {
	for _, b := range boxes {
		if !w.LightMarkedIn(b.minX, b.minZ, b.maxX, b.maxZ) {
			continue
		}
		s.bookRelight(w, b)
	}
}

func (s *Server) bookRelight(w *world.World, b changeBox) {
	s.relightsRun.Add(1)
	w.RelightAreaTracked(b.minX, b.minZ, b.maxX, b.maxZ, &s.relightWG)
}

func (s *Server) publishRelight(w *world.World, changed []world.LightChange) {
	if !s.loopRunning() {
		s.broadcastLight(w, changed)
		return
	}
	w.MarkLightChanged(changed)
}

func (s *Server) physicsFor(w *world.World) *world.Physics {
	return s.dimensionOfWorld(w).physics
}

func (s *Server) obstructed(w *world.World, x, y, z int32, state uint16) bool {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	for _, c := range clients {
		if c.theWorld() != w {
			continue
		}
		pos := c.player.Position()
		if pos.X < float64(x)-playerReachWidth/2 || pos.X > float64(x+1)+playerReachWidth/2 ||
			pos.Z < float64(z)-playerReachWidth/2 || pos.Z > float64(z+1)+playerReachWidth/2 ||
			pos.Y > float64(y+1) || pos.Y+playerReachHeight < float64(y) {
			continue
		}
		if c.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		d := c.dims(c.player.Appearance().Pose)
		if boxOverlapsPlaced(x, y, z, state,
			pos.X-d.Width/2, pos.Y, pos.Z-d.Width/2,
			pos.X+d.Width/2, pos.Y+d.Height, pos.Z+d.Width/2) {
			return true
		}
	}

	s.mobsMu.Lock()
	herd := s.herdOf(w)
	box := [6]float64{float64(x) - mobIndexMargin, float64(y), float64(z) - mobIndexMargin,
		float64(x) + 1 + mobIndexMargin, float64(y) + 1, float64(z) + 1 + mobIndexMargin}
	area, indexed := smallChunkArea(&box)
	hit := false
	herd.mobsInArea(area, indexed, func(m *entity.Mob) bool {
		hit = mobOverlapsPlaced(x, y, z, state, m)
		return !hit
	})
	if hit {
		s.mobsMu.Unlock()
		return true
	}
	for _, corpse := range herd.dying {
		if mobOverlapsPlaced(x, y, z, state, corpse.ent.mob) {
			s.mobsMu.Unlock()
			return true
		}
	}
	s.mobsMu.Unlock()

	overlaps := func(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
		return boxOverlapsPlaced(x, y, z, state, minX, minY, minZ, maxX, maxY, maxZ)
	}

	s.tntMu.Lock()
	hit = anyBody(&s.tntChunks, s.tnts, &area, indexed, func(it *tntEntity) bool {
		return it.w == w && !it.tnt.Dead && overlaps(it.tnt.X-entity.TNTHalfWidth, it.tnt.Y, it.tnt.Z-entity.TNTHalfWidth,
			it.tnt.X+entity.TNTHalfWidth, it.tnt.Y+entity.TNTHeight, it.tnt.Z+entity.TNTHalfWidth)
	})
	s.tntMu.Unlock()
	if hit {
		return true
	}

	s.fallingMu.Lock()
	hit = anyBody(&s.fallingChunks, s.fallings, &area, indexed, func(it *fallingEntity) bool {
		return it.w == w && !it.fb.Dead && overlaps(it.fb.X-entity.FallingHalfWidth, it.fb.Y, it.fb.Z-entity.FallingHalfWidth,
			it.fb.X+entity.FallingHalfWidth, it.fb.Y+entity.FallingHeight, it.fb.Z+entity.FallingHalfWidth)
	})
	s.fallingMu.Unlock()
	if hit {
		return true
	}

	s.boatsMu.Lock()
	hit = anyBody(&s.boatChunks, s.boats, &area, indexed, func(it *boatEntity) bool {
		return it.w == w && !it.boat.Dead && overlaps(it.boat.X-entity.BoatHalfWidth, it.boat.Y, it.boat.Z-entity.BoatHalfWidth,
			it.boat.X+entity.BoatHalfWidth, it.boat.Y+entity.BoatHeight, it.boat.Z+entity.BoatHalfWidth)
	})
	s.boatsMu.Unlock()
	if hit {
		return true
	}

	s.minecartsMu.Lock()
	hit = anyBody(&s.minecartChunks, s.minecarts, &area, indexed, func(it *minecartEntity) bool {
		if it.w != w || it.cart.Dead {
			return false
		}
		minX, minY, minZ, maxX, maxY, maxZ := it.cart.Box()
		return overlaps(minX, minY, minZ, maxX, maxY, maxZ)
	})
	s.minecartsMu.Unlock()
	if hit {
		return true
	}

	s.endCrystalsMu.Lock()
	hit = anyBody(&s.crystalChunks, s.endCrystals, &area, indexed, func(ent *endCrystalEntity) bool {
		if ent.w != w || ent.crystal.Dead {
			return false
		}
		minX, minY, minZ, maxX, maxY, maxZ := ent.crystal.BlastBox()
		return overlaps(minX, minY, minZ, maxX, maxY, maxZ)
	})
	s.endCrystalsMu.Unlock()
	if hit {
		return true
	}

	s.armorStandsMu.Lock()
	hit = anyBody(&s.standChunks, s.armorStands, &area, indexed, func(ent *armorStandEntity) bool {
		if ent.w != w || ent.stand.Dead || ent.stand.Marker {
			return false
		}
		minX, minY, minZ, maxX, maxY, maxZ := ent.stand.Box().Corners()
		return overlaps(minX, minY, minZ, maxX, maxY, maxZ)
	})
	s.armorStandsMu.Unlock()
	if hit {
		return true
	}

	s.mannequinsMu.Lock()
	defer s.mannequinsMu.Unlock()
	return anyBody(&s.mannequinChunks, s.mannequins, &area, indexed, func(ent *mannequinEntity) bool {
		if ent.w != w || ent.mannequin.Dead {
			return false
		}
		minX, minY, minZ, maxX, maxY, maxZ := ent.mannequin.BlastBox()
		return overlaps(minX, minY, minZ, maxX, maxY, maxZ)
	})
}

func anyBody[E any](ix *entity.ChunkIndex[E], all []E, area *chunkArea, indexed bool, hit func(E) bool) bool {
	found := false
	test := func(e E) bool {
		found = hit(e)
		return !found
	}
	if indexed {
		bodiesInChunks(ix, nil, area, test)
		return found
	}
	for _, e := range all {
		if !test(e) {
			break
		}
	}
	return found
}

var (
	playerReachWidth  = 0.6*registry.Attributes[registry.AttributeScale].Max + 1
	playerReachHeight = 1.8*registry.Attributes[registry.AttributeScale].Max + 1
)

const mobIndexMargin = 3

func mobOverlapsPlaced(x, y, z int32, state uint16, m *entity.Mob) bool {
	hw := m.BbWidth() / 2
	return boxOverlapsPlaced(x, y, z, state,
		m.X-hw, m.Y, m.Z-hw, m.X+hw, m.Y+m.BbHeight(), m.Z+hw)
}

func boxOverlapsPlaced(x, y, z int32, state uint16, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	if !cellNearBox(x, y, z, minX, minY, minZ, maxX, maxY, maxZ) {
		return false
	}
	return blockOverlapsBody(x, y, z, state, minX, minY, minZ, maxX, maxY, maxZ)
}

func cellNearBox(x, y, z int32, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	const (
		xzPad = 4.0 / 16.0
		yPad  = 8.0 / 16.0
	)
	fx, fy, fz := float64(x), float64(y), float64(z)
	return minX < fx+1+xzPad && maxX > fx-xzPad &&
		minY < fy+1+yPad && maxY > fy &&
		minZ < fz+1+xzPad && maxZ > fz-xzPad
}

func blockOverlapsBody(x, y, z int32, state uint16, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	return world.StateCollides(state, x, y, z, minX, minY, minZ, maxX, maxY, maxZ)
}

type joinRefusal struct {
	reason protocol.Text
	text   string
}

func (e *joinRefusal) Error() string {
	if e.text != "" {
		return e.text
	}
	return "join refused: " + e.reason.Plain()
}

var errShutdownRefusal = &joinRefusal{
	reason: protocol.Text{Translate: "multiplayer.disconnect.server_shutdown"},
	text:   "server is shutting down",
}

func (s *Server) shuttingDown() bool {
	select {
	case <-s.stopping:
		return true
	default:
		return false
	}
}

// Call endJoin after each admitted join registers or is refused.
func (s *Server) beginJoin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shuttingDown() {
		return false
	}
	s.joins.Add(1)
	return true
}

func (s *Server) endJoin() { s.joins.Done() }

func (s *Server) clientsLocked() []*client {
	out := make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		out = append(out, c)
	}
	return out
}
