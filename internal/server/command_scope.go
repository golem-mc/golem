package server

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"strings"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type worldScope struct {
	srv *Server
	in  func() *dimension
	by  func() player.Profile

	quiet       bool
	spawnReason uint8
}

func (ws worldScope) summonReason() plugin.SpawnReason {
	if ws.spawnReason != 0 {
		return plugin.SpawnReason(ws.spawnReason - 1)
	}
	return plugin.SpawnCommand
}

func (ws worldScope) logSummon(msg string, args ...any) {
	if ws.quiet || !slog.Default().Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	slog.Debug(msg, append(args, "by", ws.by().Name)...)
}

// OnlinePlayers returns every player's profile in player-list order, /list's
// order.
func (ws worldScope) OnlinePlayers() []player.Profile { return ws.srv.onlineProfiles() }

func (ws worldScope) MaxPlayers() int { return int(ws.srv.maxPlayers.Load()) }

func (ws worldScope) OnlineMode() bool { return ws.srv.Config.OnlineMode }

// OnlineTargets returns every player as a target in player-list order,
// vanilla's selector resolution order.
func (ws worldScope) OnlineTargets() []command.Target {
	clients := ws.srv.playerClients()
	targets := make([]command.Target, 0, len(clients))
	for _, target := range clients {
		targets = append(targets, target)
	}
	return targets
}

// player-list order, a world-limited selector's order.
func (ws worldScope) OnlineTargetsIn(dimension string) []command.Target {
	clients := ws.srv.playerClientsIn(dimension)
	targets := make([]command.Target, 0, len(clients))
	for _, target := range clients {
		targets = append(targets, target)
	}
	return targets
}

func (ws worldScope) BroadcastSay(message *chatsecurity.Message, resolved protocol.Text) {
	ws.srv.broadcastChatMessage("minecraft:say_command", protocol.Text{Text: ws.by().Name}, resolved)
}

func (ws worldScope) BroadcastMe(message *chatsecurity.Message, resolved protocol.Text) {
	ws.srv.broadcastChatMessage("minecraft:emote_command", protocol.Text{Text: ws.by().Name}, resolved)
}

func (ws worldScope) BroadcastSystemMessage(text protocol.Text) {
	ws.srv.broadcastSystemMessage(text)
}

func (ws worldScope) Seed() int64 {
	if ws.srv.world.HasSeed() {
		return ws.srv.world.SeedValue()
	}
	return 0
}

func (ws worldScope) levelDim() *dimension {
	if d := ws.in(); d.plugin {
		return d
	}
	return ws.srv.allDims()[0]
}

func (ws worldScope) Difficulty() uint8 { return ws.levelDim().w.Difficulty() }

func (ws worldScope) SetDefaultGameMode(mode int32) int32 {
	ws.srv.setDefaultGameMode(mode)
	return ws.srv.enforceGameMode()
}

func (s *Server) setDefaultGameMode(mode int32) {
	s.defaultGameMode.Store(mode)
	s.world.SetGameType(mode)
}

func (s *Server) enforceGameMode() int32 {
	if !s.forceGameMode.Load() {
		return 0
	}
	mode := s.defaultGameMode.Load()
	var count int32
	for _, c := range s.playerClients() {
		if c.SetGameMode(mode) {
			count++
		}
	}
	return count
}

func (ws worldScope) SetDifficulty(d uint8) { ws.levelDim().w.SetDifficulty(d) }

func (ws worldScope) BroadcastDifficulty() { ws.srv.broadcastDifficultyOf(ws.levelDim().w) }

// broadcastDifficulty sends every player the difficulty and lock.
func (s *Server) broadcastDifficulty() { s.broadcastDifficultyOf(s.world) }

// broadcastDifficultyOf sends the players of w's level its difficulty and lock.
func (s *Server) broadcastDifficultyOf(w *world.World) {
	s.broadcastLevel(w, protocol.IDPlayDifficulty, difficultyPayload(w.Difficulty(), w.DifficultyLocked()))
}

func difficultyPayload(d uint8, locked bool) []byte {
	var b protocol.Buffer
	b.PutU8(d)
	b.PutBool(locked)
	return b.Bytes()
}

func (ws worldScope) SetWeather(raining, thundering bool, rainTime, thunderTime, clearTime int32) {
	ws.srv.setWeatherAllowed(ws.levelDim(), raining, thundering, rainTime, thunderTime, clearTime)
}

func (ws worldScope) RollDice(dice world.Dice) int32 { return dice.Roll(ws.levelDim().w) }

// read (vanilla's order); each draw marks the sequences' file dirty, as
func (ws worldScope) RandomSequence(id string) command.RandomSequence {
	return ws.srv.randomSequences.Get(id, ws.srv.world.SeedValue())
}

func (ws worldScope) LootRandom(id string) rules.LootRand {
	return lootReads{ws.srv}.LootRandom(id)
}

func (ws worldScope) ResetRandomSequence(id string, salt int32, hasSalt bool, includeWorldSeed, includeSequenceID bool) {
	ws.srv.randomSequences.Reset(id, ws.srv.world.SeedValue(), salt, hasSalt, includeWorldSeed, includeSequenceID)
}

func (ws worldScope) ResetAllRandomSequences(salt int32, hasSalt bool, includeWorldSeed, includeSequenceID bool) int {
	return ws.srv.randomSequences.ResetAll(salt, hasSalt, includeWorldSeed, includeSequenceID)
}

func (ws worldScope) RandomSequenceIDs() []string { return ws.srv.randomSequences.IDs() }

func (ws worldScope) DefaultClock() (string, bool) { return ws.in().w.DefaultClock() }

func (ws worldScope) ClockTime(clock string) (worldAge, total int64, ok bool) {
	return ws.levelDim().w.ClockTime(clock)
}

func (ws worldScope) GameTime() int64 {
	age, _ := ws.levelDim().w.Time()
	return age
}

func (ws worldScope) SetClockTime(clock string, ticks int64) bool {
	w := ws.levelDim().w
	return ws.changedClock(clock, ws.skipClock(plugin.SkipCommand, func() bool { return w.SetClockTime(clock, ticks) }))
}

func (ws worldScope) AddClockTime(clock string, ticks int64) {
	w := ws.levelDim().w
	ws.skipClock(plugin.SkipCommand, func() bool { w.AddClockTime(clock, ticks); return true })
	ws.srv.broadcastTimeOf(w, clock)
}

func (ws worldScope) MoveClockToMarker(clock string, ticks, period int64) bool {
	w := ws.levelDim().w
	return ws.changedClock(clock, ws.skipClock(plugin.SkipCommand, func() bool { return w.MoveClockToMarker(clock, ticks, period) }))
}

func (ws worldScope) skipClock(reason plugin.TimeSkipReason, apply func() bool) bool {
	return ws.srv.skipClock(ws.levelDim().w, reason, apply)
}

func (ws worldScope) SetClockPaused(clock string, paused bool) bool {
	return ws.changedClock(clock, ws.levelDim().w.SetClockPaused(clock, paused))
}

func (ws worldScope) SetClockRate(clock string, rate float32) bool {
	return ws.changedClock(clock, ws.levelDim().w.SetClockRate(clock, rate))
}

func (ws worldScope) changedClock(clock string, changed bool) bool {
	if changed {
		ws.srv.broadcastTimeOf(ws.levelDim().w, clock)
	}
	return changed
}

func (s *Server) broadcastTime(clocks ...string) { s.broadcastTimeOf(s.world, clocks...) }

func (s *Server) broadcastTimeOf(w *world.World, clocks ...string) {
	if len(clocks) == 0 {
		clocks = w.Clocks()
	}
	s.broadcastLevel(w, protocol.IDPlayUpdateTime, updateTimePayload(w, clocks...))
}

func (ws worldScope) rules() *world.World {
	if ws.in != nil {
		if d := ws.in(); d != nil && d.plugin {
			return d.w
		}
	}
	return ws.srv.world
}

func (ws worldScope) ownsRules() bool { return ws.rules() != ws.srv.world }

func (ws worldScope) ruleAudience() ruleAudience {
	if ws.ownsRules() {
		return ruleAudience(ws.srv.playerClientsIn(ws.in().name))
	}
	var out ruleAudience
	for _, c := range ws.srv.playerClients() {
		if !c.dimension().plugin {
			out = append(out, c)
		}
	}
	return out
}

type ruleAudience []*client

func (a ruleAudience) send(packetID int32, data []byte) {
	for _, c := range a {
		c.send(packetID, data)
	}
}

func (ws worldScope) BoolRule(id world.GameRuleIndex) bool { return ws.rules().BoolRule(id) }

func (ws worldScope) IntRule(id world.GameRuleIndex) int32 { return ws.rules().IntRule(id) }

func (ws worldScope) SetBoolRule(id world.GameRuleIndex, value bool) {
	ws.rules().SetBoolRule(id, value)
}

func (ws worldScope) SetIntRule(id world.GameRuleIndex, value int32) {
	ws.rules().SetIntRule(id, value)
}

func (ws worldScope) RuleChanged(id string) {
	s := ws.srv
	if !ws.ownsRules() {
		if r, ok := world.RuleByID(id); ok && !r.FeatureGated {
			s.mgmt.GameRuleChanged(s.managementRule(r))
		}
	}
	rules := ws.rules()
	audience := ws.ruleAudience()
	switch world.RuleIndex(id) {
	case world.RuleAdvanceTime:
		s.broadcastTimeOf(rules)
	case world.RuleImmediateRespawn:
		value := float32(0)
		if rules.BoolRule(world.RuleImmediateRespawn) {
			value = 1
		}
		audience.send(protocol.IDPlayGameEvent, gameEventPayload(protocol.GameEventImmediateRespawn, value))
	case world.RuleLimitedCrafting:
		value := float32(0)
		if rules.BoolRule(world.RuleLimitedCrafting) {
			value = 1
		}
		audience.send(protocol.IDPlayGameEvent, gameEventPayload(protocol.GameEventLimitedCrafting, value))
		for _, c := range audience {
			c.refreshCraftingResult()
		}
	case world.RuleReducedDebug:
		status := protocol.EntityStatusReducedDebugOff
		if rules.BoolRule(world.RuleReducedDebug) {
			status = protocol.EntityStatusReducedDebugOn
		}
		for _, other := range audience {
			other.send(protocol.IDPlayEntityEvent,
				entityEventPayload(other.player.EntityID, uint8(status)))
		}
	}
}

func (ws worldScope) SetWorldSpawn(pos world.SpawnPos, dimension string) {
	prev, _ := ws.srv.world.SpawnIn()
	ws.srv.world.SetSpawnIn(pos, dimension)
	ws.srv.fireSpawnChange(ws.srv.dimensionByName(dimension), prev)
	ws.srv.broadcastSpawnPosition()
	slog.Info("world spawn set", "x", pos.X, "y", pos.Y, "z", pos.Z, "by", ws.by().Name)
}

func (ws worldScope) ForcedChunks() []world.ChunkPos { return ws.in().w.ForcedChunks() }

func (ws worldScope) ChunkForced(x, z int32) bool {
	return ws.in().w.ChunkForced(world.ChunkPos{X: x, Z: z})
}

func (ws worldScope) SetChunkForced(x, z int32, forced bool) bool {
	return ws.in().w.SetChunkForced(world.ChunkPos{X: x, Z: z}, forced)
}

func (ws worldScope) DefaultOpLevel() int { return int(ws.srv.opLevel.Load()) }

func (ws worldScope) OpListExists() bool { return ws.srv.ops.hasList() }

func (ws worldScope) GrantOp(profile player.Profile, level int) {
	ws.srv.opPut(opEntry{UUID: profile.UUID.String(), Name: profile.Name, Level: level,
		BypassesPlayerLimit: ws.srv.ops.bypassesPlayerLimit(profile.UUID)})
}

func (ws worldScope) RevokeOp(profile player.Profile) { ws.srv.deop(profile.UUID) }

func (ws worldScope) OpListLevel(profile player.Profile) int {
	return ws.srv.ops.Level(profile.UUID)
}

func (ws worldScope) OpListed(profile player.Profile) bool {
	return ws.srv.ops.listed(profile.UUID)
}

func (ws worldScope) KnownProfiles() []player.Profile {
	cached := ws.srv.usercache.profiles()
	profiles := append(cached, ws.srv.bans.playerProfiles()...)
	return append(profiles, ws.srv.whitelist.profiles()...)
}

func (ws worldScope) LookupProfile(name string) (player.Profile, bool) {
	return ws.srv.lookupProfileByName(name)
}

func (ws worldScope) BanPlayer(profile player.Profile, reason string) (command.Target, bool) {
	if _, banned := ws.srv.bans.bannedPlayer(profile.UUID); banned {
		return nil, false
	}
	ws.srv.banPut(newBanEntry(profile, ws.by().Name, reason))
	target := ws.srv.clientByUUID(profile.UUID)
	if target == nil {
		return nil, true
	}
	return target, true
}

func (ws worldScope) PardonPlayer(profile player.Profile) bool {
	return ws.srv.banRemove(profile)
}

func (ws worldScope) BannedPlayers() []player.Profile { return ws.srv.bans.playerProfiles() }

func (ws worldScope) BanList() []command.BanListEntry {
	entries := ws.srv.bans.playerEntries()
	rows := make([]command.BanListEntry, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, command.BanListEntry{
			Name:   protocol.Text{Text: entry.Name},
			Source: entry.Source,
			Reason: banReasonMessage(entry.Reason),
		})
	}
	return rows
}

func (ws worldScope) OnlinePlayerIP(name string) (string, bool) {
	for _, c := range ws.srv.playerClients() {
		if strings.EqualFold(c.Name(), name) {
			return c.IP(), true
		}
	}
	return "", false
}

func (ws worldScope) BanIP(ip, reason string) ([]command.Target, bool) {
	if _, banned := ws.srv.bans.bannedIP(ip); banned {
		return nil, false
	}
	ws.srv.ipBanPut(ipBanEntry{IP: ip, Created: listTime(), Source: ws.by().Name, Expires: listExpiresNever, Reason: reason})
	var affected []command.Target
	for _, c := range ws.srv.playerClients() {
		if c.IP() == ip {
			affected = append(affected, c)
		}
	}
	return affected, true
}

func (ws worldScope) PardonIP(ip string) bool { return ws.srv.ipBanRemove(ip) }

func (ws worldScope) BannedIPs() []string { return ws.srv.bans.ipAddresses() }

func (ws worldScope) IPBanList() []command.BanListEntry {
	entries := ws.srv.bans.ipEntries()
	rows := make([]command.BanListEntry, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, command.BanListEntry{
			Name:   protocol.Text{Text: entry.IP},
			Source: entry.Source,
			Reason: banReasonMessage(entry.Reason),
		})
	}
	return rows
}

func (ws worldScope) WhitelistEnabled() bool { return ws.srv.whitelist.isEnabled() }

func (ws worldScope) SetWhitelistEnabled(enabled bool) {
	ws.srv.whitelist.setEnabled(enabled)
	ws.srv.persistSetting(func(c *config.Config) { c.WhiteList = enabled })
}

func (ws worldScope) WhitelistHas(profile player.Profile) bool {
	return ws.srv.whitelist.contains(profile.UUID)
}

func (ws worldScope) WhitelistAdd(profile player.Profile) { ws.srv.allowlistAdd(profile) }

func (ws worldScope) WhitelistRemove(profile player.Profile) { ws.srv.allowlistRemove(profile) }

func (ws worldScope) WhitelistProfiles() []player.Profile { return ws.srv.whitelist.profiles() }

func (ws worldScope) ReloadWhitelist() { ws.srv.whitelist.reload() }

func (ws worldScope) KickUnlisted() { ws.srv.kickUnlisted() }

func (ws worldScope) StopServer() { ws.srv.RequestStop() }

func (ws worldScope) TickRate() command.TickRateManager {
	return tickRateView{s: ws.srv}
}

func (ws worldScope) SaveAll(flush bool) bool { return ws.srv.SaveAll(flush) }

func (ws worldScope) SetSaving(on bool) bool { return ws.srv.SetSaving(on) }

func (ws worldScope) SetIdleTimeout(minutes int) { ws.srv.setIdleTimeout(minutes) }

func (ws worldScope) DimensionName() string { return ws.in().name }

func (ws worldScope) DimensionTypeName() string { return ws.in().w.DimensionTypeName() }

func (ws worldScope) DimensionKnown(name string) bool {
	return slices.ContainsFunc(ws.srv.allDims(), func(d *dimension) bool { return d.name == name })
}

func (ws worldScope) BlockAt(x, y, z int32) uint16 { return ws.in().w.BlockAt(x, y, z) }

func (ws worldScope) HoldChunk(x, z int32) (release func()) {
	w := ws.in().w
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	w.Acquire(pos)
	return func() { w.Release(pos) }
}

func (ws worldScope) HeightRange() (minY, maxY int32) {
	w := ws.in().w
	return w.MinY(), w.MinY() + w.Height() - 1
}

func (ws worldScope) BlockLoaded(x, y, z int32) bool { return ws.in().w.ChunkLoadedAt(x, z) }

func (ws worldScope) InWorldBounds(x, y, z int32) bool {
	w := ws.in().w
	return y >= w.MinY() && y < w.MinY()+w.Height() && rules.InWorldBoundsHorizontal(x, z)
}

func (ws worldScope) FillBiomes(box world.BiomeBox, biome string, filter func(string) bool) (int, bool) {
	s, w := ws.srv, ws.in().w
	count, chunks, ok := w.FillBiomes(box, registry.MustID("minecraft:worldgen/biome", biome), filter)
	if !ok {
		return 0, false
	}
	s.resendBiomes(w, chunks)
	return count, true
}

func (s *Server) resendBiomes(w *world.World, chunks []world.ChunkPos) {
	s.mu.RLock()
	var recipients []*client
	for _, c := range s.clients {
		if c.theWorld() == w {
			recipients = append(recipients, c)
		}
	}
	s.mu.RUnlock()
	for _, c := range recipients {
		var tracked []world.ChunkPos
		for _, pos := range chunks {
			if c.tracks(w, pos) {
				tracked = append(tracked, pos)
			}
		}
		if len(tracked) > 0 {
			c.sendIn(w, protocol.IDPlayChunksBiomes, w.BiomesPacket(tracked))
		}
	}
}

func (ws worldScope) FindClosestBiome(search world.BiomeSearch) (world.BiomeHit, bool) {
	return ws.in().w.FindClosestBiome(search)
}

func (ws worldScope) NearestStructure(ids []string, x, y, z int32, radius int) (int32, int32, string, bool) {
	return ws.in().w.NearestStructure(ids, x, y, z, radius)
}

func (ws worldScope) NearestPOI(types []string, x, y, z int32, radius int) (int32, int32, int32, string, bool) {
	w := ws.in().w
	minY, maxY := w.MinY(), w.MinY()+w.Height()-1
	r := int32(radius)
	limit := int64(radius) * int64(radius)
	var best world.SpawnPos
	var bestType string
	found := false
	for cx := world.ChunkOf(float64(x - r)); cx <= world.ChunkOf(float64(x+r)); cx++ {
		for cz := world.ChunkOf(float64(z - r)); cz <= world.ChunkOf(float64(z+r)); cz++ {
			pos := world.ChunkPos{X: cx, Z: cz}
			if !w.HasChunk(pos) {
				continue
			}
			dx := int64(max(cx*16-x, 0, x-(cx*16+15)))
			dz := int64(max(cz*16-z, 0, z-(cz*16+15)))
			if dx*dx+dz*dz > limit {
				continue
			}
			chunk, _ := w.Acquire(pos)
			if chunk == nil {
				continue
			}
			sections := w.POISections(pos)
			if sections == 0 {
				w.Release(pos)
				continue
			}
			spot, typ, dist, ok := rules.NearestPOI(w, pos, sections, minY, maxY, x, y, z, types, limit)
			w.Release(pos)
			if ok {
				best, bestType, limit, found = spot, typ, dist, true
			}
		}
	}
	return best.X, best.Y, best.Z, bestType, found
}

func (ws worldScope) LocationReader() rules.LocationReader { return ws.in().w }

func (ws worldScope) BiomeAt(x, y, z int32) string { return ws.in().w.BiomeAt(x, y, z) }

func (ws worldScope) EnvironmentFloat(attribute string, x, y, z float64) float32 {
	return ws.in().w.EnvironmentFloat(attribute, x, y, z)
}

func (ws worldScope) IsRaining() bool    { return ws.in().w.IsRaining() }
func (ws worldScope) IsThundering() bool { return ws.in().w.IsThundering() }

func (ws worldScope) ContainerSizeAt(x, y, z int32) int {
	be := ws.in().w.BlockEntity(x, y, z)
	if be == nil {
		return 0
	}
	return world.ContainerSize(be.Kind)
}

func (ws worldScope) ItemInContainerAt(x, y, z int32, slot int) protocol.ItemStack {
	var stack protocol.ItemStack
	if be := ws.in().w.BlockEntity(x, y, z); be != nil {
		be.Use(func(b *world.BlockEntity) {
			if b.Kind != world.KindCrafter {
				ws.in().w.UnpackLoot(b)
			}
			if slot >= 0 && slot < b.Len() {
				stack = b.Slots[slot]
			}
		})
	}
	return stack
}

func (ws worldScope) SetItemInContainerAt(x, y, z int32, slot int, stack protocol.ItemStack) {
	w := ws.in().w
	be := w.BlockEntity(x, y, z)
	if be == nil {
		return
	}
	redraw := -1
	be.Use(func(b *world.BlockEntity) {
		w.UnpackLoot(b)
		if slot < 0 || slot >= b.Len() {
			return
		}
		if b.Kind == world.KindChiseledBookshelf {
			if !stack.Empty() {
				if !registry.Item(stack.ItemID).InTag(registry.ItemTagIDBookshelfBooks) {
					return
				}
			} else if b.Slots[slot].Empty() {
				return
			}
			redraw = slot
		}
		b.Put(slot, stack)
		w.Touch(x, y, z)
	})
	if redraw >= 0 {
		ws.srv.setBookshelfState(w, be, redraw)
	}
	ws.srv.syncContainerViewers(w, x, y, z)
}

func (ws worldScope) UpdateItemInContainerAt(x, y, z int32, slot int, stack protocol.ItemStack) {
	w := ws.in().w
	be := w.BlockEntity(x, y, z)
	if be == nil {
		return
	}
	be.Use(func(b *world.BlockEntity) {
		if slot < 0 || slot >= b.Len() {
			return
		}
		b.PutKeepingCook(slot, stack)
		w.Touch(x, y, z)
	})
	ws.srv.syncContainerViewers(w, x, y, z)
}

func (ws worldScope) CanPlaceItemInContainerAt(x, y, z int32, slot int, stack protocol.ItemStack) bool {
	w := ws.in().w
	be := w.BlockEntity(x, y, z)
	if be == nil {
		return false
	}
	ok := true
	be.Use(func(b *world.BlockEntity) { ok = inventory.CanPlaceItem(containerSlots(b, w), stack, slot) })
	return ok
}

func (ws worldScope) BlockLootContextAt(x, y, z int32) rules.LootContext {
	w := ws.in().w
	state := w.BlockAt(x, y, z)
	be := w.BlockEntity(x, y, z)
	ctx := ws.srv.brokenBlockLootContext(w, x, y, z, state, customNameOf(be))
	ctx.Container = containerOf(be)
	return ctx
}

func (ws worldScope) HeightmapHeight(kind string, x, z int32) int32 {
	w := ws.in().w
	switch kind {
	case "motion_blocking":
		return w.MotionBlockingHeight(x, z) + 1
	case "motion_blocking_no_leaves":
		return w.NoLeavesHeight(x, z) + 1
	case "ocean_floor":
		return w.OceanFloorHeight(x, z) + 1
	default:
		return w.SurfaceHeight(x, z) + 1
	}
}

func (ws worldScope) Random() *rand.Rand { return ws.srv.levelRng }

func (ws worldScope) SetBlock(x, y, z int32, state uint16) bool {
	return ws.writeBlock(x, y, z, state, nil, commandBlockWrite)
}

func (ws worldScope) writeBlock(x, y, z int32, state uint16, defined map[string]string, policy blockWritePolicy) bool {
	w := ws.in().w
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	w.Acquire(pos)
	defer w.Release(pos)
	return ws.srv.writeBlock(w, x, y, z, state, defined, policy)
}

func (ws worldScope) breakCell(w *world.World, x, y, z int32, relight bool) bool {
	old := w.BlockAt(x, y, z)
	if !ws.srv.destroyBlockContents(w, x, y, z, old) {
		return false
	}
	policy := commandBlockWrite
	if !relight {
		policy &^= writeLight
	}
	ws.writeBlock(x, y, z, world.RemovalLeaves(old), nil, policy)
	return true
}

func (ws worldScope) SetBlockTagged(x, y, z int32, state uint16, defined map[string]string, tag nbt.CompoundTag, strict, destroy bool) bool {
	w := ws.in().w
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	w.Acquire(pos)
	defer w.Release(pos)
	if destroy {
		ws.breakCell(w, x, y, z, true)
		if world.IsKnownAirState(state) && world.IsKnownAirState(w.BlockAt(x, y, z)) {
			if !strict {
				ws.srv.updateNeighboursOnBlockSet(w, x, y, z, w.BlockAt(x, y, z))
			}
			return true
		}
	}
	policy := commandBlockWrite | writePlaced
	if strict {
		policy = strictBlockWrite
	}
	entityType, hasEntity := blockEntityTypeOf(state)
	hasTag := hasEntity && tag != nil && tag.Entries() != nil
	deferWake := !strict && hasTag
	if deferWake {
		policy = policy&^writeWake | writePlacedHooks
	}
	old := w.BlockAt(x, y, z)
	changed := ws.writeBlock(x, y, z, state, defined, policy)
	if !strict {
		ws.srv.physicsFor(w).PlacementShapeUpdates(x, y, z, state)
	}
	if !changed {
		if !ws.retagBlockEntity(x, y, z, state, tag) {
			return false
		}
		if !strict {
			ws.srv.updateNeighboursOnBlockSet(w, x, y, z, w.BlockAt(x, y, z))
		}
		return true
	}
	if !hasTag {
		return true
	}
	if tell := ws.applyCellTag(x, y, z, entityType, tag, false); tell != nil {
		tell()
	} else {
		ws.srv.markChanged(w, x, y, z)
	}
	if deferWake {
		ws.srv.blockPlacedWake(w, x, y, z, old)
	}
	return true
}

func (ws worldScope) retagBlockEntity(x, y, z int32, state uint16, tag nbt.CompoundTag) bool {
	if tag == nil || tag.Entries() == nil {
		return false
	}
	entityType, hasEntity := blockEntityTypeOf(state)
	if !hasEntity {
		return false
	}
	tell := ws.applyCellTag(x, y, z, entityType, tag, false)
	if tell == nil {
		return false
	}
	tell()
	return true
}

func (ws worldScope) applyCellTag(x, y, z int32, entityType string, tag nbt.CompoundTag, template bool) func() {
	w := ws.in().w
	before, _ := w.BlockEntityTag(x, y, z)
	previousAuto := commandBlockAutoAt(w, x, y, z)
	w.SetBlockEntityTag(x, y, z, entityType, tag)
	after, _ := w.BlockEntityTag(x, y, z)
	changed := !reflect.DeepEqual(before, after)
	if !changed && !template {
		return nil
	}
	if changed {
		ws.srv.commandBlockTagLoaded(w, x, y, z, previousAuto)
	}
	p := ws.srv.physicsFor(w)
	if template {
		return func() {
			p.NotifyBlockEntityChanged(x, y, z)
			if changed {
				ws.srv.markChanged(w, x, y, z)
			}
		}
	}
	p.NotifyBlockEntityChanged(x, y, z)
	return func() { ws.srv.markChanged(w, x, y, z) }
}

func blockEntityTypeOf(state uint16) (string, bool) {
	name, _, ok := registry.BlockStateName(state)
	if !ok {
		return "", false
	}
	entityType, ok := registry.BlockEntityTypes[name]
	return entityType, ok
}

func (s *Server) replaceBlockEntity(w *world.World, x, y, z int32, old, state uint16) {
	block := registry.BlockOf(state)
	if registry.BlockOf(old) == block {
		return
	}
	s.removeBlockEntity(w, x, y, z)
	s.ensureBlockEntity(w, x, y, z, state)
}

func (s *Server) ensureBlockEntity(w *world.World, x, y, z int32, state uint16) {
	block := registry.BlockOf(state)
	if kind, ok := containerEntityKindOf(block); ok {
		w.EnsureBlockEntity(x, y, z, kind)
		s.commandBlockEntityStarted(w, block, x, y, z)
		return
	}
	if kind, ok := world.SignEntityKind(block); ok {
		w.EnsureBlockEntity(x, y, z, kind)
		return
	}
	w.EnsureBlockEntityForBlock(x, y, z)
}

type fillWake struct {
	x, y, z int32
	old     uint16
	handNew bool
	placed  bool
}

func (ws worldScope) FillCells(changes []world.BlockChange, accept func(x, y, z int32, old uint16) bool, defined map[string]string, tag nbt.Compound, strict, destroy, handNew bool) int {
	s, w := ws.srv, ws.in().w
	sequential := !strict && handNew
	var broke []bool
	if destroy && !sequential {
		var anyBroke bool
		minX, minZ, maxX, maxZ := int32(math.MaxInt32), int32(math.MaxInt32), int32(math.MinInt32), int32(math.MinInt32)
		broke = make([]bool, len(changes))
		for i, ch := range changes {
			broke[i] = ws.breakCell(w, ch.X, ch.Y, ch.Z, false)
			if broke[i] {
				anyBroke = true
				minX, minZ = min(minX, ch.X), min(minZ, ch.Z)
				maxX, maxZ = max(maxX, ch.X), max(maxZ, ch.Z)
			}
		}
		if anyBroke {
			s.relightAreaAsync(w, minX, minZ, maxX, maxZ)
		}
	}
	var entityType string
	var hasEntity bool
	if tag != nil && len(changes) > 0 {
		entityType, hasEntity = blockEntityTypeOf(changes[0].State)
	}
	// applied has one entry per successful write in batch order, with the
	var applied []world.BlockChange
	var skipped map[int]bool
	if sequential {
		applied, skipped, broke = ws.placeCellsInOrder(changes, accept, defined, destroy)
	} else {
		applied = w.SetBlocks(changes)
	}
	count := len(applied)
	ai := 0
	var sent []world.BlockChange
	var wakes []fillWake
	var tells []func()
	for i, ch := range changes {
		if skipped[i] {
			continue
		}
		if ai >= len(applied) || applied[ai].X != ch.X || applied[ai].Y != ch.Y || applied[ai].Z != ch.Z {
			affected := destroy && broke[i]
			if affected {
				resetFillBlockEntity(s, w, ch.X, ch.Y, ch.Z, ch.State)
			}
			if hasEntity {
				if tell := ws.applyCellTag(ch.X, ch.Y, ch.Z, entityType, tag, false); tell != nil {
					affected = true
					tells = append(tells, tell)
				}
			}
			if affected {
				count++
			}
			continue
		}
		old := applied[ai].State
		ai++
		if destroy && broke[i] {
			resetFillBlockEntity(s, w, ch.X, ch.Y, ch.Z, ch.State)
		} else {
			s.replaceBlockEntity(w, ch.X, ch.Y, ch.Z, old, ch.State)
		}
		if hasEntity {
			ws.applyCellTag(ch.X, ch.Y, ch.Z, entityType, tag, false)
		}
		sent = append(sent, ch)
		if !strict {
			wakes = append(wakes, fillWake{x: ch.X, y: ch.Y, z: ch.Z, old: old, handNew: handNew, placed: sequential})
		}
	}
	s.finishCellWrites(w, sent, wakes, defined, strict)
	if !strict {
		for _, ch := range changes {
			s.physicsFor(w).PlacementShapeUpdates(ch.X, ch.Y, ch.Z, ch.State)
		}
	}
	for _, tell := range tells {
		tell()
	}
	return count
}

func (ws worldScope) placeCellsInOrder(changes []world.BlockChange, accept func(x, y, z int32, old uint16) bool, defined map[string]string, destroy bool) (applied []world.BlockChange, skipped map[int]bool, broke []bool) {
	s, w := ws.srv, ws.in().w
	if destroy {
		broke = make([]bool, len(changes))
	}
	var anyBroke bool
	minX, minZ, maxX, maxZ := int32(math.MaxInt32), int32(math.MaxInt32), int32(math.MinInt32), int32(math.MinInt32)
	for i, ch := range changes {
		if accept != nil && !accept(ch.X, ch.Y, ch.Z, w.BlockAt(ch.X, ch.Y, ch.Z)) {
			if skipped == nil {
				skipped = map[int]bool{}
			}
			skipped[i] = true
			continue
		}
		if destroy {
			broke[i] = ws.breakCell(w, ch.X, ch.Y, ch.Z, false)
			if broke[i] {
				anyBroke = true
				minX, minZ = min(minX, ch.X), min(minZ, ch.Z)
				maxX, maxZ = max(maxX, ch.X), max(maxZ, ch.Z)
			}
		}
		state := rules.WithDefinedProperties(rules.NeighborShapedState(w, s.levelRng, ch.State, ch.X, ch.Y, ch.Z), defined)
		if world.IsKnownAirState(state) && !world.IsKnownAirState(ch.State) {
			state = ch.State
		}
		old, changed := w.SwapBlock(ch.X, ch.Y, ch.Z, state)
		if !changed {
			continue
		}
		applied = append(applied, world.BlockChange{X: ch.X, Y: ch.Y, Z: ch.Z, State: old})
		s.updateNeighborShapes(w, ch.X, ch.Y, ch.Z)
		s.physicsShapePass(w, ch.X, ch.Y, ch.Z)
		s.survivalShapePass(w, ch.X, ch.Y, ch.Z)
	}
	if anyBroke {
		s.relightAreaAsync(w, minX, minZ, maxX, maxZ)
	}
	return applied, skipped, broke
}

func (s *Server) finishCellWrites(w *world.World, changes []world.BlockChange, wakes []fillWake, defined map[string]string, strict bool) {
	if !strict {
		for _, wake := range wakes {
			if wake.placed {
				continue
			}
			state := w.BlockAt(wake.x, wake.y, wake.z)
			shaped := rules.NeighborShapedState(w, s.levelRng, state, wake.x, wake.y, wake.z)
			w.SetBlock(wake.x, wake.y, wake.z, rules.WithDefinedProperties(shaped, defined))
		}
		for _, wake := range wakes {
			if !wake.placed {
				s.updateNeighborShapes(w, wake.x, wake.y, wake.z)
			}
		}
		for _, wake := range wakes {
			if wake.handNew {
				s.blockPlaced(w, wake.x, wake.y, wake.z, wake.old)
			} else {
				s.blockChanged(w, wake.x, wake.y, wake.z, wake.old)
			}
		}
	}
	s.relightCellWrites(w, changes)
	if len(changes) != 0 {
		w.MarkBlocksChanged(changes)
		if !s.loopRunning() {
			s.flushBlockChanges(w)
		}
	}
}

func (s *Server) relightCellWrites(w *world.World, sent []world.BlockChange) {
	if len(sent) == 0 {
		return
	}
	minX, minZ, maxX, maxZ := sent[0].X, sent[0].Z, sent[0].X, sent[0].Z
	for _, ch := range sent[1:] {
		minX, minZ = min(minX, ch.X), min(minZ, ch.Z)
		maxX, maxZ = max(maxX, ch.X), max(maxZ, ch.Z)
	}
	s.relightAreaAsync(w, minX, minZ, maxX, maxZ)
}

func (ws worldScope) BlockTicksIn(loX, loY, loZ, hiX, hiY, hiZ int32) world.BlockTicks {
	return ws.in().physics.BlockTicksIn(loX, loY, loZ, hiX, hiY, hiZ)
}

func (ws worldScope) ScheduleBlockTicks(ticks world.BlockTicks, offX, offY, offZ int32) {
	ws.in().physics.ScheduleBlockTicks(ticks, offX, offY, offZ)
}

func (ws worldScope) CloneCells(changes []world.BlockChange, tags []nbt.Compound, strict bool) int {
	if len(changes) == 0 {
		return 0
	}
	s, w := ws.srv, ws.in().w
	barrier := registry.BlockBarrier.DefaultState()
	bandLo, bandHi := w.MinY(), w.MinY()+w.Height()
	for _, ch := range changes {
		if ch.Y >= bandLo && ch.Y < bandHi {
			continue
		}
		cloneKeepInsideBand(&changes, &tags, bandLo, bandHi)
		break
	}
	applied := w.SetBlocks(changes)
	count := 0
	ai := 0
	var sent []world.BlockChange
	var wakes []fillWake
	var tells []func()
	for i, ch := range changes {
		var old uint16
		var stood bool
		if ai < len(applied) && applied[ai].X == ch.X && applied[ai].Y == ch.Y && applied[ai].Z == ch.Z {
			old = applied[ai].State
			ai++
		} else {
			if !w.ChunkLoadedAt(ch.X, ch.Z) {
				continue
			}
			old = ch.State
			stood = true
		}
		if ch.State != barrier {
			count++
		}
		var tag nbt.Compound
		if tags != nil {
			tag = tags[i]
		}
		if !stood {
			s.replaceBlockEntity(w, ch.X, ch.Y, ch.Z, old, ch.State)
			sent = append(sent, ch)
		}
		if tag != nil {
			if entityType, hasEntity := blockEntityTypeOf(ch.State); hasEntity {
				if tell := ws.applyCellTag(ch.X, ch.Y, ch.Z, entityType, tag, false); tell != nil && stood {
					tells = append(tells, tell)
				}
			}
		}
		if !strict {
			wakes = append(wakes, fillWake{x: ch.X, y: ch.Y, z: ch.Z, old: old})
		}
	}
	s.finishCellWrites(w, sent, wakes, nil, strict)
	for _, tell := range tells {
		tell()
	}
	return count
}

func cloneKeepInsideBand(changes *[]world.BlockChange, tags *[]nbt.Compound, bandLo, bandHi int32) {
	kept := 0
	for i, ch := range *changes {
		if ch.Y < bandLo || ch.Y >= bandHi {
			continue
		}
		(*changes)[kept] = (*changes)[i]
		if tags != nil {
			(*tags)[kept] = (*tags)[i]
		}
		kept++
	}
	*changes = (*changes)[:kept]
	if tags != nil {
		*tags = (*tags)[:kept]
	}
}

func (ws worldScope) BlockEntityTagAt(x, y, z int32) (nbt.CompoundTag, bool) {
	return ws.in().w.BlockEntityData(x, y, z)
}

// the store's lock. vanilla: CommandStorage.get
func (ws worldScope) ReadCommandStorage(id string, fn func(nbt.CompoundTag)) {
	ws.srv.storages.Read(id, fn)
}

// ModifyCommandStorage edits a live compound under the store's lock.
func (ws worldScope) ModifyCommandStorage(id string, fn func(nbt.CompoundTag) bool) {
	ws.srv.storages.Modify(id, fn)
}

func (ws worldScope) SetCommandStorage(id string, data nbt.CompoundTag) {
	ws.srv.storages.Set(id, data)
}

func (ws worldScope) CreateStopwatch(id string) bool { return ws.srv.stopwatches.Create(id) }

func (ws worldScope) StopwatchSeconds(id string) (float64, bool) {
	return ws.srv.stopwatches.ElapsedSeconds(id)
}

func (ws worldScope) RestartStopwatch(id string) bool { return ws.srv.stopwatches.Restart(id) }

func (ws worldScope) RemoveStopwatch(id string) bool { return ws.srv.stopwatches.Remove(id) }

func (ws worldScope) StopwatchIDs() []string { return ws.srv.stopwatches.IDs() }

func (ws worldScope) Functions() *command.Functions { return ws.srv.funcs.Load().lib }

func (ws worldScope) DataPacks() command.DataPacks { return ws.srv.packs }

func (ws worldScope) ScheduledEvents() *world.TimerQueue { return ws.srv.scheduled }

func (ws worldScope) Scoreboard() command.Scoreboard { return ws.srv.scoreboard }

func (ws worldScope) BlockBoxLoaded(x0, z0, x1, z1 int32) bool {
	w := ws.in().w
	loX, hiX := world.ChunkOf(float64(x0)), world.ChunkOf(float64(x1))
	loZ, hiZ := world.ChunkOf(float64(z0)), world.ChunkOf(float64(z1))
	for cx := loX; cx <= hiX; cx++ {
		for cz := loZ; cz <= hiZ; cz++ {
			if !w.ChunkLoaded(world.ChunkPos{X: cx, Z: cz}) {
				return false
			}
		}
	}
	return true
}

func (ws worldScope) PlaceFeature(feature world.ConfiguredFeature, x, y, z int32) bool {
	changes, extras, ok := ws.in().w.PlaceConfiguredFeature(feature, rand.Int63(), x, y, z)
	if ok {
		ws.writePlacement(changes, extras, world.StructurePlaced)
	}
	return ok
}

func (ws worldScope) PlaceStructure(id string, x, z int32) world.StructurePlacement {
	return ws.writePlacement(ws.in().w.PlaceStructure(id, rand.Int63(), x, z))
}

func (ws worldScope) PlaceJigsaw(pool, target string, depth int, x, y, z int32) world.StructurePlacement {
	return ws.generateJigsaw(pool, target, depth, x, y, z, false)
}

func (ws worldScope) generateJigsaw(pool, target string, depth int, x, y, z int32, keep bool) world.StructurePlacement {
	return ws.writePlacement(ws.in().w.GenerateJigsaw(pool, target, depth, rand.Int63(), x, y, z, keep))
}

func (ws worldScope) writePlacement(changes []world.BlockChange, extras world.PlacementExtras, res world.StructurePlacement) world.StructurePlacement {
	if res != world.StructurePlaced {
		return res
	}
	w := ws.in().w
	for _, ch := range changes {
		w.SetBlock(ch.X, ch.Y, ch.Z, ch.State)
	}
	w.QueuePlacementTicks(extras.ScheduledTicks)
	ws.srv.tellBlockChanges(w, changes)
	var tells []func()
	for _, tag := range extras.BlockEntities {
		id, _ := nbt.Get[nbt.String](tag, "id")
		x, _ := nbt.IntField(tag, "x")
		y, _ := nbt.IntField(tag, "y")
		z, _ := nbt.IntField(tag, "z")
		tells = append(tells, ws.applyCellTag(x, y, z, string(id), tag, true))
	}
	for _, tell := range tells {
		tell()
	}
	command.PlaceTemplateEntities(ws, extras.Entities, slog.Debug)
	return res
}

func (ws worldScope) ListTemplates() []string {
	return ws.srv.structures.List(registry.BuiltinTemplates)
}

func (ws worldScope) LoadTemplate(id string) (*world.Template, bool) {
	return ws.srv.structures.Get(id)
}

func (ws worldScope) PlaceTemplate(t *world.PlacedTemplate, strict bool) {
	s, w := ws.srv, ws.in().w
	changes, tags := t.Changes, t.Tags
	bandLo, bandHi := w.MinY(), w.MinY()+w.Height()
	cloneKeepInsideBand(&changes, &tags, bandLo, bandHi)
	barrier := registry.BlockBarrier.DefaultState()
	var sent []world.BlockChange
	index := map[[3]int32]int{}
	note := func(ch world.BlockChange) {
		pos := [3]int32{ch.X, ch.Y, ch.Z}
		if i, ok := index[pos]; ok {
			sent[i] = ch
			return
		}
		index[pos] = len(sent)
		sent = append(sent, ch)
	}
	reshape := func(x, y, z int32) {
		for _, ch := range rules.UpdateNeighborShapes(w, x, y, z) {
			note(ch)
		}
	}
	waterlog := func(pos [3]int32) {
		x, y, z := pos[0], pos[1], pos[2]
		old := w.BlockAt(x, y, z)
		next, _, ok := rules.PlaceLiquidWater(old)
		if !ok || !w.SetBlock(x, y, z, next) {
			return
		}
		note(world.BlockChange{X: x, Y: y, Z: z, State: next})
		s.waterlogEffects(w, old, x, y, z)
		s.blockChanged(w, x, y, z, old)
		reshape(x, y, z)
	}
	var placed []world.BlockChange
	var fluids rules.TemplateWater
	var tells []func()
	for i, ch := range changes {
		x, y, z := ch.X, ch.Y, ch.Z
		before := w.BlockAt(x, y, z)
		old := before
		if tags[i] != nil && ch.State != barrier && w.SetBlock(x, y, z, barrier) {
			s.replaceBlockEntity(w, x, y, z, before, barrier)
			old = barrier
		}
		if !w.SetBlock(x, y, z, ch.State) {
			continue
		}
		s.replaceBlockEntity(w, x, y, z, old, ch.State)
		note(ch)
		placed = append(placed, ch)
		if !strict {
			s.blockTemplatePlaced(w, x, y, z, old)
			reshape(x, y, z)
		}
		if entityType, ok := blockEntityTypeOf(ch.State); tags[i] != nil && ok {
			if world.RandomizableContainerEntity(entityType) {
				tags[i]["LootTableSeed"] = nbt.Long(t.Loot.NextLong())
			}
			tells = append(tells, ws.applyCellTag(x, y, z, entityType, tags[i], true))
		}
		fluids.Placed([3]int32{x, y, z}, ch.State, before, waterlog)
	}
	fluids.Fill(w, waterlog)
	if !strict {
		p := s.physicsFor(w)
		edgeChanges, effects, primes := p.NotifyTemplateEdges(placed)
		for _, e := range effects {
			s.tellEffect(w, e)
		}
		s.runWakePrimes(w, primes)
		s.tellBlockChanges(w, edgeChanges)
		for _, cell := range placed {
			x, y, z := cell.X, cell.Y, cell.Z
			old := w.BlockAt(x, y, z)
			shaped := rules.NeighborShapedState(w, s.levelRng, old, x, y, z)
			w.SetBlock(x, y, z, shaped)
			changes, effects, primes := p.NotifyTemplateCell(x, y, z)
			s.finishBlockWake(w, x, y, z, old, changes, effects, primes, false, true, true)
		}
	}
	for i := range sent {
		sent[i].State = w.BlockAt(sent[i].X, sent[i].Y, sent[i].Z)
	}
	s.tellSectionBlocks(w, sent)
	s.relightCellWrites(w, sent)
	for _, tell := range tells {
		tell()
	}
}

func resetFillBlockEntity(s *Server, w *world.World, x, y, z int32, state uint16) {
	block := registry.BlockOf(state)
	if kind, ok := containerEntityKindOf(block); ok {
		w.EnsureBlockEntity(x, y, z, kind)
		s.commandBlockEntityStarted(w, block, x, y, z)
		return
	}
	if kind, ok := world.SignEntityKind(block); ok {
		w.EnsureBlockEntity(x, y, z, kind)
		return
	}
	w.EnsureBlockEntityForBlock(x, y, z)
}

func (ws worldScope) summonMob(kind string, x, y, z float64, tag nbt.Compound) (int32, *entitySnapshot, error) {
	mobType := entity.MobTypeOf(kind)
	if !entity.KnownMobKind(mobType) {
		return 0, nil, errNotSimulated
	}
	s, dim := ws.srv, ws.in()
	reason := spawnReasonCode(ws.summonReason())
	var id int32
	if tag == nil {
		id = s.spawnBareSummonedMob(dim, mobType, x, y, z, reason)
	} else {
		var err error
		id, err = s.spawnSummonedMobFacing(dim, mobType, x, y, z, tag, func(ent *mobEntity) {
			ent.spawnReason = reason
		})
		if err != nil {
			if errors.Is(err, errDuplicateUUID) {
				return 0, nil, command.ErrDuplicateUUID
			}
			return 0, nil, err
		}
	}
	ws.logSummon("mob summoned", "kind", kind, "x", x, "y", y, "z", z)
	if id == 0 {
		return 0, nil, errNotSimulated
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, m := range s.herdOf(dim.w).book {
		if m.mob.ID == id {
			return id, s.mobSnapshot(m, dim.name, nil), nil
		}
	}
	return id, nil, nil
}

func (ws worldScope) SummonMob(kind string, x, y, z float64) (int32, uuid.UUID, bool) {
	id, snap, err := ws.summonMob(kind, x, y, z, nil)
	if err != nil {
		return 0, uuid.Nil, false
	}
	if snap == nil {
		return id, uuid.Nil, true
	}
	return id, snap.uuid, true
}

func (ws worldScope) SummonMobTagged(kind string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	id, snap, err := ws.summonMob(kind, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	if snap == nil {
		return id, uuid.Nil, nil
	}
	ws.srv.standBodyRiders(ws.in().w, snap.uuid, snap.pos.X, snap.pos.Y, snap.pos.Z, riders)
	return id, snap.uuid, nil
}

func (ws worldScope) SummonOrb(x, y, z float64, value int, noGravity bool, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	identity, tagged, err := ws.srv.summonIdentity(tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	it := ws.srv.newOrbEntity(ws.in().w, x, y, z, 0, 0, 0, value)
	applyOrbTag(it, tag)
	if tagged {
		it.uuid = identity
	}
	it.orb.SetPos(x, y, z)
	it.orb.Value = value
	it.orb.NoGravity = noGravity
	it.sentVX, it.sentVY, it.sentVZ = it.orb.VX, it.orb.VY, it.orb.VZ
	ws.srv.registerOrb(it)
	ws.standRiders(it.uuid, x, y, z, tag, riders)
	ws.logSummon("orb summoned", "value", value, "x", x, "y", y, "z", z)
	return it.orb.ID, it.uuid, nil
}

func (ws worldScope) SummonTNT(x, y, z float64, fuse int, noGravity bool, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	identity, tagged, err := ws.srv.summonIdentity(tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	it := ws.srv.newTNTEntity(ws.in().w, x, y, z, fuse, 0, uuid.Nil, false)
	if it == nil {
		return 0, uuid.Nil, errNotSimulated
	}
	applyTNTTag(it, tag)
	if tagged {
		it.uuid = identity
	}
	it.tnt.SetPos(x, y, z)
	it.tnt.Fuse = fuse
	it.tnt.NoGravity = noGravity
	it.tnt.OwnerID = ws.srv.resolveOwner(it.ownerUUID)
	ws.srv.registerTNT(it)
	ws.standRiders(it.uuid, x, y, z, tag, riders)
	ws.logSummon("tnt summoned", "x", x, "y", y, "z", z, "fuse", fuse)
	return it.tnt.ID, it.uuid, nil
}

func (ws worldScope) EntityDisplayName(entityType string, id uuid.UUID, name protocol.Text) protocol.Text {
	if entity.KnownMobKind(entity.MobTypeOf(entityType)) {
		ws.srv.mobsMu.Lock()
		h := ws.srv.herdOf(ws.in().w)
		if m := h.byUUID[id]; m != nil {
			name = mobBaseName(h.book[m])
		}
		ws.srv.mobsMu.Unlock()
	}
	return entityDisplayName(ws.srv.scoreboard, entityType, id, &name)
}

func (ws worldScope) SummonLightning(x, y, z float64) (int32, uuid.UUID, bool) {
	it := ws.srv.spawnBolt(ws.in().w, x, y, z, false, plugin.LightningCommand)
	if it == nil {
		return 0, uuid.UUID{}, false
	}
	ws.logSummon("lightning bolt summoned", "x", x, "y", y, "z", z)
	return it.bolt.ID, it.uuid, true
}

func (ws worldScope) SummonItem(x, y, z float64, stack protocol.ItemStack, pickupDelay int, noGravity bool, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	identity, tagged, err := ws.srv.summonIdentity(tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	vx, vy, vz := entityMotionOfTag(tag)
	it := ws.srv.newItemEntity(ws.in().w, stack, x, y, z, vx, vy, vz, pickupDelay)
	applyItemTag(it, tag)
	if tagged {
		it.uuid = identity
	}
	it.item.SetPos(x, y+entity.ItemHalfSize, z)
	it.item.Stack = stack
	it.item.NoGravity = noGravity
	it.item.PickupDelay = pickupDelay
	reason := ws.summonReason()
	it.spawnReason = spawnReasonCode(reason)
	ws.srv.registerItem(it)
	ws.srv.itemsSpawned(reason, it)
	ws.standRiders(it.uuid, x, y, z, tag, riders)
	ws.logSummon("item summoned", "item", stack.ItemID, "count", stack.Count, "x", x, "y", y, "z", z)
	return it.item.ID, it.uuid, nil
}

func (ws worldScope) standRiders(vehicle uuid.UUID, x, y, z float64, tag nbt.Compound, riders []nbt.Compound) {
	ws.srv.standBodyRiders(ws.in().w, vehicle, x, y, z, riders)
	ws.seatSummonedMobs(vehicle, x, y, z, tag)
}

func (ws worldScope) seatSummonedMobs(vehicle uuid.UUID, x, y, z float64, tag nbt.Compound) {
	list, ok := nbt.Get[nbt.List](tag, passengersKey)
	if !ok {
		return
	}
	var seat *entitySnapshot
	for _, item := range list.Items {
		c, ok := item.(nbt.CompoundTag)
		if !ok {
			continue
		}
		kind, _ := nbt.Get[nbt.String](c.Entries(), "id")
		if seat == nil {
			for _, e := range ws.Entities(command.EntityQuery{UUID: &vehicle, Dimension: ws.in().name}) {
				seat, _ = e.(*entitySnapshot)
			}
			if seat == nil {
				return
			}
		}
		_, rider, err := ws.summonMob(string(kind), x, y, z, summonTag(c.Entries(), string(kind), x, y, z))
		if err == nil && rider != nil {
			rider.StartRiding(seat)
		}
	}
}

func (ws worldScope) SummonArmorStand(x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	ent, err := ws.srv.summonArmorStand(ws.in().w, x, y, z, tag, ws.summonReason())
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.standRiders(ent.uuid, x, y, z, tag, riders)
	ws.logSummon("armor stand summoned", "x", x, "y", y, "z", z)
	return ent.stand.ID, ent.uuid, nil
}

func (ws worldScope) SummonFallingBlock(x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	it, err := ws.srv.summonFallingBlock(ws.in().w, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.standRiders(it.uuid, x, y, z, tag, riders)
	ws.logSummon("falling block summoned", "x", x, "y", y, "z", z)
	return it.fb.ID, it.uuid, nil
}

func (ws worldScope) SummonArrow(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	it, err := ws.srv.summonArrow(ws.in().w, name, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.standRiders(it.uuid, x, y, z, tag, riders)
	ws.logSummon("arrow summoned", "name", name, "x", x, "y", y, "z", z)
	return it.arrow.ID, it.uuid, nil
}

func (ws worldScope) SummonThrown(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	it, err := ws.srv.summonThrown(ws.in().w, name, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.standRiders(it.uuid, x, y, z, tag, riders)
	ws.logSummon("thrown body summoned", "kind", name, "x", x, "y", y, "z", z)
	return it.throwable.ID, it.uuid, nil
}

func (ws worldScope) SummonPainting(x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	p, err := ws.srv.summonPainting(ws.in().w, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.standRiders(p.uuid, x, y, z, tag, riders)
	ws.logSummon("painting summoned", "x", x, "y", y, "z", z)
	return p.id, p.uuid, nil
}

func (ws worldScope) SummonFrame(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	f, err := ws.srv.summonFrame(ws.in().w, name, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.standRiders(f.uuid, x, y, z, tag, riders)
	ws.logSummon("item frame summoned", "name", name, "x", x, "y", y, "z", z)
	return f.id, f.uuid, nil
}

func (ws worldScope) SummonFixture(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	ent, err := ws.srv.summonFixture(ws.in().w, name, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.srv.standBodyRiders(ws.in().w, ent.uuid, x, y, z, riders)
	ws.logSummon("fixture summoned", "name", name, "x", x, "y", y, "z", z)
	return ent.id, ent.uuid, nil
}

func (ws worldScope) SummonSaved(name string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	tag, riders := splitBodyRiders(tag)
	id, identity, err := ws.srv.summonSaved(ws.in().w, name, x, y, z, tag)
	if err != nil {
		return 0, uuid.Nil, err
	}
	if typ, ok := registry.EntityTypeByName(registry.Qualify(name)); !ok || typ.CanSerialize() {
		ws.standRiders(identity, x, y, z, tag, riders)
	}
	ws.logSummon("saved kind summoned", "name", name, "x", x, "y", y, "z", z)
	return id, identity, nil
}

func (ws worldScope) SummonBoat(kind string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	it, err := ws.srv.summonBoat(ws.in().w, kind, x, y, z, tag, ws.summonReason())
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.logSummon("boat summoned", "kind", kind, "x", x, "y", y, "z", z)
	return it.boat.ID, it.uuid, nil
}

func (ws worldScope) SummonMinecart(kind string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	it, err := ws.srv.summonMinecart(ws.in().w, kind, x, y, z, tag, ws.summonReason())
	if err != nil {
		return 0, uuid.Nil, err
	}
	ws.logSummon("minecart summoned", "kind", kind, "x", x, "y", y, "z", z)
	return it.cart.ID, it.uuid, nil
}

func disguisedChatPayload(chatType string, sender, message protocol.Text, target *protocol.Text) []byte {
	var b protocol.Buffer
	b.PutText(message)
	b.PutVarInt(registry.MustID("minecraft:chat_type", chatType) + 1)
	b.PutText(sender)
	if target == nil {
		b.PutBool(false)
	} else {
		b.PutBool(true)
		b.PutText(*target)
	}
	return b.Bytes()
}
