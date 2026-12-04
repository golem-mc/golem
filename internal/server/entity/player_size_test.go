package entity

import (
	"testing"
)

func TestAPlayersStandingDimensions(t *testing.T) {
	if PlayerWidth != 0.6 {
		t.Errorf("PlayerWidth = %v, want the vanilla standing width of 0.6", PlayerWidth)
	}
	if PlayerHeight != 1.8 {
		t.Errorf("PlayerHeight = %v, want the vanilla standing height of 1.8", PlayerHeight)
	}
	if PlayerHalf != PlayerWidth/2 {
		t.Errorf("PlayerHalf = %v, want half of the width (%v)", PlayerHalf, PlayerWidth/2)
	}
}
