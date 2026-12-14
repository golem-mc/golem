package server

import (
	"fmt"
	"log/slog"
	"math"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

const (
	ticksPerSecond = 20

	playerLatencyTicks = 601
	tickInterval       = time.Second / ticksPerSecond

	defaultTimeSyncTicks = 20
)

func (s *Server) startTick() {
	if s.tickDone != nil {
		return // already running: a second loop would tick the world twice
	}
	s.tickDone = make(chan struct{})
	s.tickExited = make(chan struct{})
	s.backstopMu.Lock()
	s.tickRunning = true
	s.backstopMu.Unlock()
	s.lastSaveTick = s.ticksRun.Load()
	s.lastTimeSync = s.ticksRun.Load()
	ended := make(chan struct{})
	s.tickEnded.Store(&ended)
	go s.tickLoop(s.tickDone, s.tickExited)

	if ticks := s.autoSaveTicks.Load(); ticks > 0 {
		slog.Debug("auto-save started", "ticks", ticks)
	} else {
		slog.Debug("auto-save is off")
	}
}

func (s *Server) stopTick() {
	if s.tickDone == nil {
		return
	}
	close(s.tickDone)
	<-s.tickExited
	s.tickDone = nil
	s.tickExited = nil
	s.bgSave.Wait()
	for _, d := range s.allDims() {
		d.w.DrainSaves()
	}
	s.backstopMu.Lock()
	defer s.backstopMu.Unlock()
	s.tickRunning = false
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	for _, c := range clients {
		if c.keepAlive == nil {
			continue
		}
		_ = c.conn.SetReadDeadline(time.Time{})
	}
}

func (s *Server) armReadDeadline(c *client) error {
	s.backstopMu.RLock()
	defer s.backstopMu.RUnlock()
	var deadline time.Time
	if s.tickRunning {
		deadline = time.Now().Add(2 * time.Duration(s.keepAliveTimeout.Load()))
	}
	return c.conn.SetReadDeadline(deadline)
}

func overloadThreshold(nanosPerTick int64) time.Duration {
	return time.Second + 20*time.Duration(nanosPerTick)
}

func overloadWarningInterval(nanosPerTick int64) time.Duration {
	return 10*time.Second + 100*time.Duration(nanosPerTick)
}

type tickClock interface {
	Now() time.Time
	Wait(t time.Time, done <-chan struct{}) bool
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

func (wallClock) Wait(t time.Time, done <-chan struct{}) bool {
	d := time.Until(t)
	if d <= 0 {
		select {
		case <-done:
			return false
		default:
			return true
		}
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-done:
		return false
	case <-timer.C:
		return true
	}
}

func (s *Server) loopClock() tickClock {
	s.tickClockMu.RLock()
	defer s.tickClockMu.RUnlock()
	if s.tickClock == nil {
		return wallClock{}
	}
	return s.tickClock
}

func (s *Server) tickLoop(done, exited chan struct{}) {
	defer close(exited)
	defer s.nextTickNanos.Store(0)
	clock := s.loopClock()
	s.tickClockMu.RLock()
	log := s.tickLog
	s.tickClockMu.RUnlock()
	if log == nil {
		log = slog.Default()
	}
	// Delay the first tick by one interval. Vanilla starts immediately.
	next := clock.Now().Add(tickInterval)
	if !clock.Wait(next, done) {
		return
	}
	var lastWarning time.Time
	for {
		sprintTick := false
		if s.tickRate.Sprinting() {
			sprint, finished := s.tickRate.ClaimSprintTick(time.Now().UnixNano())
			if finished != nil {
				s.sprintReported(finished)
			}
			if sprint {
				sprintTick = true
				next = clock.Now()
				lastWarning = next
			}
		}
		if !sprintTick {
			nanosPerTick := s.tickRate.NanosPerTick()
			behind := clock.Now().Sub(next)
			if behind > overloadThreshold(nanosPerTick) && next.Sub(lastWarning) >= overloadWarningInterval(nanosPerTick) {
				ticks := int64(behind / time.Duration(nanosPerTick))
				log.Warn(fmt.Sprintf("Can't keep up! Is the server overloaded? Running %dms or %d ticks behind",
					behind.Milliseconds(), ticks))
				next = next.Add(time.Duration(ticks) * time.Duration(nanosPerTick))
				lastWarning = next
			}
			next = next.Add(time.Duration(nanosPerTick))
		}
		var ok bool
		if next, ok = s.holdStepTick(clock, next, done); !ok {
			return
		}
		s.nextTickNanos.Store(next.UnixNano())
		now := time.Now()
		s.sendTickSamples(now)
		start := time.Now()
		if !s.runTick() {
			return
		}
		s.metrics.Tick(start, time.Now())
		if !s.waitForTick(clock, next, done) {
			return
		}
		if sprintTick {
			s.tickRate.EndSprintTick(time.Now().UnixNano())
		}
	}
}

func (s *Server) holdStepTick(clock tickClock, next time.Time, done <-chan struct{}) (time.Time, bool) {
	if _, real := clock.(wallClock); !real {
		return next, true
	}
	at, ok := s.tickRate.StepRequestedAt()
	if !ok {
		return next, true
	}
	due := at.Add(time.Duration(s.tickRate.NanosPerTick()))
	wait := time.Until(due)
	if wait <= 0 {
		return next, true
	}
	if !clock.Wait(due, done) {
		return next, false
	}
	return next.Add(wait), true
}

func (s *Server) waitForTick(clock tickClock, next time.Time, done <-chan struct{}) bool {
	if _, real := clock.(wallClock); !real || s.plugins == nil {
		return clock.Wait(next, done)
	}
	queued := s.plugins.CallsQueued()
	for {
		d := time.Until(next)
		if d <= 0 {
			return clock.Wait(next, done)
		}
		timer := time.NewTimer(d)
		select {
		case <-timer.C:
			return true
		case <-done:
			timer.Stop()
			return false
		case <-queued:
			timer.Stop()
			s.plugins.RunCallsBetweenTicks()
		}
	}
}

func (s *Server) runTick() (ok bool) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		slog.Error("Encountered an unexpected exception", "panic", p, "stack", string(debug.Stack()))
		s.crashed.Store(true)
		s.releaseTickLocks()
		s.deferWakes.Store(false)
		s.RequestStop()
		ok = false
	}()
	s.tickMu.Lock()
	defer s.tickMu.Unlock()
	s.tick()
	return true
}

func (s *Server) lockTick(mu *sync.Mutex) {
	mu.Lock()
	s.tickLocks = append(s.tickLocks, mu)
	if fault := s.tickLockFault.Load(); fault != nil {
		(*fault)(mu)
	}
}

func (s *Server) unlockTick(mu *sync.Mutex) {
	for i, v := range slices.Backward(s.tickLocks) {
		if v == mu {
			s.tickLocks = slices.Delete(s.tickLocks, i, i+1)
			break
		}
	}
	mu.Unlock()
}

// Only the tick goroutine may use lockTick. Shared sections use lockedDo.
func lockedDo(mu *sync.Mutex, fn func()) {
	mu.Lock()
	defer mu.Unlock()
	fn()
}

func (s *Server) releaseTickLocks() {
	for _, v := range slices.Backward(s.tickLocks) {
		v.Unlock()
	}
	s.tickLocks = s.tickLocks[:0]
}

func (s *Server) Crashed() bool { return s.crashed.Load() }

func (s *Server) tick() {
	var pluginTickStart time.Time
	if s.plugins != nil {
		if s.plugins.Has(pluginruntime.ServerTickEnd) {
			pluginTickStart = time.Now()
		}
		s.plugins.StartTick()
		s.fireChunkEvents()
	}
	if fault := s.tickFault.Load(); fault != nil {
		(*fault)()
	}
	if paused, first := s.emptyPause.Tick(s.PlayerCount(), s.tickRate.Sprinting()); paused {
		if first {
			slog.Info(fmt.Sprintf("Server empty for %d seconds, pausing", s.emptyPause.Seconds()))
			s.autoSave()
		}
		s.endPluginTick(pluginTickStart)
		s.signalTickEnd()
		return
	}
	s.deferWakes.Store(true)
	s.tickRate.Tick()
	runs := s.tickRate.Running()
	if runs {
		s.tickFunctions()
		s.tickBorders()
		s.tickWeather()
	}
	s.tickSleeping()
	s.tickMinecartTracking()
	if runs {
		s.tickTime()
		s.tickPhysics(nil)
		s.setItemStepDeferral(true)
		s.tickFallingBlocks()
		s.setItemStepDeferral(false)
		s.setItemStepDeferral(true)
		s.tickBolts()
		s.setItemStepDeferral(false)
		s.tickBlockEntities()
		s.tickBrushes()
	}
	s.flushAllBlockChanges()
	s.tickPortals()
	s.tickAutoSave()
	s.tickPlayerLatency()
	s.tickTimeSync()
	if runs {
		s.setItemStepDeferral(true)
	}
	s.tickSurvival()
	s.tickDeadBodies()
	s.tickPlayerTracking()
	s.tickWaypoints()
	s.tickBoats()
	s.tickMinecarts()
	s.fireVehicleMoves()
	if runs {
		s.tickDragonCrystals()
		s.tickMobs()
		s.tickMannequins()
		s.tickItems()
		s.tickPaintings()
		s.tickFrames()
		s.tickKnots()
		s.tickArrows()
		s.tickThrowables()
		s.tickBobbers()
		s.tickClouds()
		s.tickFangs()
		s.tickOrbs()
		s.tickTNT()
		s.tickFireworks()
		s.tickNaturalSpawning()
		s.tickRaids()
		s.tickArmorStands()
		s.tickEndCrystals()
		s.tickDragonFight()
		s.tickOminousItemSpawners()
		s.tickCushions()
		s.tickEyes()
		s.finishSulfurLaunches()
		s.tickRedstoneTouch()
	} else {
		watchers := s.trackingWatchers()
		for _, watcher := range watchers {
			if c := watcher.c; c.velocityDirty {
				c.stepVelocity(c.theWorld(), c.player.Position().OnGround)
			}
		}
		s.tickMobTracking(watchers)
		itemTracker.frozenPass(s, watchers)
		orbTracker.frozenPass(s, watchers)
		paintingTracker.frozenPass(s, watchers)
		arrowTracker.frozenPass(s, watchers)
		thrownTracker.frozenPass(s, watchers)
		bobberTracker.frozenPass(s, watchers)
		tntTracker.frozenPass(s, watchers)
		fireworkTracker.frozenPass(s, watchers)
		fallingTracker.frozenPass(s, watchers)
		boatTracker.frozenPass(s, watchers)
		cloudTracker.frozenPass(s, watchers)
		s.tickArmorStandTracking(watchers)
		endCrystalTracker.frozenPass(s, watchers)
		mannequinTracker.frozenPass(s, watchers)
		eyeTracker.frozenPass(s, watchers)
		s.tickItemPickups()
		s.tickOrbPickups()
		s.tickArrowPickups()
	}
	if runs {
		s.tickGameTests()
	}
	s.tickEffectTracking()
	s.tickSeats()
	s.tickFixtureTracking()
	s.flushBlastMotions()
	s.flushDestroyed()
	s.flushPortalNotes()
	s.tickDebugSubscriptions()
	s.tickKeepAlives(s.loopClock().Now())
	s.ticksRun.Add(1)
	s.wakeMailboxes()
	s.endPluginTick(pluginTickStart)
	s.signalTickEnd()
}

func (s *Server) signalTickEnd() {
	next := make(chan struct{})
	if ended := s.tickEnded.Swap(&next); ended != nil {
		close(*ended)
	}
}

func (s *Server) awaitTickEnds(n int, limit time.Duration) {
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	for range n {
		s.backstopMu.RLock()
		running := s.tickRunning
		s.backstopMu.RUnlock()
		ended := s.tickEnded.Load()
		if !running || ended == nil {
			return
		}
		select {
		case <-*ended:
		case <-timeout.C:
			return
		}
	}
}

type trackingWatcher struct {
	c           *client
	x, z        float64
	chunkRadius int32

	changedAt uint64
}

type trackingStamp struct {
	mu          sync.Mutex
	set         bool
	w           *world.World
	sx, sy, sz  int32 // the player's section
	chunkRadius int32
	hidden      *map[int32]struct{}
	pct         int32
	changedAt   uint64
}

func (s *Server) trackingTick() uint64 { return s.ticksRun.Load() + 1 }

func (t *trackingStamp) read(w *world.World, x, y, z float64, chunkRadius int32, hidden *map[int32]struct{}, pct int32, tick uint64) uint64 {
	sx, sy, sz := int32(math.Floor(x))>>4, int32(math.Floor(y))>>4, int32(math.Floor(z))>>4
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.set || t.w != w || t.sx != sx || t.sy != sy || t.sz != sz || t.chunkRadius != chunkRadius || t.hidden != hidden || t.pct != pct {
		t.set, t.w, t.sx, t.sy, t.sz, t.chunkRadius, t.hidden, t.pct = true, w, sx, sy, sz, chunkRadius, hidden, pct
		t.changedAt = tick
	}
	return t.changedAt
}

func (t *trackingStamp) invalidate() {
	t.mu.Lock()
	t.set = false
	t.mu.Unlock()
}

// The caller holds s.mu for reading.
func (s *Server) trackingWatchersLocked() []trackingWatcher {
	watchers := make([]trackingWatcher, 0, len(s.clients))
	tick := s.trackingTick()
	pct := s.entityBroadcastRange.Load()
	for _, c := range s.clients {
		if c.player == nil {
			continue
		}
		watchers = append(watchers, newTrackingWatcher(c, tick, pct))
	}
	return watchers
}

func newTrackingWatcher(c *client, tick uint64, pct int32) trackingWatcher {
	pos := c.player.Position()
	radius := c.chunkRadius()
	return trackingWatcher{
		c: c, x: pos.X, z: pos.Z, chunkRadius: radius,
		changedAt: c.tracking.read(c.theWorld(), pos.X, pos.Y, pos.Z, radius, c.hidden.Load(), pct, tick),
	}
}

func (s *Server) trackingWatchers() []trackingWatcher {
	s.mu.RLock()
	watchers := s.trackingWatchersLocked()
	s.mu.RUnlock()
	return watchers
}

func sendShows(shows []outbound, showTos []showTo) {
	for i, show := range shows {
		showTos[i].c.sendOutboundIn(showTos[i].w, show)
	}
}

func (s *Server) tickSurvival() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	s.crammers.built, s.crammers.clients = false, clients
	s.mapHolders.built, s.mapHolders.clients = false, slices.Clone(clients)

	for _, c := range clients {
		if c.keepAlive == nil {
			continue
		}
		if c.equipmentDue.Swap(false) {
			c.broadcastEquipment()
		}
		c.tickInventoryAdvancements()
		c.tickAttackStrength()
		c.tickVitals()
		c.tickStats()
		c.tickAttributes()
		c.tickScoreCriteria()
		c.tickOpenWindow()
		c.tickLodestoneCompasses()
		c.tickMaps()
		c.updateSwimming()
		c.updateFallFlying()
		c.tickSpinAttack()
		c.tickCamera()
		c.tickDig()
		c.tickDemo()
		c.flushBlockAck()
		c.tickFlying()
		c.tickLocationAdvancements()
		c.flushAdvancements()
	}
}

func (s *Server) tickTime() {
	s.world.TickTime()
	now, _ := s.world.Time()
	for _, dim := range s.allDims() {
		if dim.plugin {
			dim.w.TickTime()
			dimNow, _ := dim.w.Time()
			dim.w.ExpireTickets(dimNow)
			continue
		}
		dim.w.ExpireTickets(now)
	}
	s.tickScheduled()
}

func (s *Server) tickScheduled() {
	now, _ := s.world.Time()
	s.scheduled.Tick(now, s.runScheduled)
}

func (s *Server) tickTimeSync() {
	n := s.ticksRun.Load()
	if s.timeSyncTicks == 0 || n-s.lastTimeSync < s.timeSyncTicks {
		return
	}
	s.lastTimeSync = n
	s.broadcastLevel(s.world, protocol.IDPlayUpdateTime, updateTimePayload(s.world))
	for _, d := range s.allDims() {
		if d.plugin {
			s.broadcastLevel(d.w, protocol.IDPlayUpdateTime, updateTimePayload(d.w))
		}
	}
}

func (s *Server) tickPlayerLatency() {
	n := s.ticksRun.Load()
	if n-s.lastPlayerInfo < playerLatencyTicks {
		return
	}
	s.lastPlayerInfo = n
	s.mu.RLock()
	players := make([]*player.Player, 0, len(s.clients))
	for _, c := range s.clients {
		if c.player != nil {
			players = append(players, c.player)
		}
	}
	s.mu.RUnlock()
	if len(players) > 0 {
		s.broadcast(protocol.IDPlayPlayerInfoUpdate, playerInfoLatency(players))
	}
}

func updateTimePayload(w *world.World, clocks ...string) []byte {
	worldAge, views := w.ClockViews(clocks...)
	var b protocol.Buffer
	b.PutI64(worldAge)
	b.PutVarInt(int32(len(views)))
	for _, view := range views {
		b.PutVarInt(registry.MustID("minecraft:world_clock", view.Name))
		b.PutVarLong(view.Total)
		b.PutF32(view.Fraction)
		b.PutF32(view.Rate)
	}
	return b.Bytes()
}

func (s *Server) tickKeepAlives(now time.Time) {
	if s.keepAliveNow != nil {
		now = s.keepAliveNow()
	}
	s.tickConfigKeepAlives(now)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	for _, c := range clients {
		if c.keepAlive == nil || c.keepAlive.failure() != nil {
			continue
		}
		if err := c.keepAlive.tick(now,
			time.Duration(s.keepAliveInterval.Load()),
			time.Duration(s.keepAliveTimeout.Load()),
			c.sendPlayKeepAlive); err != nil {
			c.keepAlive.setFailure(err)
			c.disconnectAfterDrain(protocol.Text{Translate: "disconnect.timeout"})
		}
		c.tickRateLimit()
		c.tickIdle()
	}
}

func (s *Server) endPluginTick(start time.Time) {
	if s.plugins != nil && s.plugins.Has(pluginruntime.ServerTickEnd) {
		mspt := float64(0)
		if !start.IsZero() {
			mspt = float64(time.Since(start)) / 1e6
		}
		s.plugins.Fire(&plugin.ServerTickEndEvent{Tick: s.plugins.Current(), MSPT: mspt})
	}
}
