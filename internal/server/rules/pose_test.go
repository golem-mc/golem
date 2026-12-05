package rules

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func vanillaOrderPlayerPose(desired Pose, free bool, fit func(Pose) bool) (Pose, bool) {
	if !fit(protocol.PoseSwimming) {
		return desired, false
	}
	if free || fit(desired) {
		return desired, true
	}
	if fit(protocol.PoseSneaking) {
		return protocol.PoseSneaking, true
	}
	return protocol.PoseSwimming, true
}

func TestPlayerPoseMatchesVanillaOrder(t *testing.T) {
	desiredPoses := []Pose{
		protocol.PoseStanding, protocol.PoseSleeping, protocol.PoseFallFlying,
		protocol.PoseSwimming, protocol.PoseSpinAttack, protocol.PoseSneaking,
		protocol.PoseDying,
	}
	sw := PlayerDimensionsOf(protocol.PoseSwimming)
	for _, desired := range desiredPoses {
		d := PlayerDimensionsOf(desired)
		covers := d.Width >= sw.Width && d.Height >= sw.Height
		for mask := range 8 {
			swimFits, desiredFits, crouchFits := mask&1 != 0, mask&2 != 0, mask&4 != 0
			switch desired {
			case protocol.PoseSwimming:
				desiredFits = swimFits
			case protocol.PoseSneaking:
				desiredFits = crouchFits
			}
			if covers && desiredFits && !swimFits {
				continue
			}
			fit := func(p Pose) bool {
				switch p {
				case protocol.PoseSwimming:
					return swimFits
				case protocol.PoseSneaking:
					return crouchFits
				case desired:
					return desiredFits
				}
				t.Fatalf("desired %d: fit asked of pose %d", desired, p)
				return false
			}
			for _, free := range []bool{false, true} {
				wantPose, wantOK := vanillaOrderPlayerPose(desired, free, fit)
				gotPose, gotOK := PlayerPose(desired, free, fit)
				if gotPose != wantPose || gotOK != wantOK {
					t.Errorf("desired %d, free %v, swim %v desired %v crouch %v: got (%d, %v), want (%d, %v)",
						desired, free, swimFits, desiredFits, crouchFits, gotPose, gotOK, wantPose, wantOK)
				}
			}
		}
	}
}
