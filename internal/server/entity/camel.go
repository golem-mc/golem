package entity

import (
	"math"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const TypeCamel = registry.EntityTypeCamel

const (
	camelDashCooldown   = 55
	camelSitTicks       = 40
	camelStandTicks     = 52
	camelMinPoseTicks   = 400
	camelSitHeightDrop  = 1.43
	camelBabyAnchor     = 0.09375
	camelAdultAnchor    = 0.375
	camelJump           = float64(float32(0.42))
	camelSittingEye     = 0.845
	camelBabySittingH   = 0.425
	camelBabySittingEye = 0.41
)

func init() {
	kinds[TypeCamel] = &kind{
		fireAverse:  true,
		maxHeadYRot: 30,
		name:        "Camel", width: float64(float32(1.7)), height: 2.375, eyeHeight: float64(float32(2.275)),
		babyWidth: float64(float32(0.95)), babyHeight: float64(float32(1.4)), babyEye: float64(float32(1.38)),
		babyable: true, maxHealth: 32, speed: float64(float32(0.09)), stepHeight: 1.5,
		temptTag: &registry.ItemTagIDCamelFood, temptPace: 2.5, followPace: 2.5, panicPace: 4, strollPace: 2,
		volume: 0.8, ambientInterval: 400,
		sounds: MobSounds{Ambient: registry.SoundEntityCamelAmbient, Hurt: registry.SoundEntityCamelHurt, Death: registry.SoundEntityCamelDeath, Eat: registry.SoundEntityCamelEat, Step: registry.SoundEntityCamelStep},
	}
	mobTracking[TypeCamel] = tracking{rangeChunks: 10, updateInterval: 3}
}

type camelState struct {
	lastPose     int64
	pending      []MobEvent
	dashing      bool
	dashCooldown int
	forward      bool
}

func (m *Mob) SetCamelForward(v bool) { m.camel.forward = v }

func (m *Mob) CamelSitting() bool { return m.camel.lastPose < 0 }

func (m *Mob) CamelDashing() bool { return m.camel.dashing }

func (m *Mob) CamelPoseTick() int64 { return m.camel.lastPose }

func (m *Mob) camelPoseTime() int64 {
	t := m.camel.lastPose
	if t < 0 {
		t = -t
	}
	return m.GameTime - t
}

func (m *Mob) camelInTransition() bool {
	if m.CamelSitting() {
		return m.camelPoseTime() < camelSitTicks
	}
	return m.camelPoseTime() < camelStandTicks
}

func (m *Mob) camelRefusesToMove() bool {
	return IsCamel(m.Type) && (m.CamelSitting() || m.camelInTransition())
}

func (m *Mob) camelPoseHeight(sitting bool) float64 {
	k := m.kind()
	switch {
	case sitting && m.IsBaby():
		return camelBabySittingH
	case sitting:
		return k.height - camelSitHeightDrop
	case m.IsBaby():
		return k.babyHeight
	}
	return k.height
}

func (m *Mob) camelCanChangePose(w World) bool {
	return boxFits(w, m.collideCtx(), m.X, m.Z, m.Y, m.camelPoseHeight(!m.CamelSitting()), m.width()/2)
}

func (m *Mob) camelSound(t *tickView, sound registry.Sound) {
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: m.SoundVolume(), Pitch: m.VoicePitch()})
}

func (m *Mob) camelSitDown(t *tickView) {
	if m.CamelSitting() {
		return
	}
	m.camelSound(t, m.CamelSound(CamelSit))
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobEntityAction})
	m.SetMetadataCamelLastPose(-m.GameTime)
}

func (m *Mob) camelStandUp(t *tickView) {
	if !m.CamelSitting() {
		return
	}
	m.camelSound(t, m.CamelSound(CamelStand))
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobEntityAction})
	m.SetMetadataCamelLastPose(m.GameTime)
}

func (m *Mob) CamelStandUpInstantly() {
	m.camelResetFullStand()
	m.camel.pending = append(m.camel.pending, MobEvent{Mob: m, Kind: MobEntityAction})
}

func (m *Mob) camelResetFullStand() {
	m.SetMetadataCamelLastPose(max(0, m.GameTime-camelStandTicks-1))
}

func (m *Mob) CamelJump(power int32) bool {
	if power <= 0 || m.Horse.Saddle.Empty() || m.camelRefusesToMove() {
		return false
	}
	m.camelSetDashing(true)
	return true
}

func (m *Mob) camelSetDashing(v bool) {
	if m.camel.dashing == v {
		return
	}
	m.SetMetadataCamelDashing(v)
	if m.camel.dashCooldown == 0 {
		m.camel.dashCooldown = camelDashCooldown
	}
}

func (m *Mob) camelStep(t *tickView) {
	t.events = append(t.events, m.camel.pending...)
	m.camel.pending = m.camel.pending[:0]
	if m.camel.dashing && m.camel.dashCooldown < camelDashCooldown-5 && (m.OnGround || m.InWater() || m.Vehicle != nil) {
		m.camelSetDashing(false)
	}
	if m.camel.dashCooldown > 0 {
		m.camel.dashCooldown--
		if m.camel.dashCooldown == 0 {
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: m.CamelSound(CamelDashReady), Volume: 1, Pitch: 1})
		}
	}
	if m.Horse.Rider == uuid.Nil {
		m.camel.forward = false
	}
	if m.camelRefusesToMove() && m.OnGround {
		m.VX, m.VZ = 0, 0
	}
	if m.CamelSitting() && m.InWater() {
		m.CamelStandUpInstantly()
		return
	}
	if !m.CamelSitting() || !m.Alive() || m.NoAI {
		return
	}
	if m.camel.forward && !m.camelInTransition() {
		m.camelStandUp(t)
		return
	}
	if !m.camelInTransition() && m.LeashHolderID == 0 && len(m.navOf().nav.path) > 0 && m.camelCanChangePose(t.w) {
		m.camelStandUp(t)
	}
}

func (m *Mob) camelAnchor(front bool, scale float64) float64 {
	sitOffset := camelAdultAnchor
	if m.IsBaby() {
		sitOffset = camelBabyAnchor
	}
	base := m.height() - sitOffset
	diff := scale * float64(float32(camelSitHeightDrop))
	bottom := scale * 0.2
	drop := diff - bottom
	sitting, transition := m.CamelSitting(), m.camelInTransition()
	if transition {
		var dur, half int
		var flex float64
		switch {
		case sitting:
			dur, half = camelSitTicks, 28
			flex = 0.1
			if front {
				flex = 0.5
			}
		default:
			dur, half = camelStandTicks, 32
			flex = 0.35
			if front {
				half, flex = 24, 0.6
			}
		}
		pose := math.Max(0, math.Min(float64(m.camelPoseTime()), float64(dur)))
		first := pose < float64(half)
		part := (pose - float64(half)) / float64(dur-half)
		if first {
			part = pose / float64(half)
		}
		flexPoint := diff - flex*drop
		lerp := func(a, b float64) float64 { return a + part*(b-a) }
		switch {
		case sitting && first:
			base += lerp(diff, flexPoint)
		case sitting:
			base += lerp(flexPoint, bottom)
		case first:
			base += lerp(bottom-diff, bottom-flexPoint)
		default:
			base += lerp(bottom-flexPoint, 0)
		}
	}
	if sitting && !transition {
		base += bottom
	}
	return base
}

func (m *Mob) camelSeat(index int, animal bool) (x, y, z float64) {
	scale := m.attrScale()
	if m.IsBaby() {
		scale *= 0.6
	}
	offset := 0.5
	if m.riderCount() > 1 {
		if index > 0 {
			offset = -0.7
		}
		if animal {
			offset += 0.2
		}
	}
	return 0, m.camelAnchor(index <= 0, scale), offset * scale
}

func (m *Mob) camelCanBeRidden() bool {
	return m.Alive() && !m.IsBaby() && m.riderCount() < 2
}

func (m *Mob) camelStepVoice(state uint16) registry.Sound {
	sand := registry.BlockOf(state).InTag(registry.TagIDCamelSandStepSoundBlocks)
	if m.Type == TypeCamelHusk {
		if sand {
			return registry.SoundEntityCamelHuskStepSand
		}
		return registry.SoundEntityCamelHuskStep
	}
	if sand {
		return registry.SoundEntityCamelStepSand
	}
	return registry.SoundEntityCamelStep
}

func camelGoals(m *Mob) []goalEntry {
	idle := func() bool { return !m.camelRefusesToMove() }
	look := &lookAtPlayer{m: m, reach: 6}
	wander := &runOneGoal{m: m, flags: GoalMove, weights: []int{1, 1, 1, 1}, choices: []Goal{
		&gatedGoal{Goal: &randomStroll{m: m, interval: 1, pace: 2, ignoreIdle: true, emptyPick: true,
			pick: func(t *tickView) (Waypoint, bool) { return landRandomPos(t.w, m, strollSpreadXZ, strollSpreadY) }}, enabled: idle},
		&gatedGoal{Goal: &lookWalkChoice{m: m, pace: 2, look: look.player}, enabled: idle},
		&camelSitGoal{m: m},
		&doNothingGoal{m: m, min: 30, max: 60},
	}}
	return []goalEntry{newFloatGoal(m),
		{&panicGoal{m: m, pace: 4, brain: true, refuse: func() bool { return m.Horse.Rider != uuid.Nil }, onStart: m.CamelStandUpInstantly}, priorityPanic, GoalMove, goalBrainTicks},
		{&breedGoal{m: m}, priorityBreed, GoalMove | GoalLook, goalAlternateTicks},
		{&temptGoal{m: m, stopAt: 3.5}, priorityTempt, dynamicGoalFlags, goalAlternateTicks},
		{&gatedGoal{Goal: &followParentGoal{m: m, ranged: &followRange{min: 5, max: 16, scan: 16}}, enabled: idle}, priorityFollowParent, dynamicGoalFlags, goalAlternateTicks},
		{wander, priorityStroll, dynamicGoalFlags, goalEveryTick},
		{look, priorityLookAt, GoalLook, goalBrainTicks},
		{&randomLookAround{m: m}, priorityLookAround, GoalMove | GoalLook, goalEveryTick},
	}
}

type camelSitGoal struct{ m *Mob }

func (g *camelSitGoal) CanStart(t *tickView) bool {
	m := g.m
	return !m.InWater() && m.camelPoseTime() >= camelMinPoseTicks && m.LeashHolderID == 0 && m.OnGround &&
		m.Horse.Rider == uuid.Nil && m.camelCanChangePose(t.w)
}

func (g *camelSitGoal) Start(t *tickView) {
	if g.m.CamelSitting() {
		g.m.camelStandUp(t)
	} else if !g.m.panicking() {
		g.m.camelSitDown(t)
	}
}

func (g *camelSitGoal) ShouldContinue(*tickView) bool { return false }
func (g *camelSitGoal) Tick(*tickView)                {}
func (g *camelSitGoal) Stop(*tickView)                {}

func (m *Mob) camelFields(c *mobCodec) {
	if !c.load {
		c.set("LastPoseTick", nbt.Long(m.camel.lastPose))
		return
	}
	var tick int64
	if v, ok := c.tag["LastPoseTick"].(nbt.Long); ok {
		tick = int64(v)
	}
	m.SetMetadataCamelLastPose(tick)
}
