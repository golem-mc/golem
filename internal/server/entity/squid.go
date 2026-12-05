package entity

import (
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	squidSwimArm   = 0.2
	squidSwimDip   = 0.1
	squidRollEvery = 25
	squidIdleAfter = 100
	squidFleeSpeed = 3.0
)

func (m *Mob) squidMoveStep(t *tickView) []MobEvent {
	m.squidWander()
	if attacker := m.squidAttacker(t); attacker != nil &&
		m.InWater() && Dist2(m.X, m.Y, m.Z, attacker.X, attacker.Y, attacker.Z) < 100 {
		m.squidFleeFrom(t, attacker)
	}

	events := m.squidTravel(t)
	m.squid.oldPitch, m.squid.oldYaw = m.squid.pitch, m.Yaw

	m.squid.tentacle += m.squid.pace
	if m.squid.tentacle > math.Pi*2 {
		m.squid.tentacle -= math.Pi * 2
		if m.Rand.Intn(10) == 0 {
			m.squid.pace = squidSwimArm / (1 + m.Rand.Float64())
		}
		events = append(events, MobEvent{Mob: m, Kind: MobTentacleReset})
	}

	if m.InWater() {
		if m.squid.tentacle < math.Pi {
			if m.squid.tentacle/math.Pi > 0.75 {
				m.VX, m.VY, m.VZ = m.squid.moveX, m.squid.moveY, m.squid.moveZ
			}
		} else {
			m.VX, m.VY, m.VZ = m.VX*0.9, m.VY*0.9, m.VZ*0.9
		}
		m.Yaw = easeYaw(m.Yaw, float32(yawToward(m.VX, m.VZ)))
		pitch := -float32(world.MthAtan2(math.Hypot(m.VX, m.VZ), m.VY)) * world.MthRadToDeg
		m.squid.pitch += (pitch - m.squid.pitch) * 0.1
	} else {
		m.squid.pitch += (-90 - m.squid.pitch) * 0.02
	}
	return events
}

func (m *Mob) glowSquidStep() {
	if m.DarkTicks > 0 {
		m.SetMetadataDarkTicks(m.DarkTicks - 1)
	}
}

func (m *Mob) squidTravel(t *tickView) []MobEvent {
	wasOnGround := m.OnGround
	oldX, oldY, oldZ := m.X, m.Y, m.Z
	_, lift, levitating := m.travelEffects(&m.FallDistance)
	vx, vy, vz := m.VX, m.VY, m.VZ
	wasStuck := m.stuck != (stuckFactor{})
	m.move(t.w, &t.contacts, vx, vy, vz)
	events := t.events
	if !m.InWater() {
		m.updateMobFluids(t.w)
		if m.InWater() {
			if wasStuck {
				vx, vy, vz = 0, 0, 0
			}
			events = m.waterSplash(events, vx, vy, vz)
		}
	}
	m.bankFall(t.w, oldX, oldY, oldZ, m.InWater())
	events = m.finishFall(t.w, events, wasOnGround)
	if m.InWater() {
		return events
	}

	m.VX, m.VZ = 0, 0
	_, drag := m.airDrags()
	if levitating {
		m.VY = lift * drag
	} else {
		m.VY = (m.VY - m.gravity()) * drag
	}
	return events
}

func easeYaw(current, target float32) float32 {
	delta := math.Mod(float64(target-current)+540, 360) - 180
	return current + float32(delta*0.1)
}

func (m *Mob) squidWander() {
	if (m.Age+int(m.ID))%2 != 0 && m.Age > 1 {
		return
	}
	if m.NoActionTicks > squidIdleAfter {
		m.squid.moveX, m.squid.moveY, m.squid.moveZ = 0, 0, 0
		return
	}
	if m.Rand.Intn(squidRollEvery) != 0 && m.InWater() && m.hasSquidVector() {
		return
	}
	angle := m.Rand.Float64() * math.Pi * 2
	m.squid.moveX = math.Cos(angle) * squidSwimArm
	m.squid.moveY = -squidSwimDip + m.Rand.Float64()*squidSwimDip*2
	m.squid.moveZ = math.Sin(angle) * squidSwimArm
}

func (m *Mob) hasSquidVector() bool {
	return m.squid.moveX*m.squid.moveX+m.squid.moveY*m.squid.moveY+m.squid.moveZ*m.squid.moveZ > 1.0e-5
}

func (m *Mob) squidAttacker(t *tickView) *Player {
	id := m.LastAttackerID()
	if id == 0 {
		return nil
	}
	for i := range t.players {
		if p := &t.players[i]; p.EntityID == id && !p.Dead {
			return p
		}
	}
	for _, other := range t.others {
		if other != nil && other.ID == id && other.Alive() {
			return &Player{X: other.X, Y: other.Y, Z: other.Z, EntityID: other.ID}
		}
	}
	return nil
}

func (m *Mob) squidFleeFrom(t *tickView, attacker *Player) {
	fleeX, fleeY, fleeZ := m.X-attacker.X, m.Y-attacker.Y, m.Z-attacker.Z
	ahead := t.w.BlockAt(floorI(m.X+fleeX), floorI(m.Y+fleeY), floorI(m.Z+fleeZ))
	if !rules.IsWater(ahead) && registry.BlockOf(ahead) != registry.BlockAir {
		return
	}
	if length := math.Sqrt(fleeX*fleeX + fleeY*fleeY + fleeZ*fleeZ); length > 0 {
		push := squidFleeSpeed
		if length > 5 {
			push -= (length - 5) / 5
		}
		if push > 0 {
			fleeX, fleeY, fleeZ = fleeX*push, fleeY*push, fleeZ*push
		}
	}
	if registry.BlockOf(ahead) == registry.BlockAir {
		fleeY = 0
	}
	m.squid.moveX, m.squid.moveY, m.squid.moveZ = fleeX/20, fleeY/20, fleeZ/20
}

func (m *Mob) hurtBodyResult(softened bool) HurtResult {
	m.noteGuardianHurt()
	m.noteShulkerHurt()
	m.noteHorseHurt()
	hurt := HurtResult{BodyHurt: true, Accepted: true, Softened: softened}
	if m.is(TypeSquid) {
		hurt.Accepted = m.LastAttackerID() != 0
		if hurt.Accepted {
			m.Squirt = true
			if m.Type == TypeGlowSquid {
				m.SetMetadataDarkTicks(100)
			}
		}
	}
	return hurt
}

func (m *Mob) SquidInk(directions *[30][3]float32) (x, y, z float64) {
	const toRadians = float32(math.Pi) / 180
	pitch := float64(m.squid.oldPitch * toRadians)
	yaw := float64(-m.squid.oldYaw * toRadians)
	sp, cp := float64(levelgen.MthSin(pitch)), float64(levelgen.MthCos(pitch))
	sy, cy := float64(levelgen.MthSin(yaw)), float64(levelgen.MthCos(yaw))

	scale := float32(0.3)
	if m.IsBaby() {
		scale = 0.1
	}
	for i := range directions {
		side := float64(m.Rand.Float32())*0.6 - 0.3
		depth := float64(m.Rand.Float32())*0.6 - 0.3
		strength := float64(scale + m.Rand.Float32()*2)
		vertical, forward := depth*sp-cp, depth*cp+sp
		directions[i] = [3]float32{
			float32((side*cy + forward*sy) * strength),
			float32(vertical * strength),
			float32((forward*cy - side*sy) * strength),
		}
	}
	return m.X + sp*sy, m.Y - cp + 0.5, m.Z + sp*cy
}

func squidSpawnPositionOk(w SpawnWorld, category SpawnCategory, x, y, z int32) bool {
	if conductorAt(w, x, y+1, z) {
		return false
	}
	if category == CategoryUndergroundWater {
		if registry.BlockOf(w.BlockAt(x, y, z)) != registry.BlockWater {
			return false
		}
		return y <= w.SeaLevel()-33 &&
			w.BlockLightAt(x, y, z) == 0 && w.SkyLightAt(x, y, z) == 0
	}
	if !rules.IsWater(w.BlockAt(x, y, z)) {
		return false
	}
	sea := w.SeaLevel()
	return y >= sea-13 && y <= sea &&
		registry.BlockOf(w.BlockAt(x, y+1, z)) == registry.BlockWater && rules.IsWater(w.BlockAt(x, y-1, z))
}

func floorI(v float64) int32 { return int32(math.Floor(v)) }
