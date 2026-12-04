package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type HurtGate interface {
	Listening() bool
	Ask(*HurtProbe)
}

type BarterGate interface {
	Listening() bool
	Ask(m *Mob, input protocol.ItemStack, outcome []protocol.ItemStack) []protocol.ItemStack
}

type HurtProbe struct {
	Mob     *Mob
	Type    registry.DamageType
	CauseID int32
	Direct  uuid.UUID
	Amount  float64
	Final   float64
	Cancel  bool
}

type HurtResult struct {
	BodyHurt bool
	Accepted bool
	Softened bool
}

type HurtSource struct {
	ID               int32
	UUID             uuid.UUID
	Living           bool
	Player, Creative bool
}

func (s HurtSource) livingID() int32 {
	if !s.Living {
		return 0
	}
	return s.ID
}

type hurtContext struct {
	causeID       int32
	direct        uuid.UUID
	effectiveness float64
}

func (m *Mob) previewHurt(amount float64, damageType registry.DamageType, effectiveness float64) float64 {
	if m.Type == TypeWolf && m.WearsWolfArmor() && !damageType.InTag(registry.DamageTypeTagIDBypassesWolfArmor) {
		return 0
	}
	if !rules.ArmourBypassed(damageType) {
		amount = m.armouredBy(amount, effectiveness)
	}
	return max(m.afterResistance(amount, damageType)-m.Absorption, 0)
}

func (m *Mob) askHurt(amount float64, damageType registry.DamageType, ctx hurtContext) (float64, bool) {
	p := &HurtProbe{Mob: m, Type: damageType, CauseID: ctx.causeID, Direct: ctx.direct, Amount: amount,
		Final: m.previewHurt(amount, damageType, ctx.effectiveness)}
	m.Gate.Ask(p)
	if p.Cancel || p.Amount <= 0 || m.Dead {
		return 0, false
	}
	return p.Amount, true
}
