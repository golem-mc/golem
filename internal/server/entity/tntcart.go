package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/registry"
)

const (
	TNTCartFuse               = 80
	TNTCartDefaultPower       = float32(4)
	TNTCartDefaultSpeedFactor = float32(1)
	TNTCartMaxSetting         = float32(128)
	TNTCartImpactSpeedSqr     = float64(float32(0.01))
	TNTCartFallThreshold      = 3.0
	tntCartSpeedCap           = 5.0
)

type TNTCart struct {
	Fuse        int32
	Power       float32
	SpeedFactor float32
	OwnerID     int32
}

func NewTNTCart() TNTCart {
	return TNTCart{Fuse: -1, Power: TNTCartDefaultPower, SpeedFactor: TNTCartDefaultSpeedFactor}
}

func (t *TNTCart) Primed() bool { return t.Fuse > -1 }

func (t *TNTCart) Step() (explode bool) {
	if t.Fuse > 0 {
		t.Fuse--
		return false
	}
	return t.Fuse == 0
}

func (t *TNTCart) Radius(roll, speedSqr float64) float64 {
	speed := math.Min(math.Sqrt(speedSqr), tntCartSpeedCap)
	return float64(float32(float64(t.Power) + float64(t.SpeedFactor)*roll*1.5*speed))
}

func FallSpeedSqr(fall float64) float64 {
	power := fall / 10.0
	return power * power
}

func BreakFuse(rng *rand.Rand) int32 {
	return int32(rng.Intn(20) + rng.Intn(20))
}

func ClampTNTCartSetting(v float32) float32 {
	return min(max(v, 0), TNTCartMaxSetting)
}

type TNTCartHit struct {
	DamageType       registry.DamageType
	OwnerID          int32
	Ignites          bool
	FireArrow        bool
	FireArrowSpeedSq float64
}

type TNTCartBlast struct {
	X, Y, Z float64
	Radius  float64
	OwnerID int32
	Primed  bool
}

// Apply these effects after releasing the cart lock.
type TNTCartEffects struct {
	Primes []TNTCartBlast
	Blasts []TNTCartBlast
}

type TNTCartEnv struct {
	Rng      *rand.Rand
	Explodes bool
}

func (t *TNTCart) Prime(m *Minecart, env TNTCartEnv, ownerID int32, fx *TNTCartEffects) {
	if !env.Explodes {
		return
	}
	t.Fuse = TNTCartFuse
	if ownerID != 0 && t.OwnerID == 0 {
		t.OwnerID = ownerID
	}
	fx.Primes = append(fx.Primes, TNTCartBlast{X: m.X, Y: m.Y, Z: m.Z})
}

func (t *TNTCart) Explode(m *Minecart, env TNTCartEnv, ownerID int32, speedSq float64, fx *TNTCartEffects) {
	if m.Dead {
		return
	}
	if env.Explodes {
		fx.Blasts = append(fx.Blasts, TNTCartBlast{
			X: m.X, Y: m.Y, Z: m.Z,
			Radius:  t.Radius(env.Rng.Float64(), speedSq),
			OwnerID: ownerID,
			Primed:  t.Primed(),
		})
	} else if !t.Primed() {
		return
	}
	m.Dead = true
	m.NoLoot = true
}

func (t *TNTCart) Hurt(m *Minecart, env TNTCartEnv, damage float64, dropless bool, hit TNTCartHit, fx *TNTCartEffects) bool {
	if m.Dead {
		return false
	}
	if hit.FireArrow {
		t.Explode(m, env, hit.OwnerID, hit.FireArrowSpeedSq, fx)
		if m.Dead {
			return true
		}
	}
	landed := m.Hurt(damage, hit.DamageType, dropless)
	if !landed {
		return false
	}
	if !m.Dead {
		if hit.Ignites {
			t.destroy(m, env, hit, fx)
		}
		return landed
	}
	if hit.Ignites || !dropless {
		m.Dead, m.NoLoot = false, false
		t.destroy(m, env, hit, fx)
	}
	return landed
}

func (t *TNTCart) destroy(m *Minecart, env TNTCartEnv, hit TNTCartHit, fx *TNTCartEffects) {
	speedSq := m.VX*m.VX + m.VZ*m.VZ
	if hit.Ignites || speedSq >= TNTCartImpactSpeedSqr {
		if t.Fuse < 0 {
			t.Prime(m, env, hit.OwnerID, fx)
			t.Fuse = BreakFuse(env.Rng)
		}
		return
	}
	m.Dead = true
}

func (t *TNTCart) Tick(m *Minecart, env TNTCartEnv, fx *TNTCartEffects) {
	if fall := m.LandedFall; fall > 0 {
		m.LandedFall = 0
		if fall >= TNTCartFallThreshold {
			t.Explode(m, env, t.OwnerID, FallSpeedSqr(fall), fx)
		}
	}
	if m.OnActivator && m.ActivatorPowered && t.Fuse < 0 && !m.Dead {
		t.Prime(m, env, 0, fx)
	}
	if m.Dead {
		return
	}
	speedSq := m.VX*m.VX + m.VZ*m.VZ
	if t.Step() {
		t.Explode(m, env, t.OwnerID, speedSq, fx)
	}
	if m.HorizontalCollision && speedSq >= TNTCartImpactSpeedSqr {
		t.Explode(m, env, t.OwnerID, speedSq, fx)
	}
}
