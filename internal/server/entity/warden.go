package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const TypeWarden = registry.EntityTypeWarden

const (
	wardenEmergeTicks      = 134
	wardenDigTicks         = 100
	wardenDigCooldown      = 1200
	wardenDarknessInterval = 120
)

type wardenState struct {
	digCooldown, emerging               int64
	digging                             int
	Pose                                int
	started                             bool
	anger                               []wardenSuspect
	hurt                                []wardenHurt
	clientAnger                         int
	conversionDelay                     int
	touchCooldown, sniffCooldown        int64
	sniffing                            bool
	sniffTicks, sensorDelay             int
	nearest                             int32
	disturbance                         Waypoint
	disturbanceTicks                    int
	roarTarget                          int32
	roarTicks, sonicTicks               int
	sonicCooldown                       int64
	roarSoundDelay, roarSoundCooldown   int64
	sonicSoundDelay, sonicSoundCooldown int64
	attackCooldown                      int
	roarPlayed, sonicFired              bool
	vibrationCooldown, recentProjectile int64
	vibration                           wardenVibration
	vibrationCandidate                  wardenVibration
	vibrateTicks                        int
	vibrating                           bool
	vibrationOfferedAge                 int64
	vibrationReload                     bool
	// Keep unmodeled memories so unloading preserves the vanilla brain data.
	memories *memoryMap
}

func (m *Mob) WardenEmerging() {
	m.Warden.emerging = wardenEmergeTicks
	m.SetMetadataWardenPose(protocol.PoseEmerging)
}

func (m *Mob) wardenUnderground() bool {
	return m.Type == TypeWarden && (m.Warden.Pose == protocol.PoseEmerging || m.Warden.Pose == protocol.PoseDigging)
}

func (m *Mob) wardenStep(t *tickView) bool {
	s := &m.Warden
	m.wardenVibrationTick(t)
	if (m.Persistence || m.requiresCustomPersistence()) && s.digCooldown > 0 {
		s.digCooldown = wardenDigCooldown
	}
	if m.NoAI {
		return m.wardenUnderground()
	}
	m.wardenCombatCooldowns()
	defer m.wardenAngerTick(t)
	m.wardenSensesTick(t)
	if (int64(m.Age)+int64(m.ID))%wardenDarknessInterval == 0 {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobWardenDarkness, X: m.X, Y: m.Y, Z: m.Z, Radius: 20})
	}
	if s.digCooldown > 0 {
		s.digCooldown--
	}
	sound := func(sound registry.Sound) {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobSounded, SoundID: sound, Volume: 5, Pitch: 1})
	}
	if s.Pose == protocol.PoseEmerging {
		if !s.started {
			s.started = true
			sound(registry.SoundEntityWardenEmerge)
			return true
		}
		if s.emerging > 0 {
			s.emerging--
			return true
		}
		m.SetMetadataWardenPose(protocol.PoseStanding)
		s.started = false
	}
	if s.Pose == protocol.PoseDigging {
		s.digging++
		if s.digging > wardenDigTicks {
			m.Discarded = true
		}
		return true
	}
	if s.digCooldown == 0 && s.roarTarget == 0 && m.TargetID == 0 {
		if !m.navDone() {
			return false
		}
		if m.OnGround {
			m.SetMetadataWardenPose(protocol.PoseDigging)
			s.digging = 0
			m.stopSeeking()
			sound(registry.SoundEntityWardenDig)
		} else if m.InWater() || m.InLava() {
			sound(registry.SoundEntityWardenAgitated)
			m.Discarded = true
		}
		return true
	}
	if held := m.wardenCombatStep(t); held || m.TargetID != 0 {
		return held
	}
	return m.wardenSniffStep(t)
}

func (m *Mob) wardenFields(c mobCodec) {
	s := &m.Warden
	m.wardenAngerFields(c)
	m.brainFields(c, &s.memories, func(b *memoryCodec) {
		if b.load {
			m.SetMetadataWardenPose(protocol.PoseStanding)
			s.started, s.digging = false, 0
			s.roarTarget, s.roarTicks, s.sonicTicks, s.attackCooldown = 0, 0, 0, 0
			s.roarPlayed, s.sonicFired = false, false
			s.sniffTicks, s.sensorDelay, s.nearest, s.disturbanceTicks = 0, 0, 0, 0
			s.vibrating, s.vibrateTicks, s.vibrationReload = false, 0, false
		}
		unit := nbt.NewOrderedCompound(0)
		memoryExpiry(b, "minecraft:dig_cooldown", unit, &s.digCooldown)
		memoryExpiry(b, "minecraft:is_emerging", unit, &s.emerging)
		memoryExpiry(b, "minecraft:sonic_boom_cooldown", unit, &s.sonicCooldown)
		memoryExpiry(b, "minecraft:sonic_boom_sound_delay", unit, &s.sonicSoundDelay)
		memoryExpiry(b, "minecraft:sonic_boom_sound_cooldown", unit, &s.sonicSoundCooldown)
		memoryExpiry(b, "minecraft:roar_sound_delay", unit, &s.roarSoundDelay)
		memoryExpiry(b, "minecraft:roar_sound_cooldown", unit, &s.roarSoundCooldown)
		memoryExpiry(b, "minecraft:touch_cooldown", unit, &s.touchCooldown)
		memoryExpiry(b, "minecraft:sniff_cooldown", unit, &s.sniffCooldown)
		memoryExpiry(b, "minecraft:vibration_cooldown", unit, &s.vibrationCooldown)
		memoryExpiry(b, "minecraft:recent_projectile", unit, &s.recentProjectile)
		b.unit("minecraft:is_sniffing", &s.sniffing)
		if !b.load {
			return
		}
		if listener, ok := nbt.Get[nbt.Compound](c.tag, "listener"); ok {
			candidate, current, travel := decodeWardenListener(listener)
			s.vibrationCandidate, s.vibration, s.vibrateTicks = candidate, current, travel
			s.vibrationOfferedAge, s.vibrating = candidate.tick, current.hasVibration
			s.vibrationReload = current.hasVibration
		}
		if s.emerging > 0 {
			m.SetMetadataWardenPose(protocol.PoseEmerging)
		}
	})
	current := s.vibration
	current.hasVibration = s.vibrating
	c.field("listener", c.built(func() nbt.Tag { return vibrationListenerTag(s.vibrationCandidate, current, s.vibrateTicks) }), nil)
}

func wardenGoals(m *Mob) []goalEntry {
	return []goalEntry{newFloatGoal(m), {&meleeAttackGoal{m: m, brain: true, followUnseen: true,
		pace: 1.2, interval: 18, swingStatus: 4, swingSound: registry.SoundEntityWardenAttackImpact,
		swingVolume: 10, swingPitch: m.VoicePitch,
		holdSwing: func() bool { return m.Warden.attackCooldown > 0 },
		onSwing:   func() { m.Warden.sonicCooldown = 40 },
	}, 1, GoalMove | GoalLook, goalEveryTick}, {&wardenInvestigateGoal{m: m}, 2, GoalMove | GoalLook, goalEveryTick},
		{&gatedGoal{Goal: newBrainIdle(m, 0.5, nil), enabled: func() bool { return !m.Warden.sniffing }}, 10, dynamicGoalFlags, goalEveryTick}}
}

func (m *Mob) wardenImmune(damageType registry.DamageType) bool {
	return m.wardenUnderground() && !rules.InvulnerabilityBypassed(damageType)
}

func (m *Mob) WardenSuppressesShrieker(x, y, z int32) bool {
	if m.Type != TypeWarden {
		return false
	}
	cx, cy, cz := float64(x)+0.5, float64(y)+0.5, float64(z)+0.5
	x0, y0, z0, x1, y1, z1 := m.BlastBox()
	return x0 < cx+24 && x1 > cx-24 && y0 < cy+24 && y1 > cy-24 && z0 < cz+24 && z1 > cz-24
}
