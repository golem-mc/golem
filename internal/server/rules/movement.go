package rules

import "github.com/golem-mc/golem/internal/server/player"

const movePacketBurst = 5

func MovedTooQuickly(movedSq, expectedSq float64, packets int, fallFlying bool, speed float64) bool {
	if packets > movePacketBurst {
		packets = 1
	}
	metersPerTick := float32(100)
	if fallFlying {
		metersPerTick = 300
	}
	budget := float64(metersPerTick * float32(packets))
	if speed > 1 {
		budget *= speed * speed
	}
	return movedSq-expectedSq > budget
}

type MoveCheck struct {
	Tick    uint64
	Anchor  [3]float64
	Packets int
}

func (m *MoveCheck) Reset(x, y, z float64) { m.Anchor = [3]float64{x, y, z} }

type MoveStep struct {
	Tick                       uint64
	Was, To                    player.Position
	TickRunning                bool
	MovementCheck, ElytraCheck bool
	FallFlying                 bool
	Spectator                  bool

	Speed float64

	Collides func() bool
}

type MoveVerdict struct {
	Refused bool

	TooQuick bool

	Back player.Position

	Delta [3]float64
}

func (m *MoveCheck) Judge(s MoveStep) MoveVerdict {
	if m.Tick != s.Tick {
		m.Tick, m.Packets = s.Tick, 0
		m.Anchor = [3]float64{s.Was.X, s.Was.Y, s.Was.Z}
	}
	if s.TickRunning {
		m.Packets++
		if s.MovementCheck && (!s.FallFlying || s.ElytraCheck) {
			dx, dy, dz := s.To.X-m.Anchor[0], s.To.Y-m.Anchor[1], s.To.Z-m.Anchor[2]
			if MovedTooQuickly(dx*dx+dy*dy+dz*dz, 0, m.Packets, s.FallFlying, s.Speed) {
				return MoveVerdict{Refused: true, TooQuick: true, Back: s.Was, Delta: [3]float64{dx, dy, dz}}
			}
		}
	}

	if s.Spectator || s.Collides == nil || !s.Collides() {
		return MoveVerdict{}
	}
	back := s.Was
	back.Yaw, back.Pitch = s.To.Yaw, s.To.Pitch
	return MoveVerdict{Refused: true, Back: back}
}
