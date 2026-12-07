package server

import (
	"math"
	"math/rand"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Run blasts outside every lock.
type blast struct {
	w         *world.World
	x, y, z   float64
	radius    float64
	causeID   int32
	causeName string

	causeKiller *rules.Killer

	causeUUID uuid.UUID
	directID  int32

	directUUID uuid.UUID

	directRemoved *removedBody

	directName *protocol.Text
	directType string
	directLoot *rules.LootEntity

	directInWater bool

	directLiving bool
	damageType   registry.DamageType

	silent bool
	rng    *rand.Rand

	chargedHeads bool

	blockResist func(bx, by, bz int32) (float64, bool)

	spared func(bx, by, bz int32) bool

	interaction rules.ExplosionInteraction

	harmless       bool
	knockbackScale float64

	burst       bool
	breezeBurst bool

	look *registry.EnchExplosionLook
	gust bool
	fire bool

	reflectedFireball bool

	sourceTeam string

	source *blastSourceBlock

	yield *float32
}

type blastSourceBlock struct {
	x, y, z int32
	state   uint16
}

type playerBlast struct {
	c          *client
	kx, ky, kz float64
	pushable   bool

	reached bool
}

type blastInputs struct {
	cancelled bool
	at        rules.Blast
	blocks    *world.BlockSnapshot
	destroyed rules.BlastBlocks
	// Read items and orbs before hurts can spawn either.
	items []*itemEntity
	orbs  []*orbEntity

	clients []*client

	sparedTeam string
	teams      map[string]string

	causeCreative bool
	causeIsPlayer bool
	causeIsMob    bool
	mobCause      entity.HurtSource
}

// Apply each body kind in field order before sending the explosion packet.
type blastEffects struct {
	heads     []mobDrops
	paintings []paintingTell
	frames    []frameTell
	knots     []knotTell
	cushions  []*fixtureEntity
	stands    []*armorStandEntity
	crystals  []*endCrystalEntity

	removed []int32
	spills  []itemSpill
	bullets []bulletStrike

	players   []playerBlast
	destroyed int
	cancelled bool
}

func (s *Server) runExplosion(blast blast) {
	var ok bool
	if blast, ok = s.explosionPrime(blast); !ok {
		return
	}
	s.gameEvent(blast.w, rules.GameEventExplode, blast.x, blast.y, blast.z, rules.GameEventContext{})
	s.sendBlast(blast, s.applyBlast(blast))
}

// Take each kind's lock separately and release them all before applying effects.
func (s *Server) applyBlast(b blast) blastEffects {
	in := s.blastInputs(b)
	if b.source != nil {
		b = s.blockExplodeEvent(b, &in)
	} else if b.directUUID != (uuid.UUID{}) {
		b = s.entityExplodeEvent(b, &in)
	}
	defer func() {
		if in.blocks != nil {
			in.blocks.Release()
		}
	}()
	fx := blastEffects{destroyed: len(in.destroyed), cancelled: in.cancelled}
	s.blastPlayers(b, &in, &fx)
	s.blastMobs(b, &in, &fx)
	s.blastBoats(b, &in)
	s.blastMinecarts(b, &in, &fx)
	s.blastHanging(b, &in, &fx)
	s.blastStands(b, &in, &fx)
	s.blastMannequins(b, &in)
	fx.crystals = s.blastEndCrystals(b, &in)
	s.blastPushed(b, &in, &fx)
	in.blocks.Release()
	in.blocks = nil
	s.applyBlastEffects(b.w, &fx, in.causeCreative, b.causeID, in.causeIsPlayer)
	s.blastBlocks(b, in.destroyed)
	return fx
}

func (s *Server) blastInputs(b blast) blastInputs {
	in := blastInputs{
		at:     rules.Blast{X: b.x, Y: b.y, Z: b.z, Radius: b.radius, KnockbackScale: b.knockbackScale},
		blocks: b.w.SnapshotBlocks(),
	}
	in.destroyed = rules.ExplosionBlocks(in.blocks, b.rng, b.x, b.y, b.z, b.radius, b.blockResist)
	if b.spared != nil {
		in.destroyed = slices.DeleteFunc(in.destroyed, func(c [3]int32) bool { return b.spared(c[0], c[1], c[2]) })
	}
	s.itemsMu.Lock()
	in.items = slices.Clone(s.items)
	s.itemsMu.Unlock()
	s.orbsMu.Lock()
	in.orbs = slices.Clone(s.orbs)
	s.orbsMu.Unlock()
	s.mu.RLock()
	in.clients = make([]*client, 0, len(s.clients))
	for _, c := range s.clients {
		if c.theWorld() == b.w {
			in.clients = append(in.clients, c)
		}
	}
	in.causeCreative = creativeClient(s.clients[b.causeUUID])
	in.causeIsPlayer = s.clients[b.causeUUID] != nil
	in.mobCause = entity.HurtSource{ID: b.causeID, UUID: b.causeUUID, Player: in.causeIsPlayer, Creative: in.causeCreative}
	s.mu.RUnlock()
	if b.sourceTeam != "" {
		if t, ok := s.scoreboard.Team(b.sourceTeam); ok && !t.FriendlyFire {
			in.sparedTeam, in.teams = b.sourceTeam, s.scoreboard.MemberTeams()
		}
	}
	return in
}

func (in *blastInputs) spares(id uuid.UUID) bool {
	return in.sparedTeam != "" && in.teams[id.String()] == in.sparedTeam
}

func (in *blastInputs) sparesHanging(w rules.BlockReader, id uuid.UUID, invulnerable bool, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	return (invulnerable && !in.causeCreative || in.spares(id)) &&
		rules.ExplosionExposure(w, minX, minY, minZ, maxX, maxY, maxZ, in.at.X, in.at.Y, in.at.Z) == 0
}

func (s *Server) blastPlayers(b blast, in *blastInputs, fx *blastEffects) {
	difficulty := b.w.Difficulty()
	fx.players = make([]playerBlast, len(in.clients))
	for i, c := range in.clients {
		fx.players[i].c = c
		pos := c.player.Position()
		dist, ok := in.at.Reach(pos.X, pos.Y, pos.Z)
		if !ok {
			continue
		}
		var resist float64
		c.player.Attributes(func(a *player.Attributes) {
			resist = a.Value(rules.ExplosionKnockbackResistanceAttribute)
		})
		eyeY := pos.Y + c.dims(c.player.Appearance().Pose).EyeHeight
		hit := in.at.Hit(in.blocks, dist, c.Box, func() (x, y, z float64) { return pos.X, eyeY, pos.Z }).Resisted(resist)
		fx.players[i] = playerBlast{c: c, kx: hit.KX, ky: hit.KY, kz: hit.KZ,
			pushable: rules.ExplosionPushesPlayer(c.player.GameMode(), c.flying.Load()), reached: true}
		if p := &fx.players[i]; p.pushable {
			p.kx, p.ky, p.kz, p.pushable = s.knockbackEventBy(c.pluginSelf(), s.blastPusher(b), p.kx, p.ky, p.kz)
		}
		if in.sparedTeam != "" && in.teams[c.player.Name] == in.sparedTeam {
			continue
		}
		if damage := rules.ExplosionAfterDifficulty(hit.Damage, difficulty); damage > 0 && !b.harmless {
			c.hurt(damage, b.damageType, blastCause(b))
		}
	}
}

func (s *Server) blastPusher(b blast) plugin.Entity {
	switch {
	case b.directRemoved != nil:
		return pluginRemoved{host: s.pluginAdapter, id: b.directRemoved.id, typ: b.directRemoved.typ, at: s.blastLocation(b)}
	case b.directUUID != uuid.Nil:
		return pluginEntity{host: s.pluginAdapter, id: b.directUUID}
	case b.causeUUID != uuid.Nil:
		return pluginEntity{host: s.pluginAdapter, id: b.causeUUID}
	}
	return nil
}

func (s *Server) blastMobs(b blast, in *blastInputs, fx *blastEffects) {
	w := b.w
	pusher := s.blastPusher(b)
	var pushes []*mobKnockback
	type landed struct {
		ent         *mobEntity
		kind        entity.MobType
		dealt, took float64
	}
	var hurts []landed
	var statuses sendList
	s.mobsMu.Lock()
	herd := s.herdOf(w)
	if b.causeID != 0 {
		owner, _ := s.mobByEntityIDAnyDimLocked(b.causeID)
		in.causeIsMob = owner != nil || !in.causeIsPlayer && b.directLiving && b.directID == b.causeID
		in.mobCause.Living = in.causeIsPlayer || in.causeIsMob
		if owner != nil {
			in.mobCause.UUID = owner.uuid
		}
	}
	for _, m := range herd.herd {
		if b.directLiving && m.ID == b.directID {
			continue
		}
		if m.Type == entity.TypeEnderDragon {
			s.blastDragon(b, in, m, herd.book[m], pusher, &pushes, func(dealt, took float64) {
				hurts = append(hurts, landed{herd.book[m], m.Type, dealt, took})
			})
			continue
		}
		dist, ok := in.at.Reach(m.X, m.Y, m.Z)
		if !ok {
			continue
		}
		hit := in.at.Hit(in.blocks, dist, m.BlastBox, m.EyePosition).
			Resisted(m.ExplosionKnockbackResistance())
		oldVX, oldVY, oldVZ, oldImpulse := m.VX, m.VY, m.VZ, m.Impulse
		if b.harmless || (in.sparedTeam != "" && m.Team == in.sparedTeam) {
			m.PushByBlast(hit.KX, hit.KY, hit.KZ)
			if kb := s.holdMobKnockbackBy(herd.book[m], pusher, oldVX, oldVY, oldVZ, oldImpulse); kb != nil {
				pushes = append(pushes, kb)
			}
			continue
		}
		wasAlive := m.Alive()
		damage := hit.Damage
		if b.reflectedFireball && m.ReflectedFireballKills() {
			damage = entity.ReflectedFireballDamage
		}
		healthBefore := m.Health
		hurt := s.hurtByBlast(b, m, damage, hit.KX, hit.KY, hit.KZ, in.mobCause)
		herd.record(m).collectHurtStatus(&statuses, hurt.Status)
		if took := healthBefore - m.Health; took > 0 && b.causeID != 0 {
			hurts = append(hurts, landed{herd.book[m], m.Type, damage, took})
		}
		if kb := s.holdMobKnockbackBy(herd.book[m], pusher, oldVX, oldVY, oldVZ, oldImpulse); kb != nil {
			pushes = append(pushes, kb)
		}
		if b.chargedHeads && wasAlive && m.Dead && w.BoolRule(world.RuleMobDrops) {
			if stacks := m.RollChargedHead(s.lootLevelAt(w, m.X, m.Y, m.Z)); len(stacks) > 0 {
				fx.heads = append(fx.heads, mobDrops{w: w, stacks: stacks, x: m.X, y: m.Y, z: m.Z})
				b.chargedHeads = false
			}
		}
	}
	protection := s.takeMobProtection()
	s.mobsMu.Unlock()
	statuses.send()
	protection.tell()
	for _, kb := range pushes {
		s.applyMobKnockback(kb)
	}
	if len(hurts) > 0 {
		if k := s.entityClient(b.causeID); k != nil {
			cause := blastCause(b)
			direct := rules.LootEntity{Type: b.directType}
			for _, h := range hurts {
				blow := s.blowOf(b.w, b.damageType, cause, h.dealt, h.took, false)
				if cause.directID != 0 {
					blow.Direct = func() rules.LootEntity { return direct }
				}
				k.hurtEntityAdvancements(advancement.Entity{Loot: s.mobLoot(h.ent), Blow: &blow})
			}
		}
	}
}

func (in *blastInputs) sparesVehicles(b blast) bool {
	return in.causeIsMob && !b.w.BoolRule(world.RuleMobGriefing)
}

func (s *Server) blastBoats(b blast, in *blastInputs) {
	if in.sparesVehicles(b) {
		return
	}
	eachLive(s, &boatTracker, b.w, func(it *boatEntity) {
		if dist, ok := in.at.Reach(it.boat.X, it.boat.Y, it.boat.Z); ok {
			hit := in.at.Hit(in.blocks, dist, it.boat.BlastBox, it.boat.EyePosition)
			if !b.harmless && !in.spares(it.uuid) {
				it.boat.Hurt(hit.Damage, b.damageType, in.causeCreative)
			}
			it.boat.Push(hit.KX, hit.KY, hit.KZ)
		}
	})
}

// Release the cart lock before a hurt retakes it.
func (s *Server) blastMinecarts(b blast, in *blastInputs, fx *blastEffects) {
	if in.sparesVehicles(b) {
		return
	}
	type hurt struct {
		it     *minecartEntity
		damage float64
	}
	var hurts []hurt
	eachLive(s, &minecartTracker, b.w, func(it *minecartEntity) {
		dist, ok := in.at.Reach(it.cart.X, it.cart.Y, it.cart.Z)
		if !ok {
			return
		}
		hit := in.at.Hit(in.blocks, dist, it.cart.BlastBox, it.cart.EyePosition)
		it.cart.Push(hit.KX, hit.KY, hit.KZ)
		queueMotion(s, b.w, &it.bodyTrack, minecartTracker.lock(s), it.cart.ID, &it.cart.VX, &it.cart.VY, &it.cart.VZ)
		if !b.harmless && !in.spares(it.uuid) {
			hurts = append(hurts, hurt{it, hit.Damage})
		}
	})
	for _, h := range hurts {
		s.minecartHurtBy(h.it, b.w, h.damage, in.causeCreative, entity.TNTCartHit{DamageType: b.damageType, OwnerID: b.causeID, Ignites: true})
	}
}

func (s *Server) blastHanging(b blast, in *blastInputs, fx *blastEffects) {
	if !b.affectsBlocklike() || b.harmless || b.directInWater {
		return
	}
	s.paintingsMu.Lock()
	var gone []*paintingEntity
	for _, p := range s.paintings {
		if _, ok := in.at.Reach(paintingCentreX(p), paintingCentreY(p), paintingCentreZ(p)); ok && p.w == b.w &&
			!in.sparesHanging(in.blocks, p.uuid, p.invulnerable, p.minX, p.minY, p.minZ, p.maxX, p.maxY, p.maxZ) {
			gone = append(gone, p)
		}
	}
	if s.hangingBreakListened() {
		s.paintingsMu.Unlock()
		by := removedByBlast(b)
		gone = slices.DeleteFunc(gone, func(p *paintingEntity) bool { return !s.askHangingBreak(p.uuid, by) })
		s.paintingsMu.Lock()
		gone = slices.DeleteFunc(gone, func(p *paintingEntity) bool { return paintingTracker.byIDLocked(s, b.w, p.id) != p })
	}
	for _, p := range gone {
		fx.paintings = append(fx.paintings, paintingTellOf(p))
		paintingTracker.removeLocked(s, p)
	}
	s.paintingsMu.Unlock()

	s.framesMu.Lock()
	var goneFrames []*frameEntity
	for _, f := range s.frames {
		if _, ok := in.at.Reach(frameCentreX(f), frameCentreY(f), frameCentreZ(f)); ok && f.w == b.w && !f.fixed &&
			!in.sparesHanging(in.blocks, f.uuid, f.invulnerable, f.minX, f.minY, f.minZ, f.maxX, f.maxY, f.maxZ) {
			goneFrames = append(goneFrames, f)
		}
	}
	if s.entityDamageListened() || s.hangingBreakListened() {
		s.framesMu.Unlock()
		goneFrames = askBlastBodies(s, b, goneFrames, func(f *frameEntity) uuid.UUID { return f.uuid })
		by := removedByBlast(b)
		goneFrames = slices.DeleteFunc(goneFrames, func(f *frameEntity) bool { return !s.askHangingBreak(f.uuid, by) })
		s.framesMu.Lock()
		goneFrames = slices.DeleteFunc(goneFrames, func(f *frameEntity) bool { return frameTracker.byIDLocked(s, b.w, f.id) != f })
	}
	for _, f := range goneFrames {
		fx.frames = append(fx.frames, frameTellOf(f))
		frameTracker.removeLocked(s, f)
	}
	s.framesMu.Unlock()

	s.knotsMu.Lock()
	for _, k := range s.knots {
		minX, minY, minZ, maxX, maxY, maxZ := knotBox(k)
		if _, ok := in.at.Reach((minX+maxX)/2, (minY+maxY)/2, (minZ+maxZ)/2); ok && k.w == b.w &&
			!in.sparesHanging(in.blocks, k.uuid, k.invulnerable, minX, minY, minZ, maxX, maxY, maxZ) {
			fx.knots = append(fx.knots, knotTellOf(k))
		}
	}
	s.knotsMu.Unlock()

	fx.cushions = s.cushionsWhere(b.w, func(_, _, _, _, _, _, x, y, z float64) bool {
		_, ok := in.at.Reach(x, y, z)
		return ok
	})
	fx.cushions = slices.DeleteFunc(fx.cushions, func(c *fixtureEntity) bool {
		minX, minY, minZ, maxX, maxY, maxZ := entity.FixtureBox(c.kind, c.tag, c.x, c.y, c.z)
		return in.sparesHanging(in.blocks, c.uuid, s.cushionInvulnerable(c), minX, minY, minZ, maxX, maxY, maxZ)
	})
}

func (s *Server) blastStands(b blast, in *blastInputs, fx *blastEffects) {
	if !b.affectsBlocklike() {
		return
	}
	s.armorStandsMu.Lock()
	defer s.armorStandsMu.Unlock()
	for _, ent := range s.armorStands {
		if ent.w != b.w || ent.stand.Dead || ent.stand.Invisible || ent.stand.Marker {
			continue
		}
		dist, ok := in.at.Reach(ent.stand.X, ent.stand.Y, ent.stand.Z)
		if !ok {
			continue
		}
		if b.harmless || ent.stand.InvulnerableTo(b.damageType, in.causeCreative) || in.spares(ent.uuid) {
			hit := in.at.Hit(in.blocks, dist, ent.stand.BlastBox, ent.stand.EyePosition)
			ent.stand.Push(hit.KX, hit.KY, hit.KZ)
			continue
		}
		fx.stands = append(fx.stands, ent)
	}
	if s.entityDamageListened() {
		s.armorStandsMu.Unlock()
		fx.stands = askBlastBodies(s, b, fx.stands, func(e *armorStandEntity) uuid.UUID { return e.uuid })
		s.armorStandsMu.Lock()
		fx.stands = slices.DeleteFunc(fx.stands, func(e *armorStandEntity) bool { return standTracker.byIDLocked(s, b.w, e.stand.ID) != e })
	}
	for _, ent := range fx.stands {
		standTracker.removeLocked(s, ent)
	}
}

func (s *Server) blastMannequins(b blast, in *blastInputs) {
	var told []mannequinHurt
	at := &[3]float64{b.x, b.y, b.z}
	cause, direct := int32(0), int32(0)
	if b.causeID != 0 {
		cause = b.causeID + 1
	}
	if b.directID != 0 {
		direct = b.directID + 1
	}
	s.mannequinsMu.Lock()
	for _, ent := range s.mannequins {
		m := ent.mannequin
		if ent.w != b.w || m.Dead || m.Dying() {
			continue
		}
		dist, ok := in.at.Reach(m.X, m.Y, m.Z)
		if !ok {
			continue
		}
		eyeY := m.Y + m.EyeHeight()
		hit := in.at.Hit(in.blocks, dist, m.BlastBox, func() (x, y, z float64) { return m.X, eyeY, m.Z }).
			Resisted(m.Attributes.Value(rules.ExplosionKnockbackResistanceAttribute))
		if !b.harmless && !in.spares(ent.uuid) {
			if fx, landed := s.hurtMannequinLocked(ent, hit.Damage, b.damageType, cause, direct, at, in.causeCreative, nil); landed {
				told = append(told, fx)
			}
		}
		m.Push(hit.KX, hit.KY, hit.KZ)
	}
	s.mannequinsMu.Unlock()
	for _, fx := range told {
		s.tellMannequinHurt(fx)
	}
}

func (b blast) affectsBlocklike() bool {
	if b.directType == "minecraft:wind_charge" || b.directType == "minecraft:breeze_wind_charge" {
		return false
	}
	return b.w.BoolRule(world.RuleMobGriefing) || b.interaction.RemovesBlocks()
}

func (b blast) sparesItems() bool {
	return !b.affectsBlocklike()
}

const tntSightCacheMin = 64

const tntParallelMin = tntSightCacheMin

type tntBlastTarget struct {
	it   *tntEntity
	dist float64
}

func (s *Server) blastPushed(b blast, in *blastInputs, fx *blastEffects) {
	var hurtItems [][3]float64
	verdicts := s.askBlastItems(b, in)
	s.itemsMu.Lock()
	items := in.items
	if b.sparesItems() {
		items = nil
	}
	walkLive(&itemTracker, items, b.w, func(it *itemEntity) {
		if dist, ok := in.at.Reach(it.item.FeetPosition()); ok {
			hit := in.at.Hit(in.blocks, dist, it.item.BlastBox, it.item.EyePosition)
			damage := float32(hit.Damage)
			if v, asked := verdicts[it]; asked {
				damage = v
			}
			landed := !b.harmless && !in.spares(it.uuid) && (verdicts == nil || damage > 0) && it.item.Hurt(damage, b.damageType, in.causeCreative)
			if landed {
				x, y, z := it.item.FeetPosition()
				hurtItems = append(hurtItems, [3]float64{x, y, z})
			}
			if landed && it.item.Dead {
				s.itemHasDead = true
				fx.removed = append(fx.removed, it.item.ID)
				fx.spills = append(fx.spills, spillOf(it))
				s.entityDestroyed(it.uuid)
				return
			}
			it.item.Push(hit.KX, hit.KY, hit.KZ)
			queueMotion(s, b.w, &it.bodyTrack, &s.itemsMu, it.item.ID, &it.item.VX, &it.item.VY, &it.item.VZ)
		}
	})
	s.itemsMu.Unlock()
	for _, p := range hurtItems {
		s.gameEvent(b.w, rules.GameEventEntityDamage, p[0], p[1], p[2], s.attackerEventContext(b.causeID))
	}
	s.orbsMu.Lock()
	walkLive(&orbTracker, in.orbs, b.w, func(it *orbEntity) {
		if dist, ok := in.at.Reach(it.orb.X, it.orb.Y, it.orb.Z); ok {
			hit := in.at.Hit(in.blocks, dist, it.orb.BlastBox, it.orb.EyePosition)
			if !b.harmless && !in.spares(it.uuid) && it.orb.HurtDead(hit.Damage) {
				s.orbHasDead = true
				fx.removed = append(fx.removed, it.orb.ID)
				s.entityDestroyed(it.uuid)
				return
			}
			it.orb.Push(hit.KX, hit.KY, hit.KZ)
			queueMotion(s, b.w, &it.bodyTrack, &s.orbsMu, it.orb.ID, &it.orb.VX, &it.orb.VY, &it.orb.VZ)
		}
	})
	s.orbsMu.Unlock()

	s.arrowsMu.Lock()
	walkLive(&arrowTracker, s.arrows, b.w, func(it *arrowEntity) {
		if dist, ok := in.at.Reach(it.arrow.X, it.arrow.Y, it.arrow.Z); ok {
			hit := in.at.Hit(in.blocks, dist, it.arrow.BlastBox, it.arrow.EyePosition)
			it.arrow.Push(hit.KX, hit.KY, hit.KZ)
			queueMotion(s, b.w, &it.bodyTrack, &s.arrowsMu, it.arrow.ID, &it.arrow.VX, &it.arrow.VY, &it.arrow.VZ)
		}
	})
	walkLive(&thrownTracker, s.thrown, b.w, func(it *thrownEntity) {
		if dist, ok := in.at.Reach(it.throwable.X, it.throwable.Y, it.throwable.Z); ok {
			if it.throwable.Redirectable() {
				it.throwable.OwnerID, it.ownerUUID = b.causeID, b.causeUUID
			}
			if it.throwable.Kind.IsWindCharge() {
				return
			}
			hit := in.at.Hit(in.blocks, dist, it.throwable.BlastBox, it.throwable.EyePosition)
			if it.throwable.Kind == entity.ThrownShulkerBullet && !b.harmless && !in.spares(it.uuid) {
				fx.bullets = append(fx.bullets, it.strikeBullet())
				return
			}
			it.throwable.Push(hit.KX, hit.KY, hit.KZ)
		}
	})
	s.arrowsMu.Unlock()

	s.blastTNT(b, in, fx, tntParallelMin, runtime.GOMAXPROCS(0))
	eachLive(s, &fallingTracker, b.w, func(it *fallingEntity) {
		if dist, ok := in.at.Reach(it.fb.X, it.fb.Y, it.fb.Z); ok {
			hit := in.at.Hit(in.blocks, dist, it.fb.BlastBox, it.fb.EyePosition)
			it.fb.Push(hit.KX, hit.KY, hit.KZ)
		}
	})
	s.blastDrifters(b, in, fx)
}

func (s *Server) blastDrifters(b blast, in *blastInputs, fx *blastEffects) {
	eachLive(s, &fireworkTracker, b.w, func(it *fireworkEntity) {
		r := it.rocket
		if hit, ok := in.pushAt(r.X, r.Y, r.Z, r.BlastBox, r.EyePosition); ok {
			r.Push(hit.KX, hit.KY, hit.KZ)
			queueMotion(s, b.w, &it.bodyTrack, fireworkTracker.lock(s), r.ID, &r.VX, &r.VY, &r.VZ)
		}
	})
	eachLive(s, &eyeTracker, b.w, func(it *eyeEntity) {
		e := it.eye
		if hit, ok := in.pushAt(e.X, e.Y, e.Z, e.BlastBox, e.EyePosition); ok {
			e.Push(hit.KX, hit.KY, hit.KZ)
			queueMotion(s, b.w, &it.bodyTrack, eyeTracker.lock(s), e.ID, &e.VX, &e.VY, &e.VZ)
		}
	})
	eachLive(s, &cloudTracker, b.w, func(it *cloudEntity) {
		c := it.cloud
		hit, ok := in.pushAt(c.X, c.Y, c.Z,
			func() (float64, float64, float64, float64, float64, float64) { return c.Box().Corners() },
			func() (float64, float64, float64) { return c.X, c.Y + eyeOfHeight(0.5), c.Z })
		if ok {
			it.vx, it.vy, it.vz = it.vx+hit.KX, it.vy+hit.KY, it.vz+hit.KZ
		}
	})
	eachLive(s, &fangsTracker, b.w, func(it *fangsEntity) {
		f := it.fangs
		hit, ok := in.pushAt(f.X, f.Y, f.Z, f.BlastBox,
			func() (float64, float64, float64) { return f.X, f.Y + eyeOfHeight(entity.FangsHeight), f.Z })
		if ok {
			it.vx, it.vy, it.vz = it.vx+hit.KX, it.vy+hit.KY, it.vz+hit.KZ
		}
	})

	s.fixturesMu.Lock()
	for _, it := range s.fixtures {
		if it.dead || it.w != b.w {
			continue
		}
		box := func() (float64, float64, float64, float64, float64, float64) {
			return entity.FixtureBox(it.kind, it.tag, it.x, it.y, it.z)
		}
		hit, ok := in.pushAt(it.x, it.y, it.z, box, func() (float64, float64, float64) {
			_, minY, _, _, maxY, _ := box()
			return it.x, it.y + eyeOfHeight(maxY-minY), it.z
		})
		if ok {
			vx, vy, vz := entityMotionOfTag(it.tag)
			it.tag["Motion"] = vec3Tag(vx+hit.KX, vy+hit.KY, vz+hit.KZ)
		}
	}
	s.fixturesMu.Unlock()
}

func (in *blastInputs) pushAt(x, y, z float64, box func() (float64, float64, float64, float64, float64, float64), eye func() (float64, float64, float64)) (rules.BlastHit, bool) {
	dist, ok := in.at.Reach(x, y, z)
	if !ok {
		return rules.BlastHit{}, false
	}
	return in.at.Hit(in.blocks, dist, box, eye), true
}

func eyeOfHeight(height float64) float64 { return float64(float32(height) * 0.85) }

func (s *Server) blastTNT(b blast, in *blastInputs, fx *blastEffects, parallelMin, workers int) {
	s.tntMu.Lock()
	defer s.tntMu.Unlock()
	near := s.tntBlasts.near(s.tnts, b.x, b.y, b.z, b.radius*2)
	targets := s.tntBlastTargets[:0]
	walkLive(&tntTracker, near, b.w, func(it *tntEntity) {
		if dist, ok := in.at.Reach(it.tnt.X, it.tnt.Y, it.tnt.Z); ok {
			targets = append(targets, tntBlastTarget{it: it, dist: dist})
		}
	})
	if len(targets) == 0 {
		return
	}

	n := len(targets)
	if cap(s.tntBlastHits) < n {
		s.tntBlastHits = make([]rules.BlastHit, n)
	}
	hits := s.tntBlastHits[:n]

	if n >= parallelMin && workers > 1 {
		minX, maxX := b.x, b.x
		minY, maxY := b.y, b.y
		minZ, maxZ := b.z, b.z
		for _, t := range targets {
			bx0, by0, bz0, bx1, by1, bz1 := t.it.tnt.BlastBox()
			minX, maxX = min(minX, bx0), max(maxX, bx1)
			minY, maxY = min(minY, by0), max(maxY, by1)
			minZ, maxZ = min(minZ, bz0), max(maxZ, bz1)
		}
		sight := rules.NewPrefilledBlocks(in.blocks,
			int32(math.Floor(minX))-1, int32(math.Floor(minY))-1, int32(math.Floor(minZ))-1,
			int32(math.Floor(maxX))+1, int32(math.Floor(maxY))+1, int32(math.Floor(maxZ))+1)
		defer sight.Release()

		const batch = 32
		w := min(workers, (n+batch-1)/batch)
		var next atomic.Int64
		var wg sync.WaitGroup
		for range w {
			wg.Go(func() {
				for {
					start := int(next.Add(batch) - batch)
					if start >= n {
						return
					}
					end := min(start+batch, n)
					for i := start; i < end; i++ {
						t := targets[i]
						hits[i] = in.at.Hit(sight, t.dist, t.it.tnt.BlastBox, t.it.tnt.BlastOrigin)
					}
				}
			})
		}
		wg.Wait()
	} else {
		var sight rules.BlockReader = in.blocks
		if n >= tntSightCacheMin {
			cache := rules.NewCachedBlocks(in.blocks, b.x, b.y, b.z, b.radius*2+1)
			defer cache.Release()
			sight = cache
		}
		for i, t := range targets {
			hits[i] = in.at.Hit(sight, t.dist, t.it.tnt.BlastBox, t.it.tnt.BlastOrigin)
		}
	}

	for i, t := range targets {
		hit := hits[i]
		t.it.tnt.Push(hit.KX, hit.KY, hit.KZ)
		queueMotion(s, b.w, &t.it.bodyTrack, &s.tntMu, t.it.tnt.ID, &t.it.tnt.VX, &t.it.tnt.VY, &t.it.tnt.VZ)
	}
	clear(targets)
	s.tntBlastTargets = targets[:0]
}

// The caller holds the body's lock, mu.
func queueMotion[S any](s *Server, w *world.World, t *bodyTrack[S], mu *sync.Mutex, id int32, vx, vy, vz *float64) {
	if t.motionQueued {
		return
	}
	if len(t.tracked) == 0 {
		t.motionDue(*vx, *vy, *vz, false)
		return
	}
	t.motionQueued = true
	s.blastMotionMu.Lock()
	s.blastMotions = append(s.blastMotions, func() {
		mu.Lock()
		t.motionQueued = false
		var watchers []uuid.UUID
		var data []byte
		if t.motionDue(*vx, *vy, *vz, false) && len(t.tracked) > 0 {
			data, watchers = entityVelocityPayload(id, *vx, *vy, *vz), trackedWatchers(t.tracked)
		}
		mu.Unlock()
		if watchers != nil {
			s.tellWatchers(w, watchers, []outbound{{id: protocol.IDPlaySetEntityMotion, data: data}})
		}
	})
	s.blastMotionMu.Unlock()
}

// Runs after every phase that can explode, so a body pushed twice in a tick is told once.
func (s *Server) flushBlastMotions() {
	s.blastMotionMu.Lock()
	run := s.blastMotions
	s.blastMotions = nil
	s.blastMotionMu.Unlock()
	for _, f := range run {
		f()
	}
}

func (s *Server) applyBlastEffects(w *world.World, fx *blastEffects, causeCreative bool, causeID int32, causeIsPlayer bool) {
	for _, drops := range fx.heads {
		s.scatterDrops(drops)
	}
	for _, tell := range fx.paintings {
		s.nonLivingDied(tell.w, tell.centreX, tell.centreY, tell.centreZ, rules.GameEventContext{})
		s.breakPaintingTail(tell, causeCreative)
	}
	for _, tell := range fx.frames {
		s.nonLivingDied(tell.w, tell.centreX, tell.centreY, tell.centreZ, rules.GameEventContext{})
		s.breakFrameTail(tell, causeCreative)
	}
	for _, tell := range fx.knots {
		s.nonLivingDied(tell.w, tell.x, tell.y, tell.z, rules.GameEventContext{})
		s.downKnot(tell)
	}
	for _, ent := range fx.cushions {
		s.breakCushion(ent, cushionBreakBy(causeCreative))
	}
	for _, ent := range fx.stands {
		s.breakArmorStandTail(ent, armorStandBreak{equipment: true})
	}
	for _, ent := range fx.crystals {
		sourceID := int32(0)
		if causeIsPlayer {
			sourceID = causeID
		}
		s.destroyEndCrystal(ent, sourceID)
	}
	for _, id := range fx.removed {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{id}))
	}
	s.spillContents(fx.spills)
	applyEach(s, fx.bullets, (*Server).bulletStruck)
}

func (s *Server) blastBlocks(b blast, destroyed rules.BlastBlocks) {
	w := b.w
	var removed []world.BlockChange
	if b.interaction.RemovesBlocks() {
		// Batch sorted crater removals. Vanilla shuffles and removes each block separately.
		dug := make([]world.BlockChange, 0, len(destroyed))
		for _, pos := range destroyed {
			dug = append(dug, world.BlockChange{X: pos[0], Y: pos[1], Z: pos[2], State: airBlockState})
		}
		removed = w.SetBlocks(dug)
		// Finish all removals before any neighbor wake can write into the crater.
		updates := make([]world.BlockChange, len(removed))
		for i, old := range removed {
			updates[i] = world.BlockChange{X: old.X, Y: old.Y, Z: old.Z, State: airBlockState}
		}
		s.tellSectionBlocks(w, updates)
	}
	var drops rules.BlastDrops
	if len(removed) > 0 {
		var loot blastBlockLoot
		for _, old := range removed {
			s.explodedBlock(b, old, &drops, &loot)
		}
	}
	for _, d := range drops.Drops() {
		s.spawnBlockDrop(w, d.Pos[0], d.Pos[1], d.Pos[2], d.Stack)
	}
	if b.interaction == rules.ExplosionTrigger {
		canTrigger := !b.breezeBurst || w.BoolRule(world.RuleMobGriefing)
		for _, pos := range destroyed {
			x, y, z := pos[0], pos[1], pos[2]
			state := w.BlockAt(x, y, z)
			if isHiveState(state) {
				s.angerBeesAround(w, x, y, z)
				continue
			}
			if !canTrigger || state == airBlockState {
				continue
			}
			changes, effects, primes := s.physicsFor(w).ExplosionTrigger(x, y, z)
			for _, e := range effects {
				s.tellEffect(w, e)
			}
			s.tellBlockChanges(w, changes)
			for _, t := range primes {
				s.primeTNT(w, t)
			}
		}
	}
	for _, old := range removed {
		s.updateNeighborShapes(w, old.X, old.Y, old.Z)
		s.blockChanged(w, old.X, old.Y, old.Z, old.State)
	}
	if b.fire {
		for _, c := range rules.ExplosionFireCells(w, s.levelRng, destroyed) {
			s.setBlockAndTell(w, c[0], c[1], c[2], rules.FireStateForPlacement(w, c[0], c[1], c[2]))
		}
	}
	s.relightChanges(w, removed)
}

type blastBlockLoot struct {
	context rules.LootContext
	stacks  []protocol.ItemStack
}

func (loot *blastBlockLoot) setBlock(b blast, old world.BlockChange) {
	ctx := &loot.context
	if ctx.Level == nil {
		w := b.w
		ctx.Level = rules.LevelWithoutOrigin(w, w.LootReads())
		ctx.HasBlock = true
		ctx.Radius = b.interaction.LootRadius(b.radius)
		if b.yield != nil {
			ctx.Radius = yieldLootRadius(*b.yield)
		}
		ctx.This.Type = b.directType
		if b.directLoot != nil {
			ctx.This = *b.directLoot
		}
		ctx.BlockAt = func(dx, dy, dz int32) uint16 {
			o := ctx.Origin
			return w.BlockAt(rules.BlockOf(o[0])+dx, rules.BlockOf(o[1])+dy, rules.BlockOf(o[2])+dz)
		}
	}
	ctx.BlockState = old.State
	ctx.SetBlockOrigin(old.X, old.Y, old.Z)
}

func (s *Server) explodedBlock(b blast, old world.BlockChange, drops *rules.BlastDrops, loot *blastBlockLoot) {
	w := b.w
	block := registry.BlockOf(old.State)
	switch rules.ExplodedBlockOf(block, w) {
	case rules.ExplodedNothing:
		return
	case rules.ExplodedPrimed:
		s.spawnTNT(w,
			float64(old.X)+0.5, float64(old.Y), float64(old.Z)+0.5,
			rules.TNTShortFuse(b.rng, entity.TNTDefaultFuse),
			b.causeID, b.causeName, b.causeUUID, true)
		return
	case rules.ExplodedInfested:
		s.spawnInfestation(w, old.X, old.Y, old.Z)
	}

	loot.setBlock(b, old)
	ctx := &loot.context
	if registry.PistonHasBlockEntityBlocks[block] {
		s.explodeBlockEntity(b, old, block, ctx)
	} else {
		setBlockLootComponents(ctx, w, old.X, old.Y, old.Z, nil, world.ItemComponents{})
		ctx.BlockEntity, ctx.Extra = nil, nil
	}
	loot.stacks = rules.RollLootInto(loot.stacks[:0], rules.BlockLootTable(block), ctx, b.rng)
	pos := [3]int32{old.X, old.Y, old.Z}
	for _, stack := range loot.stacks {
		drops.Add(stack, pos)
	}
}

func (s *Server) explodeBlockEntity(b blast, old world.BlockChange, block registry.Block, ctx *rules.LootContext) {
	w := b.w
	if isHiveState(old.State) {
		if hiveBlasters[b.directType] {
			s.releaseHiveBees(w, old.X, old.Y, old.Z, old.State, nil, true)
		}
		s.angerBeesAround(w, old.X, old.Y, old.Z)
	}
	components, tag := brokenBlockEntity(w, old.X, old.Y, old.Z)
	setBlockLootComponents(ctx, w, old.X, old.Y, old.Z, nil, components)
	ctx.BlockEntity, ctx.Extra = tag, components.Extra
	if block == registry.BlockCreakingHeart {
		s.creakingHeartExploded(b, old.X, old.Y, old.Z, old.State)
	}
	container, customName := s.breakBlockEntity(w, old.X, old.Y, old.Z, old.State, true,
		func(be *world.BlockEntity, spills []protocol.ItemStack) {
			for _, stack := range spills {
				s.spawnBlockDrop(w, old.X, old.Y, old.Z, stack)
			}
		})
	ctx.Container = container
	if customName != nil {
		ctx.CustomName = customName
	}
}

func (s *Server) sendBlast(b blast, fx blastEffects) {
	for _, p := range fx.players {
		pos := p.c.player.Position()
		if entity.Dist2(pos.X, pos.Y, pos.Z, b.x, b.y, b.z) >= 64*64 {
			continue
		}
		if p.pushable {
			p.c.player.AddVelocity(p.kx, p.ky, p.kz)
		}
		if p.reached {
			impact := [3]float64{pos.X, pos.Y, pos.Z}
			p.c.player.UpdateVitals(func(v *player.Vitals) {
				v.ExplosionImpact, v.ExplosionCause = &impact, b.directType
				if b.directType == "minecraft:wind_charge" {
					rules.SetImpulseImpact(v, impact)
				} else {
					v.ImpulseGraceTicks = 0
				}
			})
		}
		if fx.cancelled {
			continue
		}
		p.c.sendIn(b.w, protocol.IDPlayExplosion, b.payload(int32(fx.destroyed), p.kx, p.ky, p.kz, p.pushable))
	}
}

// mobsMu guards pendingExploder.
func (s *Server) hurtByBlast(b blast, m *entity.Mob, damage, kx, ky, kz float64, cause entity.HurtSource) entity.HurtResult {
	s.pendingExploder = blastCause(b).exploder
	defer func() { s.pendingExploder = nil }()
	return m.HurtByCausedBlast(damage, kx, ky, kz, b.damageType, cause)
}

func blastCause(b blast) *damageCause {
	cause, direct := b.causeID, b.directID
	if cause == 0 {
		cause = -1
	}
	if direct != 0 {
		direct++
	}
	c := &damageCause{entityID: cause, directID: direct, x: b.x, y: b.y, z: b.z, killer: b.causeKiller, directName: b.directName}
	if b.directUUID != uuid.Nil {
		c.exploder = &removedBody{id: b.directUUID, typ: blastEntityType(b), isCause: b.causeID != 0 && b.causeID == b.directID}
	}
	return c
}

func (b blast) payload(blockCount int32, kx, ky, kz float64, pushed bool) []byte {
	var p protocol.Buffer
	p.PutF64(b.x)
	p.PutF64(b.y)
	p.PutF64(b.z)
	p.PutF32(float32(b.radius))
	p.PutI32(blockCount)
	p.PutBool(pushed)
	if pushed {
		p.PutF64(kx)
		p.PutF64(ky)
		p.PutF64(kz)
	}
	switch {
	case b.gust:
		if rules.ExplosionSmall(b.radius) {
			p.PutVarInt(protocol.ParticleGustEmitterSmall)
		} else {
			p.PutVarInt(protocol.ParticleGustEmitterLarge)
		}
		p.PutVarInt(protocol.SoundEventBreezeWindBurst)
		p.PutVarInt(0)
		p.PutBool(!b.silent)
		return p.Bytes()
	case b.burst:
		if rules.ExplosionSmall(b.radius) {
			p.PutVarInt(protocol.ParticleGustEmitterSmall)
		} else {
			p.PutVarInt(protocol.ParticleGustEmitterLarge)
		}
		if b.breezeBurst {
			p.PutVarInt(protocol.SoundEventBreezeWindBurst)
		} else {
			p.PutVarInt(protocol.SoundEventWindChargeBurst)
		}
		p.PutVarInt(0) // no block particle alternatives
		p.PutBool(!b.silent)
		return p.Bytes()
	}
	if l := b.look; l != nil {
		if rules.ExplosionSmall(b.radius) {
			p.PutVarInt(l.Small)
			p.PutRaw(l.SmallOptions)
		} else {
			p.PutVarInt(l.Large)
			p.PutRaw(l.LargeOptions)
		}
		protocol.PutSoundHolder(&p, l.Sound)
		p.PutVarInt(int32(len(l.Blocks)))
		for _, e := range l.Blocks {
			p.PutVarInt(e.Particle)
			p.PutRaw(e.Options)
			p.PutF32(e.Scaling)
			p.PutF32(e.Speed)
			p.PutVarInt(e.Weight)
		}
		p.PutBool(!b.silent)
		return p.Bytes()
	}
	if rules.ExplosionSmall(b.radius) {
		p.PutVarInt(protocol.ParticleExplosion)
	} else {
		p.PutVarInt(protocol.ParticleExplosionEmitter)
	}
	p.PutVarInt(protocol.SoundEventGenericExplode)
	p.PutVarInt(2) // the block particle alternatives
	p.PutVarInt(protocol.ParticlePoof)
	p.PutF32(0.5)
	p.PutF32(1.0)
	p.PutVarInt(1)
	p.PutVarInt(protocol.ParticleSmoke)
	p.PutF32(1.0)
	p.PutF32(1.0)
	p.PutVarInt(1)
	p.PutBool(!b.silent)
	return p.Bytes()
}

func (t *mobDimTick) creeperExploded(fx *mobEffects, ev entity.MobEvent) {
	h, w := t.h, t.w
	var explodedUUID uuid.UUID
	portalCooldown := 0
	causeName := mobTypeName(ev.Mob).Plain()
	causeKiller := &rules.Killer{Name: mobTypeName(ev.Mob)}
	if ent, ok := h.book[ev.Mob]; ok {
		explodedUUID = ent.uuid
		portalCooldown = ent.portal.Cooldown
		causeName = mobName(ent)
		causeKiller = t.s.mobKiller(ent)
		h.forget(ev.Mob)
		fx.scoreDrops = append(fx.scoreDrops, goneMob{ent.uuid, plugin.RemoveDiscard})
		fx.remove(w, ev.Mob.ID)
		m := ev.Mob
		if m.Type == entity.TypeCreeper {
			if active := m.AllEffects(); len(active) > 0 {
				fx.creeperClouds = append(fx.creeperClouds, creeperCloud{w: w, x: m.X, y: m.Y, z: m.Z, effects: active})
			}
		}
		minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
		fx.triggers = append(fx.triggers, mobEffectTrigger{
			w: w, body: m,
			box: entity.NewAABB(minX, minY, minZ, maxX, maxY, maxZ).Inflate(2),
			x:   m.X, y: m.Y, z: m.Z,
			dice: m.Rand, effects: m.AllEffects(),
			killed: true, height: maxY - minY,
		})
	}
	interaction := rules.MobExplosionInteraction(w)
	if ev.Mob.Type == entity.TypeSulfurCube {
		interaction = rules.TNTExplosionInteraction(w)
		if !w.BoolRule(world.RuleMobGriefing) {
			interaction = rules.ExplosionKeep
		}
	}
	var blockResist func(int32, int32, int32) (float64, bool)
	var spared func(int32, int32, int32) bool
	if ev.Mob.Type == entity.TypeSulfurCube && (portalCooldown > 0 || t.sulfurPortalCooling[ev.Mob]) {
		spared, blockResist = portalSparing(w)
	}
	fx.blasts = append(fx.blasts, blast{
		blockResist: blockResist, spared: spared,
		w: w,
		x: ev.X, y: ev.Y, z: ev.Z,
		radius:       ev.Radius,
		fire:         ev.Fire,
		causeID:      ev.Mob.ID,
		causeName:    causeName,
		causeKiller:  causeKiller,
		directID:     ev.Mob.ID,
		directUUID:   explodedUUID,
		directType:   ev.Mob.Type.Name(),
		directLoot:   frozenMobLoot(ev.Mob),
		directLiving: true,
		silent:       ev.Mob.Silent,

		directInWater: ev.Mob.InWater(),
		chargedHeads:  ev.Mob.Powered,

		causeUUID:  explodedUUID,
		damageType: rules.DamageTypePlayerExplosion,
		rng:        ev.Mob.Rand,
		sourceTeam: ev.Mob.Team,

		interaction: interaction,
	})
}

func (s *Server) blastDragon(b blast, in *blastInputs, m *entity.Mob, ent *mobEntity, pusher plugin.Entity, pushes *[]*mobKnockback, landedHurt func(dealt, took float64)) {
	defer m.AimDragonPart(entity.DragonBody)
	typ := int32(m.Type)
	for part := -1; part < 8; part++ {
		x, y, z := m.X, m.Y, m.Z
		box, aim := m.BlastBox, m.EyePosition
		if part >= 0 {
			p := entity.DragonPartTarget(m, typ, part)
			x, y, z = (p.MinX+p.MaxX)/2, p.MinY, (p.MinZ+p.MaxZ)/2
			box = func() (float64, float64, float64, float64, float64, float64) {
				return p.MinX, p.MinY, p.MinZ, p.MaxX, p.MaxY, p.MaxZ
			}
			aim = func() (float64, float64, float64) { return x, p.EyeY, z }
		}
		dist, ok := in.at.Reach(x, y, z)
		if !ok {
			continue
		}
		hit := in.at.Hit(in.blocks, dist, box, aim)
		if part == -1 {
			hit = hit.Resisted(m.ExplosionKnockbackResistance())
			oldVX, oldVY, oldVZ, oldImpulse := m.VX, m.VY, m.VZ, m.Impulse
			m.PushByBlast(hit.KX, hit.KY, hit.KZ)
			if kb := s.holdMobKnockbackBy(ent, pusher, oldVX, oldVY, oldVZ, oldImpulse); kb != nil {
				*pushes = append(*pushes, kb)
			}
		}
		if !b.harmless {
			m.AimDragonPart(part)
			before := m.Health
			s.hurtByBlast(b, m, hit.Damage, 0, 0, 0, in.mobCause)
			if took := before - m.Health; took > 0 && b.causeID != 0 {
				landedHurt(m.DragonPartDamage(hit.Damage), took)
			}
		}
	}
}

func portalSparing(w *world.World) (spared func(int32, int32, int32) bool, blockResist func(int32, int32, int32) (float64, bool)) {
	spared = func(x, y, z int32) bool { return registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockNetherPortal }
	blockResist = func(x, y, z int32) (float64, bool) {
		if spared(x, y, z) {
			return -0.3, true
		}
		return 0, false
	}
	return spared, blockResist
}
