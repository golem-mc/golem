package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func IsHarness(stack protocol.ItemStack) bool {
	return !stack.Empty() && registry.Item(stack.ItemID).InTag(registry.ItemTagIDHarnesses)
}

func (m *Mob) WearsHarness() bool { return IsHarness(m.Body) }

func (m *Mob) canTakeHarness() bool {
	return m.Type == TypeHappyGhast && m.Alive() && !m.IsBaby() && m.Body.Empty()
}

func (m *Mob) EquipHarness(stack protocol.ItemStack) bool {
	if !IsHarness(stack) || !m.canTakeHarness() {
		return false
	}
	stack.Count = 1
	m.SetEquipment(6, stack)
	m.BodyDropChance = guaranteedDropChance
	return true
}

const (
	happyGhastStillTicks = 10
	happyGhastStillGrace = 60
	happyGhastLeashTicks = 5
)

func (m *Mob) StaysStill() bool { return m.stillTimeout > 0 }

func (m *Mob) IsLeashHolder() bool { return m.leashHolder }

func (m *Mob) notifyQuadLeash(afterGhast bool) {
	if afterGhast {
		m.quadLeashAfter = true
		return
	}
	m.leashHolderTime = happyGhastLeashTicks
}

func (m *Mob) happyGhastLeashStep() {
	if m.leashHolderTime > 0 {
		m.leashHolderTime--
	}
	m.SetMetadataLeashHolder(m.leashHolderTime > 0)
	if m.quadLeashAfter {
		m.leashHolderTime = happyGhastLeashTicks
		m.quadLeashAfter = false
	}
}

func (m *Mob) PlayerBoarded() registry.Sound {
	if m.Type != TypeHappyGhast {
		return registry.SoundNone
	}
	m.SetMetadataStillTimeout(0)
	if !m.sharedSeatOccupied && len(m.PassengerIDs()) == 1 {
		return registry.SoundEntityHappyGhastHarnessGogglesDown
	}
	return registry.SoundNone
}

func (m *Mob) PlayerLeft() registry.Sound {
	if m.Type != TypeHappyGhast {
		return registry.SoundNone
	}
	m.SetMetadataStillTimeout(happyGhastStillTicks)
	if m.clearHappyGhastHomeAfterDismount() {
		return registry.SoundEntityHappyGhastHarnessGogglesUp
	}
	return registry.SoundNone
}

func (m *Mob) SetSharedSeatOccupied(occupied bool) registry.Sound {
	if m.Type != TypeHappyGhast || m.sharedSeatOccupied == occupied {
		return registry.SoundNone
	}
	m.sharedSeatOccupied = occupied
	if occupied && !m.isVehicle() {
		return registry.SoundEntityHappyGhastHarnessGogglesDown
	}
	if !occupied && m.clearHappyGhastHomeAfterDismount() {
		return registry.SoundEntityHappyGhastHarnessGogglesUp
	}
	return registry.SoundNone
}

func (m *Mob) happyGhastHasPassengers() bool { return m.sharedSeatOccupied || m.isVehicle() }

func (m *Mob) clearHappyGhastHomeAfterDismount() bool {
	if m.Type != TypeHappyGhast || m.happyGhastHasPassengers() {
		return false
	}
	m.home = homeState{}
	return true
}

func (m *Mob) happyGhastHomeStep() {
	if m.leashed() || m.happyGhastHasPassengers() {
		return
	}
	radius := int32(32)
	if !m.IsBaby() && m.Body.Empty() {
		radius = 64
	}
	c := m.cell()
	if x, y, z, oldRadius, ok := m.HomeRestriction(); ok && oldRadius == radius {
		dx, dy, dz := float64(c.X)-float64(x), float64(c.Y)-float64(y), float64(c.Z)-float64(z)
		reach := float64(radius + 16)
		if dx*dx+dy*dy+dz*dz < reach*reach {
			return
		}
	}
	m.RestrictTo(c.X, c.Y, c.Z, radius)
}

func (m *Mob) happyGhastStillStep(players []Player) {
	if m.stillTimeout > 0 && m.Age > happyGhastStillGrace {
		m.SetMetadataStillTimeout(m.stillTimeout - 1)
	}
	if m.playerAboveGhast(players) {
		m.SetMetadataStillTimeout(happyGhastStillTicks)
	}
}

func (m *Mob) playerAboveGhast(players []Player) bool {
	minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
	boxMinX, boxMinY, boxMinZ := minX-1, maxY-1e-5, minZ-1
	boxMaxX, boxMaxY, boxMaxZ := maxX+1, maxY+(maxY-minY)/2, maxZ+1
	for _, p := range players {
		if p.Spectator || p.Dead || p.OnHappyGhast {
			continue
		}
		if p.X >= boxMinX && p.X < boxMaxX && p.Y >= boxMinY && p.Y < boxMaxY && p.Z >= boxMinZ && p.Z < boxMaxZ {
			return true
		}
	}
	return false
}

func (m *Mob) happyGhastHealStep(w World) {
	if m.Age%20 != 0 || !m.Alive() || m.Health >= m.healthCap() {
		return
	}
	c := m.cell()
	period := 600
	if w.InClouds(m.X, m.Y, m.Z, m.BbHeight()) || w.PrecipitatesAt(c.X, c.Y, c.Z) {
		period = 20
	}
	if m.Age%period == 0 {
		m.heal(1)
	}
}

func (m *Mob) happyGhastStep(w World, players []Player) {
	m.happyGhastLeashStep()
	m.happyGhastStillStep(players)
	m.happyGhastHealStep(w)
}
