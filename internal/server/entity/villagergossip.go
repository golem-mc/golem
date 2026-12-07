package entity

import (
	"slices"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/nbt"
)

type ReputationEvent uint8

const (
	ReputationTrade ReputationEvent = iota
	ReputationVillagerHurt
	ReputationVillagerKilled
	ReputationZombieVillagerCured
)

const (
	gossipDayTicks      = 24000
	gossipCooldown      = 1200
	gossipChatTicks     = 60
	gossipTransferCount = 10
	gossipTalkDist2     = 5.0
)

type villagerGossip struct {
	gossips    Gossips
	lastDecay  int64
	lastGossip int64
	scan       int
	witnesses  map[*Mob]villagerWitness
	level      World
}

type villagerWitness struct {
	order   int
	checked bool
	visible bool
}

func (m *Mob) PlayerReputation(id uuid.UUID) int32 { return m.vg.gossips.Reputation(id) }

func (m *Mob) OnReputationEvent(ev ReputationEvent, source uuid.UUID) {
	if m.Type != TypeVillager {
		return
	}
	if m.vg.gossips == nil {
		m.vg.gossips = Gossips{}
	}
	switch ev {
	case ReputationZombieVillagerCured:
		m.vg.gossips.add(source, GossipMajorPositive, 20)
		m.vg.gossips.add(source, GossipMinorPositive, 25)
	case ReputationTrade:
		m.vg.gossips.add(source, GossipTrading, 2)
	case ReputationVillagerHurt:
		m.vg.gossips.add(source, GossipMinorNegative, 25)
	case ReputationVillagerKilled:
		m.vg.gossips.add(source, GossipMajorNegative, 25)
	}
}

func (m *Mob) setRetaliate(id int32) {
	m.Retaliate = id
	m.retaliateStamp = m.Age
	if id != 0 {
		m.lastAttackerID, m.lastAttackerAge = id, m.Age
	}
	if id != 0 && m.Type == TypePiglin {
		m.barter.hurtBy = id
	}
}

func (m *Mob) villagerGossipStep() {
	vg := &m.vg
	if m.Unhappy > 0 {
		m.SetMetadataUnhappy(m.Unhappy - 1)
	}
	now := m.GameTime
	if vg.lastDecay == 0 {
		vg.lastDecay = now
		return
	}
	if now < vg.lastDecay+gossipDayTicks {
		return
	}
	vg.gossips.decay()
	vg.lastDecay = now
}

func (m *Mob) resetWitnesses() {
	m.vg.witnesses, m.vg.level = nil, nil
	m.vg.scan = m.Rand.Intn(villagerDangerScan)
	m.vb.kids.scan = m.Rand.Intn(villagerDangerScan)
}

func (m *Mob) senseWitnesses(t *tickView) {
	vg := &m.vg
	if vg.scan--; vg.scan > 0 {
		return
	}
	vg.scan = villagerDangerScan
	vg.level = t.w
	if bodies, ok := t.w.(*Bodies); ok {
		vg.level = bodies.World
	}
	clear(vg.witnesses)
	if t.villagersKnown && len(t.villagers) <= 1 {
		return
	}
	reach := m.followRange()
	box := m.mobBox().Inflate(reach)
	near := t.villagers
	if !t.villagersKnown || len(near) > villagerGridMinHerd {
		near = m.herdNearUnordered(t, reach)
	}
	for order, o := range near {
		if o == m || o.Type != TypeVillager || !o.Alive() || !box.Crosses(o.mobBox()) {
			continue
		}
		if vg.witnesses == nil {
			vg.witnesses = make(map[*Mob]villagerWitness)
		}
		if m.push != nil {
			order = o.pushIdx
		}
		vg.witnesses[o] = villagerWitness{order: order}
	}
}

func (m *Mob) seesWitness(w World, o *Mob) bool {
	candidate, remembered := m.vg.witnesses[o]
	if candidate.checked {
		return candidate.visible
	}
	r := m.visibilityRange(&Player{Invisible: o.hasEffect(mobEffectInvisibility), Worn: o.Worn})
	visible := o.Alive() && Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z) <= r*r && m.seesPoint(w, o.X, o.Y+o.EyeHeight(), o.Z)
	if remembered {
		candidate.checked, candidate.visible = true, visible
		m.vg.witnesses[o] = candidate
	}
	return visible
}

func (m *Mob) tellWitnesses(killer uuid.UUID) {
	for o := range m.vg.witnesses {
		if m.seesWitness(m.vg.level, o) {
			o.OnReputationEvent(ReputationVillagerKilled, killer)
		}
	}
}

func (m *Mob) gossipWith(o *Mob) bool {
	now := m.GameTime
	if cooling(now, m.vg.lastGossip) || cooling(now, o.vg.lastGossip) {
		return false
	}
	if m.vg.gossips == nil {
		m.vg.gossips = Gossips{}
	}
	m.vg.gossips.transferFrom(o.vg.gossips, m.Rand.Intn, gossipTransferCount)
	m.vg.lastGossip, o.vg.lastGossip = now, now
	return true
}

func cooling(now, last int64) bool { return now >= last && now < last+gossipCooldown }

type villagerChatGoal struct {
	m      *Mob
	target *Mob
	left   int
	act    villagerActivity
	recalc int
	pace   float64
	stop   float64
}

func (g *villagerChatGoal) CanStart(t *tickView) bool {
	m := g.m
	switch m.vb.activity {
	case actIdle:
		if m.Rand.Intn(4) != 0 {
			return false
		}
		g.target = m.nearestSeen(t, 64, func(o *Mob) bool { return o.Type == TypeVillager })
		g.pace, g.stop = 0.5, 2
	case actMeet:
		mp := m.vb.meetingPoint
		if m.Rand.Intn(100) != 0 || !m.memHere(mp) || !m.nearCenter(mp.at(), 4) {
			return false
		}
		g.target = m.nearestSeen(t, 32, func(o *Mob) bool { return o.Type == TypeVillager })
		g.pace, g.stop = 0.3, 1
	default:
		return false
	}
	g.act = m.vb.activity
	return g.target != nil
}

func (g *villagerChatGoal) Start(t *tickView) {
	g.left, g.recalc = gossipChatTicks, 0
	g.m.seekTo(t.w, g.target.X, g.target.Y, g.target.Z, g.pace, int32(g.stop))
}

func (g *villagerChatGoal) ShouldContinue(t *tickView) bool {
	tg := g.target
	return g.left > 0 && tg != nil && tg.Alive() && !tg.gone && g.m.vb.activity == g.act && g.m.sees(t, tg)
}

func (g *villagerChatGoal) Tick(t *tickView) {
	g.left--
	g.m.lookAtMob(g.target)
	if g.recalc--; g.recalc <= 0 {
		g.recalc = reducedTickDelay(followReplan)
		g.m.seekTo(t.w, g.target.X, g.target.Y, g.target.Z, 0.5, 2)
	}
	if Dist2(g.m.X, g.m.Y, g.m.Z, g.target.X, g.target.Y, g.target.Z) <= gossipTalkDist2 {
		if g.m.gossipWith(g.target) {
			g.m.spawnGolemIfNeeded(t, golemGossipVillagers)
		}
		g.m.shareWith(t, g.target)
	}
}

func (g *villagerChatGoal) Stop(*tickView) {
	g.target = nil
	g.m.stopSeeking()
}

func (m *Mob) saveGossip(out nbt.CompoundTag) {
	list := nbt.List{Elem: nbt.TypeCompound}
	for _, e := range m.vg.gossips.entries() {
		entry := nbt.NewOrderedCompound(3)
		entry.Set("Target", nbt.UUIDToIntArray(e.target))
		entry.Set("Type", nbt.String(gossipTypes[e.typ].id))
		entry.Set("Value", nbt.Int(e.value))
		list.Items = append(list.Items, entry)
	}
	out.Set("Gossips", list)
}

func (m *Mob) loadGossip(c nbt.Compound) {
	vg := &m.vg
	vg.lastDecay = 0
	if v, ok := nbt.LongValue(c["LastGossipDecay"]); ok {
		vg.lastDecay = v
	}
	list, held := nbt.Get[nbt.List](c, "Gossips")
	if !held && m.Type == TypeZombieVillager {
		vg.gossips = nil
		return
	}
	vg.gossips = Gossips{}
	for _, item := range list.Items {
		e, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		target, ok := nbt.UUIDField(e, "Target")
		name, _ := nbt.Get[nbt.String](e, "Type")
		value, _ := nbt.IntValue(e["Value"])
		typ := slices.IndexFunc(gossipTypes[:], func(t gossipTypeInfo) bool {
			return t.id == string(name)
		})
		if !ok || typ < 0 || value <= 0 {
			continue
		}
		vals := vg.gossips[target]
		vals[typ] = value
		vg.gossips[target] = vals
	}
}
