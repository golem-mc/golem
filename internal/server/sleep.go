package server

import (
	"math"
	"slices"
	"strconv"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

const sleepTicksToSkip = 100

const sleepTicksAfterWake = 110

func sleepingPercentage(w *world.World) int {
	return int(w.IntRule(world.RulePlayersSleeping))
}

func sleepersNeeded(active, percentage int) int {
	needed := max(int(math.Ceil(float64(float32(active)*float32(percentage)/100.0))), 1)
	return needed
}

func (s *Server) updateSleepingPlayerList() {
	for _, d := range s.allDims() {
		if s.recountSleepers(d) {
			s.announceSleepStatus(d)
		}
	}
}

func (s *Server) recountSleepers(d *dimension) bool {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	// Take sleepMu before the players' locks.
	s.sleepMu.Lock()
	defer s.sleepMu.Unlock()
	active, sleeping, present := 0, 0, 0
	for _, c := range clients {
		if c.keepAlive == nil || c.theWorld() != d.w {
			continue
		}
		present++
		if c.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		active++
		if c.player.Sleep().Lying {
			sleeping++
		}
	}
	if present == 0 {
		return false
	}

	wasActive, wasSleeping := d.sleepStatus.active, d.sleepStatus.sleeping
	d.sleepStatus = sleepCounts{active: active, sleeping: sleeping}

	if wasSleeping <= 0 && sleeping <= 0 {
		return false
	}
	return wasActive != active || wasSleeping != sleeping
}

func (s *Server) announceSleepStatus(d *dimension) {
	pct := sleepingPercentage(d.w)
	if pct > 100 {
		return
	}
	s.sleepMu.Lock()
	active, sleeping := d.sleepStatus.active, d.sleepStatus.sleeping
	s.sleepMu.Unlock()

	var message protocol.Text
	if sleeping >= sleepersNeeded(active, pct) {
		message = protocol.Text{Translate: "sleep.skipping_night"}
	} else {
		message = protocol.Text{
			Translate: "sleep.players_sleeping",
			With: []protocol.Text{
				{Text: strconv.Itoa(sleeping)},
				{Text: strconv.Itoa(sleepersNeeded(active, pct))},
			},
		}
	}
	s.broadcastWorld(d.w, protocol.IDPlaySystemChat, systemChatPayload(message, true))
}

// Hold lookMu through the pose and its packets, taking bedMu before claiming the bed.
func (c *client) startSleeping(w *world.World, x, y, z int32, bed registry.Block, canSetSpawn bool) bool {
	c.dismountBoat(false)
	c.dismountMinecart(false)
	c.dismountCushion(false)

	// Read the rule before taking lookMu or bedMu.
	cannotPass := sleepingPercentage(c.theWorld()) > 100
	c.lookMu.Lock()
	c.srv.bedMu.Lock()
	height, ok := rules.BedSleepHeight(w, x, y, z)
	if !ok || bedOccupiedNow(w, x, y, z) {
		c.srv.bedMu.Unlock()
		c.lookMu.Unlock()
		return false
	}
	pos := c.player.Position()
	pos.X, pos.Y, pos.Z = float64(x)+0.5, float64(y)+height+0.125, float64(z)+0.5
	c.player.SetSleep(player.Sleep{Lying: true, X: x, Y: y, Z: z})
	c.resetStat(player.Custom(registry.CustomStatTimeSinceRest))
	c.player.SetPosition(pos)
	look := c.player.Appearance()
	c.refreshPose(&look)
	c.player.SetAppearance(look)
	c.tellObserversTeleported()
	if cannotPass {
		c.send(protocol.IDPlaySystemChat,
			systemChatPayload(protocol.Text{Translate: "sleep.not_possible"}, true))
	}
	c.srv.updateSleepingPlayerList()
	c.srv.setBedOccupied(w, x, y, z, true)
	c.srv.broadcastWorld(w, protocol.IDPlayEntityMetadata, playerMetadata(c.player, true))
	c.srv.bedMu.Unlock()
	c.lookMu.Unlock()
	c.awardStat(player.Custom(rules.SleptInBedStat(bed)), 1)
	if canSetSpawn {
		c.sleptInBedAdvancements()
	}
	return true
}

func (c *client) stopSleeping(forceful, updateSleepers bool) {
	c.pluginBedLeave()
	ticks := 100
	if forceful {
		ticks = 0
	}
	c.lookMu.Lock()
	var sl player.Sleep
	c.player.UpdateSleep(func(s *player.Sleep) {
		sl = *s
		if s.Lying {
			*s = player.Sleep{Ticks: ticks}
		}
	})
	if !sl.Lying {
		c.lookMu.Unlock()
		return
	}
	w := c.theWorld()

	c.srv.broadcastWorld(w, protocol.IDPlayEntityAnimation,
		entityAnimationPayload(c.player.EntityID, protocol.AnimationLeaveBed))

	x, y, z := sl.X, sl.Y, sl.Z
	pos := c.player.Position()
	state := w.BlockAt(x, y, z)
	if bed := registry.BlockOf(state); bed.InGroup(registry.GroupBed) {
		if rules.BedRuleOf(w.DimensionTypeName(), bed).DestroyOnLeave && bed == registry.BlockStrawBed {
			c.srv.destroyStrawBed(w, x, y, z)
		}
		if facing := registry.StateValue(state, registry.PropFacing); facing != "" {
			sx, sy, sz, yaw := standUpPosition(w, x, y, z, facing, pos.Yaw)
			pos.X, pos.Y, pos.Z = sx, sy, sz
			pos.Yaw, pos.Pitch = yaw, 0
		}
	}
	sync := c.placeAt(pos)
	c.tellObserversTeleported()

	look := c.player.Appearance()
	c.refreshPose(&look)
	c.player.SetAppearance(look)

	if updateSleepers {
		c.srv.updateSleepingPlayerList()
	}
	c.send(protocol.IDPlaySyncPosition, sync)
	if registry.BlockOf(w.BlockAt(x, y, z)).InGroup(registry.GroupBed) {
		c.srv.setBedOccupied(w, x, y, z, false)
	}
	c.srv.broadcastWorld(w, protocol.IDPlayEntityMetadata, sleepEndMetadata(c.player))
	c.lookMu.Unlock()
}

func (s *Server) setBedOccupied(w *world.World, x, y, z int32, occupied bool) {
	state := w.BlockAt(x, y, z)
	if !registry.BlockOf(state).InGroup(registry.GroupBed) {
		return
	}
	if registry.StateBool(state, registry.PropOccupied) == occupied {
		return
	}
	newState, ok := registry.WithBool(state, registry.PropOccupied, occupied)
	if !ok {
		return
	}
	w.SetBlock(x, y, z, newState)
	s.markChanged(w, x, y, z)
	s.blockChanged(w, x, y, z, state)
}

func bedOccupiedNow(w *world.World, x, y, z int32) bool {
	state := w.BlockAt(x, y, z)
	return registry.BlockOf(state).InGroup(registry.GroupBed) && registry.StateBool(state, registry.PropOccupied)
}

func (c *client) monsterNearBed(w *world.World, x, y, z int32) bool {
	herd := c.srv.herdOf(w)
	c.srv.mobsMu.Lock()
	defer c.srv.mobsMu.Unlock()

	cx, cy, cz := float64(x)+0.5, float64(y), float64(z)+0.5
	minX, minY, minZ := cx-8, cy-5, cz-8
	maxX, maxY, maxZ := cx+8, cy+5, cz+8
	vitals := c.player.Vitals()
	mode := c.player.GameMode()
	sleeper := &entity.Player{EntityID: c.player.EntityID, UUID: c.player.UUID, Dead: vitals.Dead,
		Huntable: !vitals.Dead && mode != protocol.GameModeCreative && mode != protocol.GameModeSpectator}
	near := func(m *entity.Mob) bool {
		if !m.PreventsRest(w, sleeper) {
			return false
		}
		bx0, by0, bz0, bx1, by1, bz1 := m.BlastBox()
		return bx0 <= maxX && bx1 >= minX && by0 <= maxY && by1 >= minY && bz0 <= maxZ && bz1 >= minZ
	}
	if slices.ContainsFunc(herd.herd, near) {
		return true
	}
	for _, corpse := range herd.dying {
		if near(corpse.ent.mob) {
			return true
		}
	}
	return false
}

func (s *Server) tickSleeping() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	for _, d := range s.allDims() {
		s.passNight(d, clients)
	}

	for _, c := range clients {
		if c.keepAlive == nil {
			continue
		}
		c.player.UpdateSleep(func(s *player.Sleep) {
			if !s.Lying && s.Ticks > 0 {
				s.Ticks++
				if s.Ticks >= sleepTicksAfterWake {
					s.Ticks = 0
				}
			}
		})
	}

	for _, c := range clients {
		if c.keepAlive == nil {
			continue
		}
		w := c.theWorld()
		sl := c.player.Sleep()
		if !sl.Lying {
			continue
		}
		if _, ok := rules.BedSleepHeight(w, sl.X, sl.Y, sl.Z); !ok {
			c.stopSleeping(true, true)
			continue
		}
		c.player.UpdateSleep(func(s *player.Sleep) {
			if s.Lying && s.Ticks < sleepTicksToSkip {
				s.Ticks++
			}
		})
		if w.BrightOutside() {
			c.stopSleeping(false, true)
		}
	}
}

func (s *Server) passNight(d *dimension, clients []*client) {
	w := d.w
	pct := sleepingPercentage(w)
	s.sleepMu.Lock()
	enough := d.sleepStatus.sleeping >= sleepersNeeded(d.sleepStatus.active, pct)
	s.sleepMu.Unlock()
	if !enough {
		return
	}
	deep := 0
	for _, c := range clients {
		if c.theWorld() != w {
			continue
		}
		if c.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		if sl := c.player.Sleep(); sl.Lying && sl.Ticks >= sleepTicksToSkip {
			deep++
		}
	}
	s.sleepMu.Lock()
	needed := sleepersNeeded(d.sleepStatus.active, pct)
	s.sleepMu.Unlock()
	if deep < needed {
		return
	}
	if clock, ok := w.DefaultClock(); ok && w.BoolRule(world.RuleAdvanceTime) {
		// Send the clock jump before the wake packets.
		s.skipClock(w, plugin.SkipNight, func() bool { w.WakeUpFromSleep(clock); return true })
		s.broadcastLevel(w, protocol.IDPlayUpdateTime, updateTimePayload(w, clock))
	}
	s.wakeUpAllPlayers(d, clients)
	if w.BoolRule(world.RuleAdvanceWeather) && w.IsRaining() && s.resetWeatherAllowed(d) {
		w.ResetWeatherCycle()
	}
}

func (s *Server) wakeUpAllPlayers(d *dimension, clients []*client) {
	s.sleepMu.Lock()
	d.sleepStatus.sleeping = 0
	s.sleepMu.Unlock()
	for _, c := range clients {
		if c.theWorld() == d.w && c.player.Sleep().Lying {
			c.stopSleeping(false, false)
		}
	}
}

func standUpPosition(w *world.World, x, y, z int32, facing string, yaw float32) (sx, sy, sz float64, wyaw float32) {
	fd, known := facingDelta[facing]
	if !known {
		fd = facingDelta["south"]
	}
	if sx, sy, sz, ok := rules.BedStandUpSpot(w, x, y, z, [2]int32{fd[0], fd[1]}, yaw); ok {
		return sx, sy, sz, wakeYaw(x, z, sx, sz)
	}
	sx, sy, sz = float64(x)+0.5, float64(y)+1.1, float64(z)+0.5
	return sx, sy, sz, wakeYaw(x, z, sx, sz)
}

func wakeYaw(bx, bz int32, sx, sz float64) float32 {
	dx, dz := float64(bx)+0.5-sx, float64(bz)+0.5-sz
	if dx == 0 && dz == 0 {
		return -90
	}
	return command.WrapDegrees(float32(math.Atan2(dz, dx)*180/math.Pi - 90))
}
