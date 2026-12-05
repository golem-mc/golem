package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
)

type Pose = int32

type PlayerDimensions struct {
	Width     float64
	Height    float64
	EyeHeight float64
}

func (d PlayerDimensions) Scaled(s float64) PlayerDimensions {
	if s == 1 {
		return d
	}
	f := float32(s)
	return PlayerDimensions{
		Width:     float64(float32(d.Width) * f),
		Height:    float64(float32(d.Height) * f),
		EyeHeight: float64(float32(d.EyeHeight) * f),
	}
}

const MaxPlayerHalfWidth = float64(float32(0.6) * 16 / 2)

var playerPoseDimensions = map[Pose]PlayerDimensions{
	protocol.PoseStanding:   {Width: 0.6, Height: 1.8, EyeHeight: 1.62},
	protocol.PoseSleeping:   {Width: 0.2, Height: 0.2, EyeHeight: 0.2},
	protocol.PoseFallFlying: {Width: 0.6, Height: 0.6, EyeHeight: 0.4},
	protocol.PoseSwimming:   {Width: 0.6, Height: 0.6, EyeHeight: 0.4},
	protocol.PoseSpinAttack: {Width: 0.6, Height: 0.6, EyeHeight: 0.4},
	protocol.PoseSneaking:   {Width: 0.6, Height: 1.5, EyeHeight: 1.27},
}

var standingPlayerDimensions = playerPoseDimensions[protocol.PoseStanding]

type DismountPose struct {
	Dims PlayerDimensions
}

var PlayerDismountPoses = []DismountPose{
	{Dims: PlayerDimensionsOf(protocol.PoseStanding)},
	{Dims: PlayerDimensionsOf(protocol.PoseSneaking)},
	{Dims: PlayerDimensionsOf(protocol.PoseSwimming)},
}

func PlayerDimensionsOf(pose Pose) PlayerDimensions {
	if dims, ok := playerPoseDimensions[pose]; ok {
		return dims
	}
	return standingPlayerDimensions
}

func PlayerEyeHeight(pose Pose) float64 {
	return PlayerDimensionsOf(pose).EyeHeight
}

func DesiredPose(sleeping, swimming, fallFlying, spinAttack, sneaking, flying bool) Pose {
	switch {
	case sleeping:
		return protocol.PoseSleeping
	case swimming:
		return protocol.PoseSwimming
	case fallFlying:
		return protocol.PoseFallFlying
	case spinAttack:
		return protocol.PoseSpinAttack
	case sneaking && !flying:
		return protocol.PoseSneaking
	default:
		return protocol.PoseStanding
	}
}

func PlayerPose(desired Pose, free bool, fit func(Pose) bool) (pose Pose, decided bool) {
	d, sw := PlayerDimensionsOf(desired), PlayerDimensionsOf(protocol.PoseSwimming)
	covers := d.Width >= sw.Width && d.Height >= sw.Height
	if !free && covers && fit(desired) {
		return desired, true
	}
	if !fit(protocol.PoseSwimming) {
		return desired, false
	}
	if free || !covers && fit(desired) {
		return desired, true
	}

	if fit(protocol.PoseSneaking) {
		return protocol.PoseSneaking, true
	}
	return protocol.PoseSwimming, true
}
