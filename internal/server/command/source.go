package command

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/commandsyntax"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/internal/server/metrics"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type EntityQuery struct {
	Type         string      // an entity type's name; "" for any
	Dimension    string      // a dimension's name; "" for every dimension
	Box          *[6]float64 // min x, y, z then max x, y, z; nil for anywhere
	SectionOrder bool
	UUID         *uuid.UUID  // the one entity asked for; nil for any
	Tags         []TagFilter // every one must pass

	Limit  int
	Accept func(Entity) bool

	Order  int
	Anchor player.Position

	IncludeDead bool
}

type TagFilter = commandsyntax.TagFilter

func (q *EntityQuery) RejectsTags(size int, contains func(string) bool) bool {
	if q == nil {
		return false
	}
	for _, f := range q.Tags {
		if !f.Passes(size, contains) {
			return true
		}
	}
	return false
}

func (q *EntityQuery) Rejects(typ, dim string, box [6]float64, id uuid.UUID) bool {
	return q.RejectsHead(typ, dim, id) || q.RejectsBox(box)
}

func (q *EntityQuery) RejectsHead(typ, dim string, id uuid.UUID) bool {
	if q == nil {
		return false
	}
	if q.Type != "" && typ != q.Type || q.Dimension != "" && dim != q.Dimension {
		return true
	}
	return q.UUID != nil && id != *q.UUID
}

func (q *EntityQuery) RejectsBox(box [6]float64) bool {
	if q == nil || q.Box == nil {
		return false
	}
	b := q.Box
	return !(box[3] > b[0] && box[0] < b[3] && box[4] > b[1] && box[1] < b[4] && box[5] > b[2] && box[2] < b[5])
}

type ItemFilter func(stack protocol.ItemStack) bool

type RandomSequence interface {
	IntBetween(lo, hi int32) int32
}

type Context struct {
	Pos      player.Position
	HasPos   bool
	Dim      string
	HasDim   bool
	Executor Entity
	Eyes     bool
	Quiet    bool
	Silent   bool
}

type Move struct {
	Pos          player.Position
	Offset       player.Position
	RelX         bool
	RelY         bool
	RelZ         bool
	RelYaw       bool
	RelPitch     bool
	DeltaX       bool
	DeltaY       bool
	DeltaZ       bool
	RotateDelta  bool
	KeepRotation bool
	Want         player.Position
	Command      bool
	LookAt       *LookAt
}

type LookAt struct {
	Pos      player.Position
	FromEyes bool
	Entity   int32
	ToEyes   bool
}

type Entity interface {
	DisplayName() protocol.Text

	PlainName() string

	EntityType() string

	UUID() uuid.UUID

	EntityID() int32

	DimensionName() string

	Position() player.Position

	EyePosition() player.Position

	Box() (minX, minY, minZ, maxX, maxY, maxZ float64)

	Alive() bool

	Kill()

	Swing(offHand bool, anim registry.SwingAnimation) bool

	Teleport(move Move, dim string, by string)

	Rotate(yaw, pitch float32)

	LookAt(yaw, pitch float32, look LookAt)

	ItemIn(slot ItemSlot) (protocol.ItemStack, bool)

	SetItemIn(slot ItemSlot, stack protocol.ItemStack) bool

	UpdateItemIn(slot ItemSlot, update func(protocol.ItemStack) (protocol.ItemStack, bool)) bool

	Tags() []string

	AddTag(tag string) bool

	RemoveTag(tag string) bool
}

type Target interface {
	Entity

	Name() string

	Profile() player.Profile

	GameModeNumber() int32

	EyePosition() player.Position

	SetGameMode(mode int32) bool

	Notify(text protocol.Text)

	ShowTitle(kind TitleKind, text protocol.Text)

	SetTitleTimes(fadeIn, stay, fadeOut int32)

	ClearTitles(reset bool)

	AddPostEffect(id string) bool
	RemovePostEffect(id string) bool
	ClearPostEffects() bool

	PostEffects() []string

	Teleport(move Move, dim string, by string)

	Rotate(yaw, pitch float32)

	Kill()

	SetCamera(target Entity)

	PickBlock(reach float64) (x, y, z int32)

	HighlightTestPos(absolute, relative [3]int32)

	GiveItem(stack protocol.ItemStack)

	AddItem(stack protocol.ItemStack) bool

	ClearInventory(filter ItemFilter, count int64, hasCount bool) int64

	SetSpawnPoint(pos world.SpawnPos, yaw, pitch float32, dimension string)

	PlaySound(name string, source int32, x, y, z float64, volume, pitch float32, seed int64)

	StopSound(source int32, sound string)

	SendParticle(id int32, data []byte, force bool, x, y, z float64, dx, dy, dz, speed float32, count int32)

	Transfer(host string, port int32)

	GiveExperiencePoints(points int)
	GiveExperienceLevels(levels int)
	SetExperiencePoints(points int) bool
	SetExperienceLevels(levels int) bool
	ExperiencePoints() int
	ExperienceLevels() int

	Advancements() *advancement.Progress
	FlushAdvancements(show bool)
	AnnounceAdvancements()
	BroadcastItemChanges()

	IncomingMessage(from protocol.Text, message *chatsecurity.Message, resolved protocol.Text)

	OutgoingMessage(from protocol.Text, message *chatsecurity.Message, to protocol.Text, resolved protocol.Text)

	TeamMessage(outgoing bool, from protocol.Text, message *chatsecurity.Message, team protocol.Text, resolved protocol.Text)

	IP() string

	Disconnect(reason protocol.Text)

	ShowDialog(dialog DialogRef)
	ClearDialog()

	PermLevel() int
	SetPermLevel(level int)
	ResendPermissionState()
}

type BanListEntry struct {
	Name   protocol.Text
	Source string
	Reason protocol.Text
}

type Source interface {
	Name() string
	DisplayName() protocol.Text
	Position() player.Position
	EyePosition() player.Position
	PermLevel() int
	OutgoingMessage(from protocol.Text, message *chatsecurity.Message, to protocol.Text, resolved protocol.Text)

	Info(msg string, args ...any)

	Feedback(key string, with ...protocol.Text) error
	FeedbackText(text protocol.Text) error

	Silent() bool

	InformAdmins(message protocol.Text)

	Message(text protocol.Text) error

	Error(key string) error

	ErrorWith(key string, with ...protocol.Text) error

	CommandTree() *Node

	OnlinePlayers() []player.Profile
	MaxPlayers() int

	OnlineMode() bool

	OnlineTargets() []Target

	OnlineTargetsIn(dimension string) []Target

	SelfEntity() Entity

	Entities(q EntityQuery) []Entity

	InContext(ctx Context) (Source, bool)

	AnchorEyes() bool

	BiomeAt(x, y, z int32) string
	LocationReader() rules.LocationReader

	EnvironmentFloat(attribute string, x, y, z float64) float32
	IsRaining() bool
	IsThundering() bool

	HeightmapHeight(kind string, x, z int32) int32

	Random() *rand.Rand

	RandomSequence(id string) RandomSequence
	LootRandom(id string) rules.LootRand
	ResetRandomSequence(id string, salt int32, hasSalt bool, includeWorldSeed, includeSequenceID bool)
	ResetAllRandomSequences(salt int32, hasSalt bool, includeWorldSeed, includeSequenceID bool) int
	RandomSequenceIDs() []string

	ChatArgument(name string) *chatsecurity.Message

	BroadcastSay(message *chatsecurity.Message, resolved protocol.Text)
	BroadcastMe(message *chatsecurity.Message, resolved protocol.Text)

	BroadcastSystemMessage(text protocol.Text)

	Seed() int64

	Difficulty() uint8
	SetDefaultGameMode(mode int32) int32

	SetDifficulty(d uint8)
	BroadcastDifficulty()

	SetWeather(raining, thundering bool, rainTime, thunderTime, clearTime int32)
	RollDice(dice world.Dice) int32

	ClockTime(clock string) (worldAge, total int64, ok bool)
	GameTime() int64
	DefaultClock() (string, bool)
	MoveClockToMarker(clock string, ticks, period int64) bool
	SetClockTime(clock string, ticks int64) bool
	AddClockTime(clock string, ticks int64)
	SetClockPaused(clock string, paused bool) bool
	SetClockRate(clock string, rate float32) bool

	BoolRule(id world.GameRuleIndex) bool
	IntRule(id world.GameRuleIndex) int32
	SetBoolRule(id world.GameRuleIndex, value bool)
	SetIntRule(id world.GameRuleIndex, value int32)
	RuleChanged(id string)

	DimensionName() string
	DimensionTypeName() string
	DimensionKnown(name string) bool
	BlockAt(x, y, z int32) uint16
	SetBlock(x, y, z int32, state uint16) bool
	SetBlockTagged(x, y, z int32, state uint16, defined map[string]string, tag nbt.CompoundTag, strict, destroy bool) bool
	HoldChunk(x, z int32) (release func())
	HeightRange() (minY, maxY int32)
	BlockLoaded(x, y, z int32) bool
	ContainerSizeAt(x, y, z int32) int
	ItemInContainerAt(x, y, z int32, slot int) protocol.ItemStack
	SetItemInContainerAt(x, y, z int32, slot int, stack protocol.ItemStack)
	UpdateItemInContainerAt(x, y, z int32, slot int, stack protocol.ItemStack)
	CanPlaceItemInContainerAt(x, y, z int32, slot int, stack protocol.ItemStack) bool
	BlockLootContextAt(x, y, z int32) rules.LootContext
	InWorldBounds(x, y, z int32) bool
	FillCells(changes []world.BlockChange, accept func(x, y, z int32, old uint16) bool, defined map[string]string, tag nbt.Compound, strict, destroy, handNew bool) int
	FillBiomes(box world.BiomeBox, biome string, filter func(current string) bool) (count int, ok bool)
	PlaceFeature(feature world.ConfiguredFeature, x, y, z int32) bool
	PlaceStructure(id string, x, z int32) world.StructurePlacement
	PlaceJigsaw(pool, target string, depth int, x, y, z int32) world.StructurePlacement
	PlaceTemplate(t *world.PlacedTemplate, strict bool)
	FindClosestBiome(search world.BiomeSearch) (world.BiomeHit, bool)
	NearestStructure(ids []string, x, y, z int32, radius int) (fx, fz int32, found string, ok bool)
	NearestPOI(types []string, x, y, z int32, radius int) (fx, fy, fz int32, typ string, ok bool)
	TestInstanceBlocks(x, y, z int32, radius int, everyDimension bool) []TestInstanceBlock
	CreateTest(id string, x, y, z int32, size [3]int32)
	ResetTest(x, y, z int32) bool
	ClearTest(x, y, z int32)
	StopTests()
	RunTests(request TestRun)
	TestInstance(id string) (datapack.TestInstance, bool)
	FailedTests(onlyRequired bool) []string
	CloneCells(changes []world.BlockChange, tags []nbt.Compound, strict bool) int
	BlockTicksIn(loX, loY, loZ, hiX, hiY, hiZ int32) world.BlockTicks
	ScheduleBlockTicks(ticks world.BlockTicks, offX, offY, offZ int32)
	BlockEntityTagAt(x, y, z int32) (nbt.CompoundTag, bool)
	BlockBoxLoaded(x0, z0, x1, z1 int32) bool
	ListTemplates() []string
	LoadTemplate(id string) (t *world.Template, ok bool)
	SetWorldSpawn(pos world.SpawnPos, dimension string)
	WorldBorder() WorldBorder
	ForcedChunks() []world.ChunkPos
	ChunkForced(x, z int32) bool
	SetChunkForced(x, z int32, forced bool) bool
	SummonMob(kind string, x, y, z float64) (int32, uuid.UUID, bool)
	SummonMobTagged(kind string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonOrb(x, y, z float64, value int, noGravity bool, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonTNT(x, y, z float64, fuse int, noGravity bool, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonItem(x, y, z float64, stack protocol.ItemStack, pickupDelay int, noGravity bool, tag nbt.Compound) (int32, uuid.UUID, error)
	EntityDisplayName(entityType string, id uuid.UUID, name protocol.Text) protocol.Text
	SummonLightning(x, y, z float64) (int32, uuid.UUID, bool)
	SummonArmorStand(x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonFallingBlock(x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonArrow(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonThrown(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonPainting(x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonFixture(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonSaved(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonFrame(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonBoat(kind string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)
	SummonMinecart(kind string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error)

	ReadCommandStorage(id string, fn func(storage nbt.CompoundTag))
	ModifyCommandStorage(id string, fn func(live nbt.CompoundTag) (changed bool))
	SetCommandStorage(id string, data nbt.CompoundTag)

	CreateStopwatch(id string) bool
	StopwatchSeconds(id string) (float64, bool)
	RestartStopwatch(id string) bool
	RemoveStopwatch(id string) bool
	StopwatchIDs() []string

	Functions() *Functions

	DataPacks() DataPacks

	ScheduledEvents() *world.TimerQueue

	Scoreboard() Scoreboard

	DefaultOpLevel() int
	OpListExists() bool
	GrantOp(profile player.Profile, level int)
	RevokeOp(profile player.Profile)
	OpListLevel(profile player.Profile) int
	OpListed(profile player.Profile) bool

	KnownProfiles() []player.Profile

	LookupProfile(name string) (player.Profile, bool)

	FetchProfileByName(name string) (player.Profile, bool)
	FetchProfileByID(id uuid.UUID) (player.Profile, bool)

	AvatarProfile(e Entity) (nbt.Compound, bool)

	BanPlayer(profile player.Profile, reason string) (target Target, added bool)
	PardonPlayer(profile player.Profile) bool
	BannedPlayers() []player.Profile
	BanList() []BanListEntry

	OnlinePlayerIP(name string) (string, bool)
	BanIP(ip, reason string) (affected []Target, added bool)
	PardonIP(ip string) bool
	BannedIPs() []string
	IPBanList() []BanListEntry

	WhitelistEnabled() bool
	SetWhitelistEnabled(enabled bool)
	WhitelistHas(profile player.Profile) bool
	WhitelistAdd(profile player.Profile)
	WhitelistRemove(profile player.Profile)
	WhitelistProfiles() []player.Profile
	ReloadWhitelist()
	KickUnlisted()

	Metrics() *metrics.Recorder

	ServerDir() string

	TickRate() TickRateManager

	StopServer()

	AddBossBar(id string, name nbt.Tag) (display protocol.Text, created bool)

	SetBossBarPlayers(id string, targets []Target) BossBarResult

	SetBossBarValue(id string, value int32) BossBarResult

	SetBossBarMax(id string, maxValue int32) BossBarResult

	SetBossBarVisible(id string, visible bool) BossBarResult

	RemoveBossBar(id string) (display protocol.Text, remaining int, ok bool)

	SetBossBarName(id string, name nbt.Tag) BossBarResult

	SetBossBarColor(id string, color int32) BossBarResult

	SetBossBarStyle(id string, style int32) BossBarResult

	BossBar(id string) (BossBarInfo, bool)

	BossBars() []BossBarInfo

	BossBarIDs() []string

	SaveAll(flush bool) bool

	SetSaving(on bool) bool

	SetIdleTimeout(minutes int)
}

type BossBarInfo struct {
	Display    protocol.Text
	Value, Max int32
	Visible    bool
	Players    []uuid.UUID
}

type BossBarResult struct {
	Existed, Changed bool
	Display          protocol.Text
	Players          int
}

func feedbackToAdmins(src Source, key string, with ...protocol.Text) error {
	if err := src.Feedback(key, with...); err != nil {
		return err
	}
	src.InformAdmins(protocol.Text{Translate: key, With: with})
	return nil
}

type TickRateManager interface {
	Rate() float32
	SetRate(rate float32)
	NanosecondsPerTick() int64

	Frozen() bool
	SetFrozen(frozen bool)

	Step(ticks int) bool
	StopStep() bool

	Sprinting() bool
	Sprint(ticks int) bool
	StopSprint() bool
}

type FeedbackWanter interface {
	WantsFeedback() bool
}

func wantsFeedback(src Source) bool {
	if src.Silent() {
		return false
	}
	w, ok := src.(FeedbackWanter)
	return !ok || w.WantsFeedback()
}
