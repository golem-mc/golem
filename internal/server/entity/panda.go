package entity

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const TypePanda = registry.EntityTypePanda

func init() {
	kinds[TypePanda] = &kind{
		fireAverse: true,
		name:       "Panda", width: float64(float32(1.3)), height: float64(float32(1.25)), eyeHeight: float64(float32(1.25) * 0.85),
		babyWidth: float64(float32(1.3) * float32(0.5)), babyHeight: float64(float32(1.25) * float32(0.5)), babyEye: 0.28125,
		babyable: true, maxHealth: 20, speed: float64(float32(0.15)), attackDamage: 6,
		temptTag: &registry.ItemTagIDPandaFood, temptPace: 1, followPace: 1.25, strollPace: 1,
		sounds:          MobSounds{Ambient: registry.SoundEntityPandaAmbient, Hurt: registry.SoundEntityPandaHurt, Death: registry.SoundEntityPandaDeath, Eat: registry.SoundEntityPandaEat, Step: registry.SoundEntityPandaStep},
		ambientInterval: 120,
	}
	mobTracking[TypePanda] = tracking{rangeChunks: 10, updateInterval: 3}
}

type PandaGene uint8

const (
	GeneNormal PandaGene = iota
	GeneLazy
	GeneWorried
	GenePlayful
	GeneBrown
	GeneWeak
	GeneAggressive
)

var pandaGeneNames = [...]string{"normal", "lazy", "worried", "playful", "brown", "weak", "aggressive"}

func (g PandaGene) Name() string { return pandaGeneNames[g] }

func (g PandaGene) recessive() bool { return g == GeneBrown || g == GeneWeak }

func pandaGeneNamed(name string) PandaGene {
	for i, n := range pandaGeneNames {
		if n == name {
			return PandaGene(i)
		}
	}
	return GeneNormal
}

func pandaGeneVariant(main, hidden PandaGene) PandaGene {
	if main.recessive() && main != hidden {
		return GeneNormal
	}
	return main
}

func pandaRandomGene(roll int) PandaGene {
	switch {
	case roll == 0:
		return GeneLazy
	case roll == 1:
		return GeneWorried
	case roll == 2:
		return GenePlayful
	case roll == 4:
		return GeneAggressive
	case roll < 9:
		return GeneWeak
	case roll < 11:
		return GeneBrown
	}
	return GeneNormal
}

type pandaState struct {
	main, hidden        PandaGene
	unhappy, breedRetry int
	flags               uint8
	sneeze              int
	eat                 int
	rollCount           int
	rollX               float64
	rollZ               float64
	gotBamboo           bool
	didBite             bool
	scared              bool
	sitAfter            int
	backAfter           int
	forceSneeze         bool
	ground              []FoxItem
}

const (
	pandaUnhappyTime  = 32
	pandaUnhappyRetry = 600
)

const (
	pandaFlagSneeze uint8 = 2
	pandaFlagRoll   uint8 = 4
	pandaFlagSit    uint8 = 8
	pandaFlagOnBack uint8 = 16
)

const (
	pandaPriorityAttack = 3
	pandaPriorityAvoid  = 6
	pandaPrioritySit    = 7
	pandaPriorityLie    = 8
	pandaPrioritySneeze = 8
	pandaPriorityRoll   = 12
)

func pandaGoals(m *Mob) []goalEntry {
	avoid := func(monsters bool, dist float64) goalEntry {
		return goalEntry{&avoidGoal{m: m, maxDist: dist, walk: 2, sprint: 2, monsters: monsters,
			active: func() bool { return m.pandaVariant() == GeneWorried && m.pandaCanAct() }}, pandaPriorityAvoid, GoalMove, goalAlternateTicks}
	}
	return []goalEntry{newFloatGoal(m),
		{&gatedGoal{Goal: &panicGoal{m: m, pace: 2, causes: panicEnvironmentalCauses}, enabled: m.pandaNotSitting}, priorityPanic, GoalMove | dynamicGoalFlags, goalBrainTicks},
		{&hurtByGoal{m: m, alertOthers: true,
			alertTo: func(o *Mob) bool { return o.Type == TypePanda && o.pandaVariant() == GeneAggressive },
			drop:    func() bool { return m.panda.gotBamboo || m.panda.didBite }}, 1, GoalTarget, goalAlternateTicks},
		{&breedGoal{m: m}, 2, GoalMove | GoalLook, goalAlternateTicks},
		{&meleeAttackGoal{m: m, followUnseen: true, pace: float64(float32(1.2)),
			swingSound: registry.SoundEntityPandaBite, refuse: func() bool { return !m.pandaCanAct() },
			onSwing: func() { m.panda.didBite = m.pandaVariant() != GeneAggressive }}, pandaPriorityAttack, GoalMove | GoalLook, goalEveryTick},
		{&temptGoal{m: m}, 4, dynamicGoalFlags, goalAlternateTicks},
		avoid(false, 8), avoid(true, 4),
		{&pandaSitGoal{m: m}, pandaPrioritySit, GoalMove, goalAlternateTicks},
		{&pandaLieGoal{m: m}, pandaPriorityLie, 0, goalAlternateTicks},
		{&pandaSneezeGoal{pandaGoalBase{m}}, pandaPrioritySneeze, 0, goalAlternateTicks},
		{&gatedGoal{Goal: &lookAtPlayer{m: m, reach: 6}, enabled: m.pandaCanAct}, 9, GoalLook | dynamicGoalFlags, goalBrainTicks},
		{&randomLookAround{m: m}, 10, GoalMove | GoalLook, goalEveryTick},
		{&pandaRollGoal{pandaGoalBase{m}}, pandaPriorityRoll, GoalMove | GoalLook | GoalJump, goalAlternateTicks},
		{&followParentGoal{m: m}, 13, 0, goalAlternateTicks},
		{&randomStroll{m: m}, 14, GoalMove, goalAlternateTicks}}
}

func (m *Mob) PandaMainGene() PandaGene   { return m.panda.main }
func (m *Mob) PandaHiddenGene() PandaGene { return m.panda.hidden }
func (m *Mob) PandaUnhappy() int          { return m.panda.unhappy }

func (m *Mob) pandaVariant() PandaGene { return pandaGeneVariant(m.panda.main, m.panda.hidden) }

func (m *Mob) setPandaAttributes() {
	m.MaxHealth = m.kind().maxHealth
	if m.pandaVariant() == GeneWeak {
		m.MaxHealth = 10
	}
	m.SetMetadataHealth(min(m.Health, m.healthCap()))
}

func (m *Mob) finalizePanda(dice Dice) {
	m.SetMetadataPandaMain(pandaRandomGene(int(dice.NextIntN(16))))
	m.SetMetadataPandaHidden(pandaRandomGene(int(dice.NextIntN(16))))
	m.setPandaAttributes()
}

func (m *Mob) breedPanda(baby, partner *Mob) {
	if baby.Rand.Intn(2) == 1 {
		baby.SetMetadataPandaMain(m.pandaOneOfGenes())
		baby.SetMetadataPandaHidden(partner.pandaOneOfGenes())
	} else {
		baby.SetMetadataPandaMain(partner.pandaOneOfGenes())
		baby.SetMetadataPandaHidden(m.pandaOneOfGenes())
	}
	if baby.Rand.Intn(32) == 0 {
		baby.SetMetadataPandaMain(pandaRandomGene(baby.Rand.Intn(16)))
	}
	if baby.Rand.Intn(32) == 0 {
		baby.SetMetadataPandaHidden(pandaRandomGene(baby.Rand.Intn(16)))
	}
	baby.setPandaAttributes()
}

func (m *Mob) pandaOneOfGenes() PandaGene {
	if m.Rand.Intn(2) == 1 {
		return m.panda.main
	}
	return m.panda.hidden
}

func (m *Mob) pandaMayBreed(t *tickView) bool {
	if m.panda.unhappy != 0 {
		return false
	}
	if m.pandaFindsBamboo(t.w) {
		return true
	}
	if m.panda.breedRetry <= m.Age {
		m.SetMetadataPandaUnhappy(pandaUnhappyTime)
		m.panda.breedRetry = m.Age + pandaUnhappyRetry
	}
	return false
}

func (m *Mob) pandaFindsBamboo(w World) bool {
	bx, by, bz := floorI(m.X), floorI(m.Y), floorI(m.Z)
	for y := range int32(3) {
		for r := range int32(8) {
			for x := int32(0); x <= r; x = next(x) {
				z := int32(0)
				if x < r && x > -r {
					z = r
				}
				for ; z <= r; z = next(z) {
					if registry.BlockOf(w.BlockAt(bx+x, by+y, bz+z)) == registry.BlockBamboo {
						return true
					}
				}
			}
		}
	}
	return false
}

func next(v int32) int32 {
	if v > 0 {
		return -v
	}
	return 1 - v
}

// Read the genes before saved attributes and health so their bases are set.
func (m *Mob) pandaFields(out nbt.CompoundTag, load bool) {
	tag := out.Entries()
	if m.Type != TypePanda {
		return
	}
	if load {
		name, _ := nbt.Get[nbt.String](tag, "MainGene")
		m.SetMetadataPandaMain(pandaGeneNamed(string(name)))
		name, _ = nbt.Get[nbt.String](tag, "HiddenGene")
		m.SetMetadataPandaHidden(pandaGeneNamed(string(name)))
		m.setPandaAttributes()
		return
	}
	out.Set("MainGene", nbt.String(m.panda.main.Name()))
	out.Set("HiddenGene", nbt.String(m.panda.hidden.Name()))
}
