package server

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"log/slog"
	"sync"
)

type saveGroup struct {
	mu      sync.Mutex
	running int
	idle    *sync.Cond

	parked func()
}

func (g *saveGroup) Go(f func()) {
	g.mu.Lock()
	g.running++
	g.mu.Unlock()
	go func() {
		defer g.done()
		f()
	}()
}

func (g *saveGroup) done() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running--; g.running == 0 && g.idle != nil {
		g.idle.Broadcast()
	}
}

func (g *saveGroup) Wait() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.idle == nil {
		g.idle = sync.NewCond(&g.mu)
	}
	for g.running > 0 {
		if g.parked != nil {
			g.parked()
		}
		g.idle.Wait()
	}
}

func (s *Server) tickAutoSave() {
	ticks := s.autoSaveTicks.Load()
	if ticks <= 0 || int64(s.ticksRun.Load()-s.lastSaveTick)+1 < ticks {
		return
	}
	if !s.savingMu.TryLock() {
		return // the last save is still writing, or /save-off holds it; due again next tick
	}
	s.lastSaveTick = s.ticksRun.Load() + 1
	flush := s.autoSaveSnapshot(false)
	if s.hasTickClock() && !s.asyncAutoSave.Load() {
		flush()
		s.saveServerData()
		s.savingMu.Unlock()
		return
	}
	// Read under savingMu, which /save-off takes to write savingOff.
	s.saveServerData()
	s.bgSave.Go(func() {
		defer s.savingMu.Unlock()
		flush()
	})
}

func (s *Server) hasTickClock() bool {
	s.tickClockMu.RLock()
	defer s.tickClockMu.RUnlock()
	return s.tickClock != nil
}

func (s *Server) autoSave() {
	s.savingMu.Lock()
	defer s.savingMu.Unlock()
	s.autoSaveSnapshot(false)()
	s.saveServerData()
}

// Hold savingMu while taking the snapshot.
func (s *Server) autoSaveSnapshot(force bool) (flush func()) {
	slog.Debug("Autosave started")
	s.mgmt.SaveStarted()
	players := s.snapshotOnlinePlayers()
	var writes []mobWrite
	off := s.savingOff && !force
	if !off {
		writes = s.snapshotMobs()
	}
	dims := s.allDims()
	if !off {
		s.fireWorldSaves(dims)
	}
	return func() {
		s.writePlayers(players)
		if !off {
			s.writeMobs(writes)
			for _, dim := range dims {
				if force {
					dim.w.DrainSaves()
				}
				dim.w.Save()
			}
		}
		slog.Debug("Autosave finished")
		if !force {
			s.mgmt.SaveCompleted()
		}
	}
}

func (s *Server) saveServerData() {
	if !s.savingOff {
		s.saveBorders()
		s.saveRaids()
		s.saveDragonFights()
	}
	s.storages.Save()
	s.entityData.Save()
	s.maps.Save()
	s.randomSequences.Save()
	s.stopwatches.Save()
	s.traderData.Save()
	s.scheduled.Save()
	s.bossBars.Save()
	s.saveScoreboard()
}

func (s *Server) saveBorders() {
	for _, d := range s.allDims() {
		d.w.SaveBorder(d.border)
	}
}

func (s *Server) snapshotOnlinePlayers() []playerWrite {
	s.mu.RLock()
	connected := s.clientsLocked()
	s.mu.RUnlock()
	writes := make([]playerWrite, 0, len(connected))
	for _, c := range connected {
		c.saveMu.Lock()
		if c.leaving.Load() {
			c.saveMu.Unlock()
			continue
		}
		if w, ok := c.snapshotPlayerData(c.savedVehicle(false), s.savedPearlTags(c.player.UUID)); ok {
			writes = append(writes, w)
		}
		c.saveMu.Unlock()
	}
	return writes
}

func (s *Server) writePlayers(writes []playerWrite) {
	for _, w := range writes {
		if err := s.players.write(w); err != nil {
			slog.Error("could not save player data", "player", w.id, "error", err)
		}
	}
}

func (s *Server) SaveAll(flush bool) bool {
	// Wait for an in-flight save before writing the level.
	s.savingMu.Lock()
	write := s.autoSaveSnapshot(true)
	if !flush && (!s.hasTickClock() || s.asyncAutoSave.Load()) {
		s.saveAllData()
		s.mgmt.SaveCompleted()
		s.bgSave.Go(func() {
			defer s.savingMu.Unlock()
			write()
		})
		return true
	}
	defer s.savingMu.Unlock()
	write()
	s.saveAllData()
	s.mgmt.SaveCompleted()
	if flush {
		for _, name := range []string{"world", "DIM-1", "DIM1"} {
			slog.Info("ThreadedAnvilChunkStorage (" + name + "): All chunks are saved")
		}
		slog.Info("ThreadedAnvilChunkStorage: All dimensions are saved")
	}
	return true
}

func (s *Server) saveAllData() {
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
}

func (s *Server) SetSaving(on bool) bool {
	s.savingMu.Lock()
	defer s.savingMu.Unlock()
	changed := s.savingOff == on
	s.savingOff = !on
	return changed
}

func (s *Server) sendLowDiskSpaceWarning() {
	slog.Warn("Low disk space! Might not be able to save the world.")
	for _, c := range s.playerClients() {
		if s.ops.Level(c.player.UUID) >= command.PermLevelAdmins {
			c.send(protocol.IDPlayLowDiskSpaceWarning, nil)
		}
	}
}
