package entity

import "testing"

func TestHeadRotationLimitsFollowParentKind(t *testing.T) {
	for _, tc := range []struct {
		kind MobType
		xRot float32
		yRot float32
	}{
		{TypeGuardian, 180, 75},
		{TypeElderGuardian, 180, 75},
		{TypeCamel, 40, 30},
		{TypeCamelHusk, 40, 30},
	} {
		m := NewMob(tc.kind, 1, 0, 0, 0, 1)
		if got := m.maxHeadXRot(); got != tc.xRot {
			t.Errorf("%v maxHeadXRot = %v, want %v", tc.kind, got, tc.xRot)
		}
		if got := m.maxHeadYRot(); got != tc.yRot {
			t.Errorf("%v maxHeadYRot = %v, want %v", tc.kind, got, tc.yRot)
		}
	}
}
