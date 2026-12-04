package server

import (
	"fmt"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func beaconPropsAt(view windowView) [protocol.BeaconPropertyCount]int32 {
	var props [protocol.BeaconPropertyCount]int32
	if view.w == nil {
		return props
	}
	if be := view.w.w.BlockEntity(view.w.x, view.w.y, view.w.z); be != nil {
		be.Use(func(b *world.BlockEntity) {
			props = rules.BeaconProps(b.BeaconLevels, b.BeaconPrimary, b.BeaconSecondary)
		})
	}
	return props
}

// Hold the inventory lock across the window's property diff.
func (c *client) sendBeaconProperties(view windowView, props [protocol.BeaconPropertyCount]int32, force bool) error {
	if view.kind != windowBeacon || view.w == nil {
		return nil
	}
	for property, value := range props {
		if !force && view.w.SentBeacon[property] == value {
			continue
		}
		view.w.SentBeacon[property] = value
		if err := c.sendContainerProperty(view, int32(property), value); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) queueBeaconProperty(c *client, window *openWindow, property, value int32) {
	c.player.Inventory(func(*player.Inventory) {
		if c.openContainerWindow() != window {
			return
		}
		if window.SentBeacon[property] == value {
			return
		}
		window.SentBeacon[property] = value
		c.send(protocol.IDPlayContainerProperty, containerPropertyPayload(window.id, property, value))
	})
}

func readBeaconChoice(r *protocol.Reader) (effect int32, ok bool) {
	if !r.ReadBool() {
		return rules.NoBeaconEffect, r.Err() == nil
	}
	effect = r.ReadVarInt()
	if err := r.Err(); err != nil {
		return rules.NoBeaconEffect, false
	}
	if registry.MobEffectName(effect) == "" {
		return rules.NoBeaconEffect, false
	}
	return effect, true
}

func (c *client) handleSetBeaconEffect(r *protocol.Reader) error {
	primary, primaryRead := readBeaconChoice(r)
	secondary, secondaryRead := readBeaconChoice(r)
	if !primaryRead || !secondaryRead {
		err := r.Err()
		if err == nil {
			err = fmt.Errorf("unknown mob effect")
		}
		return c.decodeFailure("set_beacon", err)
	}

	view := c.currentView()
	if view.kind != windowBeacon || view.w == nil || view.be == nil {
		c.log.Debug("ignoring a set beacon effect outside a beacon window")
		return nil
	}
	if !c.containerStillOpen(view.w) {
		c.log.Debug("ignoring a set beacon effect on a window out of reach")
		return nil
	}

	// Lock order: inventory, block entity.
	var refused, beamLive bool
	c.player.Inventory(func(*player.Inventory) {
		var levels int
		view.be.Use(func(b *world.BlockEntity) { levels = b.BeaconLevels })
		if view.w.Menu[0].Empty() || !rules.BeaconValidateEffects(primary, secondary, levels) {
			refused = true
			return
		}
		view.be.Use(func(b *world.BlockEntity) {
			b.BeaconPrimary, b.BeaconSecondary = primary, secondary
			beamLive = b.BeaconBeamLive
			view.w.w.Touch(b.X, b.Y, b.Z)
		})
		view.w.Menu[0].Count--
		if view.w.Menu[0].Count <= 0 {
			view.w.Menu[0] = protocol.ItemStack{}
		}
	})
	if refused {
		return c.disconnect(fmt.Errorf("invalid beacon effects from %s", c.player.Name),
			protocol.Text{Translate: "multiplayer.disconnect.generic"})
	}

	if beamLive {
		payload := soundEffectIDAt(registry.SoundBlockBeaconPowerSelect,
			protocol.SoundCategoryBlock,
			float64(view.w.x)+0.5, float64(view.w.y)+0.5, float64(view.w.z)+0.5, 1.0, 1.0)
		c.srv.broadcastNear(view.w.w,
			float64(view.w.x)+0.5, float64(view.w.y)+0.5, float64(view.w.z)+0.5,
			soundRange(1), protocol.IDPlaySoundEffect, payload)
	}

	var sendErr error
	c.player.Inventory(func(inv *player.Inventory) {
		if err := c.sendContainerSlot(inv, view, 0, view.w.Menu[0]); err != nil {
			sendErr = err
			return
		}
		sendErr = c.sendBeaconProperties(view, beaconPropsAt(view), false)
	})
	return sendErr
}

func (s *Server) tickBeacon(w *world.World, be *world.BlockEntity, age int64) {
	x, y, z := be.X, be.Y, be.Z
	top := w.SurfaceHeight(x, z) + 1 // the first free Y: vanilla scans through it
	var prevLevels, levels int
	var primary, secondary int32
	var beamLive, scanDone bool
	base := w.MinY() - 1
	be.UseBeacon(func(b *world.BlockEntity) {
		scan := rules.BeaconScan{LastCheckY: b.BeaconScanCursor + base, HasSection: b.BeaconScanHas}
		scanDone = rules.BeaconScanStep(w, &scan, x, y, z, top)
		prevLevels = b.BeaconLevels
		if age%rules.BeaconUpdateTicks == 0 && b.BeaconBeamLive {
			if counted := rules.BeaconPyramidLevel(w, x, y, z, w.MinY()); counted != b.BeaconLevels {
				b.BeaconLevels = counted
				w.Touch(b.X, b.Y, b.Z)
			}
		}
		levels = b.BeaconLevels
		primary, secondary = b.BeaconPrimary, b.BeaconSecondary
		beamLive = b.BeaconBeamLive
		if scanDone {
			scan.LastCheckY = base
			b.BeaconBeamLive = scan.HasSection
		}
		b.BeaconScanCursor, b.BeaconScanHas = scan.LastCheckY-base, scan.HasSection
	})
	clearBeam := beamLive
	cycle := age%rules.BeaconUpdateTicks == 0

	if cycle && clearBeam && levels > 0 {
		if primary >= 0 {
			duration := rules.BeaconEffectDuration(levels)
			amplifier := rules.BeaconEffectAmplifier(levels, primary, secondary)
			lo, hi := rules.BeaconReachBounds(rules.BeaconRange(levels), w.Height(), x, y, z)
			s.mu.RLock()
			clients := s.clientsLocked()
			s.mu.RUnlock()
			for _, c := range clients {
				if c.theWorld() != w {
					continue
				}
				if c.player.GameMode() == protocol.GameModeSpectator {
					continue
				}
				pos := c.player.Position()
				if pos.X < lo[0]-rules.MaxPlayerHalfWidth || pos.X > hi[0]+rules.MaxPlayerHalfWidth ||
					pos.Z < lo[2]-rules.MaxPlayerHalfWidth || pos.Z > hi[2]+rules.MaxPlayerHalfWidth {
					continue
				}
				if b := c.bodyBoxAt(pos); !rules.BoxesIntersect(lo, hi, [3]float64{b[0], b[1], b[2]}, [3]float64{b[3], b[4], b[5]}) {
					continue
				}
				c.effectCause = effect.CauseBeacon
				c.AddEffect(effect.New(primary, duration, amplifier, true, true, true))
				if rules.BeaconAppliesSecondary(levels, primary, secondary) {
					c.effectCause = effect.CauseBeacon
					c.AddEffect(effect.New(secondary, duration, 0, true, true, true))
				}
			}
		}
		s.broadcastNear(w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, soundRange(1),
			protocol.IDPlaySoundEffect, soundEffectIDAt(registry.SoundBlockBeaconAmbient,
				protocol.SoundCategoryBlock,
				float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0))
	}
	if scanDone {
		if wasActive, isActive := prevLevels > 0, levels > 0; wasActive != isActive {
			sound := registry.SoundBlockBeaconActivate
			if !isActive {
				sound = registry.SoundBlockBeaconDeactivate
			}
			s.broadcastNear(w, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, soundRange(1),
				protocol.IDPlaySoundEffect, soundEffectIDAt(sound,
					protocol.SoundCategoryBlock,
					float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, 1.0, 1.0))
			if isActive {
				s.constructedBeacon(w, x, y, z, int32(levels))
			}
		}
	}
	if levels != prevLevels {
		s.tellBeaconLevels(w, x, y, z, levels)
	}
}

func (s *Server) tellBeaconLevels(w *world.World, x, y, z int32, levels int) {
	s.containerViewers(w, x, y, z, nil, func(c *client) {
		window := c.openContainerWindow()
		if window == nil || window.kind != windowBeacon {
			return
		}
		s.queueBeaconProperty(c, window, protocol.BeaconPropertyLevels, int32(levels))
	})
}

func (s *Server) constructedBeacon(w *world.World, x, y, z, levels int32) {
	lo := [3]float64{float64(x) - 10, float64(y) - 9, float64(z) - 10}
	hi := [3]float64{float64(x) + 10, float64(y) + 5, float64(z) + 10}
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	for _, c := range clients {
		if c.theWorld() != w || c.player.GameMode() == protocol.GameModeSpectator {
			continue
		}
		b := c.bodyBox()
		if rules.BoxesIntersect(lo, hi, [3]float64{b[0], b[1], b[2]}, [3]float64{b[3], b[4], b[5]}) {
			c.constructBeaconAdvancements(levels)
		}
	}
}
