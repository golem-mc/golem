package player

import (
	"math"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

type Property struct {
	Name      string
	Value     string
	Signature string
}

type Profile struct {
	UUID       uuid.UUID
	Name       string
	Properties []Property
}

type Position struct {
	X, Y, Z    float64
	Yaw, Pitch float32
	OnGround   bool
}

type Appearance struct {
	Sneaking   bool
	Sprinting  bool
	Swimming   bool
	FallFlying bool
	SpinAttack bool
	Pose       int32
	Eating     bool
	EatingHand int32

	SkinParts uint8

	LeftHanded bool

	Glowing, Silent, NoGravity, NameVisible bool
	Name                                    string
}

type DeathLocation struct {
	Set       bool
	Dimension string
	X, Y, Z   int32
}

type Vitals struct {
	GameMode   int32
	Health     float64
	Food       int32
	Saturation float64
	Exhaustion float64
	Dead       bool

	PreviousGameMode    int32
	HasPreviousGameMode bool

	LastDeath DeathLocation

	Absorption float64

	ExperienceLevel    int
	ExperienceProgress float32
	ExperienceTotal    int

	LastLevelUpTick int

	Score int32

	InvulnerableTicks int

	DeathTime int32

	HurtTime int

	LastHurt float64

	LastHurtBy, LastHurtMob       int32
	LastHurtByAge, LastHurtMobAge int
	LastHurtByPlayer              uuid.UUID
	LastHurtByPlayerAge           int
	LastHurtNoWolfRetaliation     bool

	FoodTicks int

	AgeTicks int

	FallDistance float64

	FallStart, LevitationStart, EnteredNether, LavaRideStart *[3]float64
	LevitationStartTick                                      int

	ExplosionImpact *[3]float64
	ExplosionCause  string

	ImpulseImpact     *[3]float64
	ImpulseGraceTicks int

	SpawnExtraParticlesOnFall bool

	FireTicks int

	AirSupply int

	TicksFrozen int

	ArrowCount      int
	RemoveArrowTime int

	StingerCount      int
	RemoveStingerTime int
}

type Sleep struct {
	Lying   bool
	X, Y, Z int32
	Ticks   int
}

type Player struct {
	Profile

	EntityID int32

	latency atomic.Int32

	mu            sync.RWMutex
	position      Position
	velocity      Velocity
	knownMovement Velocity
	movedThisTick bool
	appearance    Appearance
	inventory     Inventory
	mapHoldings   mapHoldings
	vitals        Vitals
	sleep         Sleep
	effects       effect.Set
	attributes    Attributes
	seenCredits   bool

	shoulders   Shoulders
	tags        nbt.StringSet
	locatorIcon LocatorIcon
}

func (p *Player) Attributes(fn func(a *Attributes)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.attributes)
}

func (p *Player) AttributesWithEquipment(fn func(a *Attributes, now Equipment)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.attributes, p.inventory.Equipment())
}

func (p *Player) ResetAttributes() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.attributes = p.attributes.withBasesOnly()
}

func (p *Player) Inventory(fn func(*Inventory)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mapHoldings.valid = false
	fn(&p.inventory)
}

func (p *Player) ReadInventory(fn func(*Inventory)) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	fn(&p.inventory)
}

func (p *Player) Position() Position {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.position
}

func (p *Player) SetPosition(pos Position) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.position = pos
}

type Velocity struct{ X, Y, Z float64 }

func (p *Player) Velocity() Velocity {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.velocity
}

func (p *Player) KnownMovement() Velocity {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.knownMovement
}

func (p *Player) SetKnownMovement(v Velocity) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.knownMovement, p.movedThisTick = v, true
}

func (p *Player) EndMovementTick() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.movedThisTick {
		p.knownMovement = Velocity{}
	}
	p.movedThisTick = false
}

func (p *Player) SetVelocity(v Velocity) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.velocity = v
}

func (p *Player) AddVelocity(x, y, z float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.velocity.X += x
	p.velocity.Y += y
	p.velocity.Z += z
}

const knockbackLiftCap = 0.4

func KnockStep(v Velocity, x, y, z float64, onGround bool) Velocity {
	v.X = v.X/2 + x
	v.Z = v.Z/2 + z
	if onGround {
		v.Y = math.Min(knockbackLiftCap, v.Y/2+y)
	}
	return v
}

func (p *Player) Knock(x, y, z float64, onGround bool) Velocity {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.velocity = KnockStep(p.velocity, x, y, z, onGround)
	return p.velocity
}

const (
	airDrag               = 0.91
	groundDrag            = 0.6 * 0.91
	gravityPerTick        = 0.08
	verticalDrag          = 0.98
	minMotion             = 0.003
	minHorizontalMotionSq = 9.0e-6
)

func (p *Player) StepVelocity(onGround bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := &p.velocity
	if !onGround && *v == (Velocity{}) {
		return
	}
	if v.X*v.X+v.Z*v.Z < minHorizontalMotionSq {
		v.X, v.Z = 0, 0
	}
	if math.Abs(v.Y) < minMotion {
		v.Y = 0
	}
	drag := airDrag
	if onGround {
		drag = groundDrag
		if v.Y < 0 {
			v.Y = 0
		}
	}
	v.Y = (v.Y - gravityPerTick) * verticalDrag
	v.X *= drag
	v.Z *= drag
}

func (p *Player) UpdatePosition(fn func(*Position)) Position {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.position)
	return p.position
}

func (p *Player) Appearance() Appearance {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.appearance
}

func (p *Player) SetAppearance(a Appearance) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.appearance = a
}

func (p *Player) Sleep() Sleep {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.sleep
}

func (p *Player) SetSleep(s Sleep) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sleep = s
}

func (p *Player) UpdateSleep(fn func(*Sleep)) Sleep {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.sleep)
	return p.sleep
}

func (p *Player) Latency() int32 { return p.latency.Load() }

func (p *Player) SetLatency(ms int32) { p.latency.Store(ms) }

func (p *Player) GameMode() int32 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.vitals.GameMode
}

func (p *Player) Vitals() Vitals {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.vitals
}

func (p *Player) SetVitals(v Vitals) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.vitals = v
}

func (p *Player) UpdateVitals(fn func(*Vitals)) Vitals {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.vitals)
	return p.vitals
}

func (p *Player) UpdateBody(fn func(*Vitals, *effect.Set, *Attributes)) Vitals {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(&p.vitals, &p.effects, &p.attributes)
	return p.vitals
}

func (p *Player) Effects() []effect.Instance {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.effects.All()
}

func (p *Player) Effect(id int32) (effect.Instance, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.effects.Get(id)
}

const TagCap = 1024

func (p *Player) Tags() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.tags.Values()
}

func (p *Player) SetTags(tags []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tags.Reset(tags)
}

func (p *Player) SeenCredits() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.seenCredits
}

func (p *Player) SetSeenCredits(seen bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seenCredits = seen
}

func (p *Player) AddTag(tag string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return AddTag(&p.tags, tag)
}

func (p *Player) RemoveTag(tag string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tags.Remove(tag)
}

func AddTag(tags *nbt.StringSet, tag string) bool {
	if tags.Len() >= TagCap {
		return false
	}
	return tags.Add(tag)
}
