package server

import (
	"math"
	"math/rand"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const rodPitchSpread = 0.4

const bobberOwnerRangeSquared = 1024.0

const (
	fishingWearBody  = 5
	fishingWearItem  = 3
	fishingWearCatch = 1
	fishingWearBeach = 2
)

type bobberEntity struct {
	hook        *entity.Bobber
	w           *world.World
	uuid        uuid.UUID
	owner       uuid.UUID
	hookedExtra bobberExtraRef
	bodyTrack[bobberTold]
	shotMark

	tags nbt.StringSet

	custom customName
}

type bobberTold struct {
	hooked int32
	biting bool
	name   customName
}

var bobberTracker = trackedKind[*bobberEntity, bobberTold]{
	twinAt:       posTwin((*Server).bobberTwinAt),
	setDead:      func(it *bobberEntity) { it.hook.Dead = true },
	unlistOnKill: true,
	label:        "bobber",
	setPos: func(_ *Server, it *bobberEntity, to player.Position) {
		it.hook.SetPos(to.X, to.Y, to.Z)
		it.hook.VX, it.hook.VY, it.hook.VZ = 0, 0, 0
		it.hook.Yaw, it.hook.Pitch = to.Yaw, to.Pitch
	},
	vel:         func(it *bobberEntity) (vx, vy, vz *float64) { return &it.hook.VX, &it.hook.VY, &it.hook.VZ },
	ground:      func(it *bobberEntity) *bool { return &it.hook.OnGround },
	admitsType:  func(typ string) bool { return typ == bobberEntityID },
	rangeChunks: registry.EntityTypeFishingBobber.Size().TrackingRange,
	interval:    registry.EntityTypeFishingBobber.Size().UpdateInterval,
	lock:        func(s *Server) *sync.Mutex { return &s.bobbersMu },
	list:        func(s *Server) *[]*bobberEntity { return &s.bobbers },
	chunks:      func(s *Server) *entity.ChunkIndex[*bobberEntity] { return &s.bobberChunks },
	filing:      func(it *bobberEntity) *entity.Filing { return &it.hook.Filing },
	uuid:        func(it *bobberEntity) uuid.UUID { return it.uuid },
	track:       func(it *bobberEntity) *bodyTrack[bobberTold] { return &it.bodyTrack },
	world:       func(it *bobberEntity) *world.World { return it.w },
	id:          func(it *bobberEntity) int32 { return it.hook.ID },
	dead:        func(it *bobberEntity) bool { return it.hook.Dead },
	crossed:     func(_ *Server, it *bobberEntity, _ player.Position) { it.hook.VX, it.hook.VY, it.hook.VZ = 0, 0, 0 },
	box:         func(it *bobberEntity) [6]float64 { return corners(it.hook.BlastBox()) },
	pose: func(it *bobberEntity) bodyPose {
		h := it.hook
		return bodyPose{x: h.X, y: h.Y, z: h.Z, yaw: h.Yaw, pitch: h.Pitch, onGround: h.OnGround}
	},
	pairing: bobberPairing,
	own:     func(it *bobberEntity) bobberTold { return bobberTold{it.hook.HookedID, it.hook.Biting, it.custom} },
}

func newBobberEntity(hook *entity.Bobber, w *world.World, owner uuid.UUID) *bobberEntity {
	it := &bobberEntity{hook: hook, w: w, uuid: uuid.New(), owner: owner}
	it.tickCount = 1
	return it
}

func (c *client) handleUseFishingRod(hand int32) bool {
	if c.player.Vitals().Dead {
		return false
	}
	if c.player.GameMode() == protocol.GameModeSpectator {
		return false
	}
	held := c.heldItem(hand)
	if registry.Item(held.ItemID) != registry.ItemFishingRod {
		return false
	}
	if it := c.hookOf(); it != nil {
		c.retrieveBobber(hand, it, held)
	} else {
		c.castBobber(hand)
	}
	return true
}

func (c *client) hookOf() *bobberEntity {
	c.srv.bobbersMu.Lock()
	defer c.srv.bobbersMu.Unlock()
	for _, it := range c.srv.bobbers {
		if it.owner == c.player.UUID && !it.hook.Dead {
			return it
		}
	}
	return nil
}

// Resolve watchers after releasing bobbersMu, which is a leaf lock.
func (s *Server) takeBobber(it *bobberEntity) []*client {
	s.bobbersMu.Lock()
	alive := s.bobbers[:0]
	for _, other := range s.bobbers {
		if other != it {
			alive = append(alive, other)
		} else {
			bobberTracker.unfile(other)
		}
	}
	s.bobbers = alive
	it.hook.Dead = true
	s.entityDestroyed(it.uuid)
	shown := trackedWatchers(it.tracked)
	s.bobbersMu.Unlock()
	var watchers []*client
	for _, id := range shown {
		if c := s.clientByUUID(id); c != nil && c.theWorld() == it.w {
			watchers = append(watchers, c)
		}
	}
	return watchers
}

func (s *Server) bobberTwinAt(it *bobberEntity, to *dimension, pos player.Position) *bobberEntity {
	body := *it.hook
	body.ID = s.nextEntity()
	body.SetPos(pos.X, pos.Y, pos.Z)
	body.HookedID = 0
	twin := *it
	twin.hook, twin.w = &body, to.w
	twin.tracked = nil
	twin.tags = nbt.NewStringSet(it.tags.Values())
	return &twin
}

func (c *client) castBobber(hand int32) {
	s := c.srv
	pos := c.player.Position()
	eye := pos.Y + c.dims(c.player.Appearance().Pose).EyeHeight
	held := c.heldItem(hand)
	id := s.nextEntity()
	hook := entity.NewBobber(id, pos.X, eye, pos.Z,
		float64(pos.Yaw), float64(pos.Pitch), c.player.EntityID,
		s.entitySeed(id), rules.FishingLuck(held, c.itemEnchContext()), rules.FishingLureTicks(held, c.itemEnchContext()))
	it := newBobberEntity(hook, c.theWorld(), c.player.UUID)
	s.broadcastSoundID(c.theWorld(),
		registry.SoundEntityFishingBobberThrow, protocol.SoundCategoryNeutral,
		pos.X, pos.Y, pos.Z, 0.5, rodPitch(s.soundRng))

	if c.pluginFish(plugin.FishCast, it, nil, nil) {
		bobberTracker.register(s, it)
	}
	c.awardItemStat(registry.StatTypeUsed, held.ItemID, 1)
	c.useVibration(held, rules.GameEventItemInteractStart)
}

func rodPitch(r *rand.Rand) float32 {
	return float32(rodPitchSpread / (r.Float64()*rodPitchSpread + 0.8))
}

func (c *client) retrieveBobber(hand int32, it *bobberEntity, rod protocol.ItemStack) {
	s := c.srv
	pos := c.player.Position()
	watchers := s.takeBobber(it)
	hook := it.hook
	dx := pos.X - hook.X
	dy := pos.Y - hook.Y
	dz := pos.Z - hook.Z
	near := c.theWorld() == it.w && dx*dx+dy*dy+dz*dz <= bobberOwnerRangeSquared

	var wear int32
	if near && hook.HookedID != 0 {
		wear = fishingWearBody
		var hooked plugin.Entity
		if c.pluginListening(pluginruntime.PlayerFish) {
			hooked = s.hookedPluginEntity(it)
		}
		if !c.pluginFish(plugin.FishCaughtEntity, it, hooked, nil) {
			wear = 0
		} else if pulled, wasItem, item := s.pullHookedBody(it, pos); pulled {
			var items []protocol.ItemStack
			if wasItem {
				items = []protocol.ItemStack{item}
				wear = fishingWearItem
			}
			c.fishingRodHookedAdvancements(rod, s.hookedLoot(it), items)
		} else {
			wear = 0
		}
	} else if near && hook.Nibble > 0 {
		wear = fishingWearCatch
		lift := 0.08 * math.Sqrt(math.Sqrt(dx*dx+dy*dy+dz*dz))
		luck := float64(hook.Luck) + c.luckAttribute()
		x, y, z := rules.BlockOf(hook.X), rules.BlockOf(hook.Y), rules.BlockOf(hook.Z)
		ctx := rules.LootContext{
			Level:     s.lootLevelAt(it.w, hook.X, hook.Y, hook.Z),
			Origin:    [3]float64{hook.X, hook.Y, hook.Z},
			HasOrigin: true,
			Luck:      float32(luck),
			Tool:      rules.ToolOf(rod),
			This:      rules.LootEntity{Type: "minecraft:fishing_bobber", FishingHook: &rules.LootFishingHook{OpenWater: hook.OpenWater}},
			BiomeAt:   func(dx, dy, dz int32) string { return it.w.BiomeAt(x+dx, y+dy, z+dz) },
			BlockAt:   func(dx, dy, dz int32) uint16 { return it.w.BlockAt(x+dx, y+dy, z+dz) },
		}
		loot := rules.RollLoot(rules.FishingLootTable, &ctx, s.levelRng)
		c.fishingRodHookedAdvancements(rod, s.bobberLoot(it), loot)
		for _, stack := range loot {
			item := s.newItemEntity(it.w, stack, hook.X, hook.Y, hook.Z,
				dx*0.1, dy*0.1+lift, dz*0.1, 0)
			xp := hook.Rand.Intn(6) + 1
			if !c.pluginFish(plugin.FishCaught, it, pluginItemEntity{pluginEntity{host: s.pluginAdapter, id: item.uuid}}, &xp) {
				wear = 0
				break
			}
			s.registerFreshItem(item)
			if registry.Item(stack.ItemID).InTag(registry.ItemTagIDFishes) {
				c.awardStat(player.Custom(registry.CustomStatFishCaught), 1)
			}
			vx, vy, vz := s.orbPopVector()
			s.spawnOrb(c.theWorld(), pos.X, pos.Y+0.5, pos.Z+0.5, vx, vy, vz, xp)
		}
	} else if near && !hook.OnGround {
		c.pluginFish(plugin.FishReelIn, it, nil, nil)
	}
	if near && hook.OnGround {
		wear = fishingWearBeach
		if !c.pluginFish(plugin.FishInGround, it, nil, nil) {
			wear = 0
		}
	}

	for _, watcher := range watchers {
		watcher.send(protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{hook.ID}))
	}
	s.broadcastSoundID(c.theWorld(),
		registry.SoundEntityFishingBobberRetrieve, protocol.SoundCategoryNeutral,
		pos.X, pos.Y, pos.Z, 1.0, rodPitch(s.soundRng))

	if near && wear > 0 && c.player.GameMode() != protocol.GameModeCreative {
		c.itemUse.wear = wear
		c.itemUse.finishVibration = true
		return
	}
	if held := c.heldItem(hand); registry.Item(held.ItemID) == registry.ItemFishingRod {
		c.useVibration(held, rules.GameEventItemInteractFinish)
	}
}

func (s *Server) hookedPluginEntity(it *bobberEntity) plugin.Entity {
	id := it.hook.HookedID
	if body := s.relatedByID(it.w, id); body != nil {
		return s.pluginAdapter.pluginEntityOf(body)
	}
	if ref := it.hookedExtra; ref.kind == bobberItemTargets && ref.kind.lookup(s, it.w, id, ref.uuid).EntityID == id {
		return pluginItemEntity{pluginEntity{host: s.pluginAdapter, id: ref.uuid}}
	}
	return nil
}

func (c *client) luckAttribute() float64 {
	var luck float64
	c.player.Attributes(func(a *player.Attributes) {
		luck = a.Value(registry.AttributeLuck)
	})
	return luck
}

func (s *Server) pullHookedBody(it *bobberEntity, angler player.Position) (pulled, wasItem bool, item protocol.ItemStack) {
	hook := it.hook
	dx := (angler.X - hook.X) * 0.1
	dy := (angler.Y - hook.Y) * 0.1
	dz := (angler.Z - hook.Z) * 0.1

	id := hook.HookedID
	if ref := it.hookedExtra; ref.kind != nil {
		if ref.kind == bobberItemTargets {
			item, pulled = s.pullHookedItem(it.w, id, ref.uuid, dx, dy, dz)
			wasItem = pulled
		} else {
			pulled = ref.kind.pull(s, it.w, id, ref.uuid, dx, dy, dz)
		}
	} else {
		s.mobsMu.Lock()
		ent := s.mobByEntityIDLocked(it.w, id)
		if ent != nil && ent.mob.ID == id {
			m := ent.mob
			m.VX += dx
			m.VY += dy
			m.VZ += dz
			watchers := trackedWatchers(ent.tracked)
			motion := entityVelocityPayload(id, m.VX, m.VY, m.VZ)
			s.mobsMu.Unlock()
			s.tellWatchers(it.w, watchers, []outbound{{id: protocol.IDPlaySetEntityMotion, data: motion}})
			pulled = true
		} else {
			s.mobsMu.Unlock()
			if other := s.clientByEntityID(id); other != nil && other.theWorld() == it.w {
				pulled = true
			}
		}
	}
	if pulled {
		s.broadcastWorld(it.w, protocol.IDPlayEntityEvent,
			entityEventPayload(hook.ID, protocol.EntityStatusFishingPull))
	}
	return pulled, wasItem, item
}

func (s *Server) pullHookedItem(w *world.World, id int32, uuid uuid.UUID, dx, dy, dz float64) (protocol.ItemStack, bool) {
	s.itemsMu.Lock()
	defer s.itemsMu.Unlock()
	it, ok := s.itemChunks.ByUUID(uuid)
	if !ok || it.w != w || it.item.ID != id || it.item.Dead {
		return protocol.ItemStack{}, false
	}
	it.item.VX += dx
	it.item.VY += dy
	it.item.VZ += dz
	stack := it.item.Stack
	stack.Raw = slices.Clone(stack.Raw)
	return stack, true
}

func (s *Server) hookedLoot(it *bobberEntity) func() rules.LootEntity {
	id := it.hook.HookedID
	if id != 0 {
		if ref := it.hookedExtra; ref.kind != nil {
			return ref.kind.loot(s, it.w, id, ref.uuid)
		}
		if loot := s.mobLootByEntityID(it.w, id); loot != nil {
			return loot
		}
		if other := s.clientByEntityID(id); other != nil && other.theWorld() == it.w {
			return other.LootEntity
		}
	}
	return s.bobberLoot(it)
}

func (s *Server) bobberLoot(it *bobberEntity) func() rules.LootEntity {
	return func() rules.LootEntity {
		wasDead := it.hook.Dead
		it.hook.Dead = false
		snap := s.snapshotOf(&bobberEntityOps, it, nil)
		it.hook.Dead = wasDead
		if snap == nil {
			return rules.LootEntity{Type: bobberEntityID, FishingHook: &rules.LootFishingHook{OpenWater: it.hook.OpenWater}}
		}
		return command.LootEntityOf(snap)
	}
}

func bobberPairing(it *bobberEntity) []outbound {
	spawn := bobberSpawnPayload(it)
	meta := bobberMetadataPayload(it)
	if meta == nil {
		return bundle([]outbound{{id: protocol.IDPlaySpawnEntity, data: spawn}})
	}
	return spawnAndMetadata(spawn, meta)
}

func bobberSpawnPayload(it *bobberEntity) []byte {
	h := it.hook
	return spawnEntityPayload(spawnEntity{
		id: h.ID, uuid: it.uuid, typ: protocol.EntityTypeFishingBobber,
		x: h.X, y: h.Y, z: h.Z,
		vx: h.VX, vy: h.VY, vz: h.VZ,
		pitch: encodeAngle(h.Pitch),
		yaw:   encodeAngle(h.Yaw),
		data:  h.OwnerID,
	})
}

func bobberMetadataPayload(it *bobberEntity) []byte {
	return bobberMetadataTable(it, bobberTold{})
}

func bobberMetadataDeltaPayload(it *bobberEntity, was bobberTold) []byte {
	return bobberMetadataTable(it, was)
}

func bobberMetadataTable(it *bobberEntity, was bobberTold) []byte {
	h := it.hook
	var b protocol.Buffer
	b.PutVarInt(h.ID)
	head := b.Len()
	if h.HookedID != was.hooked {
		b.PutMetadata(protocol.MetadataIndexHookedEntity, protocol.MetadataVarInt)
		b.PutVarInt(bobberHookedWire(h.HookedID))
	}
	if h.Biting != was.biting {
		b.PutMetadata(protocol.MetadataIndexBite, protocol.MetadataBoolean)
		b.PutBool(h.Biting)
	}
	it.custom.putMetadata(&b, was.name)
	if b.Len() == head {
		return nil
	}
	b.EndMetadata()
	return b.Bytes()
}

func bobberHookedWire(hookedID int32) int32 {
	if hookedID == 0 {
		return 0
	}
	return hookedID + 1
}

type bobberBiteSound struct {
	w       *world.World
	x, y, z float64
	pitch   float32
}

func (s *Server) tickBobbers() {
	// Read other kinds' hit boxes before taking the bobber and mob locks.
	var firstQuery [1]bobberTargetQuery
	queries := firstQuery[:0]
	queryIndex := make(map[*bobberEntity]int)
	s.lockTick(&s.bobbersMu)
	for _, it := range s.bobbers {
		if !it.hook.Dead {
			queryIndex[it] = len(queries)
			queries = append(queries, bobberTargetQuery{w: it.w, box: bobberSearchBox(it.hook),
				hookedID: it.hook.HookedID, hookedExtra: it.hookedExtra})
		}
	}
	hasBobbers := len(s.bobbers) != 0
	s.unlockTick(&s.bobbersMu)
	if !hasBobbers {
		return
	}
	type angler struct {
		c           *client
		w           *world.World
		pos         player.Position
		chunkRadius int32
		rod         bool
		canInteract bool
		id          int32
	}
	s.mu.RLock()
	byUUID := make(map[uuid.UUID]*angler, len(s.clients))
	watchers := make(map[*world.World][]*angler)
	for _, c := range s.clients {
		if c.player == nil {
			continue
		}
		a := &angler{
			c: c, w: c.theWorld(), pos: c.player.Position(), chunkRadius: c.chunkRadius(),
			canInteract: !c.player.Vitals().Dead && c.player.GameMode() != protocol.GameModeSpectator,
			id:          c.player.EntityID,
		}
		a.rod = isFishingRod(c.heldItem(protocol.HandMain)) || isFishingRod(c.heldItem(protocol.HandOff))
		byUUID[c.player.UUID] = a
		watchers[a.w] = append(watchers[a.w], a)
	}
	s.mu.RUnlock()
	near := nearbyWorlds(watchers, func(a *angler) trackingWatcher {
		return trackingWatcher{c: a.c, x: a.pos.X, z: a.pos.Z, chunkRadius: a.chunkRadius}
	})
	defer releaseNearbyWorlds(near)

	var roots map[int32]int32
	playerTargets := make(map[*world.World][]entity.ArrowTarget)
	for i := range queries {
		q := &queries[i]
		if _, seen := playerTargets[q.w]; !seen {
			list := watchers[q.w]
			for _, a := range list {
				roots = s.bobberVehicleRoots(a.c, a.w, roots)
			}
			targets := make([]entity.ArrowTarget, 0, len(list))
			for _, a := range list {
				target := a.c.projectileTarget(a.pos, !a.canInteract)
				target.RootVehicle = roots[a.id]
				targets = append(targets, target)
			}
			slices.SortFunc(targets, bobberTargetOrder)
			playerTargets[q.w] = targets
		}
		q.readExtras(s)
	}

	var (
		out, gone      trackSends
		metas          sendList
		bites          []bobberBiteSound
		targetHits     []targetBlockHit
		projectileHits []projectileBlockHit
		particles      []bobberParticle
		fishing        []bobberFishing
		splashes       []projectileSplash
		landings       []projectileLanding
		bodyLandings   []bodyLanding
		shots          []projectileShot
	)

	listening := s.plugins != nil && s.plugins.Has(pluginruntime.PlayerFish)
	var targetStorage [8]entity.ArrowTarget
	targets := targetStorage[:0]
	s.lockTick(&s.bobbersMu)
	s.lockTick(&s.mobsMu)
	alive := s.bobbers[:0]
	for _, it := range s.bobbers {
		if it.hook.Dead {
			bobberTracker.unfile(it)
			continue
		}

		i, ok := queryIndex[it]
		if !ok || queries[i].box != bobberSearchBox(it.hook) || queries[i].hookedID != it.hook.HookedID {
			alive = append(alive, it)
			continue
		}
		q := &queries[i]
		players := playerTargets[it.w]
		targets = q.mobTargets(targets[:0], s.herdOf(it.w), roots)
		targets = append(targets, players...)
		for _, extra := range q.extras {
			targets = append(targets, extra.ArrowTarget)
		}

		var owner *entity.BobberOwner
		if a := byUUID[it.owner]; a != nil {
			dx := a.pos.X - it.hook.X
			dy := a.pos.Y - it.hook.Y
			dz := a.pos.Z - it.hook.Z
			body := bobberPlayerTarget(players, it.hook.OwnerID)
			owner = &entity.BobberOwner{
				Body:    body,
				Fishing: a.canInteract && a.rod && a.w == it.w && dx*dx+dy*dy+dz*dz <= bobberOwnerRangeSquared,
			}
		}
		hooked := q.hookedTarget(s, players)
		it.queue(&shots, it.w, it.hook.X, it.hook.Y, it.hook.Z, it.owner)
		nibbling := it.hook.Nibble > 0
		events := it.hook.Step(it.w, owner, &hooked, targets)
		if it.hook.HookedID != q.hookedID {
			it.hookedExtra = q.extraRef(it.hook.HookedID)
		}
		if it.hook.LandedFall > 0 {
			it.hook.LandedFall = 0
			bodyLandings = append(bodyLandings, bodyLanding{w: it.w, x: it.hook.X, y: it.hook.Y, z: it.hook.Z, halfWidth: entity.BobberHalfSize})
		}
		if nibbling && it.hook.Nibble <= 0 && !it.hook.Dead && listening {
			fishing = append(fishing, bobberFishing{it: it, state: plugin.FishFailed})
		}

		for _, ev := range events {
			switch ev.Kind {
			case entity.BobberBite:
				bite := bobberBiteSound{
					w: it.w,
					x: ev.X, y: ev.Y, z: ev.Z,
					pitch: float32(1.0 + (it.hook.Rand.Float64()-it.hook.Rand.Float64())*0.4),
				}
				if listening {
					fishing = append(fishing, bobberFishing{it: it, state: plugin.FishBite, sound: bite})
				} else {
					bites = append(bites, bite)
				}
			case entity.BobberHitBlock:
				landings = append(landings, blockProjectileLanding(it.w, ev.BlockHit, it.owner))
				if isTargetBlock(ev.BlockHit.State) {
					targetHits = append(targetHits, targetBlockHit{w: it.w, block: ev.BlockHit, ownerID: it.hook.OwnerID})
				}
				if isProjectileHitBlock(ev.BlockHit.State) {
					projectileHits = append(projectileHits, projectileBlockHit{w: it.w, block: ev.BlockHit,
						entityType: protocol.EntityTypeFishingBobber, ownerID: it.hook.OwnerID, ownerUUID: it.owner})
				}
			case entity.BobberHitTarget:
				landings = append(landings, projectileLanding{w: it.w, x: ev.X, y: ev.Y, z: ev.Z, ownerUUID: it.owner})
			case entity.BobberSplashed:
				splashes = append(splashes, projectileSplash{w: it.w, x: ev.X, y: ev.Y, z: ev.Z,
					volume: ev.Volume, pitch: ev.Pitch, owner: it.owner})
			case entity.BobberParticles:
				particles = append(particles, bobberParticle{
					w: it.w, particle: ev.Particle,
					x: ev.X, y: ev.Y, z: ev.Z,
					dx: ev.SpreadX, dy: ev.SpreadY, dz: ev.SpreadZ,
					speed: ev.Speed, count: ev.Count,
				})
			}
		}

		body := bobberTracker.body(it)
		mt := body.schedule(false)
		mt.gate = mt.gate && !it.hook.Dead
		var motion []byte
		if mt.gate && it.motionDue(it.hook.VX, it.hook.VY, it.hook.VZ, false) {
			motion = entityVelocityPayload(it.hook.ID, it.hook.VX, it.hook.VY, it.hook.VZ)
		}

		now := bobberTold{it.hook.HookedID, it.hook.Biting, it.custom}
		for _, i := range body.watchers(near[it.w]) {
			a := watchers[it.w][i]
			_, told := it.tracked.get(a.c)
			to := &out
			if told {
				to = &gone
			}
			was, seen := body.settle(a.c, a.pos.X, a.pos.Z, a.chunkRadius, to)
			if !seen || !told {
				continue
			}
			if was.own != now {
				metas.add(a.c, outbound{id: protocol.IDPlayEntityMetadata, data: bobberMetadataDeltaPayload(it, was.own)})
				was.own = now
			}
			if !mt.gate {
				continue
			}
			if motion != nil {
				out.moves.add(a.c, outbound{id: protocol.IDPlaySetEntityMotion, data: motion})
			}
			body.moveTold(was, a.c, mt, &out)
		}

		if it.hook.Dead {
			removal := outbound{id: protocol.IDPlayRemoveEntities, data: removeEntitiesPayload([]int32{it.hook.ID})}
			for _, i := range body.watchers(near[it.w]) {
				a := watchers[it.w][i]
				if _, told := it.tracked.get(a.c); told {
					gone.shows = append(gone.shows, removal)
					gone.showTos = append(gone.showTos, showTo{a.c, it.w})
				}
			}
			bobberTracker.unfile(it)
			continue
		}
		alive = append(alive, it)
	}
	s.bobbers = alive
	s.unlockTick(&s.mobsMu)
	s.unlockTick(&s.bobbersMu)
	s.hitTargetBlocks(targetHits)
	s.hitProjectileBlocks(projectileHits)
	applyEach(s, shots, (*Server).projectileShootEvent)
	applyEach(s, landings, (*Server).projectileLandEvent)
	s.runBodyLandings(bodyLandings)

	sendShows(out.shows, out.showTos)
	metas.send()
	out.moves.send()
	sendShows(gone.shows, gone.showTos)
	applyEach(s, splashes, (*Server).splashProjectile)
	if len(fishing) > 0 {
		owners := make(map[uuid.UUID]*client, len(byUUID))
		for id, a := range byUUID {
			owners[id] = a.c
		}
		bites = append(bites, s.pluginFishing(fishing, owners)...)
	}
	for _, bite := range bites {
		s.broadcastSoundID(bite.w,
			registry.SoundEntityFishingBobberSplash, protocol.SoundCategoryNeutral,
			bite.x, bite.y, bite.z, 0.25, bite.pitch)
	}
	for _, p := range particles {
		s.sendParticles(p.w, p.particle, p.x, p.y, p.z, p.dx, p.dy, p.dz, p.speed, p.count)
	}
}

type bobberFishing struct {
	it    *bobberEntity
	state plugin.FishState
	sound bobberBiteSound // the splash a bite makes unless a listener cancels it
}

func (s *Server) pluginFishing(stages []bobberFishing, owners map[uuid.UUID]*client) (sounds []bobberBiteSound) {
	for _, st := range stages {
		allowed := true
		if c := owners[st.it.owner]; c != nil {
			allowed = c.pluginFish(st.state, st.it, nil, nil)
		}
		if st.state != plugin.FishBite {
			continue
		}
		if !allowed {
			s.lockTick(&s.bobbersMu)
			st.it.hook.Nibble, st.it.hook.Biting, st.it.hook.TimeUntilHooked = 0, false, 1
			s.unlockTick(&s.bobbersMu)
			continue
		}
		sounds = append(sounds, st.sound)
	}
	return sounds
}

type bobberParticle struct {
	w                 *world.World
	particle          int32
	x, y, z           float64
	dx, dy, dz, speed float32
	count             int32
}

func isFishingRod(stack protocol.ItemStack) bool {
	return registry.Item(stack.ItemID) == registry.ItemFishingRod
}

func (c *client) enchPieces() []rules.EnchPiece {
	var pieces []rules.EnchPiece
	c.player.Inventory(func(inv *player.Inventory) {
		for i, stack := range inv.Equipment() {
			pieces = append(pieces, rules.EnchPiece{Stack: stack, Slot: player.EquipmentSlots[i]})
		}
	})
	return pieces
}
