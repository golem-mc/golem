package entity

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestMobDimensionsRefreshAfterSizeAndPoseChanges(t *testing.T) {
	tests := []struct {
		kind   MobType
		change func(*Mob)
	}{
		{TypeSlime, func(m *Mob) { m.SetSize(4, true) }},
		{TypePhantom, func(m *Mob) { m.SetPhantomSize(5) }},
		{TypeSalmon, func(m *Mob) { m.SetSalmonVariant(SalmonLarge) }},
		{TypePufferfish, func(m *Mob) { m.SetPuffState(2) }},
		{TypeCamel, func(m *Mob) { m.SetMetadataCamelLastPose(-1) }},
		{TypeVillager, func(m *Mob) { m.SetMetadataSleeping(true) }},
		{TypeWarden, func(m *Mob) { m.SetMetadataWardenPose(protocol.PoseDigging) }},
		{TypeSniffer, func(m *Mob) { m.snifferTransition(SnifferDigging) }},
		{TypeGoat, func(m *Mob) { m.setLongJumpPose(true) }},
		{TypeGoat, func(m *Mob) { m.replaceLongJump(goatJump{posed: true}) }},
	}
	for _, tt := range tests {
		m := NewMob(tt.kind, 1, 0, 64, 0, 1)
		oldWidth, oldHeight := m.BbWidth(), m.BbHeight()
		tt.change(m)
		wantWidth, wantHeight := m.boxDimensions()
		if oldWidth == wantWidth && oldHeight == wantHeight {
			t.Fatalf("%s transition left the dimensions at %g by %g", tt.kind.Name(), oldWidth, oldHeight)
		}
		if width, height := m.BbWidth(), m.BbHeight(); width != wantWidth || height != wantHeight {
			t.Errorf("%s box = %g by %g, want %g by %g", tt.kind.Name(), width, height, wantWidth, wantHeight)
		}
	}
}

func TestMobLiteralDimensions(t *testing.T) {
	resolveKinds()
	m := &Mob{Type: TypeCow, BabyAge: BabyAgeStart}
	k := kindOf(TypeCow)
	if width, height := m.BbWidth(), m.BbHeight(); width != k.babyWidth || height != k.babyHeight {
		t.Errorf("literal mob box = %g by %g, want %g by %g", width, height, k.babyWidth, k.babyHeight)
	}
}
