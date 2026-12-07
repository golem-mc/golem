package entity

import (
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
)

type MobEventKind uint8

const (
	MobLaidEgg MobEventKind = iota
	MobChestOpened
	MobChestClosed
	MobChestChanged
	MobTurnedToStatue
	MobShedScute
	MobDroppedItem
	MobPandaAte
	MobSnifferDug
	MobDragonShot
	MobDragonFlame
	MobDragonFlameEnded
	MobDied
	MobDying
	MobKillingBlow
	MobAttackedPlayer
	MobAxolotlSupported
	MobDolphinGrace
	MobBlinded
	MobDolphinTreasure
	MobBurned
	MobExtinguished
	MobDismountedUnderwater
	MobMoaned
	MobBubbleSurface
	MobPrimed
	MobExploded
	MobVanished
	MobShotArrow
	MobThrewTrident
	MobThrewPotion
	MobWitchDrank
	MobWitchDrankUp
	MobWitchSparkled
	MobConverted
	MobJumped
	MobHopped
	MobRaidedCrop
	MobPickedBerries
	MobSquished
	MobLanded
	MobLandingDust
	MobBounced
	MobBeganEating
	MobAte
	MobBred
	MobArmourBroke
	MobRoared
	MobDragonSwept
	MobBodyBroke
	MobEffectChanged
	MobTotemSaved
	MobLeashDropped
	MobTentacleReset
	MobPassengersChanged
	MobPhantomSwooped
	MobPhantomBit
	MobFlopped
	MobSwam
	MobBatTookOff
	MobMeltedSnow
	MobDousedCauldron
	MobPackLocated
	MobSteppedOnSculk
	MobSteppedOnRedstoneOre
	MobStepped
	MobSplashed
	MobFlapped
	MobBouncedOff
	MobSwamStride
	MobLaidSnow
	MobWolfShook
	MobWolfShakeSound
	MobWolfShakeCancelled
	MobWolfArmorCracked
	MobWolfArmorBroke
	MobCalledReinforcement
	MobGrewUp
	MobLaidTurtleEgg
	MobStompingEgg
	MobStompedEgg
	MobLaidFrogspawn
	MobDugSand
	MobWokeInfested
	MobMergedWithStone
	MobInfestedRelease
	MobHorseTamed
	MobUseStarted
	MobUseFinished
	MobSkeletonTrapSprung
	MobHorseThrewRider
	MobTeleported
	MobTookBlock
	MobPlacedBlock
	MobGuardianCharged
	MobGuardianBeam
	MobElderCurse
	MobCreakingHurt
	MobShotFireball
	MobShotBreezeCharge
	MobShotLargeFireball
	MobSpat
	MobThrewSnowball
	MobGolemCracked
	MobGhastWarned
	MobOffersChanged
	MobWarned
	MobGoatLoweredHead
	MobGoatRaisedHead
	MobGoatSounded
	MobGoatRammedStand
	MobGoatDroppedHorn
	MobSounded
	MobEntityAction
	MobStatus
	MobFoxFaceplantDust
	MobShulkerShot
	MobShulkerCopied
	MobShulkerShell
	MobShulkerTeleported
	MobShulkerShoved
	MobEnteredHive
	MobGrewCrop
	MobFarm
	MobThrewItem
	MobSwungOffHand
	MobSeated
	MobMounted
	MobDismounted
	MobRemovedBlock
	MobLevelEvent

	MobDragonDeath
	MobBrokeBlock
	MobActed
	MobGaveGift
	MobWantsGolem
	MobRangBell
	MobCelebrated
	MobCastFangs
	MobSummonedVex
	MobWardenDarkness
	MobWardenVibration
	MobContactHurt
	MobShotWitherSkull
	MobWitherExploded
	MobWitherSmashed
	MobWitherBar
	MobLandedOnShoulder
	MobSparkled
)

type MobEvent struct {
	Mob        *Mob
	Kind       MobEventKind
	Damage     float64
	Stab       *SpearStab
	Hoglin     *HoglinBlow
	Magic      float64
	DamageType registry.DamageType
	Player     Player

	X, Y, Z float64
	Radius  float64
	Level   int32

	VX, VY, VZ float64
	Slab       [6]float64
	Effect     ArrowEffect
	Crossbow   bool
	Fire       bool
	Stack      protocol.ItemStack
	Ammo       *protocol.ItemStack
	Owned      bool
	Liked      uuid.UUID
	DropOn     [3]int32
	Potion     string

	Alternative bool

	Touch         bool
	DragonContact bool
	ContactPush   [3]float64
	Roar          bool
	Throw         [3]float64
	Sonic         *SonicBoom
	Vibration     *WardenVibrationParticle
	Ram           bool
	RamYaw        float64
	RamPush       float64
	Puff          int
	SoundHolder   *protocol.SoundHolder
	SoundID       registry.Sound
	Pitch         float32
	Centred       bool
	Unmuted       bool
	Volume        float32
	Status        int32
	Into          MobType
	Infection     *Mob
	BlockState    uint16
	Farm          FarmAction
	Target        int32
	Seed          int64

	EffectChange effect.Change

	Softened bool

	NoBubble bool

	Count int32

	Fall float64

	AfterTickDeath bool

	Partner *Mob
	Amount  int

	HolderID  int32
	Broke     bool
	Untracked bool

	MobX, MobY, MobZ float64
}

type Mobs []*Mob

func (mobs *Mobs) Tick(w World, players []Player, holders []LeashHolder) []MobEvent {
	return mobs.tickBuf(w, players, holders, nil, nil, nil, nil, nil)
}

func (mobs *Mobs) TickInto(buf []MobEvent, w World, players []Player, holders []LeashHolder, crowd *PushCrowd, stands []StandTarget, corpses []*Mob, paths *MobPathScratch) []MobEvent {
	return mobs.tickBuf(w, players, holders, buf[:0], crowd, stands, corpses, paths)
}

func (mobs *Mobs) tickBuf(w World, players []Player, holders []LeashHolder, events []MobEvent, crowd *PushCrowd, stands []StandTarget, corpses []*Mob, paths *MobPathScratch) []MobEvent {
	// Compacting the live slice would overwrite the herd seen by tick queries.
	others := make([]*Mob, len(*mobs))
	copy(others, *mobs)
	grid := takePushGrid(len(others), nil)
	grid.crowd = crowd
	defer grid.release()
	grid.build(others)
	var prey []*Mob
	villagers := grid.villagers[:0]
	for _, o := range others {
		if isPrey(o.Type) {
			prey = append(prey, o)
		}
		if o.Type == TypeVillager {
			villagers = append(villagers, o)
		}
	}
	grid.villagers = villagers
	t := herdTick{w: w, players: players, holders: holders, others: others, grid: grid, prey: prey, villagers: villagers, stands: stands, corpses: corpses, paths: paths, events: events}
	for _, m := range others {
		if m.Vehicle == nil {
			t.tick(m)
		}
	}
	// Tick riders of departed vehicles before compaction clears the tick markers.
	for _, m := range others {
		if !m.herdTicked {
			t.tick(m)
		}
	}
	alive := (*mobs)[:0]
	for _, m := range others {
		if m.herdKept {
			// Consume notifications after every leashed boat and mob has stepped.
			if m.Type == TypeHappyGhast && !m.Dormant {
				m.happyGhastLeashStep()
			}
			alive = append(alive, m)
		}
		m.herdTicked, m.herdKept = false, false
	}
	*mobs = alive
	return t.events
}

type herdTick struct {
	w         World
	players   []Player
	holders   []LeashHolder
	others    []*Mob
	grid      *pushGrid
	prey      []*Mob
	villagers []*Mob
	stands    []StandTarget
	corpses   []*Mob
	paths     *MobPathScratch
	tv        tickView
	events    []MobEvent
}

func (t *herdTick) tick(m *Mob) {
	if m.herdTicked {
		return
	}
	m.herdTicked = true
	if m.Dormant {
		m.herdKept = true
		if m.despawnStep(t.w, t.players) {
			m.gone, m.herdKept = true, false
			t.events = append(t.events, MobEvent{Mob: m, Kind: MobVanished})
			t.events = append(t.events, m.endSeats()...)
		}
		return
	}
	if m.LeashHolderID != 0 {
		m.leash = nil
		for i := range t.holders {
			if t.holders[i].EntityID == m.LeashHolderID {
				m.leash = &t.holders[i]
				break
			}
		}
	}
	m.push, m.prey, m.preyKnown, m.villagers, m.villagersKnown, m.stands, m.corpses = t.grid, t.prey, true, t.villagers, true, t.stands, t.corpses
	m.tickPaths = t.paths
	firstEvent := len(t.events)
	w := t.w
	if colliders, ok := w.(interface{ ForMob(*Mob) World }); ok {
		w = colliders.ForMob(m)
	}
	t.events = m.tickInto(t.events, &t.tv, w, t.players, t.others)
	t.events = m.drainUseEvents(t.events)
	m.tickPaths, m.leash = nil, nil
	m.push, m.prey, m.preyKnown, m.villagers, m.villagersKnown, m.stands, m.corpses = nil, nil, false, nil, false, nil, nil
	t.grid.moved(m)
	m.herdKept = !m.Dead && !m.gone
	if !m.herdKept {
		riders := append([]*Mob(nil), m.Passengers...)
		// Single conversions transfer seats when registered, so leave their links intact here.
		if !t.converting(m, t.events[firstEvent:]) {
			t.events = append(t.events, m.endSeats()...)
		}
		for _, p := range riders {
			t.tick(p)
		}
		return
	}
	if v := m.Vehicle; v != nil {
		v.seatPassenger(m)
		t.grid.moved(m)
	}
	t.tickRiders(m)
}

func (t *herdTick) converting(m *Mob, events []MobEvent) bool {
	for i := range events {
		ev := &events[i]
		if ev.Kind == MobConverted {
			return true
		}
		if ev.Kind != MobDied || m.Type != TypeVillager {
			continue
		}
		for _, killer := range t.others {
			if killer.ID == m.BlowAttacker && killer.Infects(m, t.w.Difficulty()) {
				ev.Infection = killer
				return true
			}
		}
	}
	return false
}

// Copy the passenger list because a rider's tick can end its seat.
func (t *herdTick) tickRiders(m *Mob) {
	if len(m.Passengers) == 0 {
		return
	}
	for _, p := range append([]*Mob(nil), m.Passengers...) {
		t.tick(p)
	}
}
