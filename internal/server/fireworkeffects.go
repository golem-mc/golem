package server

import (
	"cmp"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/google/uuid"
	"math"
	"slices"
)

func (s *Server) burstMobsLocked(mobHits []thrownMobHit, burst fireworkBurst, clients []*client) []thrownMobHit {
	amount := rules.FireworkBurstDamage(burst.explosions)
	if amount <= 0 {
		return mobHits
	}
	dim := s.dimensionOfWorld(burst.it.w)
	box := burst.it.rocket.Box().Inflate(rules.FireworkBurstRadius)
	minX, minY, minZ, maxX, maxY, maxZ := box.Corners()
	bounds := [6]float64{minX, minY, minZ, maxX, maxY, maxZ}
	area, indexed := smallChunkArea(&bounds)
	// Damage listeners can move or remove bodies while the locks are released.
	var nearbyBuffer [16]*entity.Mob
	nearby := nearbyBuffer[:0]
	dim.mobs.mobsInArea(area, indexed, func(m *entity.Mob) bool {
		if box.Crosses(entity.NewAABB(m.BlastBox())) {
			nearby = append(nearby, m)
		}
		return true
	})
	slices.SortFunc(nearby, func(a, b *entity.Mob) int { return cmp.Compare(a.ID, b.ID) })
	var owner *client
	for _, c := range clients {
		if c.player != nil && c.player.EntityID == burst.it.ownerID {
			owner = c
			break
		}
	}
	var shooter *entity.Mob
	if source := s.mobByEntityIDLocked(burst.it.w, burst.it.ownerID); source != nil {
		shooter = source.mob
	}
	cause := projectileHurtSource(burst.it.ownerID, owner, shooter)
	for _, m := range nearby {
		if dim.mobs.record(m) == nil {
			continue
		}
		d := math.Sqrt(entity.Dist2(burst.x, burst.y, burst.z, m.X, m.Y, m.Z))
		if !rules.FireworkBurstInBurstRange(d) {
			continue
		}
		minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
		if !rules.FireworkBurstVisible(burst.it.w,
			burst.x, burst.y, burst.z, minX, minY, minZ, maxX, maxY, maxZ) {
			continue
		}
		from := ownerHitSource(m, owner, func() *entity.Mob { return shooter })
		dealt, healthBefore := rules.FireworkBurstFalloffDamage(amount, d), m.Health
		hurt := m.HurtVia(dealt, rules.DamageTypeFireworks, cause, uuid.Nil, burst.x-m.X, burst.z-m.Z, from)
		if !hurt.BodyHurt && !hurt.Accepted {
			continue
		}
		hit := thrownMobHit{
			damageType: rules.DamageTypeFireworks,
			w:          burst.it.w,
			victimID:   m.ID,
			kind:       m.Type,
			sound:      mobSound(m, true),
			volume:     m.SoundVolume(),
			pitch:      m.VoicePitch(),
			silent:     m.Silent,
			causeID:    causeEntityID(&damageCause{entityID: burst.it.ownerID}),
			directID:   causeEntityID(&damageCause{entityID: burst.it.rocket.ID}),
			x:          m.X, y: m.Y, z: m.Z,
			vx: m.VX, vy: m.VY, vz: m.VZ,
			softened: hurt.Softened,
		}
		if ent := dim.mobs.book[m]; ent != nil {
			hit.health = ent.syncHealth()
			hit.watchers = trackedWatchers(ent.tracked)
		}
		if hurt.Accepted && cause.Player {
			hit.award, hit.direct = true, "minecraft:firework_rocket"
			hit.dealt, hit.taken = dealt, healthBefore-m.Health
		}
		mobHits = append(mobHits, hit)
	}
	return mobHits
}

func (s *Server) burstMannequins(bursts []fireworkBurst) {
	for _, burst := range bursts {
		amount := rules.FireworkBurstDamage(burst.explosions)
		if amount <= 0 {
			continue
		}
		var dists []float64
		for i, ent := range s.mannequinsWhere(burst.it.w, func(m *entity.Mannequin) bool {
			d := math.Sqrt(entity.Dist2(burst.x, burst.y, burst.z, m.X, m.Y, m.Z))
			minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
			if !rules.FireworkBurstInBurstRange(d) || !rules.FireworkBurstVisible(burst.it.w,
				burst.x, burst.y, burst.z, minX, minY, minZ, maxX, maxY, maxZ) {
				return false
			}
			dists = append(dists, d)
			return true
		}) {
			s.hurtMannequinBy(ent, rules.FireworkBurstFalloffDamage(amount, dists[i]), rules.DamageTypeFireworks,
				causeEntityID(&damageCause{entityID: burst.it.ownerID}), burst.it.rocket.ID+1, nil, false, &mannequinKnockback{x: burst.x, z: burst.z})
		}
	}
}

func (s *Server) burstArmorStands(bursts []fireworkBurst) {
	// Read the creative source before taking each body kind's lock alone.
	burstCreative := make([]bool, len(bursts))
	for i, burst := range bursts {
		if owner := s.entityClient(burst.it.ownerID); owner != nil {
			burstCreative[i] = owner.player.GameMode() == protocol.GameModeCreative
		}
	}
	s.armorStandsMu.Lock()
	var goneStands []*armorStandEntity
	for i, burst := range bursts {
		if rules.FireworkBurstDamage(burst.explosions) <= 0 {
			continue
		}
		for _, ent := range s.armorStands {
			if ent.w != burst.it.w || ent.stand.Dead || ent.stand.Invisible || ent.stand.Marker {
				continue
			}
			if ent.stand.InvulnerableTo(rules.DamageTypeFireworks, burstCreative[i]) {
				continue
			}
			d := math.Sqrt(entity.Dist2(burst.x, burst.y, burst.z, ent.stand.X, ent.stand.Y, ent.stand.Z))
			if !rules.FireworkBurstInBurstRange(d) {
				continue
			}
			minX, minY, minZ, maxX, maxY, maxZ := ent.stand.BlastBox()
			if !rules.FireworkBurstVisible(burst.it.w,
				burst.x, burst.y, burst.z, minX, minY, minZ, maxX, maxY, maxZ) {
				continue
			}
			if slices.Contains(goneStands, ent) {
				continue
			}
			goneStands = append(goneStands, ent)
		}
	}
	for _, ent := range goneStands {
		standTracker.removeLocked(s, ent)
	}
	s.armorStandsMu.Unlock()
	for _, ent := range goneStands {
		s.breakArmorStandTail(ent, armorStandBreak{equipment: true})
	}

}
