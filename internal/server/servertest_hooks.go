package server

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"math/rand"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/effect"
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

const TestFlatLevelType = "test:flat"

func InstallTestWorld() {
	testLevelType = TestFlatLevelType
	testNewGenerator = func(levelSeed string) world.Generator {
		g := world.NewFlatGenerator()
		if levelSeed != "" {
			g.SetSeed(world.ParseSeed(levelSeed))
		}
		return g
	}
}

func NewSeeded(cfg *config.Config, seed int64, plugins ...plugin.Registration) (*Server, error) {
	return newServerWith(cfg, seed, nil, plugins...)
}

const SharedNetherSeed = 0

type netherFixture struct {
	seed       int64
	structures bool
}

var netherFixtures sync.Map

func NewSeededSharingNether(cfg *config.Config, seed, netherSeed int64, plugins ...plugin.Registration) (*Server, error) {
	return newServerWith(cfg, seed, func(_ int64, structures bool) (int64, *world.GenerationFixture) {
		key := netherFixture{seed: netherSeed, structures: structures}
		build, _ := netherFixtures.LoadOrStore(key, sync.OnceValue(func() *world.GenerationFixture {
			gen := world.NewNetherGenerator(key.seed)
			if !key.structures {
				gen.DisableStructures()
			}
			return world.NewGenerationFixture(gen)
		}))
		return key.seed, build.(func() *world.GenerationFixture)()
	}, plugins...)
}

func (s *Server) SetKeepAlive(interval, timeout time.Duration) {
	s.keepAliveInterval.Store(int64(interval))
	s.keepAliveTimeout.Store(int64(timeout))
}

func (s *Server) SetKeepAliveTimeout(timeout time.Duration) {
	s.keepAliveTimeout.Store(int64(timeout))
}

func (s *Server) SetKeepAliveClock(now func() time.Time) { s.keepAliveNow = now }

func (s *Server) SetSimulationDistance(d int) { s.setSimulationDistance(d) }

func (s *Server) SetAutoSave(interval time.Duration) {
	ticks := int64(interval / tickInterval)
	if interval > 0 && ticks == 0 {
		ticks = 1
	}
	s.autoSaveTicks.Store(ticks)
}

func (s *Server) SetChunkWriteGate(gate func()) {
	for _, d := range s.allDims() {
		d.w.SetChunkWriteGate(gate)
	}
}

func (s *Server) SetAsyncAutoSave() { s.asyncAutoSave.Store(true) }

func (s *Server) SetEntityWriteFault(err error) {
	for _, d := range s.allDims() {
		d.w.SetEntityWriteFault(err)
	}
}

func (s *Server) WaitAutoSave() {
	s.savingMu.Lock()
	s.savingMu.Unlock() //nolint:staticcheck // the lock is the wait
}

func (s *Server) SetTimeSync(interval time.Duration) {
	s.timeSyncTicks = uint64(interval / tickInterval)
	if interval > 0 && s.timeSyncTicks == 0 {
		s.timeSyncTicks = 1
	}
}

func (s *Server) Time() (worldAge, dayTime int64) {
	return s.world.Time()
}

func (s *Server) SetPaused(paused bool) { s.world.SetClockPaused(world.OverworldClock, paused) }

func (s *Server) IsPaused() bool { return s.world.Paused() }

func (s *Server) GetRate() float32 { return s.world.Rate() }

func (s *Server) SetClockPaused(clock string, paused bool) {
	s.world.SetClockPaused(clock, paused)
}

func (s *Server) EndClockTime() int64 {
	_, total, _ := s.world.ClockTime(world.TheEndClock)
	return total
}

func (s *Server) PluginEntityDataKeys(id uuid.UUID) (n int) {
	s.entityData.Read(entityDataID(id), func(c nbt.CompoundTag) { n = len(c.Entries()) })
	return n
}

func (s *Server) PluginCallsQueued() <-chan struct{} {
	if s.plugins == nil {
		return nil
	}
	return s.plugins.CallsQueued()
}

func (s *Server) SetTickClock(clock tickClock, log *slog.Logger) {
	s.tickClockMu.Lock()
	s.tickClock = clock
	s.tickLog = log
	s.tickClockMu.Unlock()
}

func (s *Server) SetTickFrozen(frozen bool) { s.tickRate.SetFrozen(frozen) }

func (s *Server) StartTick() { s.startTick() }

func (s *Server) StopTick() { s.stopTick() }

func (s *Server) DisablePlugins() { s.disablePlugins() }

func (s *Server) FlushSaves() {
	for _, dim := range s.allDims() {
		dim.w.FlushSaves()
	}
}

func (s *Server) CloseWorlds() error {
	var errs []error
	for _, dim := range s.allDims() {
		errs = append(errs, dim.w.Close())
	}
	return errors.Join(append(errs, s.sessionLock.Release())...)
}

func (s *Server) LoadedChunks() int { return s.world.LoadedChunks() }

func (s *Server) RegionFileCounts() (chunks, entities int) { return s.world.RegionFileCounts() }

func (s *Server) BlockAt(x, y, z int32) uint16 { return s.world.BlockAt(x, y, z) }

func (s *Server) SetBlock(x, y, z int32, state uint16) bool {
	return s.world.SetBlock(x, y, z, state)
}

func (s *Server) PostGameEvent(event string, x, y, z float64) {
	s.gameEvent(s.world, registry.GameEventByName(event), x, y, z, rules.GameEventContext{})
}

func (s *Server) WardenAnger(wardenID int32, source uuid.UUID) int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	ent := s.mobByEntityIDLocked(s.world, wardenID)
	if ent == nil {
		return 0
	}
	tag := mobTag(ent)
	anger, _ := nbt.Get[nbt.Compound](tag, "anger")
	suspects, _ := nbt.Get[nbt.List](anger, "suspects")
	for _, item := range suspects.Items {
		if c, ok := item.(nbt.Compound); ok {
			if id, ok := nbt.UUIDField(c, "uuid"); ok && id == source {
				value, _ := nbt.IntField(c, "anger")
				return int(value)
			}
		}
	}
	return 0
}

func (s *Server) SetOverworldBiome(x, z int32, biome string) {
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	c, _ := s.world.Acquire(pos)
	defer s.world.Release(pos)
	c.SetBiome(registry.MustID("minecraft:worldgen/biome", biome))
}

func (s *Server) OverworldBiomeAt(x, y, z int32) string {
	return s.world.BiomeAt(x, y, z)
}

func (s *Server) OverworldNoiseBiomeAt(x, y, z int32) string {
	return s.world.NoiseBiome(x, y, z).Name()
}

func (s *Server) ScanOverworldSurfaces(x0, z0, x1, z1, top int32, visit func(x, y, z int32, state uint16) bool) {
	for cx := world.ChunkOf(float64(x0)); cx <= world.ChunkOf(float64(x1)); cx++ {
		for cz := world.ChunkOf(float64(z0)); cz <= world.ChunkOf(float64(z1)); cz++ {
			c, _ := s.world.Acquire(world.ChunkPos{X: cx, Z: cz})
			for z := range int32(16) {
				wz := cz*16 + z
				if wz < z0 || wz > z1 {
					continue
				}
				for x := range int32(16) {
					wx := cx*16 + x
					if wx < x0 || wx > x1 {
						continue
					}
					for y := top; y > 0; y-- {
						if state := c.BlockAt(x, y, z); state != 0 && !visit(wx, y, wz, state) {
							break
						}
					}
				}
			}
			s.world.Release(world.ChunkPos{X: cx, Z: cz})
		}
	}
}

func (s *Server) LoadBlockAt(x, y, z int32) uint16 {
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	_, _ = s.world.Acquire(pos)
	defer s.world.Release(pos)
	return s.world.BlockAt(x, y, z)
}

func (s *Server) SetLoadedBlock(x, y, z int32, state uint16) {
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	s.world.Acquire(pos)
	s.world.SetBlock(x, y, z, state)
	var saves sync.WaitGroup
	s.world.ReleaseWait(pos, &saves)
	saves.Wait()
}

func (s *Server) ForgetLodestoneAnswers() { s.world.ForgetLodestones() }

func (s *Server) ScanOverworldBlocks(x0, z0, x1, z1, y0, y1 int32, visit func(y int32, state uint16)) {
	scanColumns(s.world, x0, z0, x1, z1, y0, y1, func(_, y, _ int32, state uint16) { visit(y, state) })
}

func (s *Server) ScanOverworldBlocksAt(x0, z0, x1, z1, y0, y1 int32, visit func(x, y, z int32, state uint16)) {
	scanColumns(s.world, x0, z0, x1, z1, y0, y1, visit)
}

func (s *Server) ScanEndBlocks(x0, z0, x1, z1, y0, y1 int32, visit func(x, y, z int32, state uint16)) {
	scanColumns(s.dimensionByName(world.EndName).w, x0, z0, x1, z1, y0, y1, visit)
}

func scanColumns(w *world.World, x0, z0, x1, z1, y0, y1 int32, visit func(x, y, z int32, state uint16)) {
	var buf []uint16
	for cx := world.ChunkOf(float64(x0)); cx <= world.ChunkOf(float64(x1)); cx++ {
		for cz := world.ChunkOf(float64(z0)); cz <= world.ChunkOf(float64(z1)); cz++ {
			w.Acquire(world.ChunkPos{X: cx, Z: cz})
			bx0, bx1 := max(x0, cx*16), min(x1, cx*16+15)
			bz0, bz1 := max(z0, cz*16), min(z1, cz*16+15)
			if bx0 <= bx1 && bz0 <= bz1 && y0 <= y1 {
				buf = w.BlocksIn(bx0, y0, bz0, bx1, y1, bz1, buf)
				ny, nz := int(y1-y0+1), int(bz1-bz0+1)
				for i, state := range buf {
					if state != 0 {
						visit(bx0+int32(i/(ny*nz)), y0+int32(i/nz%ny), bz0+int32(i%nz), state)
					}
				}
			}
			w.Release(world.ChunkPos{X: cx, Z: cz})
		}
	}
}

func (s *Server) RemoveBlockEntity(x, y, z int32) {
	s.world.RemoveBlockEntity(x, y, z)
}

func (s *Server) SetOpsFile(path string) { s.ops.list.setFile(path) }

func (s *Server) OpsFile() string { return s.ops.list.file() }

func (s *Server) SetBannedPlayersFile(path string) { s.bans.players.setFile(path) }

func (s *Server) SetBannedIPsFile(path string) { s.bans.ips.setFile(path) }

func (s *Server) SetWhitelistFile(path string) { s.whitelist.list.setFile(path) }

func (s *Server) SetUsercacheFile(path string) { s.usercache.list.setFile(path) }

func (s *Server) SetSessionServer(url string) { s.sessionServer = url }

func (s *Server) BannedPlayersFile() string { return s.bans.players.file() }

func (s *Server) BannedIPsFile() string { return s.bans.ips.file() }

func (s *Server) WhitelistFile() string { return s.whitelist.list.file() }

func (s *Server) UsercacheFile() string { return s.usercache.list.file() }

func (s *Server) SetConfigFile(path string) { s.configPath = path }

func (s *Server) ConfigFile() string { return s.configPath }

func (s *Server) Difficulty() uint8 { return s.world.Difficulty() }

func (s *Server) SetDifficulty(d uint8) { s.world.SetDifficulty(d) }

func (s *Server) GameRule(id string) bool { return s.world.BoolRule(world.RuleIndex(id)) }

func (s *Server) GameRuleValue(id string) int32 { return s.world.IntRule(world.RuleIndex(id)) }

func (s *Server) SetGameRule(id string, value bool) { s.world.SetBoolRule(world.RuleIndex(id), value) }

func (s *Server) SetGameRuleValue(id string, value int32) {
	s.world.SetIntRule(world.RuleIndex(id), value)
}

func (s *Server) Raining() bool { return s.world.Raining() }

func (s *Server) IsRaining() bool { return s.world.IsRaining() }

func (s *Server) Thundering() bool { return s.world.Thundering() }

func (s *Server) TickBlockEntities() {
	defer s.manualTick()()
	s.tickBlockEntities()
}

func (s *Server) OverworldWorld() *world.World { return s.world }

func (s *Server) WorldAge() int64 {
	age, _ := s.world.Time()
	return age
}

func (s *Server) RunTick() { s.tick() }

func (s *Server) TickSurvival() {
	defer s.manualTick()()
	s.tickSurvival()
}

func (s *Server) TickSleeping() {
	defer s.manualTick()()
	s.tickSleeping()
}

func (s *Server) playerClient(name string) *client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clients {
		if c.player.Name == name {
			return c
		}
	}
	return nil
}

func (s *Server) DropConnection(name string) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	c.conn.Close()
	return true
}

func (s *Server) SwitchToConfig(name string) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	return c.switchToConfig()
}

func (s *Server) InConfig(name string) bool {
	return s.configClientNamed(name) != nil
}

func (s *Server) ResetChat(name string) bool {
	c := s.configClientNamed(name)
	if c == nil {
		return false
	}
	return c.resetChat()
}

func (s *Server) ReturnToWorld(name string) bool {
	c := s.configClientNamed(name)
	if c == nil {
		return false
	}
	return c.returnToWorld()
}

func (s *Server) Sleeping(name string) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	return c.player.Sleep().Lying
}

func (s *Server) SleepTicks(name string) int {
	c := s.playerClient(name)
	if c == nil {
		return -1
	}
	sl := c.player.Sleep()
	if !sl.Lying {
		return -1
	}
	return sl.Ticks
}

func (s *Server) SleepTimer(name string) int {
	c := s.playerClient(name)
	if c == nil {
		return -1
	}
	return c.player.Sleep().Ticks
}

func (s *Server) TickWeather() {
	defer s.manualTick()()
	s.tickWeather()
}

func (s *Server) SetWeatherState(raining, thundering bool, rainTime, thunderTime, clearTime int32) {
	s.world.SetWeather(raining, thundering, rainTime, thunderTime, clearTime)
}

func (s *Server) InventoryAt(x, y, z int32) []protocol.ItemStack {
	be := s.world.BlockEntity(x, y, z)
	if be == nil {
		return nil
	}
	var stacks []protocol.ItemStack
	be.Use(func(b *world.BlockEntity) {
		stacks = append(stacks, b.Slots...)
	})
	return stacks
}

func (s *Server) CampfireProgress(x, y, z int32) [world.CampfireSlots]int32 {
	var progress [world.CampfireSlots]int32
	if be := s.world.BlockEntity(x, y, z); be != nil {
		be.Use(func(b *world.BlockEntity) { progress = b.CampfireProgress })
	}
	return progress
}

func (s *Server) InventoryInDimension(dimension string, x, y, z int32) []protocol.ItemStack {
	be := s.dimensionByName(dimension).w.BlockEntity(x, y, z)
	if be == nil {
		return nil
	}
	var stacks []protocol.ItemStack
	be.Use(func(b *world.BlockEntity) {
		stacks = append(stacks, b.Slots...)
	})
	return stacks
}

func (s *Server) BlockEntityKindAt(x, y, z int32) (world.BlockEntityKind, bool) {
	be := s.world.BlockEntity(x, y, z)
	if be == nil {
		return world.KindNone, false
	}
	return be.Kind, true
}

func (s *Server) BlockEntityKindInDimension(dimension string, x, y, z int32) (world.BlockEntityKind, bool) {
	be := s.dimensionByName(dimension).w.BlockEntity(x, y, z)
	if be == nil {
		return world.KindNone, false
	}
	return be.Kind, true
}

func (s *Server) BlockEntityTagAt(x, y, z int32) (nbt.Compound, bool) {
	tag, ok := s.world.BlockEntityData(x, y, z)
	if !ok {
		return nil, false
	}
	return nbt.PlainCopy(tag).(nbt.Compound), true
}

func (s *Server) SetBlockEntityTagAt(x, y, z int32, kind string, tag nbt.Compound) {
	s.world.SetBlockEntityTag(x, y, z, kind, tag)
}

func (s *Server) FurnaceAt(x, y, z int32) (spent, total, lit, litTotal int32, ok bool) {
	be := s.world.BlockEntity(x, y, z)
	if be == nil || !world.IsCooking(be.Kind) {
		return 0, 0, 0, 0, false
	}
	be.Use(func(b *world.BlockEntity) {
		spent, total, lit, litTotal = b.CookingSpent, b.CookingTotal, b.LitRemaining, b.LitTotal
	})
	return spent, total, lit, litTotal, true
}

func (s *Server) SetCookingAt(x, y, z int32, spent, total int32) bool {
	be := s.world.BlockEntity(x, y, z)
	if be == nil || !world.IsCooking(be.Kind) {
		return false
	}
	be.Use(func(b *world.BlockEntity) {
		b.CookingSpent, b.CookingTotal = spent, total
	})
	return true
}

func (s *Server) BrewingAt(x, y, z int32) (brewTime, fuel int, ok bool) {
	be := s.world.BlockEntity(x, y, z)
	if be == nil || be.Kind != world.KindBrewingStand {
		return 0, 0, false
	}
	be.Use(func(b *world.BlockEntity) { brewTime, fuel = b.BrewTime, b.Fuel })
	return brewTime, fuel, true
}

func (s *Server) FurnaceRecipesUsed(x, y, z int32) (map[string]int, bool) {
	be := s.world.BlockEntity(x, y, z)
	if be == nil || !world.IsCooking(be.Kind) {
		return nil, false
	}
	var used map[string]int
	be.Use(func(b *world.BlockEntity) {
		if b.RecipesUsed.Len() == 0 {
			return
		}
		used = make(map[string]int, b.RecipesUsed.Len())
		maps.Copy(used, b.RecipesUsed.Counts())
	})
	return used, true
}

func (s *Server) InventorySlot(name string, slot int) protocol.ItemStack {
	c := s.playerClient(name)
	if c == nil {
		return protocol.ItemStack{}
	}
	var stack protocol.ItemStack
	c.player.Inventory(func(inv *player.Inventory) { stack = inv.Slots[slot] })
	return stack
}

func (s *Server) GiveSlot(name string, slot int, stack protocol.ItemStack) {
	if c := s.playerClient(name); c != nil {
		c.player.Inventory(func(inv *player.Inventory) { inv.Set(slot, stack) })
		c.resetEquipSent()
	}
}

func PlayerEquipmentForTest(p *player.Player) []byte { return playerPairingEquipment(p) }

func (s *Server) Eating(name string) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	c.eatMu.Lock()
	defer c.eatMu.Unlock()
	return c.eat.ticks > 0
}

func (s *Server) SetFood(name string, food int32) {
	if c := s.playerClient(name); c != nil {
		c.player.UpdateVitals(func(v *player.Vitals) { v.Food = food })
	}
}

func (s *Server) SetSaturation(name string, saturation float64) {
	if c := s.playerClient(name); c != nil {
		c.player.UpdateVitals(func(v *player.Vitals) { v.Saturation = saturation })
	}
}

func (s *Server) SetHealth(name string, health float64) {
	if c := s.playerClient(name); c != nil {
		c.player.UpdateVitals(func(v *player.Vitals) {
			v.Health = health
			v.InvulnerableTicks = 0
		})
	}
}

func (s *Server) Hurt(name string, amount float64) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	landed, _ := c.hurt(amount, rules.DamageTypeMobAttack, &damageCause{killer: &rules.Killer{Name: protocol.Text{Translate: "entity.minecraft.zombie"}}})
	return landed
}

func (s *Server) HurtByEntity(name string, amount float64, mobID int32) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	killer, _ := s.mobKillerByID(c.theWorld(), mobID)
	landed, _ := c.hurt(amount, rules.DamageTypeMobAttack, &damageCause{entityID: mobID, killer: killer})
	return landed
}

func (s *Server) HurtAs(name string, amount float64, typ any) bool {
	damageType := testDamageType(typ)
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	landed, _ := c.hurt(amount, damageType, nil)
	return landed
}

func (s *Server) OpenHurtWindow(name string, lastHurt float64) {
	if c := s.playerClient(name); c != nil {
		c.player.UpdateVitals(func(v *player.Vitals) {
			v.InvulnerableTicks = rules.HurtInvulnerableTicks
			v.LastHurt = lastHurt
		})
	}
}

func (s *Server) HurtFrom(name string, amount, x, z float64) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	landed, _ := c.hurt(amount, rules.DamageTypeMobAttack, &damageCause{x: x, z: z, killer: &rules.Killer{Name: protocol.Text{Translate: "entity.minecraft.zombie"}}})
	return landed
}

func (s *Server) PlayerHealth(name string) float64 {
	if c := s.playerClient(name); c != nil {
		return c.player.Vitals().Health
	}
	return -1
}

func (s *Server) PlayerHoldsChunks(name string) bool {
	c := s.playerClient(name)
	return c != nil && c.holdsChunks()
}

func (s *Server) HoldPlayerUnloaded(name string) {
	if c := s.playerClient(name); c != nil {
		c.loadTicks.Store(1 << 30)
	}
}

func (s *Server) PlayerVelocity(name string) (x, y, z float64) {
	if c := s.playerClient(name); c != nil {
		v := c.player.Velocity()
		return v.X, v.Y, v.Z
	}
	return 0, 0, 0
}

func (s *Server) SetPlayerVelocity(name string, x, y, z float64) {
	if c := s.playerClient(name); c != nil {
		c.player.SetVelocity(player.Velocity{X: x, Y: y, Z: z})
	}
}

func (s *Server) PlayerFallDistance(name string) float64 {
	if c := s.playerClient(name); c != nil {
		return c.player.Vitals().FallDistance
	}
	return -1
}

func (s *Server) PlayerFallFlying(name string) bool {
	c := s.playerClient(name)
	return c != nil && c.fallFlying.Load()
}

func (s *Server) PlayerSpinAttack(name string) bool {
	c := s.playerClient(name)
	return c != nil && c.player.Appearance().SpinAttack
}

func (s *Server) PlayerAir(name string) int {
	if c := s.playerClient(name); c != nil {
		return c.player.Vitals().AirSupply
	}
	return -1
}

func (s *Server) IgnitePlayer(name string, ticks int32) {
	if c := s.playerClient(name); c != nil {
		c.igniteForTicks(ticks)
	}
}

func (s *Server) SetPlayerFire(name string, ticks int) {
	if c := s.playerClient(name); c != nil {
		c.player.UpdateVitals(func(v *player.Vitals) { v.FireTicks = ticks })
	}
}

func (s *Server) SetPlayerAir(name string, ticks int) {
	if c := s.playerClient(name); c != nil {
		c.player.UpdateVitals(func(v *player.Vitals) { v.AirSupply = ticks })
	}
}

func (s *Server) PlayerFire(name string) int {
	if c := s.playerClient(name); c != nil {
		return c.player.Vitals().FireTicks
	}
	return -1
}

func (s *Server) PlayerPose(name string) int32 {
	if c := s.playerClient(name); c != nil {
		return int32(c.player.Appearance().Pose)
	}
	return protocol.PoseStanding
}

func (s *Server) PlayerFood(name string) int32 {
	if c := s.playerClient(name); c != nil {
		return c.player.Vitals().Food
	}
	return 0
}

func (s *Server) PlayerExhaustion(name string) float64 {
	if c := s.playerClient(name); c != nil {
		return c.player.Vitals().Exhaustion
	}
	return -1
}

func (s *Server) SetPlayerGameMode(name string, mode int32) {
	if c := s.playerClient(name); c != nil {
		c.SetGameMode(mode)
	}
}

func (s *Server) SetMobCanPickUpLoot(id int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.CanPickUpLoot = true
		}
	}
}

func (s *Server) ForcePandaSneeze(id int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.ForcePandaSneeze()
		}
	}
}

func (s *Server) TameHorse(id int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetMetadataHorseTame(true)
		}
	}
}

func (s *Server) MobPersistent(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.Persistence
		}
	}
	return false
}

func (s *Server) MobSulfurPrimed(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.SulfurPrimed()
		}
	}
	return false
}

func (s *Server) MobEquipment(id int32, slot string) protocol.ItemStack {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID != id {
			continue
		}
		switch slot {
		case "body":
			return m.Body
		case "saddle":
			return m.Horse.Saddle
		case "mainhand":
			return m.MainHand
		case "antenna":
			return m.Antenna
		}
		for i, name := range entity.ArmorSlotNames {
			if name == slot {
				return m.Worn[i]
			}
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) SetMobEquipment(id int32, slot string, stack protocol.ItemStack) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID != id {
			continue
		}
		switch slot {
		case "body":
			m.SetEquipment(6, stack)
		case "saddle", "antenna":
			m.SetEquipment(protocol.EquipSaddle, stack)
		case "mainhand":
			m.SetEquipment(protocol.EquipMainHand, stack)
		}
	}
}

func (s *Server) ArmorStandStack(id int32, slot int) protocol.ItemStack {
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	for _, ent := range s.armorStands {
		if ent.stand.ID == id {
			return ent.stand.StackOf(slot)
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) PlayerGameMode(name string) int32 {
	if c := s.playerClient(name); c != nil {
		return c.player.GameMode()
	}
	return -1
}

func (s *Server) AdvancementObtained(name, id, criterion string) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	progress, n := c.advancements.Load(), advancement.Current().Get(id)
	return progress != nil && n != nil && progress.Obtained(n, criterion)
}

func (s *Server) RecipeKnown(name, recipe string) bool {
	c := s.playerClient(name)
	return c != nil && c.recipeBookState().Knows(recipe)
}

func (s *Server) PlayerDimension(name string) string {
	c := s.playerClient(name)
	if c == nil {
		return ""
	}
	return c.dimension().name
}

func (s *Server) PlayerRides(name string) bool {
	c := s.playerClient(name)
	return c != nil && c.isPassenger()
}

func (s *Server) EndExitState(name string) (seenCredits, wonGame, traveling bool) {
	c := s.playerClient(name)
	if c == nil {
		return false, false, false
	}
	return c.player.SeenCredits(), c.wonGame.Load(), c.traveling.Load()
}

func (s *Server) SetSeenCredits(name string, seen bool) {
	if c := s.playerClient(name); c != nil {
		c.player.SetSeenCredits(seen)
	}
}

func (s *Server) PlayerPosition(name string) player.Position {
	c := s.playerClient(name)
	if c == nil {
		return player.Position{}
	}
	return c.player.Position()
}

func (s *Server) MovePlayerToDimension(name, dimension string, x, y, z float64) {
	c := s.playerClient(name)
	if c == nil {
		return
	}
	to := s.dimensionByName(dimension)
	if to == c.dimension() {
		return
	}
	if err := c.enterDimension(to, command.Move{Pos: standingAt(world.SpawnPos{
		X: int32(math.Floor(x)),
		Y: int32(math.Floor(y)),
		Z: int32(math.Floor(z)),
	})}, respawnNone, false); err != nil {
		c.log.Warn("test dimension move failed", "error", err)
	}
}

func (s *Server) RunExplosion(x, y, z, radius float64) {
	s.runExplosion(blast{
		w:           s.world,
		x:           x,
		y:           y,
		z:           z,
		radius:      radius,
		directType:  "minecraft:tnt",
		damageType:  rules.DamageTypeExplosion,
		rng:         rand.New(rand.NewSource(1)),
		interaction: rules.TNTExplosionInteraction(s.world),
	})
}

func (s *Server) SetPortalCooldown(name string, ticks int32) {
	if c := s.playerClient(name); c != nil {
		c.portalCooldown.Store(ticks)
	}
}

func (s *Server) PortalCooldown(name string) int32 {
	if c := s.playerClient(name); c != nil {
		return c.portalCooldown.Load()
	}
	return 0
}

func (s *Server) PortalTime(name string) int32 {
	if c := s.playerClient(name); c != nil {
		return c.portalIn.Load()
	}
	return 0
}

func (s *Server) BlockInDimension(dimension string, x, y, z int32) uint16 {
	return s.dimensionByName(dimension).w.BlockAt(x, y, z)
}

func (s *Server) BiomeInDimension(dimension string, x, y, z int32) string {
	return s.dimensionByName(dimension).w.BiomeAt(x, y, z)
}

func (s *Server) RainingAtInDimension(dimension string, x, y, z int32) bool {
	return s.dimensionByName(dimension).w.RainingAt(x, y, z)
}

func (s *Server) SkyDarkenInDimension(dimension string) int {
	return s.dimensionByName(dimension).w.SkyDarken()
}

func (s *Server) SetBlockInDimension(dimension string, x, y, z int32, state uint16) bool {
	return s.dimensionByName(dimension).w.SetBlock(x, y, z, state)
}

func (s *Server) EnsureBlockEntityInDimension(dimension string, x, y, z int32, kind world.BlockEntityKind) bool {
	return s.dimensionByName(dimension).w.EnsureBlockEntity(x, y, z, kind) != nil
}

func (s *Server) LoadBlockInDimension(dimension string, x, y, z int32) uint16 {
	w := s.dimensionByName(dimension).w
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	_, _ = w.Acquire(pos)
	defer w.Release(pos)
	return w.BlockAt(x, y, z)
}

func (s *Server) ChunkLoadedInDimension(dimension string, x, z int32) bool {
	return s.dimensionByName(dimension).w.ChunkLoadedAt(x, z)
}

func (s *Server) EndPortalState() uint16 { return rules.EndPortalState }

func (s *Server) SpawnMob(kind string, x, y, z float64) int32 {
	return s.spawnMobInDim(s.allDims()[0], entity.MobTypeOf(kind), x, y, z,
		entity.ChunkSeed(s.world.SeedValue(), entity.ChunkPos{
			X: world.ChunkOf(x), Z: world.ChunkOf(z),
		})^int64(math.Round(x))^int64(math.Round(z))<<32, nil)
}

func (s *Server) SpawnMobTagged(kind string, x, y, z float64, tag nbt.Compound) int32 {
	id, err := s.spawnSummonedMobInDim(s.allDims()[0], entity.MobTypeOf(kind), x, y, z, tag)
	if err != nil {
		return 0
	}
	return id
}

func (s *Server) SpawnMobNatural(kind string, x, y, z float64) int32 {
	return s.spawnMobInDim(s.allDims()[0], entity.MobTypeOf(kind), x, y, z, 1,
		entity.NewNaturalSpawnGroup(entity.GoDice{Rand: rand.New(rand.NewSource(1))}))
}

func (s *Server) SpawnMobSeeded(kind string, x, y, z float64, seed int64, natural ...bool) int32 {
	var group *entity.SpawnGroup
	if len(natural) > 0 && natural[0] {
		group = entity.NewNaturalSpawnGroup(entity.GoDice{Rand: rand.New(rand.NewSource(seed))})
	}
	return s.spawnMobInDim(s.allDims()[0], entity.MobTypeOf(kind), x, y, z, seed, group)
}

func (s *Server) SpawnMobInDimension(kind, dimension string, x, y, z float64) int32 {
	return s.spawnMobInDim(s.dimensionByName(dimension), entity.MobTypeOf(kind), x, y, z,
		entity.ChunkSeed(s.dimensionByName(dimension).w.SeedValue(), entity.ChunkPos{
			X: world.ChunkOf(x), Z: world.ChunkOf(z),
		})^int64(math.Round(x))^int64(math.Round(z))<<32, nil)
}

func (s *Server) SetMobInLove(id int32, ticks int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.world, id); ent != nil {
		ent.mob.InLove = ticks
	}
}

func (s *Server) ObserveGameEvents(fn func(event string, x, y, z float64)) {
	s.ObserveGameEventContexts(func(event string, x, y, z float64, _ rules.GameEventContext) { fn(event, x, y, z) })
}

func (s *Server) ObserveGameEventContexts(fn func(event string, x, y, z float64, ctx rules.GameEventContext)) {
	s.gameEventSeam.Store(&fn)
}

func (s *Server) SetOverworldBorder(x, z, size float64) {
	b := s.dimensionOfWorld(s.world).border
	b.SetCenter(x, z)
	b.SetSize(size)
}

func (s *Server) SetShulkerPeek(id int32, raw uint8) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.world, id); ent != nil {
		ent.mob.SetShulkerPeek(raw)
	}
}

func (s *Server) ShulkerState(id int32) (face, peek uint8, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.world, id); ent != nil && ent.mob.IsShulker() {
		return ent.mob.Shulker.Face, ent.mob.Shulker.Peek, true
	}
	return 0, 0, false
}

func (s *Server) MobBox(id int32) (minX, minY, minZ, maxX, maxY, maxZ float64, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.world, id); ent != nil {
		minX, minY, minZ, maxX, maxY, maxZ = ent.mob.BlastBox()
		return minX, minY, minZ, maxX, maxY, maxZ, true
	}
	return 0, 0, 0, 0, 0, 0, false
}

func (s *Server) MoveMob(id int32, x, z float64) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetPos(x, m.Y, z)
		}
	}
}

func (s *Server) PushMob(id int32, vx, vy, vz float64) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.Push(vx, vy, vz)
			return true
		}
	}
	return false
}

func (s *Server) SetEggTimer(id int32, ticks int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.EggTimer = ticks
			}
		}
	}
}

func (s *Server) WindBobberBite(name string) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	s.bobbersMu.Lock()
	defer s.bobbersMu.Unlock()
	for _, it := range s.bobbers {
		if it.owner == c.player.UUID && !it.hook.Dead {
			it.hook.TimeUntilLured = 0
			it.hook.TimeUntilHooked = 1
			return true
		}
	}
	return false
}

func (s *Server) BiteBobber(name string, seed int64) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	s.bobbersMu.Lock()
	defer s.bobbersMu.Unlock()
	for _, it := range s.bobbers {
		if it.owner == c.player.UUID && !it.hook.Dead {
			it.hook.Nibble = 1000
			s.LootSequenceSeed(rules.FishingLootTable, seed)
			return true
		}
	}
	return false
}

func (s *Server) BobberLuckLure(name string) (luck, lureTicks int, ok bool) {
	c := s.playerClient(name)
	if c == nil {
		return 0, 0, false
	}
	s.bobbersMu.Lock()
	defer s.bobbersMu.Unlock()
	for _, it := range s.bobbers {
		if it.owner == c.player.UUID && !it.hook.Dead {
			return it.hook.Luck, it.hook.LureTicks, true
		}
	}
	return 0, 0, false
}

func (s *Server) BobberOnGround(name string) (onGround, ok bool) {
	c := s.playerClient(name)
	if c == nil {
		return false, false
	}
	s.bobbersMu.Lock()
	defer s.bobbersMu.Unlock()
	for _, it := range s.bobbers {
		if it.owner == c.player.UUID && !it.hook.Dead {
			return it.hook.OnGround, true
		}
	}
	return false, false
}

func (s *Server) TickMobs(n int) {
	defer s.manualTick()()
	for range n {
		s.tickMobs()
	}
	if !s.entityWritesGated.Load() {
		for _, d := range s.allDims() {
			d.w.DrainSaves()
		}
	}
}

func (s *Server) TickKnots(n int) {
	defer s.manualTick()()
	for range n {
		s.tickKnots()
	}
}

func (s *Server) KnotCount() int {
	s.knotsMu.Lock()
	defer s.knotsMu.Unlock()
	return len(s.knots)
}

func (s *Server) KnotAt(x, y, z int32) (int32, bool) {
	s.knotsMu.Lock()
	defer s.knotsMu.Unlock()
	if k := s.knotAtCellLocked(s.world, x, y, z); k != nil {
		return k.id, true
	}
	return 0, false
}

func (s *Server) TickClouds(n int) {
	defer s.manualTick()()
	for range n {
		s.tickClouds()
	}
}

func (s *Server) KillMob(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		if ent := s.mobByEntityIDLocked(dim.w, id); ent != nil {
			ent.mob.Kill()
			return true
		}
	}
	return false
}

func (s *Server) SetLightningOdds(n int) { s.lightningOdds = n }

func (s *Server) SpawnTrapHorse(x, y, z float64) int32 {
	return s.spawnMobArriving(s.allDims()[0], entity.TypeSkeletonHorse, x, y, z, 0, nil, false, "", false,
		func(ent *mobEntity) { ent.mob.Horse.Trap = true })
}

func (s *Server) HorseTrap(id int32) (trap, tame, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	ent := s.mobByEntityIDLocked(s.world, id)
	if ent == nil {
		return false, false, false
	}
	return ent.mob.Horse.Trap, ent.mob.Horse.Tame, true
}

func (s *Server) StrikeLightning(x, y, z float64) {
	s.spawnBolt(s.world, x, y, z, false, plugin.LightningCommand)
}

func (s *Server) BoltCount() int {
	s.boltMu.Lock()
	defer s.boltMu.Unlock()
	return len(s.bolts)
}

func (s *Server) ForceChunkInDimension(dimension string, cx, cz int32) {
	s.dimensionByName(dimension).w.SetChunkForced(world.ChunkPos{X: cx, Z: cz}, true)
}

func (s *Server) HurtMobByWorld(id int32, amount float64, typ any) {
	damageType := testDamageType(typ)
	s.mobsMu.Lock()
	defer s.unlockMobDamage()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.HurtByWorld(amount, damageType)
		}
	}
}

func (s *Server) TickBolts(n int) {
	defer s.manualTick()()
	for range n {
		s.tickBolts()
	}
}

func (s *Server) FlushMobs() { s.saveMobs() }

func (s *Server) HoldChunk(x, z int32) (release func()) {
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	return s.world.HoldEntityTicking(pos)
}

func (s *Server) TouchChunk(x, z int32) {
	s.world.Touch(x, 0, z)
}

func (s *Server) HoldChunkInDimension(dimension string, x, z int32) (release func()) {
	pos := world.ChunkPos{X: world.ChunkOf(float64(x)), Z: world.ChunkOf(float64(z))}
	return s.dimensionByName(dimension).w.HoldEntityTicking(pos)
}

func (s *Server) RelightAt(x, z int32) { s.world.Relight(x, z) }

func (s *Server) RelightsRun() int64 { return s.relightsRun.Load() }

func (s *Server) MobCount() int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	n := 0
	for _, dim := range s.allDims() {
		n += len(dim.mobs.herd)
	}
	return n
}

type TestMob struct {
	Kind                                          string
	Celebrating                                   bool
	X, Y, Z                                       float64
	ID                                            int32
	Baby                                          bool
	Sheared                                       bool
	Powered                                       bool
	Frozen                                        int
	Age                                           int
	InLove                                        int
	UUID                                          string
	Yaw, HeadYaw                                  float32
	Pitch                                         float32
	NoAI                                          bool
	Name                                          string
	Variant                                       string
	Mushroom                                      string
	Vehicle                                       int32
	ChickenJockey                                 bool
	Standing                                      bool
	Resting                                       bool
	CreakingFrozen, CreakingActive, CreakingBound bool
	HorseFlags                                    byte
}

func (s *Server) Mobs() []TestMob {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	var mobs []TestMob
	for _, dim := range s.allDims() {
		h := dim.mobs
		for _, m := range h.herd {
			vehicle := int32(0)
			if m.Vehicle != nil {
				vehicle = m.Vehicle.ID
			}
			tm := TestMob{Kind: m.Type.Name(), UUID: h.book[m].uuid.String(), X: m.X, Y: m.Y, Z: m.Z, ID: m.ID, Baby: m.IsBaby(),
				Sheared: m.Sheared, Powered: m.Powered,
				Frozen: m.TicksFrozen,
				Age:    m.BabyAge, InLove: m.InLove,
				Yaw: m.Yaw, HeadYaw: m.HeadYaw, Pitch: m.Pitch, NoAI: m.NoAI,
				Variant: m.Variant, Mushroom: m.Mushroom,
				Vehicle: vehicle, ChickenJockey: m.ChickenJockey, Standing: m.Standing, Resting: m.Resting, Celebrating: m.Celebrating}
			if custom, _, ok := mobCustomName(h.book[m]); ok {
				tm.Name = custom.Text
			}
			if entity.IsEquine(m.Type) {
				tm.HorseFlags = m.HorseFlags(protocol.HorseFlagTame, protocol.HorseFlagBred, protocol.HorseFlagEating, protocol.HorseFlagStanding, protocol.HorseFlagMouthOpen)
			}
			if m.IsCreaking() {
				v := m.CreakingView()
				tm.CreakingFrozen, tm.CreakingActive, tm.CreakingBound = v.Frozen, v.Active, v.Bound
			}
			mobs = append(mobs, tm)
		}
	}
	return mobs
}

func (s *Server) MobPassengerIDs(id int32) []int32 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for _, m := range dim.mobs.herd {
			if m.ID == id {
				return m.PassengerIDs()
			}
		}
	}
	return nil
}

func (s *Server) MobVehicleID(id int32) int32 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for _, m := range dim.mobs.herd {
			if m.ID != id {
				continue
			}
			if m.Vehicle != nil {
				return m.Vehicle.ID
			}
			ent := dim.mobs.book[m]
			if ent.vehicle != nil {
				return ent.vehicle.boat.ID
			}
			if ent.cart != nil {
				return ent.cart.cart.ID
			}
		}
	}
	return 0
}

func (s *Server) LinkMobsForTest(vehicleID, riderID int32) bool {
	s.mobsMu.Lock()
	var vehicle, rider *mobEntity
	for _, dim := range s.allDims() {
		for _, m := range dim.mobs.herd {
			switch m.ID {
			case vehicleID:
				vehicle = dim.mobs.book[m]
			case riderID:
				rider = dim.mobs.book[m]
			}
		}
	}
	s.mobsMu.Unlock()
	if vehicle == nil || rider == nil {
		return false
	}
	s.linkMobPassengers(vehicle, rider)
	return true
}

func (s *Server) MobAngerTicks(id int32) int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range dim.mobs.book {
			if m.ID == id {
				ticks, _, _ := m.Anger()
				return ticks
			}
		}
	}
	return 0
}

func (s *Server) MobBeeFlags(id int32) (uint8, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob.BeeFlags(), true
		}
	}
	return 0, false
}

func (s *Server) MobBeeMemory(id int32) (entity.BeeMemory, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob.BeeMemory(), true
		}
	}
	return entity.BeeMemory{}, false
}

func (s *Server) MobTargetID(id int32) int32 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range dim.mobs.book {
			if m.ID == id {
				return m.TargetID
			}
		}
	}
	return 0
}

func (s *Server) MobNavSpeedFactor(id int32) float64 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range dim.mobs.book {
			if m.ID == id {
				return m.NavSpeedFactor()
			}
		}
	}
	return 0
}

func (s *Server) ShootMobArrowAt(shooterID, targetID int32) int32 {
	s.mobsMu.Lock()
	var (
		shooter, victim *entity.Mob
		w               *world.World
		ownerUUID       uuid.UUID
	)
	for _, dim := range s.allDims() {
		for m, e := range dim.mobs.book {
			switch m.ID {
			case shooterID:
				shooter, w, ownerUUID = m, e.w, e.uuid
			case targetID:
				victim = m
			}
		}
	}
	if shooter == nil || victim == nil {
		s.mobsMu.Unlock()
		return 0
	}
	_, _, _, _, shooterTop, _ := shooter.BlastBox()
	ox, oy, oz := shooter.X, shooter.Y+(shooterTop-shooter.Y)*0.85, shooter.Z
	_, victimBase, _, _, victimTop, _ := victim.BlastBox()
	tx, ty, tz := victim.X, (victimBase+victimTop)/2, victim.Z
	s.mobsMu.Unlock()

	dx, dy, dz := tx-ox, ty-oy, tz-oz
	distance := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if distance == 0 {
		return 0
	}
	const speed = 3.0
	vx, vy, vz := dx/distance*speed, dy/distance*speed, dz/distance*speed
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	return s.spawnArrow(w, ox, oy, oz, vx, vy, vz, yaw, pitch, false,
		entity.ArrowBaseDamage, entity.PickupDisallowed, shooterID, ownerUUID,
		protocol.ItemStack{}, 0)
}

func (s *Server) ShootMobArrowFrom(shooterID int32, x, y, z, vx, vy, vz float64) int32 {
	s.mobsMu.Lock()
	var (
		w         *world.World
		ownerUUID uuid.UUID
		found     bool
	)
	for _, dim := range s.allDims() {
		for m, e := range dim.mobs.book {
			if m.ID == shooterID {
				w, ownerUUID, found = e.w, e.uuid, true
			}
		}
	}
	s.mobsMu.Unlock()
	if !found {
		return 0
	}
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	return s.spawnArrow(w, x, y, z, vx, vy, vz, yaw, pitch, false,
		entity.ArrowBaseDamage, entity.PickupDisallowed, shooterID, ownerUUID,
		protocol.ItemStack{}, 0)
}

func (s *Server) SetDayTime(ticks int64) { s.world.SetClockTime(world.OverworldClock, ticks) }

func (s *Server) SetSpawning(on bool) { s.spawnDisabled.Store(!on) }

func (s *Server) SetMoveChecks(on bool) { s.moveChecksOff = !on }

func (s *Server) SetAllowFlight(on bool) { s.allowFlight.Store(on) }

func (s *Server) BlockLightAt(x, y, z int32) uint8 { return s.world.BlockLightAt(x, y, z) }

func (s *Server) BlockLightInDimension(dimension string, x, y, z int32) uint8 {
	return s.dimensionByName(dimension).w.BlockLightAt(x, y, z)
}

func (s *Server) SkyLightAt(x, y, z int32) uint8 { return s.world.SkyLightAt(x, y, z) }

func (s *Server) SpawnPass(seed int64) {
	s.spawnDisabled.Store(false)
	s.spawnRng.Seed(seed)
	s.parkPatrols()
	s.world.SetWorldAge(399)
	s.tickNaturalSpawning()
}

func (s *Server) NextSpawnRandom() int64 { return s.spawnRng.Int63() }

func (s *Server) SpawnCreaturePass(seed int64) {
	s.spawnDisabled.Store(false)
	s.spawnRng.Seed(seed)
	s.parkPatrols()
	s.world.SetWorldAge(400)
	s.tickNaturalSpawning()
}

func (s *Server) LootSequenceSeed(id string, seed int64) {
	s.randomSequences.Reset(id, seed, 0, true, true, true)
}

func (s *Server) DropSeed(seed int64) {
	s.dropMu.Lock()
	defer s.dropMu.Unlock()
	s.dropRng.SetSeed(seed)
}

func (s *Server) XpSeed(name string) int32 {
	c := s.playerClient(name)
	if c == nil {
		return 0
	}
	return c.xpSeed.Load()
}

func (s *Server) SetXpSeed(name string, seed int32) {
	if c := s.playerClient(name); c != nil {
		c.xpSeed.Store(seed)
	}
}

func (s *Server) CountBookshelves(x, y, z int32) int {
	return rules.CountBookshelves(s.world, x, y, z)
}

func (s *Server) SetExperienceLevels(name string, levels int32) {
	if c := s.playerClient(name); c != nil {
		c.player.UpdateVitals(func(v *player.Vitals) { rules.SetExperienceLevels(v, int(levels)) })
	}
}

func (s *Server) ExperienceLevels(name string) int32 {
	c := s.playerClient(name)
	if c == nil {
		return 0
	}
	return int32(c.player.Vitals().ExperienceLevel)
}

func (s *Server) SpawnStuckArrow(pickup string, x, y, z float64) int32 {
	return s.spawnStuckArrow(pickup, x, y, z, protocol.EntityTypeArrow)
}

func (s *Server) spawnStuckArrow(pickup string, x, y, z float64, entityType int32) int32 {
	var rule entity.ArrowPickup
	switch pickup {
	case "allowed":
		rule = entity.PickupAllowed
	case "creative":
		rule = entity.PickupCreativeOnly
	default:
		rule = entity.PickupDisallowed
	}
	identity := uuid.New()
	id := s.nextEntity()
	it := &arrowEntity{
		arrow: entity.NewArrow(id, x, y, z, 0, 0, 0,
			false, entity.ArrowBaseDamage, rule, 0, s.entitySeed(id)),
		uuid:       identity,
		w:          s.world,
		entityType: entityType,
	}
	it.arrow.InGround = true
	if name, props, ok := arrowLastBlock(s.world, it.arrow); ok {
		if state, found := registry.FindState(name, registry.ParseStateProps(props)); found {
			it.arrow.LastState = state
		}
	}
	s.registerArrow(it)
	return it.arrow.ID
}

func (s *Server) SpawnStuckTrident(x, y, z float64, loyalty, wear int32) int32 {
	id := int32(registry.ItemTrident)
	loyaltyEnch, _ := registry.EnchantmentID("minecraft:loyalty")
	stack := protocol.ItemStack{
		ItemID:       id,
		Count:        1,
		Damage:       wear,
		Enchantments: map[int32]int32{loyaltyEnch: loyalty},
	}
	identity := uuid.New()
	eid := s.nextEntity()
	it := &arrowEntity{
		arrow:      entity.NewTrident(eid, x, y, z, 0, 0, 0, entity.PickupAllowed, 0, stack, s.entitySeed(eid)),
		uuid:       identity,
		w:          s.world,
		entityType: protocol.EntityTypeTrident,
	}
	it.arrow.InGround = true
	it.arrow.Foil = tridentFoil(&stack)
	it.arrow.RestoreDealtDamage(true)
	if name, props, ok := arrowLastBlock(s.world, it.arrow); ok {
		if state, found := registry.FindState(name, registry.ParseStateProps(props)); found {
			it.arrow.LastState = state
		}
	}
	s.registerArrow(it)
	return it.arrow.ID
}

func (s *Server) ShootArrow(x, y, z, vx, vy, vz float64) int32 {
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	return s.spawnArrow(s.world, x, y, z, vx, vy, vz, yaw, pitch, false, entity.ArrowBaseDamage,
		entity.PickupDisallowed, 0, uuid.Nil, protocol.ItemStack{}, 0)
}

func (s *Server) ShootPiercingArrow(x, y, z, vx, vy, vz float64, level int32, crossbow bool) int32 {
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	it := newArrowEntity(s, s.world, x, y, z, vx, vy, vz, yaw, pitch, false, entity.ArrowBaseDamage,
		entity.PickupDisallowed, 0, uuid.Nil, protocol.ItemStack{}, 0)
	it.arrow.PierceLevel = level
	if crossbow {
		it.arrow.HitSound = crossbowHitSound
	}
	s.registerArrow(it)
	return it.arrow.ID
}

func (s *Server) ShootArrowFromWeapon(x, y, z, vx, vy, vz float64, weapon protocol.ItemStack) int32 {
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	return s.spawnArrow(s.world, x, y, z, vx, vy, vz, yaw, pitch, false, entity.ArrowBaseDamage,
		entity.PickupDisallowed, 0, uuid.Nil, weapon, 0)
}

func (s *Server) ShootPlayerArrow(name string, x, y, z, vx, vy, vz float64) int32 {
	c := s.playerClient(name)
	if c == nil {
		return 0
	}
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	return s.spawnArrow(c.theWorld(), x, y, z, vx, vy, vz, yaw, pitch, false, entity.ArrowBaseDamage,
		entity.PickupDisallowed, c.player.EntityID, c.player.UUID, protocol.ItemStack{}, 0)
}

func (s *Server) ShootMobArrow(ownerID int32, x, y, z, vx, vy, vz float64) int32 {
	s.mobsMu.Lock()
	var (
		w         *world.World
		ownerUUID uuid.UUID
	)
	for _, dim := range s.allDims() {
		for m, e := range dim.mobs.book {
			if m.ID == ownerID {
				w, ownerUUID = e.w, e.uuid
			}
		}
	}
	s.mobsMu.Unlock()
	if w == nil {
		return 0
	}
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	return s.spawnArrow(w, x, y, z, vx, vy, vz, yaw, pitch, false, entity.ArrowBaseDamage,
		entity.PickupDisallowed, ownerID, ownerUUID, protocol.ItemStack{}, 0)
}

func (s *Server) ShootTrident(x, y, z, vx, vy, vz float64) int32 {
	id := int32(registry.ItemTrident)
	yaw, pitch := entity.ArrowAngles(vx, vy, vz)
	return s.spawnTrident(s.world, x, y, z, vx, vy, vz, yaw, pitch,
		entity.PickupDisallowed, 0, uuid.Nil, protocol.ItemStack{ItemID: id, Count: 1})
}

func (s *Server) IgniteArrow(id int32, ticks int) {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.arrows {
		if it.arrow.ID == id {
			it.arrow.FireTicks = ticks
		}
	}
}

func (s *Server) ArrowAlive(id int32) bool {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.arrows {
		if it.arrow.ID == id && !it.arrow.Dead {
			return true
		}
	}
	return false
}

func (s *Server) SpawnOrb(x, y, z float64, value int) int32 {
	it := s.spawnOrb(s.world, x, y, z, 0, 0, 0, value)
	return it.orb.ID
}

func (s *Server) SpawnOrbMotion(x, y, z float64, value int, vx, vy, vz float64) int32 {
	it := s.spawnOrb(s.world, x, y, z, vx, vy, vz, value)
	return it.orb.ID
}

func (s *Server) SpawnTNT(x, y, z float64, fuse int) int32 {
	it := s.spawnTNT(s.world, x, y, z, fuse, 0, "", uuid.Nil, false)
	if it == nil {
		return 0
	}
	return it.tnt.ID
}

func (s *Server) SpawnBodiesForTest(players []entity.SpawnPlayer) []entity.SpawnBody {
	return s.spawnBodies(s.dimensionOfWorld(s.world), players)
}

func (s *Server) SpawnPlayerTNT(name string, x, y, z float64, fuse int) int32 {
	c := s.playerClient(name)
	if c == nil {
		return 0
	}
	it := s.spawnTNT(s.world, x, y, z, fuse, c.player.EntityID, c.player.Name, c.player.UUID, false)
	if it == nil {
		return 0
	}
	return it.tnt.ID
}

func (s *Server) SpawnFallingBlock(x, y, z int32, state uint16) int32 {
	it := s.spawnFallingBlock(s.world, world.FallingSpawn{X: x, Y: y, Z: z, State: state})
	if it == nil {
		return 0
	}
	return it.fb.ID
}

func (s *Server) SpawnBoat(x, y, z float64, kind string) int32 {
	it := s.spawnBoat(s.world, kind, x, y, z, 0, customName{})
	if it == nil {
		return 0
	}
	return it.boat.ID
}

func (s *Server) SpawnBoatInDimension(dimension string, x, y, z float64, kind string) int32 {
	it := s.spawnBoat(s.dimensionByName(dimension).w, kind, x, y, z, 0, customName{})
	if it == nil {
		return 0
	}
	return it.boat.ID
}

func (s *Server) BoatCount() int {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	n := 0
	for _, it := range s.boats {
		if !it.boat.Dead {
			n++
		}
	}
	return n
}

func (s *Server) BoatIDs() []int32 {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	ids := make([]int32, 0, len(s.boats))
	for _, it := range s.boats {
		if !it.boat.Dead {
			ids = append(ids, it.boat.ID)
		}
	}
	return ids
}

func (s *Server) TickBoats(n int) {
	defer s.manualTick()()
	for range n {
		s.tickBoats()
	}
}

func (s *Server) BoatState(id int32) (x, y, z, yaw float64, onGround, ok bool) {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id && !it.boat.Dead {
			return it.boat.X, it.boat.Y, it.boat.Z, float64(it.boat.Yaw), it.boat.OnGround, true
		}
	}
	return 0, 0, 0, 0, false, false
}

func (s *Server) BoatVelocity(id int32) (vx, vy, vz float64, ok bool) {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id && !it.boat.Dead {
			return it.boat.VX, it.boat.VY, it.boat.VZ, true
		}
	}
	return 0, 0, 0, false
}

func (s *Server) BoatRider(id int32) (string, bool) {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id && !it.boat.Dead {
			if c := it.driver(); c != nil {
				return c.player.Name, true
			}
			return "", false
		}
	}
	return "", false
}

func (s *Server) BoatPassengerIDs(id int32) []int32 {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id && !it.boat.Dead {
			return it.passengerIDs()
		}
	}
	return nil
}

func (s *Server) MountMobOnBoat(mobID, boatID int32) bool {
	var ent *mobEntity
	s.mobsMu.Lock()
	for mob, e := range s.herdOf(s.world).book {
		if mob.ID == mobID {
			ent = e
		}
	}
	s.mobsMu.Unlock()
	var boat *boatEntity
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.boat.ID == boatID && !it.boat.Dead {
			boat = it
		}
	}
	s.boatsMu.Unlock()
	return ent != nil && boat != nil && s.mountMobOnBoat(ent, boat)
}

func (s *Server) MountMobOnMinecart(mobID, cartID int32) bool {
	var ent *mobEntity
	s.mobsMu.Lock()
	for mob, e := range s.herdOf(s.world).book {
		if mob.ID == mobID {
			ent = e
		}
	}
	s.mobsMu.Unlock()
	var cart *minecartEntity
	s.minecartsMu.Lock()
	for _, it := range s.minecarts {
		if it.cart.ID == cartID && !it.cart.Dead {
			cart = it
		}
	}
	s.minecartsMu.Unlock()
	return ent != nil && cart != nil && s.mountMobOnMinecart(ent, cart, true)
}

func (s *Server) MinecartMobRidersInDimension(dimension string) [][]string {
	w := s.dimensionByName(dimension).w
	var aboard [][]*mobEntity
	s.minecartsMu.Lock()
	for _, it := range s.minecarts {
		if !it.cart.Dead && it.w == w {
			aboard = append(aboard, slices.Clone(it.mobs))
		}
	}
	s.minecartsMu.Unlock()
	return s.liveMobKinds(w, aboard)
}

func (s *Server) liveMobKinds(w *world.World, aboard [][]*mobEntity) [][]string {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	out := make([][]string, len(aboard))
	for i, mobs := range aboard {
		out[i] = []string{}
		for _, ent := range mobs {
			if ent.w == w && ent.mob.Alive() && !ent.mob.Discarded {
				out[i] = append(out[i], ent.mob.Type.Name())
			}
		}
	}
	return out
}

func (s *Server) BoatMobRidersInDimension(dimension string) [][]string {
	w := s.dimensionByName(dimension).w
	var aboard [][]*mobEntity
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.boat.Dead || it.w != w {
			continue
		}
		var mobs []*mobEntity
		for _, p := range it.passengers {
			if p.ent != nil {
				mobs = append(mobs, p.ent)
			}
		}
		aboard = append(aboard, mobs)
	}
	s.boatsMu.Unlock()
	return s.liveMobKinds(w, aboard)
}

func (s *Server) SpawnMinecart(x, y, z float64) int32 {
	it := s.spawnMinecart(s.world, entity.MinecartPlain, x, y, z)
	return it.cart.ID
}

func (s *Server) TickMinecarts(n int) {
	defer s.manualTick()()
	for range n {
		s.tickMinecartTracking()
		s.tickMinecarts()
	}
}

func (s *Server) MinecartState(id int32) (x, y, z, yaw float64, ok bool) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return it.cart.X, it.cart.Y, it.cart.Z, float64(it.cart.Yaw), true
		}
	}
	return 0, 0, 0, 0, false
}

func (s *Server) MinecartVelocityY(id int32) (vy float64, ok bool) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return it.cart.VY, true
		}
	}
	return 0, false
}

func (s *Server) MinecartVelocityZ(id int32) (vz float64, ok bool) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return it.cart.VZ, true
		}
	}
	return 0, false
}

func (s *Server) MinecartDimension(id int32) string {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return s.dimensionOfWorld(it.w).name
		}
	}
	return ""
}

func (s *Server) MinecartTags(id int32) []string {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return it.tags.Values()
		}
	}
	return nil
}

func (s *Server) MinecartKind(id int32) string {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return it.kind.Name()
		}
	}
	return ""
}

func (s *Server) MinecartCargoAt(id int32, slot int) protocol.ItemStack {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead && slot >= 0 && slot < len(it.cargo.slots) {
			return it.cargo.slots[slot]
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) StowMinecartCargo(id int32, slot int, stack protocol.ItemStack) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && slot >= 0 && slot < len(it.cargo.slots) {
			cartCargo{it: it}.Put(slot, stack)
			return
		}
	}
}

func (s *Server) MinecartSaveTag(id int32) (nbt.Compound, bool) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return minecartTag(it).Entries(), true
		}
	}
	return nil, false
}

func (s *Server) SeedMinecart(id int32, seed int64) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id {
			it.rng = rand.New(rand.NewSource(seed))
		}
	}
}

func (s *Server) MinecartFuse(id int32) (fuse int32, ok bool) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return it.tnt.Fuse, true
		}
	}
	return 0, false
}

func (s *Server) MinecartLit(id int32) (lit, ok bool) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead && it.cart.Furnace != nil {
			return it.cart.Furnace.Lit, true
		}
	}
	return false, false
}

func (s *Server) ObserveCartBlasts(fn func(radius float64)) { s.tntCartBlastSeam = fn }

func (s *Server) HurtMinecart(id int32, damage float64, ignites bool) bool {
	it := minecartTracker.byID(s, s.world, id)
	if it == nil {
		return false
	}
	return s.minecartHurtBy(it, s.world, damage, false, entity.TNTCartHit{Ignites: ignites})
}

func (s *Server) SetMinecartMotion(id int32, vx, vy, vz float64) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id {
			it.cart.VX, it.cart.VY, it.cart.VZ = vx, vy, vz
		}
	}
}

func (s *Server) SpawnMinecartOfKind(kind string, x, y, z float64) int32 {
	return s.spawnMinecart(s.world, kind, x, y, z).cart.ID
}

type TestMinecart struct {
	ID      int32
	UUID    string
	X, Y, Z float64
	Yaw     float32
}

func (s *Server) MinecartsInDimension(dimension string) []TestMinecart {
	w := s.dimensionByName(dimension).w
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	var out []TestMinecart
	for _, it := range s.minecarts {
		if it.cart.Dead || it.w != w {
			continue
		}
		out = append(out, TestMinecart{
			ID:   it.cart.ID,
			UUID: it.uuid.String(),
			X:    it.cart.X, Y: it.cart.Y, Z: it.cart.Z,
			Yaw: it.cart.Yaw,
		})
	}
	return out
}

func (s *Server) MinecartRider(id int32) (string, bool) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			if len(it.passengers) > 0 {
				return it.passengers[0].player.Name, true
			}
			return "", false
		}
	}
	return "", false
}

func (s *Server) MinecartPassengerIDs(id int32) []int32 {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for _, it := range s.minecarts {
		if it.cart.ID == id && !it.cart.Dead {
			return it.passengerIDs()
		}
	}
	return nil
}

func (s *Server) BoatLeashHolder(id int32) (holder int32, ok bool) {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id && !it.boat.Dead {
			return it.holder, true
		}
	}
	return 0, false
}

func (s *Server) BoatCargoAt(id int32, slot int) protocol.ItemStack {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id && !it.boat.Dead {
			if slot >= 0 && slot < len(it.cargo) {
				return it.cargo[slot]
			}
			return protocol.ItemStack{}
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) BoatSaveTag(id int32) (nbt.Compound, bool) {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id && !it.boat.Dead {
			return boatTag(it).Entries(), true
		}
	}
	return nil, false
}

func (s *Server) LoadedBoatTag(tag nbt.Compound) (nbt.Compound, bool) {
	it := boatOfTag(s, s.world, tag)
	if it == nil {
		return nil, false
	}
	return boatTag(it).Entries(), true
}

func (s *Server) StowBoatCargo(id int32, slot int, stack protocol.ItemStack) {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id && slot >= 0 && slot < len(it.cargo) {
			boatCargo{it: it}.Put(slot, stack)
			return
		}
	}
}

func (s *Server) DamageBoat(id int32, amount float64) {
	s.boatsMu.Lock()
	defer s.boatsMu.Unlock()
	for _, it := range s.boats {
		if it.boat.ID == id {
			it.boat.TakeDamage(amount, false)
			return
		}
	}
}

func (s *Server) MobUUID(id int32) (string, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob, ent := range s.herdOf(s.world).book {
		if mob.ID == id {
			return ent.uuid.String(), true
		}
	}
	return "", false
}

func (s *Server) ItemCount() int {
	s.itemsMu.Lock()
	defer s.itemsMu.Unlock()
	n := 0
	for _, it := range s.items {
		if !it.item.Dead {
			n++
		}
	}
	return n
}

func (s *Server) ArrowCount() int {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	n := 0
	for _, it := range s.arrows {
		if !it.arrow.Dead {
			n++
		}
	}
	return n
}

func (s *Server) OrbCount() int {
	s.orbsMu.Lock()
	defer s.orbsMu.Unlock()
	n := 0
	for _, it := range s.orbs {
		if !it.orb.Dead {
			n++
		}
	}
	return n
}

type TestOrb struct {
	X, Y, Z    float64
	VX, VY, VZ float64
	XP         int
}

func (s *Server) OrbsInWorld() []TestOrb {
	s.orbsMu.Lock()
	defer s.orbsMu.Unlock()
	var out []TestOrb
	for _, it := range s.orbs {
		if !it.orb.Dead {
			o := it.orb
			out = append(out, TestOrb{o.X, o.Y, o.Z, o.VX, o.VY, o.VZ, o.Value * o.Count})
		}
	}
	return out
}

func (s *Server) FallingCount() int {
	s.fallingMu.Lock()
	defer s.fallingMu.Unlock()
	n := 0
	for _, it := range s.fallings {
		if !it.fb.Dead {
			n++
		}
	}
	return n
}

func (s *Server) FallingBlockVelocity(id int32) (vx, vy, vz float64, ok bool) {
	s.fallingMu.Lock()
	defer s.fallingMu.Unlock()
	for _, it := range s.fallings {
		if it.fb.ID == id && !it.fb.Dead {
			return it.fb.VX, it.fb.VY, it.fb.VZ, true
		}
	}
	return 0, 0, 0, false
}

func (s *Server) FallingBlockVelocityY() (vy float64, ok bool) {
	s.fallingMu.Lock()
	defer s.fallingMu.Unlock()
	n := 0
	for _, it := range s.fallings {
		if !it.fb.Dead {
			vy = it.fb.VY
			n++
		}
	}
	return vy, n == 1
}

func (s *Server) PaintingCount() int {
	s.paintingsMu.Lock()
	defer s.paintingsMu.Unlock()
	return len(s.paintings)
}

func (s *Server) PaintingBox(id int32) (minX, minY, minZ, maxX, maxY, maxZ float64, ok bool) {
	s.paintingsMu.Lock()
	defer s.paintingsMu.Unlock()
	for _, p := range s.paintings {
		if p.id == id {
			return p.minX, p.minY, p.minZ, p.maxX, p.maxY, p.maxZ, true
		}
	}
	return 0, 0, 0, 0, 0, 0, false
}

func (s *Server) FrameCount() int {
	s.framesMu.Lock()
	defer s.framesMu.Unlock()
	return len(s.frames)
}

type TestTrackedBody struct {
	ID   int32
	UUID uuid.UUID
}

func (s *Server) CloudCount() int {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	return len(s.clouds)
}

func (s *Server) FireworkCount() int {
	s.fireworksMu.Lock()
	defer s.fireworksMu.Unlock()
	return len(s.fireworks)
}

func (s *Server) SpawnCloudEntity(x, y, z float64) TestTrackedBody {
	poison, _ := registry.PotionID("minecraft:poison")
	s.spawnCloud(s.world, x, y, z, nil, 0, protocol.PotionContents{Potion: poison}, rules.LingeringDurationScale, uuid.Nil)
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	if len(s.clouds) == 0 {
		return TestTrackedBody{}
	}
	it := s.clouds[len(s.clouds)-1]
	return TestTrackedBody{ID: it.cloud.ID, UUID: it.uuid}
}

func (s *Server) SpawnOwnerlessCloud(x, y, z float64, specs []protocol.PotionEffectSpec) TestTrackedBody {
	effects := make([]effect.Instance, 0, len(specs))
	for _, spec := range specs {
		effects = append(effects, effect.FromWireSpec(spec))
	}
	s.spawnCloud(s.world, x, y, z, effects, 0, protocol.PotionContents{}, rules.LingeringDurationScale, uuid.Nil)
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	it := s.clouds[len(s.clouds)-1]
	it.cloud.WaitTime = 0
	it.cloud.Restore(0, 3, -1e-3)
	return TestTrackedBody{ID: it.cloud.ID, UUID: it.uuid}
}

func (s *Server) SetCloudRadius(id uuid.UUID, radius float32) {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.clouds {
		if it.uuid == id {
			it.cloud.Restore(it.cloud.TickCount, radius, -1e-3)
		}
	}
}

func (s *Server) CloudState(id uuid.UUID) (age int, radius float32, ok bool) {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.clouds {
		if it.uuid == id {
			return it.cloud.TickCount, it.cloud.Radius(), true
		}
	}
	return 0, 0, false
}

func (s *Server) TuneCloud(id uuid.UUID, duration, wait, reapplication, durationOnUse int, radiusOnUse float32, particle nbt.Tag) {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.clouds {
		if it.uuid == id {
			c := it.cloud
			c.Duration, c.WaitTime, c.Reapplication = duration, wait, reapplication
			c.DurationOnUse, c.RadiusOnUse = durationOnUse, radiusOnUse
			it.customParticle = particle
		}
	}
}

func (s *Server) FireworkState(id uuid.UUID) (life, lifetime int, ok bool) {
	s.fireworksMu.Lock()
	defer s.fireworksMu.Unlock()
	for _, it := range s.fireworks {
		if it.uuid == id {
			return it.rocket.Life, it.rocket.Lifetime, true
		}
	}
	return 0, 0, false
}

func (s *Server) SpawnEyeEntity(x, y, z, vx, vy, vz float64) TestTrackedBody {
	stack := protocol.ItemStack{Count: 1}
	stack.ItemID = int32(registry.ItemEnderEye)
	e := entity.NewEyeOfEnder(s.nextEntity(), x, y, z)
	e.VX, e.VY, e.VZ = vx, vy, vz
	ent := &eyeEntity{eye: e, w: s.world, uuid: uuid.New(), stack: stack}
	eyeTracker.register(s, ent)
	return TestTrackedBody{ID: e.ID, UUID: ent.uuid}
}

func (s *Server) EyeCount() int {
	s.eyesMu.Lock()
	defer s.eyesMu.Unlock()
	return len(s.eyes)
}

func (s *Server) FireworkPosition(id uuid.UUID) (x float64, ok bool) {
	s.fireworksMu.Lock()
	defer s.fireworksMu.Unlock()
	for _, it := range s.fireworks {
		if it.uuid == id && !it.rocket.Dead {
			return it.rocket.X, true
		}
	}
	return 0, false
}

func (s *Server) BlastMotion(id uuid.UUID) (vx, vy, vz float64) {
	s.arrowsMu.Lock()
	for _, it := range s.clouds {
		if it.uuid == id {
			s.arrowsMu.Unlock()
			return it.vx, it.vy, it.vz
		}
	}
	s.arrowsMu.Unlock()
	s.eyesMu.Lock()
	defer s.eyesMu.Unlock()
	for _, it := range s.eyes {
		if it.uuid == id {
			return it.eye.VX, it.eye.VY, it.eye.VZ
		}
	}
	return 0, 0, 0
}

func (s *Server) NewestFangsMotion() (vx, vy, vz float64) {
	s.fangs.mu.Lock()
	defer s.fangs.mu.Unlock()
	it := s.fangs.list[len(s.fangs.list)-1]
	return it.vx, it.vy, it.vz
}

func (s *Server) SpawnFireworkEntity(x, y, z float64) TestTrackedBody {
	item := int32(registry.ItemFireworkRocket)
	it := s.spawnFirework(s.world, protocol.ItemStack{ItemID: item, Count: 1}, x, y, z, 0, uuid.Nil, 0)
	return TestTrackedBody{ID: it.rocket.ID, UUID: it.uuid}
}

func (s *Server) SpawnFireworkStackEntity(stack protocol.ItemStack, x, y, z float64) TestTrackedBody {
	it := s.spawnFirework(s.world, stack, x, y, z, 0, uuid.Nil, 0)
	return TestTrackedBody{ID: it.rocket.ID, UUID: it.uuid}
}

func (s *Server) SpawnFireworkAtAngle(x, y, z, vx, vy, vz float64, lifetime int) TestTrackedBody {
	item := int32(registry.ItemFireworkRocket)
	return s.SpawnFireworkStackAtAngle(protocol.ItemStack{ItemID: item, Count: 1}, x, y, z, vx, vy, vz, lifetime)
}

func (s *Server) SpawnFireworkStackAtAngle(stack protocol.ItemStack, x, y, z, vx, vy, vz float64, lifetime int) TestTrackedBody {
	it := s.newFirework(s.world, stack, x, y, z, 0, uuid.Nil, 0)
	it.rocket.VX, it.rocket.VY, it.rocket.VZ = vx, vy, vz
	it.rocket.Restore(0, lifetime, true, true)
	fireworkTracker.register(s, it)
	return TestTrackedBody{ID: it.rocket.ID, UUID: it.uuid}
}

func (s *Server) SpawnBobberEntity(x, y, z float64) TestTrackedBody {
	id := s.nextEntity()
	hook := entity.NewBobber(id, x, y, z, 0, 0, 0, s.entitySeed(id), 0, 0)
	it := newBobberEntity(hook, s.world, uuid.Nil)
	bobberTracker.register(s, it)
	return TestTrackedBody{ID: hook.ID, UUID: it.uuid}
}

func (s *Server) ServerOnlyBodiesInDimension(kind, dimension string) []TestTrackedBody {
	w := s.dimensionByName(dimension).w
	var out []TestTrackedBody
	switch kind {
	case "painting":
		s.paintingsMu.Lock()
		for _, p := range s.paintings {
			if p.w == w {
				out = append(out, TestTrackedBody{ID: p.id, UUID: p.uuid})
			}
		}
		s.paintingsMu.Unlock()
	case "frame":
		s.framesMu.Lock()
		for _, f := range s.frames {
			if f.w == w {
				out = append(out, TestTrackedBody{ID: f.id, UUID: f.uuid})
			}
		}
		s.framesMu.Unlock()
	case "knot":
		s.knotsMu.Lock()
		for _, k := range s.knots {
			if k.w == w {
				out = append(out, TestTrackedBody{ID: k.id, UUID: k.uuid})
			}
		}
		s.knotsMu.Unlock()
	case "cloud":
		s.arrowsMu.Lock()
		for _, it := range s.clouds {
			if it.w == w && !it.cloud.Dead {
				out = append(out, TestTrackedBody{ID: it.cloud.ID, UUID: it.uuid})
			}
		}
		s.arrowsMu.Unlock()
	case "firework":
		s.fireworksMu.Lock()
		for _, it := range s.fireworks {
			if it.w == w && !it.rocket.Dead {
				out = append(out, TestTrackedBody{ID: it.rocket.ID, UUID: it.uuid})
			}
		}
		s.fireworksMu.Unlock()
	case "bobber":
		s.bobbersMu.Lock()
		for _, it := range s.bobbers {
			if it.w == w && !it.hook.Dead {
				out = append(out, TestTrackedBody{ID: it.hook.ID, UUID: it.uuid})
			}
		}
		s.bobbersMu.Unlock()
	}
	return out
}

func (s *Server) SpawnKnotEntity(x, y, z int32) TestTrackedBody {
	k, _, _ := s.tieKnot(s.world, x, y, z)
	return TestTrackedBody{ID: k.id, UUID: k.uuid}
}

func (s *Server) SpawnPaintingEntity(x, y, z, variant int32) TestTrackedBody {
	painting, _ := paintingCandidate(variant)
	p := newPainting(s.nextEntity(), uuid.New(), s.world, x, y, z, 3, variant, painting.Width, painting.Height)
	paintingTracker.register(s, p)
	return TestTrackedBody{ID: p.id, UUID: p.uuid}
}

func (s *Server) SpawnFrameEntity(x, y, z int32) TestTrackedBody {
	f := newFrame(s.nextEntity(), uuid.New(), s.world, x, y, z, 3, false)
	frameTracker.register(s, f)
	return TestTrackedBody{ID: f.id, UUID: f.uuid}
}

func (s *Server) SpawnGlowFrameEntity(x, y, z int32) TestTrackedBody {
	f := newFrame(s.nextEntity(), uuid.New(), s.world, x, y, z, 3, true)
	frameTracker.register(s, f)
	return TestTrackedBody{ID: f.id, UUID: f.uuid}
}

func (s *Server) ArmorStandCount() int {
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	return len(s.armorStands)
}

func (s *Server) TickArmorStands(n int) {
	defer s.manualTick()()
	for range n {
		s.tickArmorStands()
	}
}

func (s *Server) SpawnArmorStand(x, y, z float64) int32 {
	ent, err := s.summonArmorStand(s.world, x, y, z, nil, plugin.SpawnCommand)
	if err != nil {
		panic(err)
	}
	return ent.stand.ID
}

func (s *Server) ArmorStandVelocity(id int32) (vx, vy, vz float64, ok bool) {
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	for _, ent := range s.armorStands {
		if ent.stand.ID == id && !ent.stand.Dead {
			return ent.stand.VX, ent.stand.VY, ent.stand.VZ, true
		}
	}
	return 0, 0, 0, false
}

type TestArmorStand struct {
	ID      int32
	UUID    string
	X, Y, Z float64
	VY      float64
	Yaw     float32
	Health  float64
}

func (s *Server) ArmorStandsInDimension(dimension string) []TestArmorStand {
	w := s.dimensionByName(dimension).w
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	var out []TestArmorStand
	for _, ent := range s.armorStands {
		if ent.stand.Dead || ent.w != w {
			continue
		}
		out = append(out, TestArmorStand{
			ID:   ent.stand.ID,
			UUID: ent.uuid.String(),
			X:    ent.stand.X, Y: ent.stand.Y, Z: ent.stand.Z,
			VY:  ent.stand.VY,
			Yaw: ent.stand.Yaw, Health: ent.stand.Health,
		})
	}
	return out
}

func (s *Server) MobFallDistance(id int32) (float64, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob.FallDistance, true
		}
	}
	return 0, false
}

func (s *Server) MobPos(id int32) (x, y, z float64, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob.X, mob.Y, mob.Z, true
		}
	}
	return 0, 0, 0, false
}

func (s *Server) MobVelocity(id int32) (vx, vy, vz float64, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob.VX, mob.VY, mob.VZ, true
		}
	}
	return 0, 0, 0, false
}

func (s *Server) MobPace(id int32) float64 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob.Pace()
		}
	}
	return 0
}

func (s *Server) MobOnGround(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob.OnGround
		}
	}
	return false
}

func (s *Server) MobHealth(id int32) (float64, bool) {
	return s.MobHealthInDimension(world.DimensionName, id)
}

func (s *Server) OfferGold(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.AdmireGold(protocol.ItemStack{ItemID: int32(registry.ItemGoldIngot), Count: 1})
		}
	}
	return false
}

func (s *Server) SavedDragonFight() nbt.Compound {
	return s.SavedDragonFightInDimension(world.EndName)
}

func (s *Server) SavedDragonFightInDimension(dimension string) nbt.Compound {
	dim := s.dimensionByName(dimension)
	s.saveDragonFight(dim)
	return dim.w.ReadDragonFight()
}

func (s *Server) DragonArenaSettled() bool {
	for _, dim := range s.allDims() {
		f := dim.dragonFight
		if f == nil {
			continue
		}
		f.mu.Lock()
		for _, a := range f.loading {
			if len(a.ch) == 0 {
				f.mu.Unlock()
				return false
			}
		}
		f.mu.Unlock()
	}
	return true
}

func (s *Server) MobHealthInDimension(dimension string, id int32) (float64, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.dimensionByName(dimension).w).book {
		if mob.ID == id {
			return mob.Health, true
		}
	}
	return 0, false
}

func (s *Server) BindCreaking(id int32, x, y, z int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob, ent := range s.herdOf(s.world).book {
		if mob.ID != id {
			continue
		}
		mob.CreakingBind(x, y, z)
		if be := creakingHeartAt(s.world, x, y, z); be != nil {
			be.UseLive(func(b *world.BlockEntity) { b.Creaking = ent.uuid })
		}
	}
}

type TestFish struct {
	FromBucket      bool
	SalmonSize      int
	TropicalVariant int32
	PuffState       int
	Follower        bool
	SchoolSize      int
}

func (s *Server) MobFishState(id int32) (TestFish, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return TestFish{mob.FromBucket, mob.SalmonSize, mob.TropicalVariant, mob.Puffer.State, mob.Following(), mob.Fish.SchoolSize}, true
		}
	}
	return TestFish{}, false
}

func (s *Server) SetMobHealth(id int32, health float64) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			mob.SetMetadataHealth(health)
			return true
		}
	}
	return false
}

func (s *Server) MobEffectOf(id int32, name string) (duration, amplifier int32, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID != id {
			continue
		}
		for _, in := range mob.AllEffects() {
			if registry.MobEffectName(in.ID) == name {
				return in.Duration, in.Amplifier, true
			}
		}
	}
	return 0, 0, false
}

func (s *Server) MobLeashHolder(id int32) (holder int32, ok bool) {
	return s.MobLeashHolderInDimension(world.DimensionName, id)
}

func (s *Server) MobLeashHolderInDimension(dimension string, id int32) (holder int32, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.dimensionByName(dimension).mobs.book {
		if mob.ID == id {
			return mob.LeashHolderID, true
		}
	}
	return 0, false
}

func (s *Server) OrbPos(id int32) (x, y, z float64, ok bool) {
	s.orbsMu.Lock()
	defer s.orbsMu.Unlock()
	for _, it := range s.orbs {
		if it.orb.ID == id && !it.orb.Dead {
			return it.orb.X, it.orb.Y, it.orb.Z, true
		}
	}
	return 0, 0, 0, false
}

type TestItem struct {
	ID          int32
	UUID        string
	X, Y, Z     float64
	VX, VY, VZ  float64
	Item        string
	Stack       protocol.ItemStack
	Count       int32
	PickupDelay int
	Age         int
	Health      int
	Owner       string
}

func (s *Server) SpawnItemEntity(x, y, z float64, item string, count int) int32 {
	return s.SpawnItemEntityDelay(x, y, z, item, count, entity.BreakPickupDelay)
}

func (s *Server) SpawnItemEntityDelay(x, y, z float64, item string, count, pickupDelay int) int32 {
	id, ok := registry.ItemID(item)
	if !ok {
		return 0
	}
	it := s.spawnItem(s.world, protocol.ItemStack{ItemID: id, Count: int32(count)},
		x, y-entity.ItemHalfSize, z, 0, 0, 0, pickupDelay)
	return it.item.ID
}

func (s *Server) SpawnItemThrownBy(thrower string, x, y, z float64, item string, count, pickupDelay int) int32 {
	id, ok := registry.ItemID(item)
	c := s.playerClient(thrower)
	if !ok || c == nil {
		return 0
	}
	it := s.newItemEntity(s.world, protocol.ItemStack{ItemID: id, Count: int32(count)},
		x, y-entity.ItemHalfSize, z, 0, 0, 0, pickupDelay)
	it.thrower = c.player.UUID
	s.registerFreshItem(it)
	return it.item.ID
}

func (s *Server) SpawnItemStack(x, y, z float64, stack protocol.ItemStack) int32 {
	return s.spawnItem(s.world, stack, x, y-entity.ItemHalfSize, z, 0, 0, 0, 0).item.ID
}

func (s *Server) DiscardItem(id int32) {
	s.itemsMu.Lock()
	defer s.itemsMu.Unlock()
	for _, it := range s.items {
		if it.item.ID == id {
			it.item.Dead = true
			s.itemHasDead = true
		}
	}
}

func (s *Server) SpawnOminousBannerStack(count int, x, y, z float64) int32 {
	b := ominousBanner()
	b.Count = int32(count)
	return s.spawnItem(s.world, b, x, y-entity.ItemHalfSize, z, 0, 0, 0, 0).item.ID
}

func (s *Server) OminousBanner() protocol.ItemStack { return ominousBanner() }

func (s *Server) SetItemAge(id int32, age int) {
	s.itemsMu.Lock()
	defer s.itemsMu.Unlock()
	for _, it := range s.items {
		if it.item.ID == id {
			it.item.Age = age
		}
	}
}

func (s *Server) ArrowFire(id int32) int {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.arrows {
		if it.arrow.ID == id {
			return it.arrow.FireTicks
		}
	}
	return -1
}

func (s *Server) SpawnItemEntityMotion(x, y, z float64, item string, count int, vx, vy, vz float64) int32 {
	id, ok := registry.ItemID(item)
	if !ok {
		return 0
	}
	it := s.spawnItem(s.world, protocol.ItemStack{ItemID: id, Count: int32(count)},
		x, y-entity.ItemHalfSize, z, vx, vy, vz, entity.BreakPickupDelay)
	return it.item.ID
}

func (s *Server) ItemsInDimension(dimension string) []TestItem {
	w := s.dimensionByName(dimension).w
	s.itemsMu.Lock()
	defer s.itemsMu.Unlock()
	var items []TestItem
	for _, it := range s.items {
		if it.item.Dead || it.w != w {
			continue
		}
		name, _ := registry.ItemName(it.item.Stack.ItemID)
		owner := ""
		if it.item.Target != nil {
			owner = it.item.Target.String()
		}
		items = append(items, TestItem{
			ID:   it.item.ID,
			UUID: it.uuid.String(),
			X:    it.item.X, Y: it.item.Y, Z: it.item.Z,
			VX: it.item.VX, VY: it.item.VY, VZ: it.item.VZ,
			Item:        name,
			Stack:       it.item.Stack,
			Count:       it.item.Stack.Count,
			PickupDelay: it.item.PickupDelay,
			Age:         it.item.Age,
			Health:      it.item.Health,
			Owner:       owner,
		})
	}
	return items
}

type TestTNT struct {
	ID      int32
	OwnerID int32
	X, Y, Z float64
	VY      float64
	Fuse    int
}

func (s *Server) TNTsInDimension(dimension string) []TestTNT {
	w := s.dimensionByName(dimension).w
	s.tntMu.Lock()
	defer s.tntMu.Unlock()
	var tnts []TestTNT
	for _, it := range s.tnts {
		if it.tnt.Dead || it.w != w {
			continue
		}
		tnts = append(tnts, TestTNT{
			ID:      it.tnt.ID,
			OwnerID: it.tnt.OwnerID,
			X:       it.tnt.X, Y: it.tnt.Y, Z: it.tnt.Z,
			VY:   it.tnt.VY,
			Fuse: it.tnt.Fuse,
		})
	}
	return tnts
}

func (s *Server) MobsInDimension(dimension string) []TestMob {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	var mobs []TestMob
	h := s.dimensionByName(dimension).mobs
	for _, m := range h.herd {
		mob := TestMob{Kind: m.Type.Name(), X: m.X, Y: m.Y, Z: m.Z, ID: m.ID, Variant: m.Variant, Baby: m.IsBaby(), Yaw: m.Yaw}
		if m.Vehicle != nil {
			mob.Vehicle = m.Vehicle.ID
		}
		if ent := h.book[m]; ent != nil {
			mob.UUID = ent.uuid.String()
		}
		mobs = append(mobs, mob)
	}
	return mobs
}

func (s *Server) SelectedEntities(entityType string) []command.Entity {
	var selected []command.Entity
	for _, e := range (worldScope{srv: s}).Entities(command.EntityQuery{}) {
		if e.EntityType() == entityType {
			selected = append(selected, e)
		}
	}
	return selected
}

func (s *Server) CartBoardBetween(between func()) {
	s.minecartBoardSeam = between
}

func (s *Server) CorpseExpiryBetween(between func()) {
	s.mu.Lock()
	s.corpseExpirySeam = between
	s.mu.Unlock()
}

func (s *Server) PlayerJoinBodiesBetween(between func()) {
	s.mu.Lock()
	s.playerJoinBodiesSeam = between
	s.mu.Unlock()
}

func (s *Server) BlockEntityTickBetween(between func(*world.BlockEntity)) {
	s.blockEntityTickSeam = between
}

func (s *Server) HoldChunkTakes(between func()) {
	s.chunkTakeSeam.Store(&between)
}

func (s *Server) WatchChunkStops(watch func()) {
	s.chunkStopSeam = watch
}

func (s *Server) ChunkSendersStarted() int { return int(s.chunkSenders.Load()) }

func (s *Server) HoldChunkSenders() (release func()) {
	held := make(chan struct{})
	s.chunkSenderHold.Store(&held)
	var once sync.Once
	return func() {
		once.Do(func() {
			s.chunkSenderHold.Store(nil)
			close(held)
		})
	}
}

func (s *Server) PlayerClientLoaded(name string) bool {
	c := s.playerClient(name)
	return c != nil && c.clientLoaded()
}

func (s *Server) HoldFirstChunk() (release func()) {
	held := make(chan struct{})
	s.chunkBatchSeam = func() { <-held }
	var once sync.Once
	return func() { once.Do(func() { close(held) }) }
}

func (s *Server) LeaveWaitBetween(between func()) {
	s.leaveWaitSeam = between
}

func (s *Server) Gone(name string) <-chan struct{} {
	if c := s.playerClient(name); c != nil {
		return c.gone
	}
	return nil
}

func (s *Server) SetDropUntouchedChunks(drop bool) {
	for _, dim := range s.allDims() {
		dim.w.SetDropUntouchedChunks(drop)
	}
}

func (s *Server) SetLevelSeed(seed int64) {
	s.levelRng = newDice(seed)
}

func (s *Server) SetPhysicsSeed(seed int64) {
	for _, dim := range s.allDims() {
		dim.physics.SetSeed(seed)
	}
}

func (s *Server) TickProjectiles() {
	s.tickArrows()
	s.tickFireworks()
}

func (s *Server) TickEntities(n int) {
	defer s.manualTick()()
	for range n {
		s.tickItems()
		s.tickArrows()
		s.tickThrowables()
		s.tickBobbers()
		s.tickEyes()
		s.tickOrbs()
		s.tickTNT()
	}
}

func (s *Server) TickRedstoneTouch(n int) {
	defer s.manualTick()()
	for range n {
		s.tickRedstoneTouch()
	}
}

func (s *Server) TransferDripstoneFluid(dimension string, x, y, z int32, roll float32) {
	dim := s.dimensionByName(dimension)
	base, _ := s.world.Time()
	changes := dim.physics.TransferDripstoneFluid(base, x, y, z, roll)
	for _, e := range dim.physics.TakeRandomEffects() {
		s.tellEffect(dim.w, e)
	}
	s.physicsResults(dim, changes, nil, nil, nil)
}

func (s *Server) TickPhysics(n int) {
	defer s.manualTick()()
	for i := 1; i <= n; i++ {
		s.world.TickTime()
		base, _ := s.world.Time()
		gate := s.newEntityGate()
		for _, dim := range s.allDims() {
			if dim.w.AnyChunkForced() {
				dim.physics.SetTickFilter(gate.blockFilter(dim), true)
			}
			changes, falls, primes, effects := dim.physics.Tick(base)
			for _, e := range effects {
				s.tellEffect(dim.w, e)
			}
			s.physicsResults(dim, changes, falls, primes, effects)
			for _, d := range dim.physics.TakeDispenses() {
				s.runDispense(dim.w, d)
			}
			for _, t := range dim.physics.TakeStructureTriggers() {
				s.runStructureTrigger(dim.w, t)
			}
		}
	}
}

func (s *Server) DriveTicksHere() {
	if s.plugins != nil {
		s.plugins.BindTick()
	}
}

func (s *Server) Dispense(x, y, z int32, face int32) {
	s.runDispense(s.dimensionByName(world.DimensionName).w,
		world.Dispense{X: x, Y: y, Z: z, Dir: int(face)})
}

func (s *Server) DispenseInDimension(dimension string, x, y, z int32, face int32) {
	s.runDispense(s.dimensionByName(dimension).w,
		world.Dispense{X: x, Y: y, Z: z, Dir: int(face)})
}

func (s *Server) SetPearlCarryHook(f func()) { s.carryPearlHook = f }

func (s *Server) SetWearSeed(seed int64) {
	for _, c := range s.playerClients() {
		c.ownMu.Lock()
		c.ownRng = newDice(seed)
		c.ownMu.Unlock()
	}
}

func (s *Server) SetEnvironmentSeed(seed int64) {
	s.envRng.Seed(seed)
}

func (s *Server) SetSoundSeed(seed int64) {
	s.soundRng.Seed(seed)
}

func (s *Server) BowTicks(name string) int32 {
	c := s.playerClient(name)
	if c == nil {
		return 0
	}
	c.bowMu.Lock()
	defer c.bowMu.Unlock()
	return c.bow.ticks
}

func (s *Server) TicksRun() uint64 { return s.ticksRun.Load() }

func (s *Server) AdvanceTicksRun(n uint64) { s.ticksRun.Add(n) }

func (s *Server) SetEndGatewayExit(x, y, z, ex, ey, ez int32, exact bool) {
	tag := nbt.Compound{"exit_portal": nbt.IntArray{ex, ey, ez}}
	if exact {
		tag["ExactTeleport"] = nbt.Byte(1)
	}
	s.world.SetBlockEntityTag(x, y, z, "minecraft:end_gateway", tag)
}

func (s *Server) EndGatewayExitInDimension(dimension string, x, y, z int32) (ex, ey, ez int32, ok bool) {
	tag, _ := s.dimensionByName(dimension).w.BlockEntityTag(x, y, z)
	ex, ey, ez, _, ok = rules.EndGatewayExit(tag)
	return ex, ey, ez, ok
}

func (s *Server) SetEndGatewayAge(x, y, z int32, age int64) {
	tag, _ := s.world.BlockEntityTag(x, y, z)
	tag = maps.Clone(tag)
	if tag == nil {
		tag = nbt.Compound{}
	}
	tag["Age"] = nbt.Long(age)
	s.world.SetBlockEntityTag(x, y, z, "minecraft:end_gateway", tag)
}

func (s *Server) TickPortals() {
	defer s.manualTick()()
	s.tickPortals()
}

func (s *Server) AttackTicks(name string) int32 {
	if c := s.playerClient(name); c != nil {
		return c.attackStrengthTicks.Load()
	}
	return -1
}

func (s *Server) ThrowThrown(kind entity.ThrownKind, x, y, z float64, yaw, pitch float32, ownerID int32, seed int64) int32 {
	return s.ThrowThrownInDimension(world.DimensionName, kind, x, y, z, yaw, pitch, ownerID, seed)
}

func (s *Server) ThrowThrownInDimension(dimension string, kind entity.ThrownKind, x, y, z float64, yaw, pitch float32, ownerID int32, seed int64) int32 {
	item := "minecraft:snowball"
	if kind == entity.ThrownEgg {
		item = "minecraft:egg"
	}
	if kind == entity.ThrownEnderPearl {
		item = "minecraft:ender_pearl"
	}
	if kind == entity.ThrownExperienceBottle {
		item = "minecraft:experience_bottle"
	}
	if kind.IsPotion() {
		item = "minecraft:splash_potion"
	}
	if kind == entity.ThrownLingeringPotion {
		item = "minecraft:lingering_potion"
	}
	id, _ := registry.ItemID(item)
	return s.spawnThrown(kind, s.dimensionByName(dimension).w, x, y, z, yaw, pitch, 0, 0, 0, ownerID, uuid.Nil, seed,
		protocol.ItemStack{ItemID: id, Count: 1})
}

func (s *Server) ThrowStack(kind entity.ThrownKind, x, y, z float64, yaw, pitch float32, ownerID int32, seed int64, stack protocol.ItemStack) int32 {
	return s.spawnThrown(kind, s.allDims()[0].w, x, y, z, yaw, pitch, 0, 0, 0, ownerID, uuid.Nil, seed, stack)
}

func (s *Server) ThrowMobPotion(potion string, x, y, z float64, ownerID int32) {
	s.spawnMobPotion(mobPotionThrow{
		w: s.allDims()[0].w, thrower: ownerID, potion: potion,
		x: x, y: y, z: z, vy: -0.3,
	})
}

func (s *Server) ThrowEnderPearlInDimension(dimension string, x, y, z float64, yaw, pitch float32, ownerID int32, owner uuid.UUID, seed int64) int32 {
	item := int32(registry.ItemEnderPearl)
	return s.spawnThrown(entity.ThrownEnderPearl, s.dimensionByName(dimension).w,
		x, y, z, yaw, pitch, 0, 0, 0, ownerID, owner, seed,
		protocol.ItemStack{ItemID: item, Count: 1})
}

func (s *Server) ThrowEnderPearlOf(name string, x, y, z float64, yaw, pitch float32, seed int64) int32 {
	c := s.playerClient(name)
	if c == nil {
		return 0
	}
	item := int32(registry.ItemEnderPearl)
	return s.spawnThrown(entity.ThrownEnderPearl, s.allDims()[0].w, x, y, z, yaw, pitch, 0, 0, 0,
		c.player.EntityID, c.player.UUID, seed, protocol.ItemStack{ItemID: item, Count: 1})
}

func (s *Server) ThrowPotion(kind entity.ThrownKind, potion int32, x, y, z float64, yaw, pitch float32, ownerID int32, seed int64) int32 {
	item := "minecraft:splash_potion"
	if kind == entity.ThrownLingeringPotion {
		item = "minecraft:lingering_potion"
	}
	id, _ := registry.ItemID(item)
	var value protocol.Buffer
	value.PutBool(true)
	value.PutVarInt(potion)
	value.PutBool(false)
	value.PutVarInt(0)
	value.PutBool(false)
	return s.spawnThrown(kind, s.allDims()[0].w, x, y, z, yaw, pitch, 0, 0, 0, ownerID, uuid.Nil, seed,
		protocol.ItemStack{ItemID: id, Count: 1, Raw: []protocol.RawComponent{
			{Type: protocol.DataComponentPotionContents, Data: value.Bytes()},
		}})
}

func (s *Server) SpawnPointOf(name string) (world.SpawnPos, bool, bool) {
	c := s.playerClient(name)
	if c == nil {
		return world.SpawnPos{}, false, false
	}
	own := c.spawnPoint.Load()
	if own == nil {
		return world.SpawnPos{}, false, false
	}
	return own.pos, own.forced, true
}

func (s *Server) WorldSpawn() world.SpawnPos { return s.world.Spawn() }

func (s *Server) SetWorldSpawn(pos world.SpawnPos) {
	s.world.SetSpawnIn(pos, s.world.SpawnDimension())
}

func (s *Server) TickRandomTicks(n int, only ...world.ChunkPos) {
	defer s.manualTick()()
	base, _ := s.world.Time()
	type pass struct {
		dim    *dimension
		chunks []world.ChunkPos
	}
	var passes []pass
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	for _, dim := range s.allDims() {
		var chunks []world.ChunkPos
		for _, pos := range dim.w.LoadedChunkPositions() {
			if len(only) != 0 && !slices.Contains(only, pos) {
				continue
			}
			for _, p := range spawnPlayersOf(clients, dim.w) {
				if p.Spectator {
					continue
				}
				dx, dz := pos.X-world.ChunkOf(p.X), pos.Z-world.ChunkOf(p.Z)
				if max(dx, -dx) <= randomTickTestReach && max(dz, -dz) <= randomTickTestReach {
					chunks = append(chunks, pos)
					break
				}
			}
		}
		passes = append(passes, pass{dim, chunks})
	}
	for i := 1; i <= n; i++ {
		for _, ps := range passes {
			s.randomTickChunks(ps.dim, base+int64(i), ps.chunks)
		}
	}
}

const randomTickTestReach = 1

func (s *Server) SetWorldAge(age int64) { s.world.SetWorldAge(age) }

func (s *Server) BlockNameAt(x, y, z int32) string {
	name, _, ok := registry.BlockStateName(s.world.BlockAt(x, y, z))
	if !ok {
		return ""
	}
	return name
}

func (s *Server) SetMobBaby(id int32, baby bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetBaby(baby)
		}
	}
}

func (s *Server) SetMobSoundVariant(id int32, variant string) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.SoundVariant = variant
				return true
			}
		}
	}
	return false
}

func (s *Server) SetMobVariant(id int32, variant string) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.Variant = variant
				return true
			}
		}
	}
	return false
}

func (s *Server) SetMobSilent(id int32, silent bool) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.Silent = silent
				return true
			}
		}
	}
	return false
}

func (s *Server) SetMobSize(id int32, size int) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.SetSize(size, true)
				return true
			}
		}
	}
	return false
}

func (s *Server) SetMobNoAI(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.SetMetadataNoAI(true)
				return true
			}
		}
	}
	return false
}

func (s *Server) SetMobOwner(id int32, owner uuid.UUID) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.SetMetadataTamableTame(true)
				m.SetMetadataTamableOwner(owner)
				m.Tamable.OrderedToSit = false
				m.SetMetadataTamableSittingPose(false)
				return true
			}
		}
	}
	return false
}

func (s *Server) SetMobTrusting(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.SetMetadataTrusting(true)
				return true
			}
		}
	}
	return false
}

func (s *Server) SetMobInvulnerable(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.Invulnerable = true
				return true
			}
		}
	}
	return false
}

func (s *Server) MobBoxBlocked(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range dim.mobs.book {
			if m.ID == id {
				return m.BoxBlocked(dim.w)
			}
		}
	}
	return false
}

func (s *Server) MobIsBaby(id int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.IsBaby()
		}
	}
	return false
}

func (s *Server) SetMobReinforcementBase(id int32, v float64) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetReinforcementBase(v)
		}
	}
}

func (s *Server) MakeMobLeader(id int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			t := m.Zombie.ZombieTraits
			t.LeaderBonus, t.LeaderHealth = 0.6, 3
			m.SetTraits(t)
			m.SetMetadataHealth(m.MaxHealth)
			m.CanBreakDoors = true
		}
	}
}

func (s *Server) SetMobKnockbackResistance(id int32, v float64) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetKnockbackResistance(v)
		}
	}
}

func (s *Server) SetMobAir(id int32, air int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetMetadataAirSupply(air)
		}
	}
}

func (s *Server) MobFireTicks(id int32) int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.FireTicks
		}
	}
	return 0
}

func (s *Server) SetMobFire(id int32, ticks int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetMetadataFireTicks(ticks)
		}
	}
}

func (s *Server) MobFire(id int32) int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.FireTicks
		}
	}
	return 0
}

func (s *Server) MobHurtTime(id int32) int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return int(m.HurtTime)
		}
	}
	return 0
}

func (s *Server) MobHeadItem(id int32) int32 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.Worn[3].ItemID
		}
	}
	return 0
}

func (s *Server) MobHeadStack(id int32) protocol.ItemStack {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.Worn[3]
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) SetMobWorn(id int32, slot int, stack protocol.ItemStack) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetEquipment(protocol.EquipFeet+slot, stack)
		}
	}
}

func (s *Server) SetInventoryAt(x, y, z int32, slot int, stack protocol.ItemStack) bool {
	be := s.world.BlockEntity(x, y, z)
	if be == nil {
		return false
	}
	var ok bool
	be.Use(func(b *world.BlockEntity) {
		if slot >= 0 && slot < b.Len() {
			b.Put(slot, stack)
			ok = true
		}
	})
	return ok
}

func (s *Server) SetInventoryInDimension(dimension string, x, y, z int32, slot int, stack protocol.ItemStack) bool {
	return s.SetInventoryAtInDimension(dimension, x, y, z, slot, stack)
}

func (s *Server) SetInventoryAtInDimension(dimension string, x, y, z int32, slot int, stack protocol.ItemStack) bool {
	be := s.dimensionByName(dimension).w.BlockEntity(x, y, z)
	if be == nil {
		return false
	}
	var ok bool
	be.Use(func(b *world.BlockEntity) {
		if slot >= 0 && slot < b.Len() {
			b.Put(slot, stack)
			ok = true
		}
	})
	return ok
}

func (s *Server) PlaceContainer(x, y, z int32, name string) bool {
	state, ok := registry.FindState(name, nil)
	if !ok {
		return false
	}
	kind, ok := containerEntityKindOf(registry.BlockOf(state))
	if !ok {
		return false
	}
	s.world.SetBlock(x, y, z, state)
	return s.world.EnsureBlockEntity(x, y, z, kind) != nil
}

func (s *Server) PlaceContainerInDimension(dimension string, x, y, z int32, name string) bool {
	w := s.dimensionByName(dimension).w
	state, ok := registry.FindState(name, nil)
	if !ok {
		return false
	}
	kind, ok := containerEntityKindOf(registry.BlockOf(state))
	if !ok {
		return false
	}
	w.SetBlock(x, y, z, state)
	return w.EnsureBlockEntity(x, y, z, kind) != nil
}

func (s *Server) BlastAt(x, y, z, radius float64) {
	s.runExplosion(blast{
		w: s.world,
		x: x, y: y, z: z,
		radius:      radius,
		directType:  "minecraft:tnt",
		damageType:  rules.DamageTypeExplosion,
		rng:         rand.New(rand.NewSource(1)),
		interaction: rules.TNTExplosionInteraction(s.world),
	})
}

func (s *Server) HasBlockEntity(x, y, z int32) bool {
	return s.world.BlockEntity(x, y, z) != nil
}

func (s *Server) HopperCooldownAt(x, y, z int32) int32 {
	be := s.world.BlockEntity(x, y, z)
	if be == nil || be.Kind != world.KindHopper {
		return math.MinInt32
	}
	var cooldown int32
	be.Use(func(b *world.BlockEntity) { cooldown = b.Cooldown })
	return cooldown
}

type TestArrow struct {
	ID          int32
	X, Y, Z     float64
	VX, VY, VZ  float64
	Burning     bool
	Weapon      protocol.ItemStack
	Pickup      string
	PickupStack protocol.ItemStack
	PostHit     []string
	CrossbowHit bool
	PierceLevel int32
	Foil        bool
}

func (s *Server) ArrowsInDimension(dimension string) []TestArrow {
	w := s.dimensionByName(dimension).w
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	var arrows []TestArrow
	for _, it := range s.arrows {
		if it.arrow.Dead || it.w != w {
			continue
		}
		arrows = append(arrows, TestArrow{
			ID: it.arrow.ID,
			X:  it.arrow.X, Y: it.arrow.Y, Z: it.arrow.Z,
			VX: it.arrow.VX, VY: it.arrow.VY, VZ: it.arrow.VZ,
			Burning:     it.arrow.FireTicks > 0,
			Weapon:      it.arrow.Weapon,
			Pickup:      [...]string{entity.PickupDisallowed: "disallowed", entity.PickupAllowed: "allowed", entity.PickupCreativeOnly: "creative"}[it.arrow.Pickup],
			PickupStack: it.arrow.PickupStack,
			PostHit:     postHitNames(it),
			CrossbowHit: it.arrow.HitSound == crossbowHitSound, PierceLevel: it.arrow.PierceLevel,
			Foil: it.arrow.Foil,
		})
	}
	return arrows
}

type TestThrown struct {
	ID      int32
	UUID    string
	X, Y, Z float64
	VY      float64
	Kind    string
}

func (s *Server) ThrownInDimension(dimension string) []TestThrown {
	w := s.dimensionByName(dimension).w
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	var out []TestThrown
	for _, it := range s.thrown {
		if it.throwable.Dead || it.w != w {
			continue
		}
		out = append(out, TestThrown{
			ID:   it.throwable.ID,
			UUID: it.uuid.String(),
			X:    it.throwable.X, Y: it.throwable.Y, Z: it.throwable.Z,
			VY:   it.throwable.VY,
			Kind: registry.EntityTypes[it.throwable.Kind.EntityType()],
		})
	}
	return out
}

func (s *Server) GiveEffect(name, effectName string, duration, amplifier int32, particles bool) {
	if c := s.playerClient(name); c != nil {
		c.AddEffect(effect.New(registry.MustMobEffect(effectName), duration, amplifier, false, particles, particles))
	}
}

func (s *Server) PlayerEffect(name, effectName string) (duration, amplifier int32, ok bool) {
	c := s.playerClient(name)
	if c == nil {
		return 0, 0, false
	}
	in, ok := c.player.Effect(registry.MustMobEffect(effectName))
	return in.Duration, in.Amplifier, ok
}

func (s *Server) RecordTick(start, end time.Time) { s.metrics.Tick(start, end) }

func (s *Server) FlushBlockAcks() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	for _, c := range clients {
		c.flushBlockAck()
	}
}

func (s *Server) SetTimeSinceRest(name string, ticks int) {
	if c := s.playerClient(name); c != nil {
		c.resetStat(player.Custom(registry.CustomStatTimeSinceRest))
		c.awardStat(player.Custom(registry.CustomStatTimeSinceRest), int32(ticks))
	}
}

func (s *Server) TimeSinceRest(name string) int {
	if c := s.playerClient(name); c != nil {
		return int(c.statValue(player.Custom(registry.CustomStatTimeSinceRest)))
	}
	return -1
}

func (s *Server) PhantomPass(seed int64) {
	s.spawnDisabled.Store(false)
	s.spawnRng.Seed(seed)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	s.tickPhantomSpawners(clients)
}

func (s *Server) CatSpawnerPass(seed int64) {
	s.spawnDisabled.Store(false)
	for _, dim := range s.allDims() {
		if dim.cats != nil {
			dim.cats = &entity.CatSpawner{}
		}
	}
	s.spawnRng.Seed(seed)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	s.tickCatSpawner(clients)
}

func (s *Server) TraderSpawnerPass(seed int64, chance int32) {
	s.spawnDisabled.Store(false)
	for _, dim := range s.allDims() {
		if dim.traders != nil {
			dim.traders = &entity.WanderingTraderSpawner{}
		}
	}
	s.traderData.Update(func(st *world.TraderSpawnState) { st.SpawnDelay, st.SpawnChance = 1, chance })
	s.spawnRng.Seed(seed)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	s.tickTraderSpawner(clients)
}

func (s *Server) TraderSpawnState() world.TraderSpawnState {
	var out world.TraderSpawnState
	s.traderData.Update(func(st *world.TraderSpawnState) { out = *st })
	return out
}

func (s *Server) SetMobHand(id int32, stack protocol.ItemStack) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetEquipment(protocol.EquipMainHand, stack)
		}
	}
}

func (s *Server) MobHand(id int32) protocol.ItemStack {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.MainHand
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) MobGear(id int32) (stacks [6]protocol.ItemStack, chances [6]float32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			stacks = [6]protocol.ItemStack{m.MainHand, m.OffHand, m.Worn[0], m.Worn[1], m.Worn[2], m.Worn[3]}
			return stacks, m.DropChances
		}
	}
	return stacks, chances
}

func (s *Server) SetFreeSpace(probe func(dir string) (uint64, error)) {
	for _, d := range s.allDims() {
		d.w.SetFreeSpace(probe)
	}
}

func (s *Server) FixtureCount() int {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	return len(s.fixtures)
}

func (s *Server) FixtureSavedTag() nbt.Compound {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	if len(s.fixtures) == 0 {
		return nil
	}
	return fixtureTag(s.fixtures[0]).Entries()
}

func (s *Server) EndCrystalCount() int {
	s.endCrystalsMu.Lock()
	defer s.endCrystalsMu.Unlock()
	return len(s.endCrystals)
}

func (s *Server) SpawnEndCrystal(x, y, z float64) int32 {
	ent := s.newEndCrystalEntity(s.world, x, y, z)
	s.registerEndCrystal(ent)
	return ent.crystal.ID
}

func (s *Server) SpawnInvulnerableEndCrystal(x, y, z float64) int32 {
	ent := s.newEndCrystalEntity(s.world, x, y, z)
	ent.crystal.Invulnerable = true
	s.registerEndCrystal(ent)
	return ent.crystal.ID
}

func (s *Server) SpawnEndCrystalInDimension(dimension string, x, y, z float64) int32 {
	ent := s.newEndCrystalEntity(s.dimensionByName(dimension).w, x, y, z)
	s.registerEndCrystal(ent)
	return ent.crystal.ID
}

func (s *Server) TickEndCrystals() {
	defer s.manualTick()()
	s.tickEndCrystals()
}

func (s *Server) SetEyeTargets(t entity.EyeTargets) { s.eyeTargets = t }

func (s *Server) StrikePlayerWith(mobID int32, name string, damage float64) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	strike, ok := s.testStrike(mobID, c.player.EntityID, damage)
	if !ok {
		return false
	}
	s.landingBlow(strike, []*client{c})
	return true
}

func (s *Server) RestrictMob(id, x, y, z, radius int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.RestrictTo(x, y, z, radius)
			return true
		}
	}
	return false
}

func (s *Server) MobHome(id int32) (x, y, z, radius int32, set bool, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			x, y, z, radius, set = m.HomeRestriction()
			return x, y, z, radius, set, true
		}
	}
	return 0, 0, 0, 0, false, false
}

func (s *Server) testStrike(mobID, victimID int32, damage float64) (mobStrike, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	h := s.herdOf(s.world)
	for m := range h.book {
		if m.ID == mobID {
			return mobStrike{
				w: s.world, mob: m, victimID: victimID, damage: damage,
				x: m.X, y: m.Y, z: m.Z,
				killer: s.mobKiller(h.book[m]),
				owner:  m.CreditOwner(),
			}, true
		}
	}
	return mobStrike{}, false
}

func (s *Server) SetLoginTimeout(d time.Duration) { s.loginTimeout = d }

func (s *Server) OpenMerchant(name string, offers []inventory.Offer) {
	if c := s.playerClient(name); c != nil {
		_ = c.openMerchant(&merchant{
			title:      protocol.Text{Translate: "entity.minecraft.villager"},
			offers:     offers,
			level:      1,
			regular:    true,
			canRestock: true,
		})
	}
}

func (s *Server) MerchantState(name string) (uses []int32, xp int32) {
	c := s.playerClient(name)
	if c == nil {
		return nil, 0
	}
	window := c.openContainerWindow()
	if window == nil || window.trader == nil {
		return nil, 0
	}
	c.player.Inventory(func(*player.Inventory) {
		for _, o := range window.trader.offers {
			uses = append(uses, o.Uses)
		}
		xp = window.trader.xp
	})
	return uses, xp
}

func (s *Server) TickOpenWindow(name string) {
	defer s.manualTick()()
	if c := s.playerClient(name); c != nil {
		c.tickOpenWindow()
	}
}

func (s *Server) DifficultyLocked() bool { return s.world.DifficultyLocked() }

func (s *Server) SpawnVillagerWithOffers(profession string, level int, offers nbt.Compound, x, y, z float64) int32 {
	return s.spawnMobArriving(s.allDims()[0], entity.TypeVillager, x, y, z, 0, nil, false, "", true, func(ent *mobEntity) {
		ent.mob.SetMetadataVillagerProfession(profession)
		ent.mob.SetMetadataVillagerLevel(level)
		ent.mob.Offers = offers
		ent.mob.SetJobSite("minecraft:the_end", 0, 0, 0)
	})
}

func (s *Server) SpawnVillagerAtJobSite(profession string, offers nbt.Compound, x, y, z float64, jx, jy, jz int32) int32 {
	return s.spawnMobArriving(s.allDims()[0], entity.TypeVillager, x, y, z, 0, nil, false, "", true, func(ent *mobEntity) {
		ent.mob.SetMetadataVillagerProfession(profession)
		ent.mob.SetMetadataVillagerLevel(1)
		ent.mob.Offers = offers
		ent.mob.SetJobSite(s.allDims()[0].name, jx, jy, jz)
	})
}

func (s *Server) VillagerSaved(id int32) (offers nbt.Compound, xp int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.allDims()[0].w, id); ent != nil {
		return ent.mob.Offers, ent.mob.VillagerXp
	}
	return nil, 0
}

func (s *Server) VillagerLevel(id int32) int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.allDims()[0].w, id); ent != nil {
		return ent.mob.Villager.Level
	}
	return 0
}

func (s *Server) LaunchFireball(kind entity.ThrownKind, x, y, z, dx, dy, dz float64, ownerID int32, explosionPower int) int32 {
	return s.spawnFireball(kind, s.allDims()[0].w, x, y, z, dx, dy, dz, ownerID, uuid.Nil, explosionPower, 1)
}

func (s *Server) LaunchAcceleratedFireball(kind entity.ThrownKind, x, y, z, dx, dy, dz, acceleration float64) int32 {
	return s.spawnFireball(kind, s.allDims()[0].w, x, y, z, dx, dy, dz, 0, uuid.Nil, 1, 1,
		func(t *entity.Thrown) { t.AccelerationPower = acceleration })
}

func (s *Server) LaunchShulkerBullet(x, y, z float64, targetMobID int32, seed int64) {
	s.mobsMu.Lock()
	var target entity.ArrowTarget
	found := false
	for m := range s.herdOf(s.world).book {
		if m.ID == targetMobID {
			target, found = entity.MobTarget(m.ID, mobEntityType(m.Type), m), true
		}
	}
	s.mobsMu.Unlock()
	if found {
		s.spawnShulkerBullet(shulkerShot{w: s.allDims()[0].w, x: x, y: y, z: z, target: target, axis: 1, seed: seed})
	}
}

func (s *Server) ChunksPending() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, c := range s.clients {
		n += int(c.chunkBacklog.Load())
		if !c.chunkBooked.Load() {
			n++
		}
	}
	return n
}

func (s *Server) ChunkBeat() <-chan struct{} {
	ch := make(chan struct{})
	if s.chunkBeat.CompareAndSwap(nil, &ch) {
		return ch
	}
	return *s.chunkBeat.Load()
}

func (s *Server) noteChunkBeat() {
	if ch := s.chunkBeat.Swap(nil); ch != nil {
		close(*ch)
	}
}

func (s *Server) SetSpawnClock(now func() time.Time) { s.spawnNow = now }

func (s *Server) SetQueryClock(now func() time.Time) {
	s.queryMu.Lock()
	defer s.queryMu.Unlock()
	s.queryChallenges.now = now
}

func (s *Server) StatValue(name, statType, key string) int32 {
	c := s.playerClient(name)
	if c == nil {
		return 0
	}
	stats := c.stats.Load()
	if stats == nil {
		return 0
	}
	stat, ok := player.StatNamed(statType, key)
	if !ok {
		return 0
	}
	return stats.Value(stat)
}

func (s *Server) ScoreOf(holder, objective string) (int32, bool) {
	score, ok := s.scoreboard.Score(holder, objective)
	return score.Value, ok
}

func postHitNames(it *arrowEntity) []string {
	var names []string
	for _, in := range arrowPostEffects(it) {
		names = append(names, registry.MobEffectName(in.ID))
	}
	return names
}

type TestTamable struct {
	Tame         bool
	Owner        string
	OrderedToSit bool
	SittingPose  bool
	MaxHealth    float64
}

func (s *Server) MobTamable(id int32) (TestTamable, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			t := mob.Tamable
			return TestTamable{Tame: t.Tame, Owner: t.Owner.String(), OrderedToSit: t.OrderedToSit,
				SittingPose: t.SittingPose, MaxHealth: mob.MaxHealth}, true
		}
	}
	return TestTamable{}, false
}

type TestWolf struct {
	Collar, Variant, SoundVariant string
	Baby                          bool
	Health                        float64
}

func (s *Server) WolfState(id int32) (TestWolf, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return TestWolf{Collar: mob.Collar, Variant: mob.Variant, SoundVariant: mob.SoundVariant,
				Baby: mob.IsBaby(), Health: mob.Health}, true
		}
	}
	return TestWolf{}, false
}

type CatBeds struct {
	Lying, Relaxing, SittingPose bool
	Collar                       string
}

func (s *Server) CatState(id int32) (CatBeds, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return CatBeds{Lying: mob.Lying, Relaxing: mob.RelaxStateOne,
				SittingPose: mob.Tamable.SittingPose, Collar: mob.Collar}, true
		}
	}
	return CatBeds{}, false
}

func (s *Server) SetWolfVariant(id int32, variant, collar string) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			mob.Variant = variant
			if collar != "" {
				mob.SetMetadataCollar(collar)
			}
			return true
		}
	}
	return false
}

type TestFox struct {
	Variant  int32
	Sleeping bool
	Flags    uint8
	Mouth    int32
	X, Y, Z  float64
}

func (s *Server) MobFox(id int32) (TestFox, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id && mob.Type == entity.TypeFox {
			st := TestFox{Variant: mob.Fox.Variant, Sleeping: mob.Fox.Sleeping, Flags: mob.FoxFlags(), X: mob.X, Y: mob.Y, Z: mob.Z}
			if !mob.MainHand.Empty() {
				st.Mouth = mob.MainHand.ItemID
			}
			return st, true
		}
	}
	return TestFox{}, false
}

func (s *Server) SetFoxMouth(id int32, item string) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			mob.SetEquipment(protocol.EquipMainHand, protocol.ItemStack{ItemID: registry.MustItem(item), Count: 1})
		}
	}
}

func (s *Server) TrustFox(id int32, name string) {
	c := s.playerClient(name)
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id && c != nil {
			mob.FoxTrust(c.player.UUID)
		}
	}
}

func (s *Server) FoxTrusts(id int32, name string) bool {
	c := s.playerClient(name)
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id && c != nil {
			return slices.Contains(mob.Fox.Trusted, c.player.UUID)
		}
	}
	return false
}

func (s *Server) SetMobInLoveBy(id int32, ticks int, name string) {
	c := s.playerClient(name)
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.world, id); ent != nil && c != nil {
		ent.mob.InLove = ticks
		ent.mob.SetLoveCause(c.player.UUID)
	}
}

func (s *Server) TameMobFor(id int32, name string) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			mob.SetMetadataTamableTame(true)
			mob.SetMetadataTamableOwner(c.player.UUID)
			mob.MaxHealth = 40
			return true
		}
	}
	return false
}

func (s *Server) TellBlockChanges(cells ...[3]int32) {
	changes := make([]world.BlockChange, len(cells))
	for i, c := range cells {
		changes[i] = world.BlockChange{X: c[0], Y: c[1], Z: c[2]}
	}
	s.tellBlockChanges(s.world, changes)
}

func (s *Server) SetBlockAndTell(x, y, z int32, state uint16) {
	s.setBlockAndTell(s.world, x, y, z, state)
}

func (s *Server) WaitRelights() { s.relightWG.Wait() }

func (s *Server) WaitGatewayMoves() { s.gatewayWG.Wait() }

func (s *Server) SetBeforeAckHook(f func()) { s.beforeAckHook = f }

func (s *Server) SeedInfested(seed int64) { s.infestRng = newDice(seed) }

func (s *Server) SeedMobInfested(id int32, seed int64) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SeedInfested(seed)
		}
	}
}

func (s *Server) SeedMob(id int32, seed int64) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.Rand = rand.New(rand.NewSource(seed))
		}
	}
}

func (s *Server) PortalTripsDecided() int64 { return s.portalTripsDecided.Load() }

func (s *Server) SetMobNamed(id int32, name string, visible bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m, ent := range s.herdOf(s.world).book {
		if m.ID == id {
			ent.setName(protocol.TextTag(protocol.Text{Text: name}))
			ent.nameVisible = visible
		}
	}
}

func (s *Server) SetMobLeashHolder(id, holder int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.LeashHolderID = holder
		}
	}
}

func (s *Server) SetMobPortalCooldown(id int32, ticks int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	h := s.herdOf(s.world)
	for m, ent := range h.book {
		if m.ID == id {
			ent.portal.Cooldown = ticks
			h.portalAtRest = false
		}
	}
}

func (s *Server) MobPortalCooldown(id int32) int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m, ent := range s.herdOf(s.world).book {
		if m.ID == id {
			return int(ent.portal.Cooldown)
		}
	}
	return -1
}

func (s *Server) RandomTickDripstone(dimension string, seed int64, x, y, z int32) {
	dim := s.dimensionByName(dimension)
	base, _ := s.world.Time()
	changes := dim.physics.RandomTickDripstone(base, seed, x, y, z)
	for _, e := range dim.physics.TakeRandomEffects() {
		s.tellEffect(dim.w, e)
	}
	s.physicsResults(dim, changes, nil, nil, nil)
}

func (s *Server) SetGoatRamCooldown(id int32, ticks int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetGoatRamCooldown(ticks)
		}
	}
}

func (s *Server) GiveMobEffect(id int32, name string, duration, amplifier int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.AddEffect(effect.Instance{ID: registry.MustMobEffect(name), Duration: duration, Amplifier: amplifier})
		}
	}
}

func (s *Server) GoatHornsLeft(id int32) (left, right bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return !m.Goat.NoLeftHorn, !m.Goat.NoRightHorn
		}
	}
	return false, false
}

func (s *Server) SetGoatLongJumpCooldown(id int32, ticks int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetGoatLongJumpCooldown(ticks)
		}
	}
}

func (s *Server) SetFrogLongJumpCooldown(id int32, ticks int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetFrogLongJumpCooldown(ticks)
		}
	}
}

func (s *Server) GoatLongJumpCooldown(id int32) int {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.LongJumpCooldown()
		}
	}
	return -1
}

func (s *Server) wolfOf(id int32) *entity.Mob {
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob
		}
	}
	return nil
}

func (s *Server) SetWolfArmor(id int32, item string, damage int32) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	m := s.wolfOf(id)
	if m == nil {
		return false
	}
	m.SetEquipment(6, protocol.ItemStack{})
	if item != "" {
		itemID, ok := registry.ItemID(item)
		if !ok {
			return false
		}
		m.SetEquipment(6, protocol.ItemStack{ItemID: itemID, Count: 1, Damage: damage})
	}
	return true
}

func (s *Server) WolfArmor(id int32) (item string, damage int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if m := s.wolfOf(id); m != nil && !m.Body.Empty() {
		item, _ = registry.ItemName(m.Body.ItemID)
		return item, m.Body.Damage
	}
	return "", 0
}

func (s *Server) SetMobSitting(id int32, sitting bool) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			if m.ID == id {
				m.SetMetadataTamableSittingPose(sitting)
				return true
			}
		}
	}
	return false
}

func (s *Server) SetWolfSoundVariant(id int32, variant string) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	m := s.wolfOf(id)
	if m == nil {
		return false
	}
	m.SoundVariant = variant
	return true
}

func (s *Server) AngerMob(id int32, ticks int) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	m := s.wolfOf(id)
	if m == nil {
		return false
	}
	m.SetAnger(ticks, uuid.Nil, false)
	return true
}

func (s *Server) WolfVoice(id int32) (ambient, hurt, death string) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	m := s.wolfOf(id)
	if m == nil {
		return "", "", ""
	}
	voice, _, _ := m.AmbientVoice()
	ambient = voice.Name()
	return ambient, registry.Sound(mobSound(m, true).ID + 1).Name(), registry.Sound(mobSound(m, false).ID + 1).Name()
}

func (s *Server) MobIDsOfKind(kind string) []int32 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	var ids []int32
	for m := range s.herdOf(s.world).book {
		if m.Type.Name() == kind {
			ids = append(ids, m.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *Server) MobCrossbow(id int32) (charging, loaded, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			return mob.ChargingCrossbow, mob.CrossbowLoaded(), true
		}
	}
	return false, false, false
}

func (s *Server) MobRavagerTicks(id int32) (attack, stun, roar int, ok bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			attack, stun, roar = mob.RavagerTicks()
			return attack, stun, roar, true
		}
	}
	return 0, 0, 0, false
}

func (s *Server) SetMobRavagerTicks(id int32, attack, stun, roar int) bool {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			mob.SetRavagerTicks(attack, stun, roar)
			return true
		}
	}
	return false
}

func (s *Server) ThrownTagOf(id int32) (tag nbt.Compound, ownerID int32, vx, vy, vz float64, ok bool) {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.thrown {
		if it.throwable.ID == id && !it.throwable.Dead {
			t := it.throwable
			return thrownTag(it).Entries(), t.OwnerID, t.VX, t.VY, t.VZ, true
		}
	}
	return nil, 0, 0, 0, 0, false
}

type TestRaid struct {
	X, Y, Z       int
	Started       bool
	Active        bool
	Groups        int
	OmenLevel     int
	Status        string
	Alive         int
	Progress      float32
	BarPlayers    int
	BarTitleKind  int
	BarRemaining  int
	BarWire       uuid.UUID
	LeaderWaveOne bool
}

func (s *Server) Raids() []TestRaid {
	s.raidsMu.Lock()
	defer s.raidsMu.Unlock()
	var out []TestRaid
	for _, r := range s.allDims()[0].raids.All() {
		c := r.Center()
		title := r.BarTitle()
		out = append(out, TestRaid{
			X: c.X, Y: c.Y, Z: c.Z, Started: r.Started(), Active: r.Active(), Groups: r.GroupsSpawned(),
			OmenLevel: r.OmenLevel(), Status: r.Status().String(), Alive: r.Alive(), Progress: r.Progress(),
			BarPlayers: len(r.BarPlayers()), BarTitleKind: int(title.Kind), BarRemaining: title.Remaining,
			BarWire: r.BarWire(), LeaderWaveOne: r.Leader(1) != nil,
		})
	}
	return out
}

func (s *Server) VillageNear(dimension string, x, y, z int32) bool {
	return s.dimensionByName(dimension).isVillage(int(x), int(y), int(z))
}

func (s *Server) RaidsIn(dimension string) int {
	s.raidsMu.Lock()
	defer s.raidsMu.Unlock()
	return len(s.dimensionByName(dimension).raids.All())
}

func (s *Server) SaveRaids() { s.saveRaids() }

func (s *Server) ReloadRaids() {
	s.raidsMu.Lock()
	defer s.raidsMu.Unlock()
	for _, d := range s.allDims() {
		s.loadDimensionRaids(d)
	}
}

func (s *Server) MobSaveTag(id int32) (nbt.Compound, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.world, id); ent != nil {
		return mobTag(ent), true
	}
	return nil, false
}

func (s *Server) SpawnMobFromTag(tag nbt.Compound, x, y, z float64) int32 {
	tag = maps.Clone(tag)
	delete(tag, "UUID")
	id, err := s.spawnSummonedMobFacing(s.allDims()[0], entity.MobTypeOf(string(tag["id"].(nbt.String))), x, y, z, tag, nil)
	if err != nil {
		return 0
	}
	return id
}

func (s *Server) MobRaid(id int32) (inRaid bool, wave int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m, ent := range s.herdOf(s.world).book {
		if m.ID == id && ent.raider != nil {
			return ent.raider.raid != nil, ent.raider.wave
		}
	}
	return false, 0
}

func (s *Server) ShulkerBulletState(id uuid.UUID) (targetID int32, steps int, dir int8, delta [3]float64, ok bool) {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.thrown {
		if it.uuid == id && it.throwable.Bullet != nil {
			steps, dir, delta[0], delta[1], delta[2] = it.throwable.BulletSave()
			return it.throwable.BulletTargetID(), steps, dir, delta, true
		}
	}
	return 0, 0, 0, delta, false
}

func (s *Server) TuneFireballAcceleration(id uuid.UUID, power float64) {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.thrown {
		if it.uuid == id {
			it.throwable.AccelerationPower = power
		}
	}
}

func (s *Server) MakeSkullDangerous(id uuid.UUID) {
	s.arrowsMu.Lock()
	defer s.arrowsMu.Unlock()
	for _, it := range s.thrown {
		if it.uuid == id {
			it.throwable.Dangerous = true
		}
	}
}

type TestVex struct {
	Charging  bool
	Limited   bool
	LifeTicks int
	OwnerID   int32
	BoundSet  bool
	BoundX    int32
	BoundY    int32
	BoundZ    int32
}

func (s *Server) MobVexState(id int32) (TestVex, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID != id || m.Type != entity.TypeVex {
			continue
		}
		v := TestVex{Charging: m.Vex.Charging, OwnerID: m.Vex.OwnerID}
		v.LifeTicks, v.Limited = m.VexLife()
		v.BoundX, v.BoundY, v.BoundZ, v.BoundSet = m.VexBound()
		return v, true
	}
	return TestVex{}, false
}

func (s *Server) MobOffHand(id int32) protocol.ItemStack {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.OffHand
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) MobInventory(id int32) []protocol.ItemStack {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.CarriedInventory()
		}
	}
	return nil
}

func (s *Server) MobMainHand(id int32) protocol.ItemStack {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.MainHand
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) MobSpell(id int32) uint8 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.Spell()
		}
	}
	return 0
}

func (s *Server) MobColour(id int32) string {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			return m.Colour
		}
	}
	return ""
}

func (s *Server) SetMobColour(id int32, colour string) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetMetadataColour(colour)
		}
	}
}

func (s *Server) SetMobVexOwner(id, ownerID int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	book := s.herdOf(s.world).book
	var owner uuid.UUID
	for m, ent := range book {
		if m.ID == ownerID {
			owner = ent.uuid
			break
		}
	}
	for m := range book {
		if m.ID == id && m.Type == entity.TypeVex {
			m.Vex.OwnerID = ownerID
			m.Vex.OwnerUUID = owner
		}
	}
}

func (s *Server) SpawnFangs(x, y, z float64, ownerID int32) {
	s.spawnFangs(fangsCast{w: s.world, owner: ownerID, x: x, y: y, z: z, warmup: 0})
}

func (s *Server) SpawnExpiringFangs(x, y, z float64, ownerID int32) {
	s.spawnFangs(fangsCast{w: s.world, owner: ownerID, x: x, y: y, z: z, warmup: 0})
	s.fangs.mu.Lock()
	defer s.fangs.mu.Unlock()
	f := s.fangs.list[len(s.fangs.list)-1].fangs
	f.Warmup = -7
	f.SetLife(0)
}

func (s *Server) SpawnFangsWarmup(x, y, z float64, ownerID int32, warmup int) {
	s.spawnFangs(fangsCast{w: s.world, owner: ownerID, x: x, y: y, z: z, warmup: warmup})
}

func (s *Server) RunWindBurst(x, y, z float64) {
	s.burstWindCharge(windBurst{w: s.world, x: x, y: y, z: z, rng: rand.New(rand.NewSource(1))})
}

func (s *Server) RunBreezeWindBurst(x, y, z float64) {
	s.burstWindCharge(windBurst{w: s.world, x: x, y: y, z: z, rng: rand.New(rand.NewSource(1)), breeze: true})
}

func (s *Server) RiddenMobIDs() []int32 {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	var ids []int32
	for _, dim := range s.allDims() {
		for _, m := range dim.mobs.herd {
			if !m.Discarded && len(m.PassengerIDs()) > 0 {
				ids = append(ids, m.ID)
			}
		}
	}
	return ids
}

func (s *Server) PutOnTeam(team, member string) {
	s.scoreboard.AddTeam(team, nbt.String(team))
	s.scoreboard.JoinTeam(team, []string{member})
}

func (s *Server) TeamOf(member string) (string, bool) { return s.scoreboard.PlayerTeam(member) }

func (s *Server) SetChatKeyProvider(provider chatsecurity.KeyProvider) { s.chatKeys = provider }

func (s *Server) VillagerActivity(id int32) string {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, m := range s.allDims()[0].mobs.herd {
		if m.ID == id {
			return m.VillagerActivity()
		}
	}
	return ""
}

func (s *Server) SetMobTargetPlayer(id int32, name string) bool {
	c := s.playerClient(name)
	if c == nil {
		return false
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			mob.SetMetadataTargetID(c.player.EntityID)
			return true
		}
	}
	return false
}

func (s *Server) HurtMobByMob(victim, shooter int32, amount float64, typ any) {
	damageType := testDamageType(typ)
	s.mobsMu.Lock()
	defer s.unlockMobDamage()
	for m := range s.herdOf(s.world).book {
		if m.ID == victim {
			var owner *entity.Mob
			if ent := s.mobByEntityIDLocked(s.world, shooter); ent != nil {
				owner = ent.mob
			}
			m.HurtVia(amount, damageType, projectileHurtSource(shooter, nil, owner), uuid.Nil, 0, 0, nil)
		}
	}
}

func (s *Server) PlaceMob(id int32, x, y, z float64) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.SetPos(x, y, z)
			m.VX, m.VY, m.VZ = 0, 0, 0
		}
	}
}

func (s *Server) SetDragonPhase(id int32, phase int, name string) bool {
	var target int32
	if c := s.playerClient(name); c != nil {
		target = c.player.EntityID
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent := s.mobByEntityIDLocked(s.world, id); ent != nil && ent.mob.Type == entity.TypeEnderDragon {
		ent.mob.SetDragonPhase(phase, target)
		return true
	}
	return false
}

func (s *Server) PatrolSpawnerPass(seed int64) {
	s.spawnDisabled.Store(false)
	for _, dim := range s.allDims() {
		if dim.patrols != nil {
			dim.patrols = &entity.PatrolSpawner{}
		}
	}
	s.spawnRng.Seed(seed)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	s.tickPatrolSpawner(clients)
}

func (s *Server) parkPatrols() {
	for _, dim := range s.allDims() {
		if dim.patrols != nil {
			dim.patrols = entity.NewPatrolSpawner(1 << 30)
		}
	}
}

func (s *Server) ForceGolemFlowerOffer(id int32) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for m := range s.herdOf(s.world).book {
		if m.ID == id {
			m.ForceGolemFlowerOffer()
			return
		}
	}
}

func (s *Server) ForceVillageSiege(seed int64) {
	s.spawnRng.Seed(seed)
	for _, dim := range s.allDims() {
		if dim.siege != nil {
			dim.siege.ForceTonight()
		}
	}
}

func (s *Server) VillageSiegePass() {
	disabled := s.spawnDisabled.Swap(false)
	defer s.spawnDisabled.Store(disabled)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	s.tickVillageSiege(clients)
}

func (s *Server) ContainerOpeners(x, y, z int32) int {
	return s.containerOpenerCount(s.world, x, y, z)
}

func (s *Server) SetParrotVariant(id int32, variant int) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for mob := range s.herdOf(s.world).book {
		if mob.ID == id {
			mob.SetParrotVariant(variant)
		}
	}
}

func (s *Server) ShoulderParrots(name string) (left, right int32) {
	c := s.playerClient(name)
	if c == nil {
		return -1, -1
	}
	sh := c.player.Shoulders()
	left, right = -1, -1
	if v, ok := shoulderParrotVariant(sh.Left); ok {
		left = v
	}
	if v, ok := shoulderParrotVariant(sh.Right); ok {
		right = v
	}
	return left, right
}

func (s *Server) RandomTickChunkPositions() []world.ChunkPos {
	return s.randomTickSelection(s.allDims()[0])
}

func (s *Server) ManagementHandler() http.Handler { return s.mgmt.Handler() }

func (s *Server) ManagementAddr() string {
	select {
	case <-s.mgmtBound:
		return s.mgmtAddr
	case <-s.stopReq:
		return ""
	}
}

func (s *Server) SetEntityWriteGate(gate func()) {
	s.entityWritesGated.Store(gate != nil)
	for _, d := range s.allDims() {
		d.w.SetEntityWriteGate(gate)
	}
}

func (s *Server) SetSpawnProtectionRadius(radius int) {
	s.spawnProtection.Store(int32(radius))
	s.Config.SpawnProtection = radius
}

func testDamageType(value any) registry.DamageType {
	if d, ok := value.(registry.DamageType); ok {
		return d
	}
	d, _ := registry.DamageTypeByName(value.(string))
	return d
}

func (s *Server) FirePluginEventForTest(event plugin.Event) {
	if s.plugins != nil {
		s.plugins.Fire(event)
	}
}

func (s *Server) SetDropChancesOrder(hashes [8]uint32) {
	order := entity.NewDropChancesOrder(hashes)
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		for m := range s.herdOf(dim.w).book {
			m.SetDropChancesOrder(order)
		}
	}
}

func (s *Server) BodyUUID(id int32) uuid.UUID {
	s.boatsMu.Lock()
	for _, it := range s.boats {
		if it.boat.ID == id {
			s.boatsMu.Unlock()
			return it.uuid
		}
	}
	s.boatsMu.Unlock()
	s.minecartsMu.Lock()
	for _, it := range s.minecarts {
		if it.cart.ID == id {
			s.minecartsMu.Unlock()
			return it.uuid
		}
	}
	s.minecartsMu.Unlock()
	s.tntMu.Lock()
	defer s.tntMu.Unlock()
	for _, it := range s.tnts {
		if it.tnt.ID == id {
			return it.uuid
		}
	}
	return uuid.Nil
}

func (s *Server) SetMannequinForTest(id int32, health, fall float64) {
	s.mannequinsMu.Lock()
	defer s.mannequinsMu.Unlock()
	for _, it := range s.mannequins {
		if it.mannequin.ID == id {
			it.mannequin.SetHealth(health)
			it.mannequin.FallDistance = fall
		}
	}
}

func (s *Server) SpawnMannequinForTest(x, y, z float64) int32 {
	ent := &mannequinEntity{mannequin: entity.NewMannequin(s.nextEntity(), x, y, z), w: s.world, uuid: uuid.New()}
	s.registerMannequin(ent)
	return ent.mannequin.ID
}

func (s *Server) MannequinHealthForTest(id int32) float64 {
	s.mannequinsMu.Lock()
	defer s.mannequinsMu.Unlock()
	for _, it := range s.mannequins {
		if it.mannequin.ID == id {
			return it.mannequin.Health
		}
	}
	return -1
}

func (s *Server) MannequinStackForTest(id int32, slot string) protocol.ItemStack {
	s.mannequinsMu.Lock()
	defer s.mannequinsMu.Unlock()
	for _, it := range s.mannequins {
		if it.mannequin.ID == id {
			m := it.mannequin
			return map[string]protocol.ItemStack{"head": m.Worn[3], "mainhand": m.MainHand, "offhand": m.OffHand, "body": m.Body, "saddle": m.Saddle}[slot]
		}
	}
	return protocol.ItemStack{}
}

func (s *Server) FixtureIDForTest(kind string) int32 {
	s.fixturesMu.Lock()
	defer s.fixturesMu.Unlock()
	for _, ent := range s.fixtures {
		if ent.kind == kind && !ent.dead {
			return ent.id
		}
	}
	return 0
}

func (s *Server) PutBlockEntityStack(kind world.BlockEntityKind, x, y, z int32, slot int, stack protocol.ItemStack) bool {
	be := s.world.EnsureBlockEntity(x, y, z, kind)
	if be == nil {
		return false
	}
	be.Use(func(b *world.BlockEntity) { b.Put(slot, stack) })
	return true
}

func (s *Server) SetBrewingTime(x, y, z int32, ticks int) {
	if be := s.world.BlockEntity(x, y, z); be != nil {
		be.Use(func(b *world.BlockEntity) { b.BrewTime = ticks })
	}
}

func (s *Server) BlockEntityStack(x, y, z int32, slot int) (stack protocol.ItemStack) {
	if be := s.world.BlockEntity(x, y, z); be != nil {
		be.Use(func(b *world.BlockEntity) { stack = b.Slots[slot] })
	}
	return stack
}

func (s *Server) SetSpawnTuning(c registry.MobCategory, limit, ticks int) {
	w := pluginWorld{srv: s, dim: s.allDims()[0], host: s.pluginAdapter}
	w.SetSpawnLimit(c, limit)
	w.SetTicksPerSpawn(c, ticks)
}

func (s *Server) HurtMobByPlayerProjectile(victim int32, name string, amount float64, typ any) {
	c := s.playerClient(name)
	if c == nil {
		return
	}
	damageType := testDamageType(typ)
	s.mobsMu.Lock()
	defer s.unlockMobDamage()
	for m := range s.herdOf(s.world).book {
		if m.ID == victim {
			m.HurtVia(amount, damageType, entity.HurtSource{ID: c.player.EntityID, UUID: c.player.UUID, Living: true}, uuid.Nil, 0, 0, nil)
		}
	}
}

func (s *Server) ChunkIndexDrift() error {
	for _, k := range observerTrackers() {
		if d, ok := k.(interface{ chunkDrift(*Server) error }); ok {
			if err := d.chunkDrift(s); err != nil {
				return err
			}
		}
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		h := dim.mobs
		if h.chunks.Len() != len(h.book) {
			return fmt.Errorf("%s mobs: %d live, %d filed", dim.name, len(h.book), h.chunks.Len())
		}
		for m, ent := range h.book {
			if !h.chunks.Holds(&m.Filing, entity.ChunkAt(m.X, m.Z)) {
				return fmt.Errorf("%s mob %d not filed under its chunk", dim.name, m.ID)
			}
			if got, ok := h.chunks.ByUUID(ent.uuid); !ok || got != m {
				return fmt.Errorf("%s mob %d not filed under its UUID", dim.name, m.ID)
			}
		}
	}
	return nil
}

func (s *Server) MannequinVelocityForTest(id int32) (vx, vy, vz float64) {
	s.mannequinsMu.Lock()
	defer s.mannequinsMu.Unlock()
	for _, it := range s.mannequins {
		if it.mannequin.ID == id {
			return it.mannequin.VX, it.mannequin.VY, it.mannequin.VZ
		}
	}
	return 0, 0, 0
}

func (s *Server) MannequinStateForTest(id int32, immovable bool) (health, vx, vy, vz float64) {
	s.mannequinsMu.Lock()
	defer s.mannequinsMu.Unlock()
	for _, it := range s.mannequins {
		if it.mannequin.ID == id {
			it.mannequin.Immovable = it.mannequin.Immovable || immovable
			return it.mannequin.Health, it.mannequin.VX, it.mannequin.VY, it.mannequin.VZ
		}
	}
	return 0, 0, 0, 0
}

func (s *Server) manualTick() func() {
	s.tickMu.Lock()
	return s.tickMu.Unlock
}
