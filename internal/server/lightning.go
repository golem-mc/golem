package server

import (
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"math"
	"slices"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"

	"github.com/google/uuid"
)

type boltEntity struct {
	bolt *entity.Bolt
	w    *world.World
	uuid uuid.UUID
	tags nbt.StringSet
	effectData
	bodyTrack[struct{}]
	cause uuid.UUID
	fires int
	hit   map[int32]bool
}

func boltSpawnPayload(it *boltEntity) []byte {
	typeID, _ := registry.EntityTypeID("minecraft:lightning_bolt")
	return spawnEntityPayload(spawnEntity{
		id: it.bolt.ID, uuid: it.uuid, typ: typeID,
		x: it.bolt.X, y: it.bolt.Y, z: it.bolt.Z,
		yaw: encodeAngle(it.yaw), pitch: encodeAngle(it.pitch),
		vx: it.vx, vy: it.vy, vz: it.vz,
	})
}

func (s *Server) rollThunder(dim *dimension, chunks []world.ChunkPos) {
	w := dim.w
	if !w.IsRaining() || !w.IsThundering() {
		return
	}
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	players := spawnPlayersOf(clients, w)
	for _, pos := range chunks {
		if !chunkIsSpawning(players, pos) || !rules.LightningStrikes(s.levelRng, s.lightningOdds) {
			continue
		}
		x := pos.X*16 + int32(s.levelRng.Intn(16))
		z := pos.Z*16 + int32(s.levelRng.Intn(16))
		x, y, z := s.lightningTargetAround(w, x, z)
		if !w.RainingAt(x, y, z) {
			continue
		}
		trap := s.rollTrapHorse(dim, x, y, z)
		s.spawnBolt(w, float64(x)+0.5, float64(y), float64(z)+0.5, trap, plugin.LightningWeather)
	}
}

func (s *Server) lightningTargetAround(w *world.World, x, z int32) (int32, int32, int32) {
	y := w.MotionBlockingHeight(x, z) + 1
	if rx, ry, rz, ok := w.ClosestLightningRod(x, y, z); ok {
		return rx, ry + 1, rz
	}
	search := rules.LightningSearchBox(x, y, z)
	var found [][3]int32

	s.mu.RLock()
	clients := slices.Collect(func(yield func(*client) bool) {
		for _, c := range s.clients {
			if c.theWorld() == w && !yield(c) {
				return
			}
		}
	})
	s.mu.RUnlock()
	for _, c := range clients {
		if !c.Alive() || !search.Hits(boxOf(c.Box())) {
			continue
		}
		pos := c.player.Position()
		cell := [3]int32{rules.BlockOf(pos.X), rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)}
		if w.SkyLightAt(cell[0], cell[1], cell[2]) == 15 {
			found = append(found, cell)
		}
	}
	s.mobsMu.Lock()
	for _, m := range s.herdOf(w).herd {
		if !m.Alive() || !search.Hits(boxOf(m.BlastBox())) {
			continue
		}
		cell := [3]int32{rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z)}
		if w.SkyLightAt(cell[0], cell[1], cell[2]) == 15 {
			found = append(found, cell)
		}
	}
	s.mobsMu.Unlock()
	s.armorStandsMu.Lock()
	for _, ent := range s.armorStands {
		m := ent.stand
		if ent.w != w || m.Dead || m.Health <= 0 || !search.Hits(boxOf(m.BlastBox())) {
			continue
		}
		cell := [3]int32{rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z)}
		if w.SkyLightAt(cell[0], cell[1], cell[2]) == 15 {
			found = append(found, cell)
		}
	}
	s.armorStandsMu.Unlock()
	s.mannequinsMu.Lock()
	for _, ent := range s.mannequins {
		m := ent.mannequin
		if ent.w != w || m.Dead || m.Dying() || !search.Hits(boxOf(m.BlastBox())) {
			continue
		}
		cell := [3]int32{rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z)}
		if w.SkyLightAt(cell[0], cell[1], cell[2]) == 15 {
			found = append(found, cell)
		}
	}
	s.mannequinsMu.Unlock()
	if px, py, pz, ok := rules.LightningPickTarget(s.levelRng, found); ok {
		return px, py, pz
	}
	return x, y, z
}

func boxOf(minX, minY, minZ, maxX, maxY, maxZ float64) rules.LightningBox {
	return rules.LightningBox{MinX: minX, MinY: minY, MinZ: minZ, MaxX: maxX, MaxY: maxY, MaxZ: maxZ}
}

func (s *Server) spawnBolt(w *world.World, x, y, z float64, visualOnly bool, cause plugin.LightningCause) *boltEntity {
	id := s.nextEntity()
	it := &boltEntity{
		bolt: entity.NewBolt(id, x, y, z, visualOnly, entity.NewDice(s.entitySeed(id))),
		w:    w,
		uuid: uuid.New(),
	}
	if !s.lightningAllowed(w, it.uuid, cause) {
		return nil
	}
	s.registerBolt(it)
	return it
}

func (s *Server) registerBolt(it *boltEntity) {
	boltTracker.register(s, it)
}

type boltEffect struct {
	live        *boltEntity
	step        entity.BoltStep
	w           *world.World
	uuid, cause uuid.UUID
	x, y, z     float64
	id          int32
	visualOnly  bool
	fires       int
	hit         map[int32]bool
}

type boltEffects []boltEffect

func (s *Server) tickBolts() {
	s.boltMu.Lock()
	fx := s.boltTickEffects[:0]
	alive := s.bolts[:0]
	for _, it := range s.bolts {
		step := it.bolt.Step()
		if step != (entity.BoltStep{}) {
			// Commands share this lock: one strike keeps one position and cause.
			b := it.bolt
			fx = append(fx, boltEffect{live: it, step: step, w: it.w, uuid: it.uuid, cause: it.cause,
				x: b.X, y: b.Y, z: b.Z, id: b.ID, visualOnly: b.VisualOnly, fires: it.fires, hit: it.hit})
		}
		if step.Done {
			boltTracker.unfile(it)
		} else {
			alive = append(alive, it)
		}
	}
	s.bolts = alive
	s.boltMu.Unlock()
	fx.apply(s)
	clear(fx)
	s.boltTickEffects = fx[:0]
}

// apply preserves each bolt's fire/block/hurt/advancement order, then tells removals.
func (fx boltEffects) apply(s *Server) {
	for i := range fx {
		it := &fx[i]
		step := it.step
		if step.Strike && rules.LightningFiresAtStrike(it.w.Difficulty()) {
			s.boltFire(it, 4)
		}
		if step.Strike {
			s.boltStrikeBlocks(it)
			s.gameEvent(it.w, rules.GameEventLightningStrike, it.x, it.y, it.z, rules.GameEventContext{})
		}
		if step.Flash {
			s.boltFire(it, 0)
		}
		if step.Harm {
			s.boltHurt(it)
		}
		if step.Done {
			s.boltAdvancements(it)
		}
	}
	if len(fx) == 0 {
		return
	}
	s.boltMu.Lock()
	for _, it := range fx {
		it.live.fires, it.live.hit = it.fires, it.hit
	}
	s.boltMu.Unlock()
	for _, it := range fx {
		if it.step.Done {
			s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{it.id}))
		}
	}
}

func (s *Server) boltStrikeBlocks(it *boltEffect) {
	x, y, z := rules.BlockOf(it.x), rules.BlockOf(it.y-1e-6), rules.BlockOf(it.z)
	s.afterLecternWake(it.w, func(p *world.Physics) ([]world.BlockChange, []world.Effect, []world.TNTPrime) {
		return p.LightningStruck(x, y, z)
	})
}

func (s *Server) boltFire(it *boltEffect, extra int) {
	b, w := it, it.w
	x, y, z := rules.BlockOf(b.x), rules.BlockOf(b.y), rules.BlockOf(b.z)
	if b.visualOnly {
		return
	}
	dim := s.dimensionOfWorld(w)
	s.refreshFireSpreadPlayers(dim)
	if !(fireSpreadChecker{dim: dim}).FireCanSpread(x, y, z) {
		return
	}
	light := func(x, y, z int32) {
		if rules.LightningLightsFire(w, x, y, z) && !s.pluginIgniteByLightning(w, x, y, z) {
			s.setBlockAndTell(w, x, y, z, rules.FireStateForPlacement(w, x, y, z))
			it.fires++
		}
	}
	light(x, y, z)
	for range extra {
		dx, dy, dz := rules.LightningFireOffset(s.levelRng)
		light(x+dx, y+dy, z+dz)
	}
}

func (it *boltEffect) markHit(id int32) {
	if it.hit == nil {
		it.hit = map[int32]bool{}
	}
	it.hit[id] = true
}

func (s *Server) boltAdvancements(it *boltEffect) {
	b, w := it, it.w
	view := boxOf(b.x-15, b.y-15, b.z-15, b.x+15, b.y+6+15, b.z+15)
	s.mu.RLock()
	var clients []*client
	watched := false
	for _, c := range s.clients {
		if c.theWorld() == w {
			clients = append(clients, c)
			watched = watched || c.advancements.Load() != nil
		}
	}
	s.mu.RUnlock()
	if !watched {
		return
	}
	var bystanders []string
	for _, c := range clients {
		if c.Alive() && !it.hit[c.player.EntityID] && view.Hits(boxOf(c.Box())) {
			bystanders = append(bystanders, "minecraft:player")
		}
	}
	s.mobsMu.Lock()
	for _, m := range s.herdOf(w).herd {
		if m.Alive() && !it.hit[m.ID] && view.Hits(boxOf(m.BlastBox())) {
			bystanders = append(bystanders, m.Type.Name())
		}
	}
	s.mobsMu.Unlock()
	now := time.Now()
	for _, c := range clients {
		pos := c.player.Position()
		dx, dy, dz := pos.X-b.x, pos.Y-b.y, pos.Z-b.z
		if float32(math.Sqrt(dx*dx+dy*dy+dz*dz)) >= 256 {
			continue
		}
		if progress := c.advancements.Load(); progress != nil {
			progress.LightningStrike(point(pos), [3]float64{b.x, b.y, b.z}, it.fires, bystanders, now)
		}
	}
}

func (s *Server) boltHurt(it *boltEffect) {
	b, w := it, it.w
	box := rules.LightningHurtBox(b.x, b.y, b.z)

	s.mu.RLock()
	var clients []*client
	for _, c := range s.clients {
		if c.theWorld() == w {
			clients = append(clients, c)
		}
	}
	s.mu.RUnlock()
	var struck []string
	for _, c := range clients {
		if !c.Alive() || !box.Hits(boxOf(c.Box())) {
			continue
		}
		it.markHit(c.player.EntityID)
		struck = append(struck, "minecraft:player")
		var ignite bool
		c.player.UpdateVitals(func(v *player.Vitals) {
			v.FireTicks, ignite = rules.LightningThunderHitFire(v.FireTicks)
		})
		if ignite {
			c.igniteForTicksBy(rules.LightningIgniteTicks, pluginEntity{id: it.uuid})
		}
		c.hurt(rules.LightningDamage, rules.DamageTypeLightningBolt, nil)
	}

	s.mobsMu.Lock()
	var hits []*entity.Mob
	var converts, flipped, charges []*mobEntity
	listening := s.plugins != nil && s.plugins.Has(pluginruntime.CreeperPower)
	h := s.herdOf(w)
	for _, m := range h.herd {
		if !m.Alive() || !box.Hits(boxOf(m.BlastBox())) {
			continue
		}
		it.markHit(m.ID)
		struck = append(struck, m.Type.Name())
		if (m.Type == entity.TypePig || m.Type == entity.TypeVillager) && w.Difficulty() != 0 {
			converts = append(converts, h.book[m])
			continue
		}
		if m.Type == entity.TypeMooshroom {
			if ent := h.book[m]; ent.lastBolt != it.uuid {
				ent.lastBolt = it.uuid
				if m.Mushroom == "brown" {
					m.SetMetadataMushroom("red")
				} else {
					m.SetMetadataMushroom("brown")
				}
				if !m.Silent {
					flipped = append(flipped, ent)
				}
			}
			continue
		}
		holdCharge := listening && entity.Family(m.Type) == entity.TypeCreeper
		hurt := m.ThunderHit(holdCharge, entity.CombustSource{By: pluginEntity{id: it.uuid}})
		if holdCharge {
			charges = append(charges, h.book[m])
		}
		if m.Type == entity.TypeCopperGolem {
			m.CopperStruck(it.uuid)
		}
		if hurt.BodyHurt && !hurt.Softened {
			hits = append(hits, m)
		}
	}
	s.mobsMu.Unlock()
	s.chargeCreepers(w, charges)
	var burned []*itemEntity
	s.itemsMu.Lock()
	for _, ent := range s.items {
		if ent.item.Dead || ent.w != w || !box.Hits(boxOf(ent.item.BlastBox())) {
			continue
		}
		it.markHit(ent.item.ID)
		struck = append(struck, "minecraft:item")
		if ent.item.ThunderHit() {
			s.itemHasDead = true
			burned = append(burned, ent)
		}
	}
	s.itemsMu.Unlock()
	var orbsGone []int32
	s.orbsMu.Lock()
	for _, ent := range s.orbs {
		if ent.orb.Dead || ent.w != w || !box.Hits(boxOf(ent.orb.BlastBox())) {
			continue
		}
		it.markHit(ent.orb.ID)
		struck = append(struck, "minecraft:experience_orb")
		if ent.orb.HurtDead(rules.LightningDamage) {
			s.orbHasDead = true
			orbsGone = append(orbsGone, ent.orb.ID)
		}
	}
	s.orbsMu.Unlock()
	vehicles, _, _ := s.boatSnapshots(nil)
	var vehicleHits []int32
	for _, t := range vehicles[w] {
		if box.Hits(boxOf(t.MinX, t.MinY, t.MinZ, t.MaxX, t.MaxY, t.MaxZ)) {
			it.markHit(t.EntityID)
			struck = append(struck, registry.EntityType(t.Type).Name())
			vehicleHits = append(vehicleHits, t.EntityID)
		}
	}
	var crystalHits []int32
	for _, t := range s.endCrystalSnapshots(nil)[w] {
		if box.Hits(boxOf(t.MinX, t.MinY, t.MinZ, t.MaxX, t.MaxY, t.MaxZ)) {
			it.markHit(t.EntityID)
			struck = append(struck, "minecraft:end_crystal")
			crystalHits = append(crystalHits, t.EntityID)
		}
	}
	var mannequinHits []*mannequinEntity
	s.mannequinsMu.Lock()
	for _, ent := range s.mannequins {
		m := ent.mannequin
		if ent.w != w || m.Dead || m.Dying() || !box.Hits(boxOf(m.BlastBox())) {
			continue
		}
		it.markHit(m.ID)
		struck = append(struck, mannequinEntityID)
		mannequinHits = append(mannequinHits, ent)
	}
	s.mannequinsMu.Unlock()
	var bulletHits []bulletStrike
	s.arrowsMu.Lock()
	for _, ent := range s.thrown {
		t := ent.throwable
		if ent.w != w || t.Dead || t.Kind != entity.ThrownShulkerBullet || !box.Hits(boxOf(t.BlastBox())) {
			continue
		}
		it.markHit(t.ID)
		struck = append(struck, "minecraft:shulker_bullet")
		bulletHits = append(bulletHits, ent.strikeBullet())
	}
	s.arrowsMu.Unlock()
	cause := it.cause
	if cause != uuid.Nil && len(struck) > 0 {
		if c := s.clientByUUID(cause); c != nil {
			if progress := c.advancements.Load(); progress != nil {
				progress.ChanneledLightning(struck, &advancement.Subjects{Victims: advancement.TypeOnly(struck)}, time.Now())
			}
		}
	}
	for _, ent := range converts {
		s.convertStruck(ent)
	}
	for _, ent := range flipped {
		s.broadcastSoundID(w, registry.SoundEntityMooshroomConvert, protocol.SoundCategoryNeutral,
			ent.mob.X, ent.mob.Y, ent.mob.Z, 2.0, 1.0)
	}
	for _, m := range hits {
		s.broadcastWorld(w, protocol.IDPlayDamageEvent,
			damageEventPayload(m.ID, rules.DamageTypeLightningBolt, 0, 0))
		s.broadcastWorld(w, protocol.IDPlayHurtAnimation, hurtAnimationPayload(m.ID, 0))
	}
	if len(burned) > 0 {
		ids := make([]int32, len(burned))
		spills := make([]itemSpill, len(burned))
		for i, ent := range burned {
			ids[i], spills[i] = ent.item.ID, spillOf(ent)
		}
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
		s.spillContents(spills)
	}
	for _, ent := range mannequinHits {
		s.hurtMannequin(ent, rules.LightningDamage, rules.DamageTypeLightningBolt, 0, 0, nil, false)
	}
	for _, ent := range s.cushionsWhere(w, func(minX, minY, minZ, maxX, maxY, maxZ, _, _, _ float64) bool {
		return box.Hits(boxOf(minX, minY, minZ, maxX, maxY, maxZ))
	}) {
		it.markHit(ent.id)
		s.breakCushion(ent, cushionStruck)
	}
	if len(orbsGone) > 0 {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(orbsGone))
	}
	for _, id := range vehicleHits {
		s.boatProjectileHit(boatProjectileBlow{w: w, boatID: id, damage: rules.LightningDamage})
	}
	for _, id := range crystalHits {
		s.projectileHitEndCrystal(crystalProjectileHit{w: w, crystalID: id})
	}
	applyEach(s, bulletHits, (*Server).bulletStruck)
}

func (s *Server) convertStruck(ent *mobEntity) {
	into := entity.TypeWitch
	if ent.mob.Type == entity.TypePig {
		into = entity.TypeZombifiedPiglin
	}
	if !s.transformAllowed(ent, into, plugin.TransformLightning) {
		return
	}
	s.mobsMu.Lock()
	h := s.herdOf(ent.w)
	if h.book[ent.mob] != ent || ent.mob.Dead {
		s.mobsMu.Unlock()
		return
	}
	h.remove(ent.mob)
	h.forget(ent.mob)
	holder := ent.mob.LeashHolderID
	s.mobsMu.Unlock()
	// Read the team before removing the old mob, which clears its membership.
	team, _ := s.scoreboard.PlayerTeam(ent.uuid.String())
	s.scoreboard.EntityRemoved(ent.uuid.String())

	s.broadcastWorld(ent.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{ent.mob.ID}))
	pig := into == entity.TypeZombifiedPiglin
	id := s.nextEntity()
	m := entity.NewMob(into, id, ent.mob.X, ent.mob.Y, ent.mob.Z, s.entitySeed(id))
	converted := convertedEntity(ent, m, ent.w, conversionParams{keepLootPickup: pig})
	converted.convertTeam = team
	m.LeashHolderID = holder
	if pig {
		m.EquipPiglinHand()
	} else {
		m.SetMetadataBabyAge(0)
		effective := s.effectiveDifficultyAt(ent.w, m.X, m.Z)
		local := rules.NewLocalDifficulty(ent.w.Difficulty(), effective)
		m.FinalizeSpawn(m.SpawnDice(), ent.w.Biome(rules.BlockOf(m.X), rules.BlockOf(m.Y), rules.BlockOf(m.Z)), nil, local)
		converted.raider = &raiderRef{ent: converted, canJoin: true}
	}
	m.Persistence = true
	s.addRiddenConversion(ent, converted)
}

func boltTag(it *boltEntity) *nbt.OrderedCompound {
	return boltTagAs(it, "minecraft:lightning_bolt")
}

func boltTagAs(it *boltEntity, id string) *nbt.OrderedCompound {
	b := it.bolt
	tag := orderedEntityBaseTag(id, b.X, b.Y, b.Z, it.vx, it.vy, it.vz,
		it.yaw, it.pitch, it.uuid, it.onGround, it.cooldown, it.fire, 0)
	it.put(tag)
	putTags(tag, it.tags.Values())
	return tag
}

func (s *Server) boltSnapshot(it *boltEntity, q *entityQuery) *entitySnapshot {
	typ := "minecraft:lightning_bolt"
	if rejectsEntityHead(q, typ, it.uuid, it.tags) {
		return nil
	}
	b := it.bolt
	pos := player.Position{X: b.X, Y: b.Y, Z: b.Z, Yaw: it.yaw, Pitch: it.pitch}
	e := s.snapshot(q, it.tags, it, b.ID, typ, "Lightning Bolt", it.uuid,
		s.dimensionOfWorld(it.w).name, pos, box6(b.X, b.Y, b.Z, b.X, b.Y, b.Z))
	if e != nil {
		e.bind(&s.boltMu, &it.tags, &boltEntityOps)
		e.setCustomName(it.custom.tag())
	}
	return e
}

func (s *Server) killBolt(it *boltEntity) {
	s.boltMu.Lock()
	boltTracker.unfile(it)
	s.bolts = slices.DeleteFunc(s.bolts, func(o *boltEntity) bool { return o == it })
	s.boltMu.Unlock()
	s.entityDestroyed(it.uuid)
	s.broadcastWorld(it.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{it.bolt.ID}))
}

func (s *Server) chargeCreepers(w *world.World, creepers []*mobEntity) {
	if len(creepers) == 0 {
		return
	}
	refused := make([]bool, len(creepers))
	for i, ent := range creepers {
		e := &plugin.CreeperPowerEvent{Creeper: pendingMob{id: ent.uuid}}
		s.plugins.Fire(e)
		refused[i] = e.Cancelled()
	}
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	h := s.herdOf(w)
	for i, ent := range creepers {
		if !refused[i] && h.book[ent.mob] == ent {
			ent.mob.SetMetadataPowered(true)
		}
	}
}
