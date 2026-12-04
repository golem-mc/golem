package server

import (
	"errors"
	"github.com/golem-mc/golem/internal/server/advancement"
	"iter"
	"log/slog"
	"maps"
	"math"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// Gather under mobsMu and send after releasing it.

const corpseTicks = 20

type mobEntity struct {
	spawnReason uint8
	// mobsMu guards the tracking equipment fields. Zero equipGen means unread.
	equipSeen mobEquipment
	equipGen  uint32
	equipRead uint64
	// Replace metaSeen by copy to keep shared watcher baselines immutable.
	metaSeen *mobMetadataState
	metaRead uint64
	mob      *entity.Mob
	w        *world.World
	herd     *mobHerd // registration and lookup are guarded by mobsMu
	uuid     uuid.UUID
	uuidText string

	bodyTrack[mobShown]

	locatorIcon player.LocatorIcon

	raider *raiderRef

	lastBolt uuid.UUID

	teleported bool

	equipSounds []protocol.SoundHolder

	resendOffers func()

	vehicle *boatEntity

	cart *minecartEntity

	rider *client

	extra []*client

	dying bool

	converting bool

	firstX, firstY, firstZ float64

	portal rules.EntityPortal

	pendingPassengers []uuid.UUID

	carriedPassengers []nbt.Tag

	fixtureSeat   *fixtureEntity
	extraRiderIDs []int32

	saved nbt.Compound

	name        nbt.Tag
	nameVisible bool

	tags nbt.StringSet

	convertTeam string

	leash     leashRef
	leashOf   int32
	leashWait int
}

type mobShown struct {
	meta *mobMetadataState

	wornGen    uint32
	head       uint8
	vx, vy, vz float64
	worn       mobEquipment
}

func mobShownOf(ent *mobEntity) mobShown {
	m := ent.mob
	return mobShown{head: encodeAngle(m.HeadYaw), vx: m.VX, vy: m.VY, vz: m.VZ,
		meta: ent.metadataState(), worn: mobEquipmentNow(m)}
}

func mobStackRange(m *entity.Mob) int {
	r := entity.MobTrackingRange(m.Type)
	for _, p := range m.Passengers {
		r = max(r, mobStackRange(p))
	}
	return r
}

var mobTracker = trackedKind[*mobEntity, mobShown]{
	steppedPath: true,
	rangeOf:     func(ent *mobEntity) int { return entity.MobTrackingRange(ent.mob.Type) },
	passengerRange: func(ent *mobEntity) int {
		r := 0
		if ent.rider != nil || len(ent.extra) > 0 {
			r = entity.PlayerTrackingRange
		}
		for _, p := range ent.mob.Passengers {
			r = max(r, mobStackRange(p))
		}
		return r
	},
	intervalOf: func(ent *mobEntity) int { return ent.mob.UpdateInterval() },
	lock:       func(s *Server) *sync.Mutex { return &s.mobsMu },
	all: func(s *Server) iter.Seq[*mobEntity] {
		return func(yield func(*mobEntity) bool) {
			for _, dim := range s.allDims() {
				for _, ent := range dim.mobs.book {
					if !yield(ent) {
						return
					}
				}
			}
		}
	},
	track: func(ent *mobEntity) *bodyTrack[mobShown] { return &ent.bodyTrack },
	world: func(ent *mobEntity) *world.World { return ent.w },
	id:    func(ent *mobEntity) int32 { return ent.mob.ID },

	dead: func(*mobEntity) bool { return false },
	pose: func(ent *mobEntity) bodyPose {
		m := ent.mob
		return bodyPose{x: m.X, y: m.Y, z: m.Z, yaw: m.Yaw, pitch: m.Pitch, onGround: m.OnGround}
	},
	readBody: func(ent *mobEntity) (*bodyTrack[mobShown], *world.World, int32, bodyPose) {
		m := ent.mob
		return &ent.bodyTrack, ent.w, m.ID, bodyPose{x: m.X, y: m.Y, z: m.Z, yaw: m.Yaw, pitch: m.Pitch, onGround: m.OnGround}
	},
	pairing: mobPairing,
	own:     mobShownOf,
}

type dyingMob struct {
	id      int32
	remains int

	ent *mobEntity
}

type cubeSplit struct {
	w     *world.World
	from  *mobEntity
	split entity.Split
}

type mobHerd struct {
	w    *world.World
	herd entity.Mobs

	events []entity.MobEvent
	paths  entity.MobPathScratch
	book   map[*entity.Mob]*mobEntity

	moveMarks map[*entity.Mob]markState
	moveGen   uint32
	lootExtra func(*mobHerd, *mobEntity) func(*rules.LootEntity)
	// mobsMu guards the stable, one-based records and the free slots.
	records            []*mobEntity
	freeRecords        []int
	byUUID             map[uuid.UUID]*entity.Mob
	byID               map[int32]*mobEntity // includes the IDs reserved for dragon parts
	dragonBodies       []*entity.Mob
	widePiercingBodies []*entity.Mob
	dying              []dyingMob
	woken              map[world.ChunkPos]struct{}
	carried            map[world.ChunkPos][]nbt.Tag

	listed map[world.ChunkPos]bool

	wokenForWrite map[world.ChunkPos]bool

	wakeSet   uint64
	wakeSetOK bool

	writeTeams []tagTeam

	wardens atomic.Int32

	dragons atomic.Int32

	illagers int32

	colliders int32

	vexes int32

	goats int32

	leashWaits []*mobEntity

	version uint64

	chunks     entity.ChunkIndex[*entity.Mob]
	nearSeen   map[world.ChunkPos]struct{} // scratch of mobsNearBoxes
	pistonGrid bodyPistonGrid[*entity.Mob]

	portalAtRest    bool
	pistonVersion   uint64
	pistonPopulated *atomic.Uint32
}

func (h *mobHerd) count(m *entity.Mob, n int32) {
	switch m.Type {
	case entity.TypeWarden:
		h.wardens.Add(n)
	case entity.TypeEnderDragon:
		h.dragons.Add(n)
	case entity.TypeShulker, entity.TypeHappyGhast:
		h.colliders += n
	case entity.TypeVex:
		h.vexes += n
	case entity.TypeGoat:
		h.goats += n
	default:
		if entity.IsIllagerType(m.Type) {
			h.illagers += n
		}
	}
}

func (h *mobHerd) record(m *entity.Mob) *mobEntity {
	if slot := m.RecordSlot(); slot > 0 && slot <= len(h.records) {
		if ent := h.records[slot-1]; ent != nil && ent.mob == m {
			return ent
		}
	}
	return nil
}

func (h *mobHerd) remember(ent *mobEntity) {
	h.portalAtRest = false
	ent.mob.UUID = ent.uuid
	slot := ent.mob.RecordSlot()
	if h.record(ent.mob) == nil {
		if n := len(h.freeRecords); n > 0 {
			slot = h.freeRecords[n-1]
			h.freeRecords = h.freeRecords[:n-1]
		} else {
			slot = len(h.records) + 1
			h.records = append(h.records, nil)
		}
		if h.byID == nil {
			h.byID = make(map[int32]*mobEntity)
		}
		h.byID[ent.mob.ID] = ent
		if ent.mob.Type == entity.TypeEnderDragon {
			h.dragonBodies = append(h.dragonBodies, ent.mob)
			for part := range int32(8) {
				h.byID[ent.mob.ID+1+part] = ent
			}
		}
		if ent.mob.MayExceedPiercingPadding() {
			h.widePiercingBodies = append(h.widePiercingBodies, ent.mob)
		}
	}
	h.records[slot-1] = ent
	ent.herd = h
	ent.mob.SetRecordSlot(slot)
	h.book[ent.mob] = ent
	h.chunks.Add(ent.mob, &ent.mob.Filing, entity.ChunkAt(ent.mob.X, ent.mob.Z), ent.uuid)
	if h.lootExtra != nil {
		ent.mob.LootExtra = h.lootExtra(h, ent)
	}
	h.byUUID[ent.uuid] = ent.mob
	if ent.waitingLeash() {
		h.leashWaits = append(h.leashWaits, ent)
	}
}

func (h *mobHerd) forget(m *entity.Mob) {
	if ent := h.book[m]; ent != nil {
		slot := m.RecordSlot()
		h.records[slot-1] = nil
		ent.herd = nil
		h.freeRecords = append(h.freeRecords, slot)
		m.SetRecordSlot(0)
		delete(h.byUUID, ent.uuid)
		delete(h.byID, m.ID)
		if m.Type == entity.TypeEnderDragon {
			h.dragonBodies = slices.DeleteFunc(h.dragonBodies, func(dragon *entity.Mob) bool { return dragon == m })
			for part := range int32(8) {
				delete(h.byID, m.ID+1+part)
			}
		}
		if m.MayExceedPiercingPadding() {
			h.widePiercingBodies = slices.DeleteFunc(h.widePiercingBodies, func(wide *entity.Mob) bool { return wide == m })
		}
		delete(h.book, m)
		m.Unfile()
	}
}

func (h *mobHerd) add(mobs ...*entity.Mob) {
	h.portalAtRest = false
	h.herd = append(h.herd, mobs...)
	h.version++
	if len(mobs) > 0 && h.pistonPopulated != nil {
		h.pistonPopulated.Or(pistonMobs)
	}
	for _, m := range mobs {
		h.count(m, 1)
	}
}

func (h *mobHerd) remove(mob *entity.Mob) {
	n := len(h.herd)
	h.herd = slices.DeleteFunc(h.herd, func(m *entity.Mob) bool { return m == mob })
	h.version++
	h.count(mob, int32(len(h.herd)-n))
}

func (h *mobHerd) setHerd(herd entity.Mobs) {
	h.portalAtRest = false
	h.herd = herd
	h.version++
	if len(herd) > 0 && h.pistonPopulated != nil {
		h.pistonPopulated.Or(pistonMobs)
	}
	h.wardens.Store(0)
	h.dragons.Store(0)
	h.illagers = 0
	h.colliders = 0
	h.vexes = 0
	h.goats = 0
	for _, m := range herd {
		h.count(m, 1)
	}
}

func newMobHerd(w *world.World) *mobHerd {
	return &mobHerd{
		w:       w,
		book:    make(map[*entity.Mob]*mobEntity),
		byUUID:  make(map[uuid.UUID]*entity.Mob),
		woken:   make(map[world.ChunkPos]struct{}),
		carried: make(map[world.ChunkPos][]nbt.Tag),
		listed:  make(map[world.ChunkPos]bool),

		wokenForWrite: make(map[world.ChunkPos]bool),
	}
}

type mobPortalTravel struct {
	ent    *mobEntity
	twin   *mobEntity
	kind   rules.PortalKind
	riders []mobPortalTravel
}

func (tr *mobPortalTravel) twins(s *Server, to *dimension, vehicle *mobEntity, stack []*mobEntity) []*mobEntity {
	tr.twin = vehicle
	turn := vehicle.mob.Yaw - tr.ent.mob.Yaw
	for i := range tr.riders {
		r := &tr.riders[i]
		twin := s.portalTwinOfMob(r.ent, to, player.Position{X: vehicle.mob.X, Y: vehicle.mob.Y, Z: vehicle.mob.Z}, turn)
		if twin == nil {
			continue
		}
		entity.Ride(vehicle.mob, twin.mob)
		stack = r.twins(s, to, twin, append(stack, twin))
	}
	return stack
}

func (tr mobPortalTravel) carryPlayers(s *Server, to *dimension) {
	if tr.twin == nil {
		return
	}
	s.mobsMu.Lock()
	players := slices.Clone(tr.ent.playersAboard())
	s.mobsMu.Unlock()
	for i, c := range players {
		if c.mount.Load() != tr.ent {
			continue
		}
		c.dismountMob(false)
		s.mobsMu.Lock()
		seat := horseSeat(tr.twin.mob, i)
		s.mobsMu.Unlock()
		seat.Pitch = c.player.Position().Pitch
		if err := c.enterDimension(to, command.Move{Pos: seat}, respawnNone, true); err != nil {
			c.log.Warn("mounted portal travel failed", "error", err)
			c.conn.Close()
			continue
		}
		s.seatPlayerOnMob(c, tr.twin, true)
		c.playPortalTravel()
	}
	for _, r := range tr.riders {
		r.carryPlayers(s, to)
	}
}

func (tr mobPortalTravel) putBack(h *mobHerd) {
	h.add(tr.ent.mob)
	tr.ent.uuidText = tr.ent.uuid.String()
	h.remember(tr.ent)
	for _, r := range tr.riders {
		r.putBack(h)
	}
}

type mobSend struct {
	c    *client
	w    *world.World
	id   int32
	data []byte

	near            bool
	x, y, z, radius float64
}

type mobEgg struct {
	w      *world.World
	x, y   float64
	z      float64
	stacks []protocol.ItemStack
	silent bool
	hen    uuid.UUID

	pitch float32
}

type mobDrops struct {
	w      *world.World
	stacks []protocol.ItemStack

	lasting []protocol.ItemStack

	by   uuid.UUID
	x, y float64
	z    float64

	roll *deathRoll
}

type deathRoll struct {
	mob                *entity.Mob
	killer             rules.LootKiller
	level              rules.LootLevel
	attacker, credited *client
}

func (s *Server) rollDeathLoot(deaths []mobDrops) {
	for i := range deaths {
		r := deaths[i].roll
		if r == nil {
			continue
		}
		if r.attacker != nil {
			r.killer.PlayerNBT = r.attacker.lootNBTRiding()
		}
		if r.credited != nil {
			r.killer.CreditedPlayer.NBT = r.credited.lootNBTRiding()
		}
		s.mobsMu.Lock()
		deaths[i].stacks = r.mob.RollDrops(r.killer, r.level)
		s.mobsMu.Unlock()
		deaths[i].roll = nil
	}
}

type mobXpDrop struct {
	w       *world.World
	amount  int
	x, y, z float64
}

type mobStrike struct {
	w    *world.World
	mob  *entity.Mob
	uuid uuid.UUID

	uuidText      string
	victimID      int32
	damage        float64
	x, y, z       float64
	killer        *rules.Killer
	touch         bool
	puff          int // a puffed pufferfish's state: poison, no scaling or swing
	dragonContact bool
	contactPush   [3]float64

	throw [3]float64
	pitch float32

	beam float64

	hoglin *entity.HoglinBlow

	roar  bool
	sonic *entity.SonicBoom

	stab *entity.SpearStab

	ram     bool
	ramYaw  float64
	ramPush float64

	bunny      bool
	bunnyPitch float32

	ignites    bool
	igniteRoll float32

	owner uuid.UUID
}

type mobShot struct {
	w           *world.World
	shooter     int32
	shooterUUID uuid.UUID
	x, y, z     float64
	vx, vy, vz  float64
	damage      float64
	effect      entity.ArrowEffect
	weapon      protocol.ItemStack

	ammo *protocol.ItemStack

	fireTicks int32
	crossbow  bool
	trident   bool
}

type mobPotionThrow struct {
	w           *world.World
	thrower     int32
	throwerUUID uuid.UUID
	potion      string
	x, y, z     float64
	vx, vy, vz  float64
}

const (
	effectOozing      = registry.MobEffectOozing
	effectWeaving     = registry.MobEffectWeaving
	effectWindCharged = registry.MobEffectWindCharged
)

var (
	cobwebState = registry.MustState("minecraft:cobweb", nil)
)

type mobEffectTrigger struct {
	w      *world.World
	body   *entity.Mob
	player bool
	box    entity.AABB
	x      float64
	y      float64
	z      float64
	dice   *rand.Rand

	effects []effect.Instance

	killed bool
	height float64
}

func (s *Server) sendMobSends(sends []mobSend) {
	for _, send := range sends {
		if send.c == nil {
			if send.near {
				s.broadcastNear(send.w, send.x, send.y, send.z, send.radius, send.id, send.data)
				continue
			}
			s.broadcastWorld(send.w, send.id, send.data)
			continue
		}
		send.c.sendIn(send.w, send.id, send.data)
	}
}

func (s *Server) tickMobTracking(watchers []trackingWatcher) {
	near := nearbyTracking(watchers)
	defer near.release()
	gate := s.newEntityGate()
	held := !s.tickRate.Running()
	sends := s.mobTickSends[:0]
	s.mobTickSends = nil
	var pufferTouches []pufferTouch
	s.lockTick(&s.mobsMu)
	for _, dim := range s.allDims() {
		centres := gate.centres[dim.w]
		for _, m := range dim.mobs.herd {
			ent := dim.mobs.record(m)
			if ent == nil {
				continue
			}
			if touch, ok := pufferTouchOf(dim.w, m, ent); held && ok {
				pufferTouches = append(pufferTouches, touch)
			}
			body := mobTracker.body(ent)
			var motion mobMovement
			var mt moveTick
			if ent.teleported || m.Impulse || entityTicksIn(dim.w, centres, gate.reach, herdChunk(m)) {
				motion.seated = ent.seated()
				mt = ent.movementTick(motion.seated)
			}
			for _, i := range body.watchers(near) {
				wt := watchers[i]
				if wt.c.theWorld() != dim.w {
					continue // crossed to another dimension since the snapshot
				}
				before := len(sends)
				if was, seen := mobSettle(&body, wt.c, wt.x, wt.z, wt.chunkRadius, &sends); seen && mt.gate && len(sends) == before {
					motion.move(&body, was, wt.c, mt, &sends)
				}
			}
		}
	}
	s.unlockTick(&s.mobsMu)
	s.sendMobSends(sends)
	s.recycleMobTickSends(sends)
	s.applyPufferTouches(watchers, pufferTouches)
}

type mobConversion struct {
	w    *world.World
	old  *mobEntity
	into entity.MobType

	infectionSilent                    bool
	infectionX, infectionY, infectionZ int32
}

type reinforcementCall struct {
	w      *world.World
	caller *entity.Mob
	target int32
	seed   int64
}

func spawningMonsters(w *world.World) bool {
	return w.BoolRule(world.RuleSpawnMobs) && w.BoolRule(world.RuleSpawnMonsters)
}

func (s *Server) finishReinforcement(call reinforcementCall) {
	if !spawningMonsters(call.w) {
		return
	}
	dim := s.dimensionOfWorld(call.w)
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()
	players := spawnPlayersOf(clients, call.w)
	s.mobsMu.Lock()
	kind, x, y, z := call.caller.Type, rules.BlockOf(call.caller.X), rules.BlockOf(call.caller.Y), rules.BlockOf(call.caller.Z)
	s.mobsMu.Unlock()
	area := entity.ReinforcementSpawnArea(kind, x, y, z)
	bodies := &entity.SpawnBodies{Build: func(dst []entity.SpawnBody) []entity.SpawnBody {
		return s.appendSpawnBodies(dst, dim, players, area, true)
	}}
	sx, sy, sz, ok := entity.ReinforcementSite(call.w, entity.NewDice(call.seed), kind, x, y, z, players, bodies)
	if !ok {
		return
	}
	s.spawnMobArriving(dim, kind, float64(sx), float64(sy), float64(sz), 0, nil, false, "", true, func(ent *mobEntity) {
		ent.mob.AsReinforcement(call.target)
	})
	s.mobsMu.Lock()
	call.caller.ChargeReinforcement()
	s.mobsMu.Unlock()
}

type mobBirth struct {
	w       *world.World
	mother  *entity.Mob
	partner *entity.Mob
	x, y, z float64
	amount  int

	motherID, partnerID uuid.UUID

	parentCauses [2]uuid.UUID

	breeders [2]*client
}

func (s *Server) resolveBreeders(birth *mobBirth) {
	for i, id := range birth.parentCauses {
		if id == (uuid.UUID{}) || (i == 1 && id == birth.parentCauses[0]) {
			continue
		}
		birth.breeders[i] = s.clientByUUID(id)
	}
}

func (b *mobBirth) breeder() *client {
	if b.breeders[0] != nil {
		return b.breeders[0]
	}
	return b.breeders[1]
}

func (s *Server) finishBreeding(birth mobBirth) {
	s.resolveBreeders(&birth)
	if !s.askBreed(&birth) {
		return
	}
	c := birth.breeder()
	childless := birth.mother.Type == entity.TypeTurtle || birth.mother.Type == entity.TypeFrog || birth.mother.Type == entity.TypeSniffer
	if c != nil && childless {
		c.bredAnimalsAdvancements(birth.mother.Type.Name(), birth.partner.Type.Name(), "", s.breedingParents(birth))
	}
	if c != nil {
		c.awardStat(player.Custom(registry.CustomStatAnimalsBred), 1)
	}
	villager := birth.mother.Type == entity.TypeVillager
	if birth.mother.Type != entity.TypeTurtle && !villager {
		s.broadcastWorld(birth.w, protocol.IDPlayEntityEvent,
			entityEventPayload(birth.mother.ID, protocol.EntityStatusLoveHearts))
	}
	if birth.amount > 0 && birth.w.BoolRule(world.RuleMobDrops) {
		vx, vy, vz := s.orbPopVector()
		s.spawnOrb(birth.w, birth.x, birth.y, birth.z, vx, vy, vz, birth.amount)
	}
	if birth.mother.Type == entity.TypeTurtle || birth.mother.Type == entity.TypeFrog {
		return
	}
	if birth.mother.Type == entity.TypeSniffer {
		s.laySnifferEgg(birth)
		return
	}
	biome := birth.w.Biome(rules.BlockOf(birth.x), rules.BlockOf(birth.y), rules.BlockOf(birth.z))
	born := s.standMobArriving(s.dimensionOfWorld(birth.w), birth.mother.OffspringType(birth.partner),
		birth.x, birth.y, birth.z, 0, nil, true, "", false, func(ent *mobEntity) {
			ent.spawnReason = spawnReasonCode(plugin.SpawnBreeding)
			s.mobsMu.Lock()
			birth.mother.BreedInto(ent.mob, birth.partner)
			if birth.mother.Type == entity.TypeRabbit {
				birth.mother.BreedRabbit(ent.mob, birth.partner, biome)
			}
			if birth.mother.Type == entity.TypeCat {
				birth.mother.BreedCat(ent.mob, birth.partner)
			}
			if villager {
				birth.mother.BreedVillager(ent.mob, birth.partner, biome)
			}
			if birth.mother.Type == entity.TypeFox {
				for _, p := range birth.breeders {
					if p != nil {
						ent.mob.FoxTrust(p.UUID())
					}
				}
			}
			s.mobsMu.Unlock()
		})
	child := born.mob.ID
	if c != nil {
		ents := s.breedingParents(birth)
		ents["child"] = s.mobLoot(born)
		c.bredAnimalsAdvancements(birth.mother.Type.Name(), birth.partner.Type.Name(), born.mob.Type.Name(), ents)
	}
	if villager {
		s.broadcastWorld(birth.w, protocol.IDPlayEntityEvent, entityEventPayload(child, protocol.EntityStatusVillagerHearts))
	}
}

func (s *Server) breedingParents(birth mobBirth) map[string]func() rules.LootEntity {
	return map[string]func() rules.LootEntity{
		"parent":  s.mobLootOf(birth.w, birth.mother),
		"partner": s.mobLootOf(birth.w, birth.partner),
	}
}

func (s *Server) finishConversion(cv mobConversion) {
	old := cv.old.mob
	id := s.nextEntity()
	m := entity.NewMob(cv.into, id, old.X, old.Y, old.Z, s.entitySeed(id))
	if old.Type == entity.TypeZombieVillager && cv.into == entity.TypeVillager {
		s.zombieVillagerCured(cv, m)
		return
	}
	if old.Type == entity.TypeVillager && cv.into == entity.TypeZombieVillager {
		s.villagerInfected(cv, m)
		return
	}
	if old.Type == entity.TypeHoglin {
		s.hoglinConverted(cv, m)
		return
	}
	if old.Type == entity.TypeTadpole {
		ent := convertedEntity(cv.old, m, cv.w, conversionParams{})
		m.FinishTadpoleGrowth(cv.w, old, cv.w.Biome(rules.BlockOf(old.X), rules.BlockOf(old.Y), rules.BlockOf(old.Z)))
		s.addRiddenConversion(cv.old, ent)
		if !old.Silent {
			s.broadcastSoundID(cv.w, registry.SoundEntityTadpoleGrowUp, protocol.SoundCategoryNeutral, old.X, old.Y, old.Z, 0.15, 1)
		}
		return
	}
	ent := convertedEntity(cv.old, m, cv.w, conversionParams{keepEquipment: true, keepLootPickup: true})
	if entity.Family(old.Type) == entity.TypeZombie {
		pos := world.ChunkPos{X: world.ChunkOf(old.X), Z: world.ChunkOf(old.Z)}
		cv.w.Acquire(pos)
		m.RollConversionAttributes(rules.SpecialMultiplier(s.effectiveDifficultyAt(cv.w, old.X, old.Z)))
		cv.w.Release(pos)
	}
	if old.Type == entity.TypePiglin || old.Type == entity.TypePiglinBrute {
		m.AddEffect(blowEffect(registry.MobEffectNausea, 200, 0))
	}
	s.addRiddenConversion(cv.old, ent)
	event := int32(protocol.WorldEventZombieDrowned)
	switch old.Type {
	case entity.TypePiglin, entity.TypePiglinBrute:
		if !old.Silent && cv.w.Difficulty() != rules.DifficultyPeaceful {
			sound := registry.SoundEntityPiglinConvertedToZombified
			if old.Type == entity.TypePiglinBrute {
				sound = registry.SoundEntityPiglinBruteConvertedToZombified
			}
			s.broadcastSoundID(cv.w, sound,
				mobSoundCategory(old.Type), old.X, old.Y, old.Z, old.SoundVolume(), old.VoicePitch())
		}
		return
	case entity.TypeHusk:
		event = protocol.WorldEventHuskDrowned
	case entity.TypeSkeleton:
		if old.Silent {
			return
		}
		event = protocol.WorldEventSkeletonToStray
	}
	s.broadcastLevelEvent(cv.w, event,
		int32(math.Floor(old.X)), int32(math.Floor(old.Y)), int32(math.Floor(old.Z)), 0)

}

func (s *Server) spawnSplitCube(sp cubeSplit) {
	id := s.nextEntity()
	m := entity.NewMob(sp.from.mob.Type, id, sp.split.X, sp.split.Y, sp.split.Z, s.entitySeed(id))
	m.SetSize(sp.split.Size, true)
	m.Yaw, m.HeadYaw = sp.split.Yaw, sp.split.Yaw
	s.addMob(convertedEntityCommon(sp.from, m, sp.w, false))
}

func (s *Server) fireMobEffectTrigger(tr mobEffectTrigger) {
	for _, in := range tr.effects {
		switch in.ID {
		case effectOozing:
			requested := rules.OozingSlimeCount()
			count := requested
			if maxCramming := int(tr.w.IntRule(world.RuleMaxCramming)); maxCramming >= 1 {
				count = rules.OozingSlimesToSpawn(maxCramming, s.nearbySlimeCount(tr.w, tr.body, tr.box, maxCramming), requested)
			}
			for i := 0; i < count; i++ {
				s.spawnMobArriving(s.dimensionOfWorld(tr.w), entity.TypeSlime,
					tr.x, tr.y+0.5, tr.z, 0, nil, false, "", false, func(ent *mobEntity) {
						ent.mob.SetSize(2, true)
						yaw := s.envRng.Float32() * 360
						ent.mob.Yaw, ent.mob.HeadYaw = yaw, yaw
					})
			}
		case effectWindCharged:
			if !tr.killed {
				continue
			}
			radius := 3 + float64(tr.dice.Float32())*2
			var causeID int32
			var silent bool
			if tr.body != nil {
				causeID, silent = tr.body.ID, tr.body.Silent
			}
			s.runExplosion(blast{
				w: tr.w, x: tr.x, y: tr.y + tr.height/2, z: tr.z,
				radius: radius, causeID: causeID, directID: causeID,
				interaction: rules.ExplosionTrigger,
				damageType:  rules.DamageTypePlayerExplosion,
				rng:         tr.dice,
				harmless:    true,
				silent:      silent,
				gust:        true,
				blockResist: windChargeResistanceOf(tr.w),
			})
		case effectWeaving:
			if tr.player || tr.w.BoolRule(world.RuleMobGriefing) {
				s.weaveCobwebs(tr)
			}
		}
	}
	if tr.body != nil {
		tr.body.ClearEffects()
	}
}

func (s *Server) nearbySlimeCount(w *world.World, body *entity.Mob, box entity.AABB, max int) int {
	if max < 1 {
		return 0
	}
	h := s.herdOf(w)
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	count := 0
	for _, mob := range h.herd {
		if mob == body || mob.Type != entity.TypeSlime {
			continue
		}
		minX, minY, minZ, maxX, maxY, maxZ := mob.BlastBox()
		if !entity.NewAABB(minX, minY, minZ, maxX, maxY, maxZ).Crosses(box) {
			continue
		}
		count++
		if count == max {
			break
		}
	}
	return count
}

func (s *Server) weaveCobwebs(tr mobEffectTrigger) {
	count := rules.WeavingMaxCobwebs(tr.dice)
	bx, by, bz := int32(math.Floor(tr.x)), int32(math.Floor(tr.y)), int32(math.Floor(tr.z))
	picked := make(map[[3]int32]struct{}, count)
	for draw := 0; draw < 15 && len(picked) < count; draw++ {
		pos := [3]int32{bx + int32(tr.dice.Intn(3)) - 1, by + int32(tr.dice.Intn(3)) - 1, bz + int32(tr.dice.Intn(3)) - 1}
		if _, ok := picked[pos]; ok {
			continue
		}
		if !registry.BlockOf(tr.w.BlockAt(pos[0], pos[1], pos[2])).IsReplaceable() {
			continue
		}
		if !registry.FaceSturdy(tr.w.BlockAt(pos[0], pos[1]-1, pos[2]), 1, registry.SupportFull) {
			continue
		}
		picked[pos] = struct{}{}
	}
	for pos := range picked {
		s.setBlockAndTell(tr.w, pos[0], pos[1], pos[2], cobwebState)
		s.broadcastLevelEvent(tr.w, protocol.WorldEventCobwebWeave, pos[0], pos[1], pos[2], 0)
	}
}

type conversionParams struct {
	keepEquipment  bool
	keepLootPickup bool
}

func convertedEntity(from *mobEntity, m *entity.Mob, w *world.World, params conversionParams) *mobEntity {
	m.ConvertedFrom(from.mob, params.keepEquipment)
	return convertedEntityCommon(from, m, w, params.keepLootPickup)
}

func convertedEntityCommon(from *mobEntity, m *entity.Mob, w *world.World, keepLootPickup bool) *mobEntity {
	m.SetMetadataNoAI(from.mob.NoAI)
	m.Persistence = from.mob.Persistence
	m.SetMetadataNoGravity(from.mob.NoGravity)
	m.Silent = from.mob.Silent
	m.SetMetadataLeftHanded(from.mob.LeftHanded)
	m.Invulnerable = from.mob.Invulnerable
	if keepLootPickup {
		m.CanPickUpLoot = from.mob.CanPickUpLoot
	}
	m.InheritEffects(from.mob)
	return &mobEntity{
		mob: m, w: w, uuid: uuid.New(),
		name: from.name, nameVisible: from.nameVisible,
		portal:            rules.EntityPortal{Cooldown: from.portal.Cooldown},
		tags:              nbt.NewStringSet(from.tags.Values()),
		convertTeam:       from.mob.Team,
		carriedPassengers: slices.Clone(from.carriedPassengers),

		leash: from.leash, leashOf: from.leashOf,
	}
}

type mobTrample struct {
	w       *world.World
	x, y, z float64
	width   float64
	height  float64
	fall    float64
	kind    entity.MobType
	uuid    uuid.UUID // the mob, the source of the farmland's block_change
}

func (s *Server) mobTrampledFarmland(t mobTrample) {
	if !t.w.BoolRule(world.RuleMobGriefing) {
		return
	}
	if t.width*t.width*t.height <= 0.512 {
		return
	}
	x := int32(math.Floor(t.x))
	z := int32(math.Floor(t.z))
	ground := int32(math.Floor(t.y - 0.2))
	if !s.mobMayInteract(t.w, t.uuid, x, ground, z, t.fall) {
		return
	}
	changes := s.physicsFor(t.w).FarmlandFallenOn(x, ground, z, t.fall)
	s.tellBlockChanges(t.w, changes)
	if len(changes) > 0 {
		s.gameEvent(t.w, rules.GameEventBlockChange, float64(x)+0.5, float64(ground)+0.5, float64(z)+0.5,
			rules.GameEventContext{Mob: t.uuid, Affected: t.w.BlockAt(x, ground, z)})
	}
}

func (s *Server) mobTrampled(t mobTrample) {
	s.mobTrampledFarmland(t)
	s.mobTrampledTurtleEgg(t)
}

type mobGraze struct {
	w *world.World

	mob     *entity.Mob
	x, y, z int32
}

type mobSculkStep struct {
	w       *world.World
	id      uuid.UUID
	x, y, z int32

	at [3]float64
}

func (s *Server) mobSteppedOnSculk(st mobSculkStep) {
	s.stepOnSculkSensor(st.w, st.x, st.y, st.z, st.at[0], st.at[1], st.at[2], uuid.Nil, st.id)
}

type mobBlockMove struct {
	mob     *entity.Mob
	w       *world.World
	x, y, z int32
	state   uint16
	took    bool
}

func (s *Server) mobMovedBlock(move mobBlockMove) {
	event, state := rules.GameEventBlockPlace, move.state
	if move.took {
		if move.w.BlockAt(move.x, move.y, move.z) != move.state {
			s.setMobCarried(move.mob, 0)
			return
		}
		event, state = rules.GameEventBlockDestroy, 0
	} else if !move.w.IsAirAt(move.x, move.y, move.z) {
		s.setMobCarried(move.mob, move.state)
		return
	}
	if !s.mobMayChange(move.w, move.mob, move.x, move.y, move.z, state) {
		if move.took {
			s.setMobCarried(move.mob, 0)
		} else {
			s.setMobCarried(move.mob, move.state)
		}
		return
	}
	s.setBlockAndTell(move.w, move.x, move.y, move.z, state)
	s.gameEvent(move.w, event, float64(move.x)+0.5, float64(move.y)+0.5, float64(move.z)+0.5,
		rules.GameEventContext{Affected: move.state})
}

func (s *Server) setMobCarried(m *entity.Mob, state uint16) {
	s.mobsMu.Lock()
	m.SetCarriedBlock(state)
	s.mobsMu.Unlock()
}

func (s *Server) mobGrazedGround(g mobGraze) {
	if !g.w.BoolRule(world.RuleMobGriefing) {
		return
	}
	state := g.w.BlockAt(g.x, g.y, g.z)
	block := registry.BlockOf(state)
	plant := block.InTag(registry.TagIDEdibleForSheep)
	if !plant && block != registry.BlockGrassBlock {
		return
	}
	to := registry.BlockDirt.DefaultState()
	if plant {
		to = 0
	}
	if !s.mobMayChange(g.w, g.mob, g.x, g.y, g.z, to) {
		return
	}
	if plant {
		if !g.w.SetBlock(g.x, g.y, g.z, 0) {
			return
		}
		s.broadcastLevelEvent(g.w,
			protocol.WorldEventBlockBreak, g.x, g.y, g.z, int32(state))

		s.tellBlockChanges(g.w, []world.BlockChange{{X: g.x, Y: g.y, Z: g.z}})
		s.blockChanged(g.w, g.x, g.y, g.z, state)
		return
	}
	dirt := registry.BlockDirt.DefaultState()
	if !s.writeBlock(g.w, g.x, g.y, g.z, dirt, nil, writeNeighborShapes) {
		return
	}
	s.broadcastLevelEvent(g.w,
		protocol.WorldEventBlockBreak, g.x, g.y, g.z, int32(state))
}

func (s *Server) mobRaidedCrop(g mobGraze) {
	if !g.w.BoolRule(world.RuleMobGriefing) {
		return
	}
	state := g.w.BlockAt(g.x, g.y, g.z)
	if registry.BlockOf(state) != registry.BlockCarrots {
		return
	}
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok {
		return
	}
	if age == 0 {
		s.writeBlock(g.w, g.x, g.y, g.z, airBlockState, nil, writeNeighborShapes)
		return
	}
	next, found := registry.WithInt(state, registry.PropAge, age-1)
	if !found || !g.w.SetBlock(g.x, g.y, g.z, next) {
		return
	}
	s.broadcastLevelEvent(g.w, protocol.WorldEventBlockBreak, g.x, g.y, g.z, int32(state))
	s.tellBlockChanges(g.w, []world.BlockChange{{X: g.x, Y: g.y, Z: g.z, State: next}})
	s.blockChanged(g.w, g.x, g.y, g.z, state)
}

func (s *Server) cauldronDoused(w *world.World, x, y, z int32) {
	changes := s.physicsFor(w).CauldronDoused(x, y, z)
	s.tellBlockChanges(w, changes)
	if len(changes) > 0 {
		s.gameEvent(w, rules.GameEventBlockChange, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, rules.GameEventContext{Affected: w.BlockAt(x, y, z)})
	}
}

func (s *Server) douseCellCauldron(c cellSpot) { s.cauldronDoused(c.w, c.x, c.y, c.z) }

func (s *Server) meltCellSnow(c cellSpot) {
	if c.w.BoolRule(world.RuleMobGriefing) {
		s.meltPowderSnow(c.w, c.x, c.y, c.z)
	}
}

func (s *Server) mobDousedCauldron(g mobGraze) {
	s.cauldronDoused(g.w, g.x, g.y, g.z)
}

func mobSwingArm(entityID int32) []byte {
	return swingAnimationPayload(entityID, protocol.HandMain)
}

func (m mobStrike) teamGated() bool {
	return m.touch || m.puff > 0 || m.dragonContact
}

func (m mobStrike) isGoatRam() bool {
	return m.ram && m.mob.Type == entity.TypeGoat
}

func (s *Server) landingBlow(strike mobStrike, clients []*client) {
	var victim *client
	for _, c := range clients {
		if c.player.EntityID == strike.victimID {
			victim = c
			break
		}
	}
	if strike.dragonContact && victim != nil {
		if strike.contactPush != [3]float64{} {
			victim.player.AddVelocity(strike.contactPush[0], strike.contactPush[1], strike.contactPush[2])
		}
		if strike.damage == 0 {
			return
		}
	}
	if victim != nil && strike.teamGated() && !s.scoreboard.CanHarm(victim.player.Name, strike.uuidText) {
		return
	}
	if strike.sonic != nil {
		s.sonicBoom(strike, victim)
		return
	}
	if strike.stab != nil {
		s.landingStab(strike, victim)
		return
	}
	if !strike.touch && strike.beam == 0 && !strike.ram && !strike.roar && strike.mob.Type != entity.TypeIronGolem && strike.mob.Type != entity.TypeFrog {
		s.broadcastWorld(strike.w, protocol.IDPlaySwingAnimation,
			mobSwingArm(strike.mob.ID))
	}
	if strike.hoglin != nil {
		s.hoglinCharge(strike)
	}
	if victim == nil {
		s.landingMobBlow(strike)
		return
	}
	if strike.puff > 0 {
		s.pufferStingPlayer(strike, victim)
		return
	}
	if strike.beam > 0 {
		s.guardianBeam(strike, victim)
	}
	goatRam := strike.isGoatRam()
	dealt, extra := strike.damage, 0.0
	if !goatRam {
		dealt, extra = strike.mob.BlowEnchantments(protocol.EntityTypePlayer, dealt, func(ctx *rules.EnchContext) {
			s.bindBlowLoot(strike.w, ctx, attackBody{mob: strike.mob}, attackBody{player: victim}, false)
		})
	}
	if strike.roar {
		extra = 0
	}
	scaled := rules.MobAttackAfterDifficulty(dealt, strike.w.Difficulty())
	if scaled <= 0 {
		if !goatRam {
			return
		}
		scaled = 0
	}
	damageType := rules.DamageTypeMobAttack
	if goatRam {
		damageType = rules.DamageTypeMobAttackNoAggro
	}
	postAttackType := damageType
	if strike.mob.Type == entity.TypeBee {
		damageType = rules.DamageTypeSting
	}
	cause := &damageCause{
		entityID: strike.mob.ID,
		x:        strike.x, y: strike.y, z: strike.z,
		killer: strike.killer, weapon: strike.mob.MainHand,
		shove: shovesOnBlock(strike.mob.Type),
	}
	cause.disableSeconds = livingDisableSeconds(strike.mob.Type, strike.mob.MainHand)
	landedHit, softened := victim.hurt(scaled, damageType, cause)
	if cause.blocked {
		s.hoglinThrowPlayer(strike, victim)
		s.ravagerShielded(strike, victim)
	}
	if strike.ram {
		push := strike.ramPush
		if !cause.shieldAsked {
			if blocked, _ := victim.shieldBlocks(rules.DamageTypeMobAttack, cause, scaled); blocked > 0 {
				cause.blocked = true
			}
		}
		if cause.blocked && !entity.IsNautilus(strike.mob.Type) {
			push *= 0.5
		}
		if landedHit && !softened {
			victim.knockbackFromPointExtraBy(strike.w, strike.uuid, strike.x, strike.y, strike.z, strike.ramYaw, push, syncVelocityAfterTravel)
		} else {
			victim.knockbackFromPointExtraOnlyBy(strike.w, strike.uuid, strike.ramYaw, push, syncVelocityAfterTravel)
		}
	}
	if landedHit {
		if strike.dragonContact && !softened {
			victim.velocityDirty = true
		}
		if !strike.ram {
			switch {
			case !softened:
				victim.knockbackFromPointExtraBy(strike.w, strike.uuid, strike.x, strike.y, strike.z, float64(strike.mob.Yaw), extra, syncVelocityAfterTravel)
			case extra > 0:
				victim.knockbackFromPointExtraOnlyBy(strike.w, strike.uuid, float64(strike.mob.Yaw), extra, syncVelocityAfterTravel)
			}
		}
		if strike.roar {
			return
		}
		s.killerBunnyBite(strike)
		s.beeStung(strike, victim)
		s.hoglinThrowPlayer(strike, victim)
		if strike.mob.Type == entity.TypeIronGolem {
			var resistance float64
			victim.player.Attributes(func(a *player.Attributes) {
				resistance = a.Value(registry.AttributeKnockbackResistance)
			})
			victim.addVelocity(strike.w, 0, rules.IronGolemLift(resistance), 0)
		}
		s.cubeTouchSound(strike)
		effective := s.effectiveDifficultyAt(strike.w, strike.x, strike.z)
		if name, ticks, ok := strike.mob.BlowEffect(strike.w.Difficulty(), effective); ok {
			victim.AddEffect(blowEffect(registry.MustMobEffect(name), ticks, 0))
		}
		if secs := entity.BlowIgniteSeconds(effective, strike.igniteRoll); strike.ignites && secs > 0 {
			var by plugin.Entity
			if ent := s.mobEntityOf(strike.mob); ent != nil {
				by = pendingMob{id: ent.uuid}
			}
			victim.igniteForTicksBy(secs*20, by)
		}
		s.postAttack(strike.w, attackBody{mob: strike.mob}, attackBody{player: victim}, strike.mob.MainHand, &rules.EnchContext{
			DamageType: postAttackType, Direct: true,
			Victim: protocol.EntityTypePlayer, Attacker: strike.mob.TypeID(), DirectAttacker: strike.mob.TypeID(),
		}, syncVelocityAfterTravel)
	}
}

func (s *Server) beeStung(strike mobStrike, victim *client) {
	if strike.mob.Type != entity.TypeBee {
		return
	}
	s.mobsMu.Lock()
	strike.mob.Sting()
	s.mobsMu.Unlock()
	victim.player.UpdateVitals(func(v *player.Vitals) { v.StingerCount++ })
	s.broadcastVoiceID(strike.w, strike.mob.Type, strike.mob.Silent, strike.x, strike.y, strike.z,
		registry.SoundEntityBeeSting, 1.0, 1.0)
}

func (s *Server) killerBunnyBite(strike mobStrike) {
	if !strike.bunny || strike.mob.Silent {
		return
	}
	s.broadcastSoundID(strike.w, registry.SoundEntityRabbitAttack, protocol.SoundCategoryHostile,
		strike.x, strike.y, strike.z, 1, strike.bunnyPitch)
}

func (s *Server) cubeTouchSound(strike mobStrike) {
	if strike.touch && strike.puff == 0 {
		s.broadcastVoiceID(strike.w, strike.mob.Type, strike.mob.Silent, strike.x, strike.y, strike.z,
			registry.SoundEntitySlimeAttack, 1, strike.pitch)
	}
}

func (s *Server) landingMobBlow(strike mobStrike) {
	if strike.beam > 0 {
		s.guardianBeamOnMob(strike)
	}
	// Resolve the owner before mobsMu because the lookup takes s.mu.
	var ownerID int32
	if strike.owner != uuid.Nil {
		if c := s.clientByUUID(strike.owner); c != nil && c.theWorld() == strike.w {
			ownerID = c.player.EntityID
		}
	}
	s.mobsMu.Lock()
	h := s.herdOf(strike.w)
	ent := h.byID[strike.victimID]
	if ent == nil || ent.mob.ID != strike.victimID || ent.mob.Dead {
		s.mobsMu.Unlock()
		return
	}
	victim := ent.mob
	oldVX, oldVY, oldVZ, oldImpulse := victim.VX, victim.VY, victim.VZ, victim.Impulse
	refused := false
	if strike.teamGated() {
		refused = !s.scoreboard.CanHarm(ent.uuidText, strike.uuidText)
	}
	if strike.dragonContact {
		if strike.contactPush != [3]float64{} {
			victim.Push(strike.contactPush[0], strike.contactPush[1], strike.contactPush[2])
		}
		if strike.damage == 0 || refused {
			kb := s.holdMobKnockback(ent, strike.uuid, oldVX, oldVY, oldVZ, oldImpulse)
			s.mobsMu.Unlock()
			if kb != nil {
				s.applyMobKnockback(kb)
			}
			return
		}
	}
	if refused {
		s.mobsMu.Unlock()
		return
	}
	goatRam := strike.isGoatRam()
	dealt, extra := strike.damage, 0.0
	if !goatRam {
		dealt, extra = strike.mob.BlowEnchantments(victim.TypeID(), dealt, func(ctx *rules.EnchContext) {
			s.bindBlowLoot(strike.w, ctx, attackBody{mob: strike.mob}, attackBody{mob: victim}, true)
		})
	}
	thorns := strike.beam == 0 && victim.ThornsOut()
	damageType := rules.DamageTypeMobAttack
	var landed bool
	if goatRam {
		damageType = rules.DamageTypeMobAttackNoAggro
		landed = victim.HurtByRam(dealt, strike.mob).Accepted
	} else {
		landed = victim.HurtByMobOwned(dealt, strike.mob, ownerID).Accepted
	}
	if strike.ram {
		victim.KnockbackAlong(strike.ramYaw, strike.ramPush)
	}
	if strike.roar {
		victim.Push(strike.throw[0], strike.throw[1], strike.throw[2])
	}
	if landed {
		if !strike.ram && !strike.roar && extra > 0 {
			victim.KnockbackAlong(float64(strike.mob.Yaw), extra)
		}
		hoglinThrowMob(strike, victim)
		if strike.mob.Type == entity.TypeIronGolem {
			victim.Push(0, rules.IronGolemLift(victim.KnockbackResistance()), 0)
		}
	}
	var health []byte
	var effectTell splashMobTell
	if landed {
		health = ent.syncHealth()
		effective := s.effectiveDifficultyAt(strike.w, strike.x, strike.z)
		if secs := entity.BlowIgniteSeconds(effective, strike.mob.Rand.Float32()); strike.mob.IgnitesBlow() && secs > 0 {
			var by plugin.Entity
			if attacker := h.book[strike.mob]; attacker != nil {
				by = pendingMob{id: attacker.uuid}
			}
			victim.IgniteForTicksBy(int(secs)*20, entity.CombustSource{By: by})
		}
		name, ticks, ok := strike.mob.BlowEffect(strike.w.Difficulty(), effective)
		if strike.puff > 0 {
			name, ticks, ok = "minecraft:poison", int32(60*strike.puff), true
		}
		if ok {
			if ch, ok := victim.AddEffect(blowEffect(registry.MustMobEffect(name), ticks, 0)); ok {
				effectTell = mobEffectTellOf(ent, []effect.Change{ch})
			}
		}
	}
	kind := victim.Type
	sound, volume := mobSound(victim, true), victim.SoundVolume()
	mx, my, mz := victim.X, victim.Y, victim.Z
	vx, vy, vz := victim.VX, victim.VY, victim.VZ
	yaw := mobHurtYaw(entity.Player{X: strike.x, Y: strike.y, Z: strike.z}, victim)
	kb := s.holdMobKnockback(ent, strike.uuid, oldVX, oldVY, oldVZ, oldImpulse)
	s.mobsMu.Unlock()
	if kb != nil {
		vx, vy, vz = s.applyMobKnockback(kb)
	}
	if thorns {
		s.guardianThornsOnMob(strike.w, strike.mob, victim)
	}
	if !landed {
		if strike.ram {
			s.broadcastWorld(strike.w, protocol.IDPlaySetEntityMotion,
				entityVelocityPayload(strike.victimID, vx, vy, vz))
		}
		return
	}
	s.postAttack(strike.w, attackBody{mob: strike.mob}, attackBody{mob: victim}, strike.mob.MainHand, &rules.EnchContext{
		DamageType: damageType, Direct: true, Victim: victim.TypeID(), Attacker: strike.mob.TypeID(), DirectAttacker: strike.mob.TypeID(),
	}, syncVelocityAfterTravel)

	s.killerBunnyBite(strike)
	if strike.puff > 0 {
		s.broadcastVoiceID(strike.w, strike.mob.Type, strike.mob.Silent, strike.x, strike.y, strike.z,
			registry.SoundEntityPufferFishSting, 1, 1)
	}
	s.broadcastWorld(strike.w, protocol.IDPlayDamageEvent,
		damageEventPayload(strike.victimID, damageType,
			causeEntityID(&damageCause{entityID: strike.mob.ID}), causeEntityID(&damageCause{entityID: strike.mob.ID})))
	s.broadcastWorld(strike.w, protocol.IDPlayHurtAnimation,
		hurtAnimationPayload(strike.victimID, yaw))
	s.broadcastWorld(strike.w, protocol.IDPlaySetEntityMotion,
		entityVelocityPayload(strike.victimID, vx, vy, vz))
	s.broadcastWorld(strike.w, protocol.IDPlayEntityMetadata, health)
	s.broadcastSoundHolder(strike.w, sound, mobSoundCategory(kind), mx, my, mz, volume, 1.0)
	s.cubeTouchSound(strike)

	s.tellSplashMob(strike.w, effectTell)
}

func (s *Server) effectiveDifficultyAt(w *world.World, x, z float64) float32 {
	_, clock := w.Time()
	return rules.EffectiveDifficulty(w.Difficulty(), clock,
		w.InhabitedTime(rules.BlockOf(x), rules.BlockOf(z)),
		rules.MoonBrightness(w.MoonPhase()))
}

func (h *mobHerd) wake(pos world.ChunkPos, s *Server, known map[uuid.UUID]bool, forWrite bool) wakeResult {
	tags, _, err := h.w.LoadChunkEntities(pos)
	if err != nil {
		slog.Warn("could not read the entities of a chunk, waking it without them",
			"x", pos.X, "z", pos.Z, "error", err)
		return wakeResult{}
	}
	if len(tags) == 0 && h.w.FreshlyGenerated(pos) {
		var generatedTags []nbt.Tag
		for _, c := range h.w.TakeGeneratedEntities(pos) {
			generatedTags = append(generatedTags, c)
		}
		woken := h.standUp(pos, generatedTags, s, known, forWrite, false)
		if !forWrite {
			woken.mobs = append(woken.mobs, generateNaturalMobs(s, h.w, pos)...)
		}
		if len(generatedTags) > 0 || len(woken.mobs) > 0 {
			h.w.MarkDirty(pos)
		}
		h.listed[pos] = len(generatedTags) > 0 || !forWrite
		return woken
	}
	h.listed[pos] = len(tags) > 0
	return h.standUp(pos, tags, s, known, forWrite, true)
}

func (h *mobHerd) standUp(pos world.ChunkPos, tags []nbt.Tag, s *Server, known map[uuid.UUID]bool, mobsOnly, fromDisk bool) wakeResult {
	var woken wakeResult
	if !mobsOnly {
		tags = hoistBodyRiders(tags)
	}
	for _, tag := range tags {
		compoundTag, ok := tag.(nbt.CompoundTag)
		if !ok {
			continue
		}
		compound := compoundTag.Entries()
		identity, hasUUID := entityUUIDOfTag(compound)
		if hasUUID && known[identity] {
			slog.Warn("not loading an entity whose UUID is already in the world",
				"uuid", identity, "x", pos.X, "z", pos.Z)
			continue
		}
		id, _ := nbt.Get[nbt.String](compound, "id")
		if mobsOnly {
			id = ""
		} else {
			woken.collectTeams(compound, known)
		}
		switch string(id) {
		case itemEntityID:
			if ent := itemOfTag(s, h.w, compound); ent != nil {
				woken.items = append(woken.items, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case arrowEntityID, spectralArrowEntityID, tridentEntityID:
			if ent := arrowOfTag(s, h.w, compound); ent != nil {
				woken.arrows = append(woken.arrows, ent)
				known[ent.uuid] = true
				continue
			}
		case orbEntityID:
			if ent := orbOfTag(s, h.w, compound); ent != nil {
				woken.orbs = append(woken.orbs, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case tntEntityID:
			if ent := tntOfTag(s, h.w, compound); ent != nil {
				woken.tnts = append(woken.tnts, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case fallingEntityID:
			if ent := fallingOfTag(s, h.w, compound); ent != nil {
				woken.fallings = append(woken.fallings, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case paintingEntityID:
			if ent := paintingOfTag(s, h.w, compound); ent != nil {
				woken.paintings = append(woken.paintings, ent)
				known[ent.uuid] = true
				continue
			}
		case frameEntityID, glowFrameEntityID:
			if ent := frameOfTag(s, h.w, compound); ent != nil {
				woken.frames = append(woken.frames, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case entity.MinecartPlain, entity.MinecartChest, entity.MinecartHopper, entity.MinecartTNT, entity.MinecartFurnace, entity.MinecartCommand, entity.MinecartSpawner:
			if ent := minecartOfTag(s, h.w, compound); ent != nil {
				woken.minecarts = append(woken.minecarts, ent)
				known[ent.uuid] = true
				ent.carriedPassengers = h.standVehicleRiders(s, compound, known, vehicleSeat{cart: ent}, &woken)
				continue
			}
		case armorStandEntityID:
			if ent := armorStandOfTag(s, h.w, compound); ent != nil {
				woken.armorStands = append(woken.armorStands, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case mannequinEntityID:
			if ent := mannequinOfTag(s, h.w, compound); ent != nil {
				woken.mannequins = append(woken.mannequins, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case endCrystalEntityID:
			if ent := endCrystalOfTag(s, h.w, compound); ent != nil {
				woken.endCrystals = append(woken.endCrystals, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case entity.FixtureBlockDisplay, entity.FixtureItemDisplay, entity.FixtureTextDisplay,
			entity.FixtureInteraction, entity.FixtureMarker, entity.FixtureOminousItemSpawner, entity.FixtureCushion:
			if ent := fixtureOfTag(s, h.w, compound); ent != nil {
				woken.fixtures = append(woken.fixtures, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case cloudEntityID:
			if ent := s.cloudOfTag(h.w, compound); ent != nil {
				woken.clouds = append(woken.clouds, ent)
				woken.addBodySeat(ent, compound)
				known[ent.uuid] = true
				continue
			}
		case fireworkEntityID:
			if ent := s.fireworkOfTag(h.w, compound); ent != nil {
				woken.fireworks = append(woken.fireworks, ent)
				known[ent.uuid] = true
				continue
			}
		case eyeEntityID:
			if ent := s.eyeOfTag(h.w, compound); ent != nil {
				woken.eyes = append(woken.eyes, ent)
				known[ent.uuid] = true
				continue
			}
		case fangsEntityID:
			if ent := s.fangsOfTag(h.w, compound); ent != nil {
				woken.fangs = append(woken.fangs, ent)
				known[ent.uuid] = true
				continue
			}
		default:
			typ, _ := registry.EntityTypeID(string(id))
			if kind, ok := savedThrownKind(typ); ok {
				if ent := s.thrownOfTag(h.w, kind, string(id), compound); ent != nil {
					woken.thrown = append(woken.thrown, ent)
					known[ent.uuid] = true
					continue
				}
			} else if id != "" && entity.BoatKind(string(id)) != "" {
				if ent := boatOfTag(s, h.w, compound); ent != nil {
					woken.boats = append(woken.boats, ent)
					known[ent.uuid] = true
					ent.carriedPassengers = h.standVehicleRiders(s, compound, known, vehicleSeat{boat: ent}, &woken)
					continue
				}
			}
		}
		if ent := mobOfTag(s, h.w, compound); ent != nil {
			if mobsOnly {
				woken.collectTeams(compound, known)
			}
			ent.pendingPassengers = passengersOfTag(compound)
			woken.mobs = append(woken.mobs, ent)
			known[ent.uuid] = true
			woken.mobs = append(woken.mobs, standPassengers(h, s, ent, compound, known)...)
			continue
		}
		if !mobsOnly {
			withoutTeam(compoundTag)
		}
		h.carried[pos] = append(h.carried[pos], compoundTag)
	}
	linkMobRides(woken.mobs)
	if fromDisk {
		markOriginsLoaded(woken.mobs)
		markOriginsLoaded(woken.items)
		markOriginsLoaded(woken.tnts)
		markOriginsLoaded(woken.fallings)
		markOriginsLoaded(woken.boats)
		markOriginsLoaded(woken.minecarts)
		markOriginsLoaded(woken.armorStands)
	}
	return woken
}

func passengersOfTag(compound nbt.Compound) []uuid.UUID {
	list, ok := nbt.Get[nbt.List](compound, "Passengers")
	if !ok {
		return nil
	}
	var ids []uuid.UUID
	for _, item := range list.Items {
		switch v := item.(type) {
		case nbt.CompoundTag:
			if id, ok := entityUUIDOfTag(v.Entries()); ok {
				ids = append(ids, id)
			}
		case nbt.IntArray:
			if id, ok := nbt.UUIDFromIntArray(v); ok && id != uuid.Nil {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func standPassengers(h *mobHerd, s *Server, parent *mobEntity, compound nbt.Compound, known map[uuid.UUID]bool) []*mobEntity {
	list, ok := nbt.Get[nbt.List](compound, "Passengers")
	if !ok {
		return nil
	}
	var mobs []*mobEntity
	for _, item := range list.Items {
		saved, ok := item.(nbt.CompoundTag)
		if !ok {
			continue
		}
		c := saved.Entries()
		if identity, ok := entityUUIDOfTag(c); ok && known[identity] {
			continue
		}
		ent := mobOfTag(s, h.w, c)
		if ent == nil {
			parent.carriedPassengers = append(parent.carriedPassengers, withoutTeam(saved))
			continue
		}
		ent.pendingPassengers = passengersOfTag(c)
		known[ent.uuid] = true
		mobs = append(mobs, ent)
		mobs = append(mobs, standPassengers(h, s, ent, c, known)...)
	}
	return mobs
}

func (h *mobHerd) standVehicleRiders(s *Server, compound nbt.Compound, known map[uuid.UUID]bool, seat vehicleSeat, woken *wakeResult) []nbt.Tag {
	list, ok := nbt.Get[nbt.List](compound, "Passengers")
	if !ok {
		return nil
	}
	var carried []nbt.Tag
	for _, item := range list.Items {
		saved, ok := item.(nbt.CompoundTag)
		if !ok {
			continue
		}
		c := saved.Entries()
		if identity, ok := entityUUIDOfTag(c); ok && known[identity] {
			continue
		}
		rider := mobOfTag(s, h.w, c)
		if rider == nil {
			carried = append(carried, withoutTeam(saved))
			continue
		}
		rider.pendingPassengers = passengersOfTag(c)
		known[rider.uuid] = true
		woken.mobs = append(woken.mobs, rider)
		woken.mobs = append(woken.mobs, standPassengers(h, s, rider, c, known)...)
		seat.rider = rider
		woken.seats = append(woken.seats, seat)
	}
	return carried
}

func linkMobRides(mobs []*mobEntity) {
	if len(mobs) == 0 {
		return
	}
	byUUID := make(map[uuid.UUID]*mobEntity, len(mobs))
	for _, e := range mobs {
		byUUID[e.uuid] = e
	}
	for _, veh := range mobs {
		for _, pu := range veh.pendingPassengers {
			p := byUUID[pu]
			if p == nil || p == veh || p.mob.Vehicle != nil {
				continue
			}
			entity.Ride(veh.mob, p.mob)
		}
		veh.pendingPassengers = nil
	}
}

func (h *mobHerd) boxMobs(pos world.ChunkPos, mobs []*entity.Mob, extra []nbt.Tag, steppedOff map[*mobEntity]uuid.UUID) {
	entities := h.chunkEntities(pos, mobs, extra, steppedOff)
	h.w.QueueChunkEntitiesStamped(pos, h.w.StampChunkEntities(pos), entities)
	h.listed[pos] = len(entities) > 0
}

func (h *mobHerd) chunkEntities(pos world.ChunkPos, mobs []*entity.Mob, extra []nbt.Tag, steppedOff map[*mobEntity]uuid.UUID) []nbt.Tag {
	entities := make([]nbt.Tag, 0, len(h.carried[pos])+len(mobs)+len(extra))
	entities = append(entities, h.carried[pos]...)
	var vehicles map[uuid.UUID][]nbt.Tag
	for _, t := range extra {
		if c, ok := t.(nbt.CompoundTag); ok {
			if id, ok := entityUUIDOfTag(c); ok {
				if vehicles == nil {
					vehicles = make(map[uuid.UUID][]nbt.Tag)
				}
				vehicles[id] = nil
			}
		}
	}
	for _, m := range mobs {
		if m.Vehicle != nil {
			continue
		}
		ent, ok := h.book[m]
		if !ok {
			continue
		}
		tag := mobTagIn(ent, h.book)
		if vehicle, ok := seatedVehicle(ent, steppedOff); ok {
			if riders, ok := vehicles[vehicle]; ok {
				vehicles[vehicle] = append(riders, tag)
				continue
			}
		}
		entities = append(entities, tag)
	}
	for _, t := range extra {
		if c, ok := t.(nbt.CompoundTag); ok {
			if id, ok := entityUUIDOfTag(c); ok && len(vehicles[id]) > 0 {
				c = nbt.Snapshot(c).(nbt.CompoundTag)
				list, _ := nbt.Get[nbt.List](c.Entries(), "Passengers")
				c.Set("Passengers", nbt.List{Elem: nbt.TypeCompound, Items: slices.Concat(list.Items, vehicles[id])})
				t = c
			}
		}
		entities = append(entities, t)
	}
	return nestBodyRiders(entities)
}

// The immutable vehicle UUID is safe to read with only mobsMu held.
func seatedVehicle(ent *mobEntity, steppedOff map[*mobEntity]uuid.UUID) (uuid.UUID, bool) {
	if id, ok := steppedOff[ent]; ok {
		return id, true
	}
	switch {
	case ent.cart != nil:
		return ent.cart.uuid, true
	case ent.vehicle != nil:
		return ent.vehicle.uuid, true
	}
	return uuid.Nil, false
}

type mobWrite struct {
	h        *mobHerd
	pos      world.ChunkPos
	entities []nbt.Tag
	stamp    uint64
}

func (h *mobHerd) wakeForWrite(pos world.ChunkPos, s *Server, live map[uuid.UUID]bool) []*entity.Mob {
	h.woken[pos] = struct{}{}
	h.wokenForWrite[pos] = true
	woken := h.wake(pos, s, live, true)
	h.writeTeams = append(h.writeTeams, woken.teams...)
	if h.w.FreshlyGenerated(pos) {
		woken.mobs = generateNaturalMobs(s, h.w, pos)
		if len(woken.mobs) > 0 {
			h.w.MarkDirty(pos)
		}
	}
	mobs := make([]*entity.Mob, 0, len(woken.mobs))
	for _, ent := range woken.mobs {
		ent.uuidText = ent.uuid.String()
		h.remember(ent)
		mobs = append(mobs, ent.mob)
	}
	return mobs
}

func (h *mobHerd) liveWith(known map[uuid.UUID]bool) map[uuid.UUID]bool {
	live := maps.Clone(known)
	for _, ent := range h.book {
		live[ent.uuid] = true
	}
	return live
}

func herdChunk(m *entity.Mob) world.ChunkPos {
	root := m.RootVehicle()
	return world.ChunkPos{X: world.ChunkOf(root.X), Z: world.ChunkOf(root.Z)}
}

func (s *Server) saveMobs() {
	s.writeMobs(s.snapshotMobs())
	for _, dim := range s.allDims() {
		dim.w.DrainSaves()
	}
}

func (s *Server) snapshotMobs() []mobWrite {
	kindTags := s.liveEntityTags()
	known := s.liveEntityUUIDs()
	var writes []mobWrite
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	for _, dim := range s.allDims() {
		h := dim.mobs
		byChunk := make(map[world.ChunkPos][]*entity.Mob, len(h.herd))
		for pos := range h.woken {
			if h.listed[pos] && h.w.ChunkLoaded(pos) {
				byChunk[pos] = nil
			}
		}
		for _, m := range h.herd {
			pos := herdChunk(m)
			byChunk[pos] = append(byChunk[pos], m)
		}
		tags := kindTags[dim.w]
		for pos := range tags {
			if _, ok := byChunk[pos]; ok {
				continue
			}
			if h.w.ChunkLoaded(pos) {
				byChunk[pos] = nil
			}
		}
		var live map[uuid.UUID]bool
		for pos := range byChunk {
			if _, ok := h.woken[pos]; ok {
				continue
			}
			if live == nil {
				live = h.liveWith(known)
			}
			mobs := h.wakeForWrite(pos, s, live)
			h.add(mobs...)
			byChunk[pos] = append(byChunk[pos], mobs...)
		}
		for pos, mobs := range byChunk {
			writes = append(writes, mobWrite{h, pos, h.chunkEntities(pos, mobs, tags[pos], nil), h.w.StampChunkEntities(pos)})
			h.listed[pos] = len(writes[len(writes)-1].entities) > 0
		}
	}
	return writes
}

func (s *Server) writeMobs(writes []mobWrite) {
	for _, mw := range writes {
		err := mw.h.w.SaveChunkEntitiesStamped(mw.pos, mw.stamp, mw.entities)
		if err == nil {
			continue
		}
		slog.Error("could not save the mobs of a chunk",
			"x", mw.pos.X, "z", mw.pos.Z, "error", err)
		s.mobsMu.Lock()
		if _, woken := mw.h.woken[mw.pos]; woken && mw.h.w.ChunkEntitiesStampCurrent(mw.pos, mw.stamp) {
			mw.h.listed[mw.pos] = true
		}
		s.mobsMu.Unlock()
	}
}

func (s *Server) addMob(ents ...*mobEntity) {
	s.addMobCore(false, ents...)
}

func (s *Server) addMobCore(unique bool, ents ...*mobEntity) bool {
	h := s.herdOf(ents[0].w)
	for _, ent := range ents {
		if ent.name == nil && ent.mob.KillerBunny() {
			ent.name = protocol.TextTag(protocol.Text{Translate: "entity.minecraft.killer_bunny"})
		}
		if ent.convertTeam != "" {
			s.scoreboard.JoinTeam(ent.convertTeam, []string{ent.uuid.String()})
			ent.convertTeam = ""
		}
	}

	s.mu.RLock()
	// Read watchers under the player-list lock before taking mobsMu.
	watchers := s.trackingWatchersLocked()

	s.mobsMu.Lock()
	if unique {
		for _, ent := range ents {
			if h.byUUID[ent.uuid] != nil {
				s.mobsMu.Unlock()
				s.mu.RUnlock()
				return false
			}
		}
	}
	var shownBuf [4][]*client
	var packetsBuf [4][]outbound
	shown, packets := shownBuf[:0], packetsBuf[:0]
	for _, ent := range ents {
		ent.mob.Gate = mobHurtGate{s}
		ent.mob.EffectGate = mobEffectGate{s}
		ent.mob.Barter = mobBarterGate{s}
		ent.mob.Career = s.askCareer
		ent.mob.Convert = s.askTransform
		ent.mob.Combust = s.askCombust
		h.add(ent.mob)
		ent.uuidText = ent.uuid.String()
		h.remember(ent)
		shown = append(shown, mobTracker.showLocked(ent, watchers))
		packets = append(packets, mobPairing(ent))
	}
	s.mobsMu.Unlock()
	s.mu.RUnlock()

	for i, ent := range ents {
		sendPacketsToAll(ent.w, shown[i], packets[i])
	}
	return true
}

func mobPairing(ent *mobEntity) []outbound {
	return bundle(mobPairingPackets(ent))
}

func mobPairingPackets(ent *mobEntity) []outbound {
	packets := pairing(
		outbound{id: protocol.IDPlaySpawnEntity, data: spawnMobPayload(ent)},
		outbound{id: protocol.IDPlayEntityMetadata, data: mobMetadataPayload(ent)},
		outbound{id: protocol.IDPlayEntityEquipment, data: mobEquipmentPayload(ent)},
		outbound{id: protocol.IDPlayUpdateAttributes, data: mobAttributesPayload(ent)},
	)
	if ids := ent.passengerIDs(); len(ids) > 0 {
		packets = append(packets, outbound{id: protocol.IDPlaySetPassengers,
			data: setPassengersPayload(ent.mob.ID, ids)})
	}
	if v := ent.mob.Vehicle; v != nil {
		var vehicle *mobEntity
		if ent.herd != nil {
			vehicle = ent.herd.record(v)
		}
		var ids []int32
		if vehicle != nil {
			ids = vehicle.passengerIDs()
		} else {
			ids = v.PassengerIDs()
		}
		packets = append(packets, outbound{id: protocol.IDPlaySetPassengers,
			data: setPassengersPayload(v.ID, ids)})
	}
	if ent.mob.LeashHolderID != 0 {
		packets = append(packets, outbound{id: protocol.IDPlaySetEntityLink,
			data: leashLinkPayload(ent.mob.ID, ent.mob.LeashHolderID)})
	}
	return packets
}

func (ent *mobEntity) passengerIDs() []int32 {
	return append(ent.mob.PassengerIDs(), ent.extraRiderIDs...)
}

func (s *Server) spawnGhastling(dim *dimension, g world.GhastlingSpawn) {
	x, y, z := float64(g.X)+0.5, float64(g.Y), float64(g.Z)+0.5
	id := s.spawnMobArriving(dim, entity.TypeHappyGhast, x, y, z, 0, nil, true, "", false, func(ent *mobEntity) {
		yaw := commandBlockFacingYaw(g.Facing)
		ent.mob.Yaw, ent.mob.HeadYaw, ent.mob.Pitch = yaw, yaw, 0
	})
	s.broadcastEntitySoundID(dim.w, nil, id, registry.SoundEntityGhastlingSpawn, protocol.SoundCategoryBlock, x, y, z, 1.0, 1.0)
}

func (s *Server) hatchTurtles(dim *dimension, h world.TurtleHatch) {
	for i := range h.Eggs {
		x := float64(h.X) + 0.3 + float64(i)*0.2
		z := float64(h.Z) + 0.3
		s.spawnMobArriving(dim, entity.TypeTurtle, x, float64(h.Y), z, 0, nil, true, "", false, func(ent *mobEntity) {
			ent.spawnReason = spawnReasonCode(plugin.SpawnEgg)
			ent.mob.Home = entity.Waypoint{X: h.X, Y: h.Y, Z: h.Z}
		})
	}
}

func spawnStandsOnGround(w *world.World, x, y, z float64) bool {
	state := w.BlockAt(int32(math.Floor(x)), int32(math.Floor(y))-1, int32(math.Floor(z)))
	return registry.CollisionHeight(state) > 0
}

func (s *Server) spawnMobInDim(dim *dimension, kind entity.MobType, x, y, z float64, seed int64, group *entity.SpawnGroup) int32 {
	return s.spawnMobArriving(dim, kind, x, y, z, seed, group, false, "", true, nil)
}

func (s *Server) spawnMobArriving(dim *dimension, kind entity.MobType, x, y, z float64, seed int64, group *entity.SpawnGroup, baby bool, variant string, finalize bool, prep func(*mobEntity)) int32 {
	return s.standMobArriving(dim, kind, x, y, z, seed, group, baby, variant, finalize, prep).mob.ID
}

func (s *Server) standMobArriving(dim *dimension, kind entity.MobType, x, y, z float64, seed int64, group *entity.SpawnGroup, baby bool, variant string, finalize bool, prep func(*mobEntity)) *mobEntity {
	ent := s.newArrivingMob(dim, kind, x, y, z, seed)
	m := ent.mob
	if baby {
		m.SetBaby(true)
		if variant != "" {
			m.Variant = variant
		}
	} else if finalize {
		s.finalizeMobSpawn(dim.w, ent, group, false)
	}
	if prep != nil {
		prep(ent)
	}
	if ent.spawnReason == 0 && group != nil {
		ent.spawnReason = spawnReasonCode(plugin.SpawnNatural)
	}
	s.addArrivingMob(dim, ent, finalize && !baby)
	return ent
}

func (s *Server) newArrivingMob(dim *dimension, kind entity.MobType, x, y, z float64, seed int64) *mobEntity {
	id := s.nextMobEntity(kind)
	identity := uuid.New()
	if seed == 0 {
		seed = s.entitySeed(id)
	}
	m := entity.NewMob(kind, id, x, y, z, seed)
	m.SetParrotSoundRandom(s.envRng)
	m.OnGround = spawnStandsOnGround(dim.w, x, y, z)
	m.GroundGuess = true
	ent := &mobEntity{
		mob:  m,
		w:    dim.w,
		uuid: identity,
	}
	if woken, ok := s.wakeChunkOnce(dim, world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}); ok {
		s.registerWake(woken)
	}
	return ent
}

func (s *Server) addArrivingMob(dim *dimension, ent *mobEntity, finalized bool) {
	m := ent.mob
	m.DressSpawnLeader(ominousBanner())
	spawnSound := finalized && m.Type == entity.TypeCopperGolem && !m.Silent
	spawnX, spawnY, spawnZ := m.X, m.Y, m.Z
	s.addMob(ent)
	if !s.spawnAllowed(ent) {
		return
	}
	if spawnSound {
		s.broadcastSoundID(dim.w, registry.SoundEntityCopperGolemSpawn, protocol.SoundCategoryNeutral, spawnX, spawnY, spawnZ, 1, 1)
	}
	if m.Jockey != entity.JockeyNone {
		s.resolveJockey(dim, ent)
	}
}

func (s *Server) finalizeMobSpawn(w *world.World, ent *mobEntity, group *entity.SpawnGroup, structure bool) {
	m := ent.mob
	if entity.IsRaiderType(m.Type) {
		ent.raider = &raiderRef{s: s, ent: ent, canJoin: m.Type != entity.TypeWitch || structure || !group.Natural()}
	}
	x, y, z := m.X, m.Y, m.Z
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	w.Acquire(pos)
	defer w.Release(pos)
	effective := s.effectiveDifficultyAt(w, x, z)
	local := rules.NewLocalDifficulty(w.Difficulty(), effective)
	local.Halloween = rules.IsHalloween(s.spawnTime())
	local.Moon = rules.MoonBrightness(w.MoonPhase())
	biome := w.Biome(rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z))
	if m.Type == entity.TypeStrider {
		m.MonsterJockeysDisabled = !spawningMonsters(w)
	}
	if m.Type == entity.TypeHusk {
		minX, minY, minZ, maxX, maxY, maxZ := entity.CamelHuskSpawnBox(rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z))
		m.CamelHuskFits = !w.BoxCollides(minX, minY, minZ, maxX, maxY, maxZ)
	}
	bx, by, bz := rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z)
	ctx := rules.SpawnContext{
		Biome:          biome,
		MoonBrightness: local.Moon,
		InStructure:    entity.StructurePredicate(w, bx, by, bz),
	}
	if structure {
		m.FinalizeStructureSpawnAt(m.SpawnDice(), ctx, local)
	} else {
		m.FinalizeSpawnAt(m.SpawnDice(), ctx, group, local)
	}
	m.InitBruteHome(w.DimensionName())
	m.SetSpawnSize(rules.SpecialMultiplier(effective))
}

func (s *Server) structureMobFinalizer(dim string) world.StructureMobFinalizer {
	return func(tag nbt.Compound, biome registry.Biome, blackCat bool, rng levelgen.RandomSource) nbt.Compound {
		_, clock := s.world.Time()
		moon := rules.MoonBrightness(s.world.MoonPhase())
		d := s.world.Difficulty()
		local := rules.NewLocalDifficulty(d, rules.EffectiveDifficulty(d, clock, 0, moon))
		local.Halloween = rules.IsHalloween(s.spawnTime())
		local.Moon = moon
		return entity.FinalizeStructureTag(tag, dim, biome, blackCat, local, rng)
	}
}

var (
	errDuplicateUUID = errors.New("duplicate uuid")
	errNotSimulated  = errors.New("mob kind not simulated")
)

func (s *Server) spawnBareSummonedMob(dim *dimension, kind entity.MobType, x, y, z float64, reason uint8) int32 {
	ent := s.newArrivingMob(dim, kind, x, y, z, 0)
	applyMobTag(ent.mob, ent, nil)
	ent.mob.OnGround, ent.mob.GroundGuess = false, false
	s.finalizeMobSpawn(dim.w, ent, nil, false)
	ent.spawnReason = reason
	s.addArrivingMob(dim, ent, true)
	return ent.mob.ID
}

func (s *Server) spawnSummonedMobInDim(dim *dimension, kind entity.MobType, x, y, z float64, tag nbt.Compound) (int32, error) {
	return s.spawnSummonedMobFacing(dim, kind, x, y, z, tag, nil)
}

func (s *Server) spawnSummonedMobFacing(dim *dimension, kind entity.MobType, x, y, z float64, tag nbt.Compound, prep func(*mobEntity)) (int32, error) {
	id, _, err := s.spawnTaggedMob(dim, kind, x, y, z, tag, prep)
	return id, err
}

func (s *Server) spawnTaggedMob(dim *dimension, kind entity.MobType, x, y, z float64, tag nbt.Compound, prep func(*mobEntity)) (id int32, spawned bool, err error) {
	compound := maps.Clone(tag)
	compound["id"] = nbt.String(kind.Name())
	if woken, ok := s.wakeChunkOnce(dim, world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}); ok {
		s.registerWake(woken)
	}
	pos := world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
	dim.w.Acquire(pos)
	ent := loadMobOfTag(s, dim.w, compound, true)
	dim.w.Release(pos)
	if ent == nil {
		return 0, false, errNotSimulated
	}
	ent.mob.SetPos(x, y, z)
	if prep != nil {
		prep(ent)
	}
	giveRidersUUIDs(compound)
	var riders wakeResult
	mobs := s.standWithRiders(s.herdOf(dim.w), ent, compound, &riders)
	for _, r := range mobs[1:] {
		r.mob.SetPos(x, y, z)
		if r.spawnReason == 0 {
			r.spawnReason = ent.spawnReason
		}
	}
	if !s.addMobCore(true, mobs...) {
		return 0, false, errDuplicateUUID
	}
	if !s.spawnAllowed(ent) {
		for _, r := range mobs[1:] {
			s.discardSpawned(r)
		}
		return ent.mob.ID, false, nil
	}
	s.relinkVexOwners()
	for _, t := range riders.teams {
		s.joinTagTeam(t)
	}
	return ent.mob.ID, true, nil
}

func giveRidersUUIDs(compound nbt.CompoundTag) {
	list, ok := nbt.Get[nbt.List](compound.Entries(), "Passengers")
	if !ok {
		return
	}
	list, _ = nbt.Copy(list).(nbt.List)
	compound.Set("Passengers", list)
	for _, item := range list.Items {
		c, ok := item.(nbt.CompoundTag)
		if !ok {
			continue
		}
		if _, has := entityUUIDOfTag(c); !has {
			c.Set("UUID", nbt.UUIDToIntArray(uuid.New()))
		}
		giveRidersUUIDs(c)
	}
}

func (s *Server) mobByEntityID(w *world.World, id int32) *mobEntity {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	return s.mobByEntityIDLocked(w, id)
}

func (s *Server) mobByEntityIDLocked(w *world.World, id int32) *mobEntity {
	return s.herdOf(w).byID[id]
}

func (s *Server) mobByEntityIDAnyDimLocked(id int32) (*mobEntity, *dimension) {
	for _, dim := range s.allDims() {
		if ent := dim.mobs.byID[id]; ent != nil && ent.mob.ID == id {
			return ent, dim
		}
	}
	return nil, nil
}

func (s *Server) mobByUUIDLocked(id uuid.UUID, first *dimension) (*mobEntity, *dimension) {
	if id == uuid.Nil {
		return nil, nil
	}
	find := func(dim *dimension) *mobEntity {
		if m := dim.mobs.byUUID[id]; m != nil && !m.Discarded() {
			return dim.mobs.book[m]
		}
		return nil
	}
	if first != nil {
		if ent := find(first); ent != nil {
			return ent, first
		}
	}
	for _, dim := range s.allDims() {
		if dim == first {
			continue
		}
		if ent := find(dim); ent != nil {
			return ent, dim
		}
	}
	return nil, nil
}

func (s *Server) mobOrCorpseByUUIDLocked(id uuid.UUID, first *dimension) (*mobEntity, *dimension) {
	if ent, dim := s.mobByUUIDLocked(id, first); ent != nil || id == uuid.Nil {
		return ent, dim
	}
	for _, dim := range s.allDims() {
		for _, body := range dim.mobs.dying {
			if body.ent.uuid == id && !body.ent.mob.Discarded() {
				return body.ent, dim
			}
		}
	}
	return nil, nil
}

func (s *Server) mobNameByID(w *world.World, id int32) (string, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	ent := s.mobByEntityIDLocked(w, id)
	if ent == nil {
		return "", false
	}
	return mobName(ent), true
}

func (s *Server) mobKillerByID(w *world.World, id int32) (*rules.Killer, bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	ent := s.mobByEntityIDLocked(w, id)
	if ent == nil {
		return nil, false
	}
	return s.mobKiller(ent), true
}

func (s *Server) entityKiller(w *world.World, id int32) *rules.Killer {
	if id == 0 {
		return nil
	}
	if c := s.entityClient(id); c != nil {
		return &rules.Killer{Name: c.DisplayName(), Weapon: c.heldItem(protocol.HandMain)}
	}
	if k, ok := s.mobKillerByID(w, id); ok {
		return k
	}
	return nil
}

func (s *Server) killMob(ent *mobEntity) {
	if ent.mob.Type == entity.TypeEnderDragon {
		s.killDragon(ent)
		return
	}
	// Read kill credit without advancing the tick's player movement state.
	in := mobTickInputs{clientByEntityID: make(map[int32]*client)}
	s.mu.RLock()
	for _, c := range s.clients {
		in.clientByEntityID[c.player.EntityID] = c
	}
	s.mu.RUnlock()
	centers := s.lootRaidCenters()
	fx := newMobEffects(s)
	s.mobsMu.Lock()
	h := s.herdOf(ent.w)
	if h.book[ent.mob] != ent || !ent.mob.Alive() {
		s.mobsMu.Unlock()
		return
	}
	events := ent.mob.KillAndReport(ent.w)
	if ent.mob.Dead {
		fx.sends = append(fx.sends, mobSend{w: ent.w, id: protocol.IDPlayDamageEvent,
			data: damageEventPayload(ent.mob.ID, rules.DamageTypeGenericKill, 0, 0)})
		h.remove(ent.mob)
	}
	t := mobDimTick{s: s, dim: s.dimensionOfWorld(ent.w), h: h, w: ent.w, raidCenters: centers[ent.w]}
	t.mountGameEvents(&fx, events)
	for _, ev := range events {
		t.event(&fx, &in, ev)
	}
	s.mobsMu.Unlock()
	fx.apply(s, &in)
}

func (s *Server) teleportMob(ent *mobEntity, to player.Position, yaw, pitch float32, by string) {
	s.mobsMu.Lock()
	s.placeMob(ent, to, yaw, pitch)
	s.mobsMu.Unlock()
	logTeleported("mob", to, by, "kind", ent.mob.Type)
}

func (s *Server) turnTeleportMob(ent *mobEntity, move command.Move, by string) {
	s.leaveBoatOrCartSeat(ent)
	s.mobsMu.Lock()
	if move.Command && move.LookAt == nil && !move.KeepRotation {
		move = move.AgainstAngles(ent.mob.Yaw, ent.mob.Pitch)
	}
	to := move.Pos
	turn := teleportTurn(move)
	book := s.herdOf(ent.w).book
	entity.TurnPassengers(ent.mob, turn, func(p *entity.Mob) {
		if rider := book[p]; rider != nil {
			rider.teleported = true
		}
	})
	yaw, pitch := to.Yaw, to.Pitch
	if move.LookAt == nil {
		yaw, pitch = turn.Apply(ent.mob.Yaw, ent.mob.Pitch)
	}
	var severed []seatNews
	if veh := ent.mob.Vehicle; veh != nil {
		entity.Dismount(veh, ent.mob)
		severed = append(severed, mobSeatNews(ent, veh, rules.GameEventEntityDismount))
	}
	s.placeMob(ent, to, yaw, pitch)
	if move.Command && !ent.mob.FallFlying {
		ent.mob.OnGround = true
	}
	s.mobsMu.Unlock()
	s.sendSeatNews(severed)
	logTeleported("mob", to, by, "kind", ent.mob.Type)
}

// Hold mobsMu while moving the body.
func (s *Server) placeMob(ent *mobEntity, to player.Position, yaw, pitch float32) {
	m := ent.mob
	m.SetPos(to.X, to.Y, to.Z)
	m.VY = 0
	m.Yaw, m.Pitch = yaw, clampBodyPitch(pitch)
	m.HeadYaw = yaw
	m.Trading = false
	ent.teleported = true
	s.herdOf(ent.w).pistonGrid.built = false
}

func (s *Server) rotateMob(ent *mobEntity, yaw, pitch float32) {
	var watchers []uuid.UUID
	var rot, head protocol.Buffer
	s.mobsMu.Lock()
	m := ent.mob
	m.Yaw, m.Pitch = yaw, clampBodyPitch(pitch)
	m.HeadYaw = yaw
	encYaw, encPitch, encHead := encodeAngle(m.Yaw), encodeAngle(m.Pitch), encodeAngle(m.HeadYaw)
	for id, was := range ent.tracked.all() {
		was.yaw, was.pitch, was.own.head = encYaw, encPitch, encHead
		watchers = append(watchers, id)
	}
	protocol.PutMoveEntityRot(&rot, m.ID, encYaw, encPitch, m.OnGround)
	head.PutVarInt(m.ID)
	head.PutU8(encHead)
	s.mobsMu.Unlock()
	for _, id := range watchers {
		s.mu.RLock()
		c := s.clients[id]
		s.mu.RUnlock()
		if c == nil || c.theWorld() != ent.w {
			continue
		}
		c.send(protocol.IDPlayEntityRotation, rot.Bytes())
		c.send(protocol.IDPlayHeadRotation, head.Bytes())
	}
}

func (s *Server) mobTwinAt(ent *mobEntity, to *dimension, pos player.Position) *mobEntity {
	twin := mobOfTag(s, to.w, mobTag(ent))
	if twin == nil {
		return nil
	}
	twin.mob.SetPos(pos.X, pos.Y, pos.Z)
	return twin
}

func (s *Server) portalTwinOfMob(ent *mobEntity, to *dimension, at player.Position, turn float32) *mobEntity {
	twin := s.mobTwinAt(ent, to, at)
	if twin == nil {
		return nil
	}
	m := twin.mob
	if turn != 0 {
		m.Yaw += turn
		m.HeadYaw = m.Yaw
	}
	if holder := ent.mob.RemoveLeash(); holder != 0 {
		m.CarryLeashAcross(holder)
		twin.leashOf = holder
		if knot := s.knotByEntityID(ent.w, holder); knot != nil {
			s.discardEmptiedKnot(knot)
		}
	}
	return twin
}

func (s *Server) finishMobTravel(tr mobPortalTravel) {
	ent := tr.ent
	pos := player.Position{X: ent.mob.X, Y: ent.mob.Y, Z: ent.mob.Z}
	s.crossPortal(ent.w, ent.mob.ID, pos, tr.kind, func(to *dimension, spot world.SpawnPos, exitAxis [2]int32) func() {
		turn := portalTurnAt(ent.w, tr.kind, player.Position{X: ent.mob.X, Y: ent.mob.Y, Z: ent.mob.Z, Yaw: ent.mob.Yaw}, exitAxis)
		at := standingAt(spot)
		if tr.kind == rules.PortalNether {
			at = netherArrivalPosition(ent.w, to.w, pos, spot, ent.mob.BbWidth(), ent.mob.BbHeight(), true)
		}
		twin := s.portalTwinOfMob(ent, to, at, turn)
		if twin == nil {
			slog.Error("could not carry a mob across a portal", "kind", ent.mob.Type)
			return nil
		}
		stack := tr.twins(s, to, twin, []*mobEntity{twin})
		return func() {
			s.addMob(stack...)
			tr.carryPlayers(s, to)
			if len(stack) > 1 {
				s.broadcastWorld(ent.w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(riderIDs(tr.riders, nil)))
			}
			slog.Debug("mob travelled through a portal", "kind", ent.mob.Type, "to", to.name, "x", twin.mob.X, "y", twin.mob.Y, "z", twin.mob.Z)
		}
	}, func() {
		s.mobsMu.Lock()
		defer s.mobsMu.Unlock()
		tr.putBack(s.herdOf(ent.w))
	})
}

func riderIDs(riders []mobPortalTravel, ids []int32) []int32 {
	for _, r := range riders {
		ids = riderIDs(r.riders, append(ids, r.ent.mob.ID))
	}
	return ids
}

func (ent *mobEntity) seated() bool {
	return ent.vehicle != nil || ent.cart != nil || ent.mob.Vehicle != nil || ent.fixtureSeat != nil
}

func mobSettle(v *trackedBody[*mobEntity, mobShown], c *client, x, z float64, radius int32, sends *[]mobSend) (*toldBody[mobShown], bool) {
	was, seen, packets := v.settlePackets(c, x, z, radius)
	for _, p := range packets {
		*sends = append(*sends, mobSend{c: c, w: v.w, id: p.id, data: p.data})
	}
	return was, seen
}

type mobMovement struct {
	seated   bool
	head     uint8
	headRead bool

	vel, headPkt []byte
}

func (ent *mobEntity) movementTick(seated bool) moveTick {
	m := ent.mob
	mt := ent.ride(ent.stepDue(m.UpdateInterval(), m.Impulse), seated)
	m.Impulse = false
	mt.teleported = ent.teleported
	if mt.gate {
		ent.teleported = false
	}
	return mt
}

func (motion *mobMovement) move(v *trackedBody[*mobEntity, mobShown], was *toldBody[mobShown], c *client, mt moveTick, sends *[]mobSend) {
	ent, m := v.b, v.b.mob
	mt.rotationOnly = motion.seated
	if !motion.seated {
		dx, dy, dz := m.VX-was.own.vx, m.VY-was.own.vy, m.VZ-was.own.vz
		if diff := dx*dx + dy*dy + dz*dz; diff > motionThreshold || diff > 0 && m.VX == 0 && m.VY == 0 && m.VZ == 0 {
			if motion.vel == nil {
				motion.vel = entityVelocityPayload(m.ID, m.VX, m.VY, m.VZ)
			}
			*sends = append(*sends, mobSend{c: c, w: v.w, id: protocol.IDPlaySetEntityMotion, data: motion.vel})
			was.own.vx, was.own.vy, was.own.vz = m.VX, m.VY, m.VZ
		}
	}
	if ent.rider == c && m.Steered() {
		return
	}
	if p, ok := v.movePacket(was, mt); ok {
		*sends = append(*sends, mobSend{c: c, w: v.w, id: p.id, data: p.data})
	}
	if !motion.headRead {
		motion.head, motion.headRead = encodeAngle(m.HeadYaw), true
	}
	if motion.head != was.own.head {
		was.own.head = motion.head
		if motion.headPkt == nil {
			var head protocol.Buffer
			head.PutVarInt(m.ID)
			head.PutU8(motion.head)
			motion.headPkt = head.Bytes()
		}
		*sends = append(*sends, mobSend{c: c, w: v.w, id: protocol.IDPlayHeadRotation, data: motion.headPkt})
	}
}

func mobEntityType(kind entity.MobType) int32 {
	return int32(kind)
}

func mobSound(m *entity.Mob, hurt bool) protocol.SoundHolder {
	if hurt && (m.TotemSaved() || m.DragonDying() || m.Health <= 0) {
		return protocol.SoundHolder{ID: -1}
	}
	sounds := m.Sounds()
	sound := sounds.Death
	if hurt {
		sound = sounds.Hurt
	}
	if sound != registry.SoundNone {
		return registeredSoundHolder(sound)
	}
	fallback := mobDamageSounds[m.Type]
	if hurt {
		return fallback.hurt
	}
	return fallback.death
}

func registeredSoundHolder(sound registry.Sound) protocol.SoundHolder {
	return sound.Holder()
}

const (
	giantDamageSound     = "minecraft:entity." + "giant."
	mooshroomDamageSound = "minecraft:entity.mooshroom."
)

var mobDamageSounds = [registry.EntityTypeCount]struct{ hurt, death protocol.SoundHolder }{
	entity.TypeChicken:   {registeredSoundHolder(registry.SoundEntityChickenHurt), registeredSoundHolder(registry.SoundEntityChickenDeath)},
	entity.TypeCow:       {registeredSoundHolder(registry.SoundEntityCowHurt), registeredSoundHolder(registry.SoundEntityCowDeath)},
	entity.TypePig:       {registeredSoundHolder(registry.SoundEntityPigHurt), registeredSoundHolder(registry.SoundEntityPigDeath)},
	entity.TypeSheep:     {registeredSoundHolder(registry.SoundEntitySheepHurt), registeredSoundHolder(registry.SoundEntitySheepDeath)},
	entity.TypeTurtle:    {registeredSoundHolder(registry.SoundEntityTurtleHurt), registeredSoundHolder(registry.SoundEntityTurtleDeath)},
	entity.TypeGiant:     {protocol.SoundHolder{Name: giantDamageSound + "hurt"}, protocol.SoundHolder{Name: giantDamageSound + "death"}},
	entity.TypeMooshroom: {protocol.SoundHolder{Name: mooshroomDamageSound + "hurt"}, protocol.SoundHolder{Name: mooshroomDamageSound + "death"}},
}

func mobSoundCategory(kind entity.MobType) int32 {
	if entity.Enemy(kind) || kind == entity.TypeEnderDragon { // vanilla: EnderDragon.getSoundSource
		return protocol.SoundCategoryHostile
	}
	return protocol.SoundCategoryNeutral
}

func mobVoiceSend(w *world.World, m *entity.Mob, sound protocol.SoundHolder, volume, pitch float32) (mobSend, bool) {
	return mobVoiceSendAt(w, m, m.X, m.Y, m.Z, sound, volume, pitch)
}

func mobVoiceSendAt(w *world.World, m *entity.Mob, x, y, z float64, sound protocol.SoundHolder, volume, pitch float32) (mobSend, bool) {
	if sound.ID < 0 && sound.Name == "" || m.Silent {
		return mobSend{}, false
	}
	send := mobVoicePacket(w, x, y, z, soundEffectHolderAt(sound, mobVoiceCategory(m), x, y, z, volume, pitch), volume)
	send.radius = soundHolderRange(sound, volume)
	return send, true
}

func mobVoiceIDSend(w *world.World, m *entity.Mob, sound registry.Sound, volume, pitch float32) (mobSend, bool) {
	if sound == registry.SoundNone || m.Silent {
		return mobSend{}, false
	}
	return mobVoicePacket(w, m.X, m.Y, m.Z, soundEffectIDAt(sound, mobVoiceCategory(m), m.X, m.Y, m.Z, volume, pitch), volume), true
}

func mobVoiceCategory(m *entity.Mob) int32 {
	category := mobSoundCategory(m.Type)
	if m.KillerBunny() {
		category = protocol.SoundCategoryHostile
	}
	return category
}

func mobVoicePacket(w *world.World, x, y, z float64, data []byte, volume float32) mobSend {
	return mobSend{
		w: w, id: protocol.IDPlaySoundEffect,
		data: data,
		near: true, x: x, y: y, z: z, radius: soundRange(volume),
	}
}

func mobHurtTold(w *world.World, m *entity.Mob, damageType registry.DamageType) []mobSend {
	return mobHurtToldBy(w, m, damageType, 0, 0, nil)
}

func mobHurtToldBy(w *world.World, m *entity.Mob, damageType registry.DamageType, cause, direct int32, at *[3]float64) []mobSend {
	sends := []mobSend{{w: w, id: protocol.IDPlayDamageEvent,
		data: damageEventPayloadAt(m.ID, damageType, cause, direct, at)}}
	if send, ok := mobVoiceSend(w, m, mobSound(m, true), m.SoundVolume(), m.VoicePitch()); ok {
		sends = append(sends, send)
	}
	return sends
}

const phantomBiteEvent = 1039

const batTakeoffEvent = 1025

type inkCloud struct {
	sound         registry.Sound
	particle      int32
	x, y, z       float64
	origin        [3]float64
	directions    [30][3]float32
	volume, pitch float32
	silent        bool
}

type mobInk struct {
	w     *world.World
	kind  entity.MobType
	cloud *inkCloud
}

func takeInk(m *entity.Mob) *inkCloud {
	if !m.Squirt {
		return nil
	}
	m.Squirt = false
	cloud := &inkCloud{
		sound:    m.Sounds().Squirt,
		particle: protocol.ParticleSquidInk,
		x:        m.X,
		y:        m.Y,
		z:        m.Z,
		volume:   m.SoundVolume(),
		pitch:    m.VoicePitch(),
		silent:   m.Silent,
	}
	if m.Type == entity.TypeGlowSquid {
		cloud.particle = protocol.ParticleGlowSquidInk
	}
	cloud.origin[0], cloud.origin[1], cloud.origin[2] = m.SquidInk(&cloud.directions)
	return cloud
}

func (s *Server) sendInk(w *world.World, kind entity.MobType, cloud *inkCloud) {
	if cloud == nil {
		return
	}
	s.broadcastVoiceID(w, kind, cloud.silent, cloud.x, cloud.y, cloud.z, cloud.sound, cloud.volume, cloud.pitch)
	x, y, z := cloud.origin[0], cloud.origin[1], cloud.origin[2]
	recipients := s.particleRecipients(w, x, y, z, particleRange)
	if len(recipients) == 0 {
		return
	}
	var packets [len(cloud.directions)]outbound
	for i, dir := range cloud.directions {
		packets[i] = outbound{id: protocol.IDPlayLevelParticles,
			data: particlesPayload(cloud.particle, false, x, y, z, dir[0], dir[1], dir[2], 0.1, 0)}
		shareOutbound(&packets[i], len(recipients))
	}
	var sends sendList
	for _, c := range recipients {
		sends.addAll(c, w, packets[:])
	}
	sends.send()
}

func (s *Server) sendMobInk(ink mobInk) {
	s.sendInk(ink.w, ink.kind, ink.cloud)
}

func blockFallSound(w *world.World, x, y, z float64) (registry.Sound, float32, float32, bool) {
	state := w.BlockAt(rules.BlockOf(x), rules.BlockOf(y-0.2), rules.BlockOf(z))
	if world.IsAirState(state) {
		return registry.SoundNone, 0, 0, false
	}
	return rules.BlockFallSound(registry.BlockOf(state))
}

func mobDisplayName(kind entity.MobType) string {
	if name, ok := entity.MobName(kind); ok {
		return name
	}
	return "Mob"
}

func mobName(ent *mobEntity) string {
	if _, plain, ok := mobCustomName(ent); ok {
		return plain
	}
	return mobTypeEnglishName(ent.mob)
}

func (s *Server) mobKiller(ent *mobEntity) *rules.Killer {
	return &rules.Killer{Name: s.mobKillerName(ent), Weapon: ent.mob.MainHand}
}

func (s *Server) mobKillerName(ent *mobEntity) protocol.Text {
	name := mobBaseName(ent)
	return entityDisplayName(s.scoreboard, ent.mob.Type.Name(), ent.uuid, &name)
}

func mobBaseName(ent *mobEntity) protocol.Text {
	if text, _, ok := mobCustomName(ent); ok {
		return text
	}
	return mobTypeName(ent.mob)
}

func mobTypeName(m *entity.Mob) protocol.Text {
	if m.Type == entity.TypeVillager {
		return protocol.Text{Translate: "entity.minecraft.villager." + strings.TrimPrefix(m.Villager.Profession, "minecraft:")}
	}
	return protocol.Text{Translate: "entity.minecraft." + strings.TrimPrefix(m.Type.Name(), "minecraft:")}
}

func mobTypeEnglishName(m *entity.Mob) string {
	if m.Type == entity.TypeVillager {
		return mobTypeName(m).Plain()
	}
	if name, ok := entity.MobName(m.Type); ok {
		return name
	}
	return mobTypeName(m).Translate
}

func cubeSound(m *entity.Mob, jump bool) registry.Sound {
	sounds := cubeMovementSounds[m.Type]
	if jump {
		if m.Size <= 1 {
			return sounds.smallJump
		}
		return sounds.jump
	}
	if m.Size <= 1 {
		return sounds.smallSquish
	}
	if m.SulfurCubeFilled() {
		return registry.SoundEntitySulfurCubeBounce
	}
	return sounds.squish
}

var cubeMovementSounds = [registry.EntityTypeCount]struct{ jump, smallJump, squish, smallSquish registry.Sound }{
	entity.TypeSlime:      {registry.SoundEntitySlimeJump, registry.SoundEntitySlimeJumpSmall, registry.SoundEntitySlimeSquish, registry.SoundEntitySlimeSquishSmall},
	entity.TypeMagmaCube:  {registry.SoundEntityMagmaCubeJump, registry.SoundEntityMagmaCubeJump, registry.SoundEntityMagmaCubeSquish, registry.SoundEntityMagmaCubeSquishSmall},
	entity.TypeSulfurCube: {registry.SoundEntitySulfurCubeJump, registry.SoundEntitySmallSulfurCubeJump, registry.SoundEntitySulfurCubeSquish, registry.SoundEntitySmallSulfurCubeSquish},
}

func spawnMobPayload(ent *mobEntity) []byte {
	m := ent.mob
	var data int32
	if m.Type == entity.TypeWarden && m.WardenPose() == protocol.PoseEmerging {
		data = 1
	}
	return spawnEntityPayload(spawnEntity{
		id: m.ID, uuid: ent.uuid, typ: mobEntityType(m.Type), data: data,
		x: m.X, y: m.Y, z: m.Z,
		vx: m.VX, vy: m.VY, vz: m.VZ,
		pitch:   encodeAngle(m.Pitch),
		yaw:     encodeAngle(m.Yaw),
		headYaw: encodeAngle(m.HeadYaw),
	})
}

func dyingMetadataPayload(id int32) []byte {
	var b protocol.Buffer
	b.PutVarInt(id)
	b.PutMetadata(protocol.MetadataIndexPose, protocol.MetadataPose)
	b.PutVarInt(protocol.PoseDying)
	b.PutMetadata(protocol.MetadataIndexLivingHealth, protocol.MetadataFloat)
	b.PutF32(0)
	b.PutU8(protocol.MetadataEnd)
	return b.Bytes()
}

func mobHealthPayload(ent *mobEntity) []byte {
	var b protocol.Buffer
	b.PutVarInt(ent.mob.ID)
	b.PutMetadata(protocol.MetadataIndexLivingHealth, protocol.MetadataFloat)
	b.PutF32(float32(ent.mob.Health))
	b.EndMetadata()
	return b.Bytes()
}

func sheepColourByte(m *entity.Mob) uint8 {
	var colour uint8
	for dye, name := range registry.DyeNames {
		if m.Colour == name {
			colour = uint8(dye)
			break
		}
	}
	if m.Sheared {
		colour |= 0x10
	}
	return colour
}

func sheepColourTell(ent *mobEntity) []byte {
	m := ent.mob
	colour := sheepColourByte(m)
	var b protocol.Buffer
	b.PutVarInt(m.ID)
	b.PutMetadata(protocol.MetadataIndexSheepColour, protocol.MetadataByte)
	b.PutU8(colour)
	b.EndMetadata()
	ent.updateShownMetadata(func(state *mobMetadataState) { state.sheepColour = colour })
	return b.Bytes()
}

func mooshroomVariantID(m *entity.Mob) int32 {
	if m.Mushroom == "brown" {
		return 1
	}
	return 0
}

func mobEquipmentPayload(ent *mobEntity) []byte {
	m := ent.mob
	slots := mobEquipmentNow(m)
	var used []int
	for slot, stack := range slots {
		if !stack.Empty() {
			used = append(used, slot)
		}
	}
	if len(used) == 0 {
		return nil
	}
	return equipmentEntriesPayload(m.ID, slots[:], used)
}

func tickMobCompasses(m *entity.Mob, probe *lodestoneProbe, dim string) {
	w := probe.w
	bottom, top := w.MinY(), w.MinY()+w.Height()
	if cleared, ok := rules.ClearLostLodestone(probe, m.MainHand, dim, bottom, top); ok {
		m.SetEquipment(protocol.EquipMainHand, cleared)
	}
	if cleared, ok := rules.ClearLostLodestone(probe, m.OffHand, dim, bottom, top); ok {
		m.SetEquipment(protocol.EquipOffHand, cleared)
	}
	for i := range m.Worn {
		if cleared, ok := rules.ClearLostLodestone(probe, m.Worn[i], dim, bottom, top); ok {
			m.SetEquipment(protocol.EquipFeet+i, cleared)
		}
	}
	if cleared, ok := rules.ClearLostLodestone(probe, m.Body, dim, bottom, top); ok {
		m.SetEquipment(protocol.EquipBody, cleared)
	}
	if cleared, ok := rules.ClearLostLodestone(probe, m.SaddleSlot(), dim, bottom, top); ok {
		m.SetEquipment(protocol.EquipSaddle, cleared)
	}
}

type mobEquipment [protocol.EquipSaddle + 1]protocol.ItemStack

func mobEquipmentNow(m *entity.Mob) mobEquipment {
	var slots mobEquipment
	slots[protocol.EquipMainHand], slots[protocol.EquipOffHand] = m.MainHand, m.OffHand
	copy(slots[protocol.EquipFeet:], m.Worn[:])
	slots[protocol.EquipBody], slots[protocol.EquipSaddle] = m.Body, m.SaddleSlot()
	return slots
}

func mobEquipmentSame(seen *mobEquipment, m *entity.Mob) bool {
	for i := range seen {
		live := m.EquipmentSlot(i)
		if seen[i].ItemID == 0 && live.ItemID == 0 && seen[i].Count == live.Count {
			continue // two bare empty slots; components only ride on an item
		}
		if !seen[i].Equal(live) {
			return false
		}
	}
	return true
}

func equipmentEntriesPayload(id int32, slots []protocol.ItemStack, used []int) []byte {
	var b protocol.Buffer
	b.PutVarInt(id)
	for i, slot := range used {
		if i < len(used)-1 {
			b.PutU8(uint8(slot) | 0x80)
		} else {
			b.PutU8(uint8(slot))
		}
		b.PutSlot(slots[slot])
	}
	return b.Bytes()
}

func (s *Server) setMobSlot(ent *mobEntity, wire int, stack protocol.ItemStack) {
	s.updateMobSlot(ent, wire, func(protocol.ItemStack) (protocol.ItemStack, bool) {
		return stack, true
	})
}

func (s *Server) updateMobSlot(ent *mobEntity, wire int, update func(protocol.ItemStack) (protocol.ItemStack, bool)) {
	s.mobsMu.Lock()
	stack, write := update(ent.mob.EquipmentSlot(wire))
	if !write {
		s.mobsMu.Unlock()
		return
	}
	before := mobEquipmentNow(ent.mob)
	ent.mob.SetEquipment(wire, stack)
	equipped := mobEquipmentNow(ent.mob)
	used := equipmentChanged(before[:], equipped[:])
	if len(used) == 0 {
		s.mobsMu.Unlock()
		return
	}
	payload := equipmentEntriesPayload(ent.mob.ID, equipped[:], used)
	var watchers []uuid.UUID
	for id, tracked := range ent.tracked.all() {
		for _, slot := range used {
			tracked.own.worn[slot] = equipped[slot]
		}
		tracked.own.wornGen = 0
		watchers = append(watchers, id)
	}
	s.mobsMu.Unlock()
	for _, id := range watchers {
		s.mu.RLock()
		c := s.clients[id]
		s.mu.RUnlock()
		if c == nil || c.theWorld() != ent.w {
			continue
		}
		c.send(protocol.IDPlayEntityEquipment, payload)
	}
}

func equipmentChanged(was, now []protocol.ItemStack) []int {
	if equipmentSame(was, now) {
		return nil
	}
	var used []int
	for slot := range now {
		if !now[slot].Equal(was[slot]) {
			used = append(used, slot)
		}
	}
	return used
}

func equipmentSame(a, b []protocol.ItemStack) bool {
	for i := range a {
		if a[i].ItemID == 0 && b[i].ItemID == 0 && a[i].Count == b[i].Count {
			continue // two bare empty slots; components only ride on an item
		}
		if !a[i].Equal(b[i]) {
			return false
		}
	}
	return true
}

func mobAttributesPayload(ent *mobEntity) []byte {
	m := ent.mob
	a := m.Attributes()
	if a == nil {
		a = m.BuildAttributes(savedAttributes(ent.saved))
	} else {
		m.SyncSpeedModifiers(a)
	}
	return attributesPayload(m.ID, a.Syncable())
}

func savedAttributes(saved nbt.Compound) nbt.List {
	if list, ok := nbt.Get[nbt.List](saved, "attributes"); ok {
		return list
	}
	return nbt.List{}
}

const lastHurtByMemory = 100

func (s *Server) herdOf(w *world.World) *mobHerd {
	return s.dimensionOfWorld(w).mobs
}

func (c *client) attackMob(target int32) {
	ent := c.srv.mobByEntityID(c.theWorld(), target)
	if ent == nil {
		return
	}
	minX, minY, minZ, maxX, maxY, maxZ := c.srv.mobAttackBox(ent, target)
	if !c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ) {
		return
	}
	held := c.attackWeapon()
	blow, ok := c.prepareAttack(held, mobEntityType(ent.mob.Type), true, func() *rules.LootEntity {
		return c.srv.mobAttackLoot(ent)
	})
	if !ok {
		return
	}
	pos := c.player.Position()
	attacker := entity.Player{
		X: pos.X, Y: pos.Y, Z: pos.Z,
		Yaw:      float64(pos.Yaw),
		Pitch:    float64(pos.Pitch),
		EntityID: c.player.EntityID,
		Huntable: true,
		Creative: c.player.GameMode() == protocol.GameModeCreative,
	}
	attacker = c.sized(attacker)

	c.srv.mobsMu.Lock()
	healthBefore := ent.mob.Health
	var pricks *rules.Killer
	if ent.mob.ThornsOut() {
		pricks = c.srv.mobKiller(ent)
	}
	extra := rules.AttackKnockback(rules.EnchantedKnockback(held, &blow.context, c.attackKnockbackBase()), blow.feedback.Knockback)
	oldVX, oldVY, oldVZ, oldImpulse := ent.mob.VX, ent.mob.VY, ent.mob.VZ, ent.mob.Impulse
	hurt, ink, laid, softened := landMobHurt(ent, blow.damage, attacker, extra, held, blow.context, nil, int(target-ent.mob.ID-1))
	kb := c.srv.holdMobKnockback(ent, c.player.UUID, oldVX, oldVY, oldVZ, oldImpulse)
	var thorns mobThorns
	if laid {
		thorns = mobRetaliations(ent, &blow.context, held)
	}
	mx, my, mz := ent.mob.X, ent.mob.Y, ent.mob.Z
	onGround := ent.mob.OnGround
	kind := ent.mob.Type
	_, lowY, _, _, highY, _ := ent.mob.BlastBox()
	dealt := healthBefore - ent.mob.Health
	resisted, absorbed := ent.mob.BlowResisted, ent.mob.BlowAbsorbed
	c.srv.mobsMu.Unlock()
	if kb != nil {
		vx, vy, vz := c.srv.applyMobKnockback(kb)
		if hurt != nil {
			hurt.vx, hurt.vy, hurt.vz = vx, vy, vz
		}
	}
	if pricks != nil {
		c.srv.guardianThorns(c, ent.mob.ID, mx, my, mz, pricks)
	}
	if !laid {
		c.attackSound(soundAttackNoDamage)
		return
	}
	c.awardDamageStat(registry.CustomStatDamageDealtResisted, resisted)
	c.awardDamageStat(registry.CustomStatDamageDealtAbsorbed, absorbed)
	c.noteHurtMob(ent.mob.ID)
	self := c.LootEntity
	c.hurtEntityAdvancements(advancement.Entity{Type: kind.Name(), Loot: c.srv.mobLoot(ent), Blow: &advancement.Blow{
		Dealt: blow.damage, Taken: dealt, Type: blow.context.DamageType, Attacker: self, Direct: self}})

	w := c.theWorld()
	if !softened {
		c.srv.broadcastMobHurt(w, hurt)
	} else {
		c.srv.sendInk(w, kind, ink)
	}
	if blow.feedback.Sweep {
		c.sweepHurt(w, held, blow.baseDamage, ent.mob.ID, minX, minY, minZ, maxX, maxY, maxZ, blow.strength)
	}
	c.landedBlowFeedback(blow.feedback, ent.mob.ID)
	if blow.smash {
		c.landSmash(w, blow.fall, smashVictim{id: ent.mob.ID, x: mx, y: my, z: mz, onGround: onGround,
			halfWidth: (maxX - minX) / 2, damage: blow.damage})
	}
	c.thornsFromMob(w, thorns, syncVelocityNow)
	c.resetSmashFall(blow.smash)
	c.awardWeaponHit(held)
	c.wearAttackWeapon(registry.StackDamagePerAttack(held))
	c.damageDealt(w, mx, (lowY+highY)/2, mz, dealt)
	c.exhaust(rules.AttackExhaustion)
	c.endSprintAfterKnockback(extra)
}

func mobHurtYaw(attacker entity.Player, m *entity.Mob) float32 {
	return float32(math.Atan2(-(attacker.X-m.X), attacker.Z-m.Z) * 180 / math.Pi)
}

func eggVariantOfItem(item registry.Item) string {
	switch item {
	case registry.ItemEgg:
		return "minecraft:temperate"
	case registry.ItemBrownEgg:
		return "minecraft:warm"
	case registry.ItemBlueEgg:
		return "minecraft:cold"
	}
	return ""
}

func (s *Server) spawnEgg(egg mobEgg) {
	for _, stack := range egg.stacks {
		it := s.newItemAtFeet(egg.w, stack, egg.x, egg.y, egg.z)
		s.registerFreshItem(it)
		s.askMobDrop(egg.hen, it)
	}
	s.broadcastVoiceID(egg.w, entity.TypeChicken, egg.silent, egg.x, egg.y, egg.z,
		registry.SoundEntityChickenEgg, 1.0, egg.pitch)
	s.gameEvent(egg.w, rules.GameEventEntityPlace, egg.x, egg.y, egg.z, rules.GameEventContext{Mob: egg.hen})
}

type turtleEgg struct {
	w       *world.World
	x, y, z int32
	eggs    int
}

func (s *Server) layTurtleEgg(egg turtleEgg) {
	state, ok := registry.WithInt(registry.BlockTurtleEgg.DefaultState(), registry.PropEggs, egg.eggs)
	if !ok {
		return
	}
	s.setBlockAndTell(egg.w, egg.x, egg.y, egg.z, state)
}

func (s *Server) scatterDrops(drops mobDrops) {
	for _, stack := range drops.stacks {
		it := s.newItemAtFeet(drops.w, stack, drops.x, drops.y, drops.z)
		s.registerFreshItem(it)
		s.askMobDrop(drops.by, it)
	}
	for _, stack := range drops.lasting {
		vx, vy, vz := entity.PopVelocity(s.popRng)
		it := s.newItemEntity(drops.w, stack, drops.x, drops.y, drops.z, vx, vy, vz, entity.BreakPickupDelay)
		it.item.Age = entity.ItemExtendedAge
		s.registerFreshItem(it)
	}
}

func (s *Server) spawnMobXp(drop mobXpDrop) {
	s.spawnOrbs(drop.w, drop.x, drop.y, drop.z, drop.amount)
}

func (c *client) handleInteract(r *protocol.Reader) error {
	c.useSwing = swingNone
	target := r.ReadVarInt()
	hand := r.ReadVarInt()
	ox, oy, oz := r.ReadLpVec3()
	sneaking := r.ReadBool() // the sneak key, which the boat the target is reads
	if err := r.Err(); err != nil {
		return c.decodeFailure("interact", err)
	}
	hand = wireHand(hand)
	defer c.swingForUse(hand)
	if !c.clientLoaded() {
		return nil
	}
	if c.player.Vitals().Dead {
		return nil
	}
	if c.targetOutsideBorder(target) {
		return nil
	}
	if !c.pluginInteractEntity(target, hand, float64(ox), float64(oy), float64(oz)) {
		return nil
	}
	if it := c.srv.boatByEntityID(c.theWorld(), target); it != nil {
		return c.useOnBoat(it, hand, sneaking)
	}
	if it := c.srv.minecartByEntityID(c.theWorld(), target); it != nil {
		return c.useOnMinecart(it, hand, sneaking)
	}
	if c.player.GameMode() == protocol.GameModeSpectator {
		return nil
	}
	if ent := c.srv.fixtureByEntityID(c.theWorld(), target, entity.FixtureCushion); ent != nil {
		return c.useOnCushion(ent, sneaking)
	}
	if c.srv.frameByEntityID(c.theWorld(), target) != nil {
		return c.useItemFrame(target, hand)
	}
	if knot := c.srv.knotByEntityID(c.theWorld(), target); knot != nil {
		return c.useKnot(knot, hand, sneaking)
	}
	if c.useInteraction(target, hand) {
		return nil
	}
	if handled, err := c.useOnArmorStand(target, hand, ox, oy, oz); handled {
		return err
	}
	if c.nameBody(target, hand) {
		return nil
	}
	return c.useOnMob(target, hand, sneaking)
}

func (c *client) nameBody(target int32, hand int32) bool {
	held := c.heldItem(hand)
	if registry.Item(held.ItemID) != registry.ItemNameTag || held.CustomName == nil {
		return false
	}
	if !c.nameArmorStand(target, held) && !c.nameMannequin(target, held) {
		return false
	}
	c.useSwing = swingPredicted
	if c.player.GameMode() != protocol.GameModeCreative {
		_ = c.consumeHeld(hand)
	}
	return true
}

func (c *client) useOnMob(target int32, hand int32, sneaking bool) error {
	ent := c.srv.mobByEntityID(c.theWorld(), target)
	if ent == nil {
		return nil
	}
	pos := c.player.Position()
	minX, minY, minZ, maxX, maxY, maxZ := c.srv.mobAttackBox(ent, target)
	if !rules.WithinEntityInteractionRange(c.entityRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		minX, minY, minZ, maxX, maxY, maxZ) {
		return nil
	}
	if c.spawnEggOnMob(ent, hand) {
		return nil
	}
	held := c.heldItem(hand)
	if consumed, err := c.mobInteract(ent, hand, held, sneaking); consumed || err != nil {
		return err
	}
	if c.equipOnInteract(ent, hand, held) {
		return nil
	}
	if ent.mob.Type == entity.TypeSheep {
		if _, ok := rules.DyeItemColour(held); ok {
			return c.dyeSheep(ent, hand)
		}
	}
	return nil
}

func (c *client) mobInteract(ent *mobEntity, hand int32, held protocol.ItemStack, sneaking bool) (consumed bool, err error) {
	c.useSwing = swingPredicted
	defer func() {
		if !consumed {
			c.useSwing = swingNone
		}
	}()
	item := registry.Item(held.ItemID)
	s := c.srv
	s.mobsMu.Lock()
	dead := ent.mob.Dead
	if entity.IsNautilus(ent.mob.Type) {
		ent.mob.Persistence = true
	}
	baby := ent.mob.IsBaby()
	armadilloScared := ent.mob.ArmadilloScared()
	filledCube := ent.mob.SulfurCubeFilled()
	primedCube := ent.mob.SulfurPrimed()
	leashedToPlayer := ent.mob.LeashHolderID == c.player.EntityID
	shearable := ent.mob.Shearable()
	leashable := entity.CanBeLeashed(ent.mob)
	s.mobsMu.Unlock()
	if dead {
		c.useSwing = swingNone
		return true, nil
	}
	tagUsed := item == registry.ItemNameTag && held.CustomName != nil
	switch {
	case ent.mob.Type == entity.TypeCreeper && registry.Item(held.ItemID).InTag(registry.ItemTagIDCreeperIgniters):
		return true, c.igniteCreeper(ent, held, hand)
	case sneaking && !tagUsed && !baby && leashable && c.tieLedOntoMob(ent, hand):
		return true, nil
	case item == registry.ItemShears && !tagUsed && c.shearLeashesOfMob(ent, hand):
		return true, nil
	case item == registry.ItemShears && !sneaking && c.shearEquipment(ent, hand, held):
		return true, nil
	case leashedToPlayer && !tagUsed:
		if handled, err := c.bindLeadToMob(ent, held, hand); handled {
			return true, err
		}
		return false, nil
	case item == registry.ItemLead && (ent.mob.Type != entity.TypeSulfurCube || filledCube) && ent.mob.Type != entity.TypeVillager && ent.mob.Type != entity.TypeWanderingTrader:
		if handled, err := c.bindLeadToMob(ent, held, hand); handled {
			return true, err
		}
		return false, nil
	case ent.mob.Type == entity.TypeSulfurCube && !baby && primedCube && !tagUsed:
		return false, nil
	case ent.mob.Type == entity.TypeSulfurCube && !baby && (item == registry.ItemFlintAndSteel || item == registry.ItemFireCharge):
		return c.igniteSulfurCube(ent, hand, held)
	case ent.mob.Type == entity.TypeDolphin && !held.Empty() && item.InTag(registry.ItemTagIDFishes):
		return true, c.feedDolphin(ent, hand)
	case ent.mob.Type == entity.TypeIronGolem && item == registry.ItemIronIngot:
		return c.repairIronGolem(ent, hand)
	case ent.mob.Type == entity.TypeArmadillo && !baby && item == registry.ItemBrush:
		return true, c.brushArmadillo(ent, hand, held)
	case ent.mob.Type == entity.TypeCopperGolem && held.Empty():
		return true, c.takeFromCopperGolem(ent)
	case ent.mob.Type == entity.TypeCopperGolem && ent.mob.CopperAccepts(item):
		return true, c.useOnCopperGolem(ent, hand, held)
	case ent.mob.Type == entity.TypeSheep && !shearable && item == registry.ItemShears:
		c.useSwing = swingNone
		return true, nil
	case shearable && item == registry.ItemShears:
		return true, c.shearMob(ent, hand)
	case ent.mob.Type == entity.TypeSulfurCube && !baby && item.InTag(registry.ItemTagIDSulfurCubeSwallowable):
		return c.feedSulfurCube(ent, hand, held)
	case ent.mob.Type == entity.TypeSulfurCube && !baby && item == registry.ItemBucket:
		return true, c.bucketMob(ent, hand)
	case ent.mob.Type != entity.TypeSulfurCube && entity.MobBucketItem(ent.mob.Type) != "" && item == registry.ItemWaterBucket:
		return true, c.bucketMob(ent, hand)
	case ent.mob.Type == entity.TypeGoat && !baby && item == registry.ItemBucket:
		return true, c.milkGoat(ent, hand)
	case (ent.mob.Type == entity.TypeCow || ent.mob.Type == entity.TypeMooshroom) && !baby && item == registry.ItemBucket:
		return true, c.milkCow(ent, hand)
	case ent.mob.Type == entity.TypeMooshroom && !baby && item == registry.ItemBowl:
		return true, c.stewFromMooshroom(ent, hand)
	case tagUsed:
		return true, c.nameMob(ent, hand)
	case armadilloScared:
		c.useSwing = swingNone
		return item == registry.ItemGoldenDandelion, nil
	case ent.mob.Type == entity.TypeZombieVillager && item == registry.ItemGoldenApple:
		return true, c.cureZombieVillager(ent, hand)
	case ent.mob.Type == entity.TypePiglin && item == registry.ItemGoldIngot:
		return c.offerGoldToPiglin(ent, hand, held)
	case item == registry.ItemGoldenDandelion && ent.mob.CanLockAge():
		return true, c.lockAge(ent, hand)
	case ent.mob.Type == entity.TypeVillager || ent.mob.Type == entity.TypeWanderingTrader:
		return c.useOnVillager(ent, hand)
	case entity.IsEquine(ent.mob.Type):
		return c.useOnHorse(ent, hand, held, sneaking)
	case entity.IsNautilus(ent.mob.Type):
		return c.useOnNautilus(ent, hand, held, sneaking)
	case ent.mob.IsStrider() || ent.mob.Type == entity.TypePig:
		return c.useOnStrider(ent, hand, held, sneaking)
	case ent.mob.Type == entity.TypeWolf:
		return c.useOnWolf(ent, hand, held, sneaking)
	case ent.mob.Type == entity.TypeCat:
		return c.useOnCat(ent, hand, held)
	case ent.mob.Type == entity.TypeOcelot:
		return c.useOnOcelot(ent, hand, held)
	case ent.mob.Type == entity.TypeParrot:
		return c.useOnParrot(ent, hand, held)
	case ent.mob.Type == entity.TypeAllay:
		return c.useOnAllay(ent, hand, held)
	case ent.mob.Type == entity.TypeHappyGhast:
		return c.useOnHappyGhast(ent, hand, held, sneaking)
	case ent.mob.Type == entity.TypeMooshroom && !baby && !ent.mob.FedBy(held):
		return c.flowerToMooshroom(ent, hand, item)
	case ent.mob.Type == entity.TypeBee && beeFlowerEffect(held):
		return true, c.feedBeeFlower(ent, hand, held)
	case ent.mob.Type == entity.TypePanda && c.srv.pandaScared(ent):
		return false, nil
	case ent.mob.Type == entity.TypePanda && c.srv.pandaStandUp(ent):
		c.useSwing = swingServer
		return true, nil
	case ent.mob.FedBy(held):
		return c.feedMob(ent, hand)
	}
	return false, nil
}

func (c *client) igniteCreeper(ent *mobEntity, held protocol.ItemStack, hand int32) error {
	s := c.srv
	s.mobsMu.Lock()
	if ent.mob.Dead {
		s.mobsMu.Unlock()
		return nil
	}
	x, y, z := ent.mob.X, ent.mob.Y, ent.mob.Z
	ent.mob.Ignite()
	pitch := ent.mob.Rand.Float32()*0.4 + 0.8
	s.mobsMu.Unlock()

	sound := registry.SoundItemFlintandsteelUse
	if registry.Item(held.ItemID) == registry.ItemFireCharge {
		sound = registry.SoundItemFirechargeUse
	}
	s.broadcastSoundIDExcept(ent.w, c,
		sound, mobSoundCategory(ent.mob.Type), x, y, z, 1.0, pitch)

	if c.player.GameMode() == protocol.GameModeCreative {
		return nil
	}
	if registry.StackMaxDamage(held) > 0 {
		c.wearHeld(hand, 1)
		return nil
	}
	return c.consumeHeld(hand)
}

func (c *client) shearMob(ent *mobEntity, hand int32) error {
	s := c.srv
	take, done := s.shearOffAsking(ent, c.heldItem(hand), c.pluginShear(ent))
	if !done {
		return nil
	}
	c.useSwing = swingPredicted
	if ent.mob.Type == entity.TypeSheep {
		c.useSwing = swingServer
	}
	s.tellShear(ent.w, take, protocol.SoundCategoryPlayer)
	s.gameEvent(ent.w, rules.GameEventShear, take.x, take.y, take.z, c.gameEventContext(0))
	if ent.mob.Type == entity.TypeSulfurCube && len(take.drops) > 0 {
		s.mobsMu.Lock()
		after := s.bodyInteraction(ent)
		s.mobsMu.Unlock()
		c.shearedEquipmentAdvancements(after, take.drops[0])
	}
	if ent.mob.Type == entity.TypeMooshroom {
		s.convertShearedMooshroom(ent)
	}
	c.wearHeld(hand, 1)
	return nil
}

func (c *client) dyeSheep(ent *mobEntity, hand int32) error {
	s := c.srv
	colour, _ := rules.DyeItemColour(c.heldItem(hand))
	colour, ok := c.sheepDyeAllowed(ent, colour)
	if !ok {
		return nil
	}
	s.mobsMu.Lock()
	m := ent.mob
	recoloured := m.Dye(colour)
	x, y, z := m.X, m.Y, m.Z
	var metadata []byte
	if recoloured {
		metadata = sheepColourTell(ent)
	}
	s.mobsMu.Unlock()
	if !recoloured {
		return nil
	}
	c.useSwing = swingPredicted
	s.broadcastEntitySoundID(ent.w, c, m.ID, registry.SoundItemDyeUse, protocol.SoundCategoryPlayer, x, y, z, 1.0, 1.0)
	s.broadcastWorld(ent.w, protocol.IDPlayEntityMetadata, metadata)
	if c.player.GameMode() == protocol.GameModeCreative {
		return nil
	}
	return c.consumeHeld(hand)
}

func (s *Server) convertShearedMooshroom(ent *mobEntity) {
	if !s.transformAllowed(ent, entity.TypeCow, plugin.TransformSheared) {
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
	x, y, z := ent.mob.X, ent.mob.Y, ent.mob.Z
	holder := ent.mob.LeashHolderID
	s.mobsMu.Unlock()
	team, _ := s.scoreboard.PlayerTeam(ent.uuid.String())
	s.scoreboard.EntityRemoved(ent.uuid.String())

	s.broadcastWorld(ent.w, protocol.IDPlayRemoveEntities,
		removeEntitiesPayload([]int32{ent.mob.ID}))
	id := s.nextEntity()
	m := entity.NewMob(entity.TypeCow, id, x, y, z, s.entitySeed(id))
	cow := convertedEntity(ent, m, ent.w, conversionParams{})
	m.LeashHolderID = holder
	cow.convertTeam = team
	s.addRiddenConversion(ent, cow)
}

type shearTake struct {
	drops     []protocol.ItemStack
	sound     registry.Sound
	x, y, z   float64
	dropY     float64
	entityID  int32
	metadata  []byte
	mooshroom bool
	sheep     bool
	copper    bool
}

func (s *Server) shearOff(ent *mobEntity, tool protocol.ItemStack) (take shearTake, done bool) {
	return s.shearOffAsking(ent, tool, nil)
}

func (s *Server) shearOffAsking(ent *mobEntity, tool protocol.ItemStack, ask func(drops []protocol.ItemStack) ([]protocol.ItemStack, bool)) (take shearTake, done bool) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	m := ent.mob
	if !m.Shearable() {
		return shearTake{}, false
	}
	if m.Type == entity.TypeCopperGolem {
		return shearTake{
			drops: []protocol.ItemStack{m.CopperShear()},
			x:     m.X, y: m.Y, z: m.Z,
			entityID: m.ID,
			sound:    registry.SoundEntityCopperGolemShear,
			dropY:    m.Y + 1.5,
			copper:   true,
		}, true
	}
	take = shearTake{
		drops: m.RollShear(tool, s.lootLevelAt(ent.w, m.X, m.Y, m.Z)),
		x:     m.X, y: m.Y, z: m.Z,
		entityID: m.ID,
		sound:    registry.SoundEntitySheepShear,
		dropY:    m.Y + 0.5,
	}
	if m.Type == entity.TypeSulfurCube {
		take.sound = registry.SoundEntitySulfurCubeEject
		take.dropY = m.Y + m.BbHeight()
	}
	if ask != nil {
		s.mobsMu.Unlock()
		drops, ok := ask(take.drops)
		s.mobsMu.Lock()
		if !ok || !m.Shearable() {
			return shearTake{}, false
		}
		take.drops = drops
	}
	if m.Type != entity.TypeSulfurCube {
		m.SetMetadataSheared(true)
	}
	if m.Type == entity.TypeBogged {
		take.dropY, take.sound = m.Y+m.BbHeight(), registry.SoundEntityBoggedShear
	}
	if m.Type == entity.TypeSnowGolem {
		take.dropY, take.sound = m.Y+1.7, registry.SoundEntitySnowGolemShear
	}
	if m.Type == entity.TypeMooshroom {
		take.dropY, take.sound = m.Y+m.BbHeight(), registry.SoundEntityMooshroomShear
		take.mooshroom = true
	}
	if m.Type == entity.TypeSheep {
		take.dropY, take.sheep = m.Y+1.0, true
		take.metadata = sheepColourTell(ent)
	}
	return take, true
}

func (s *Server) tellShear(w *world.World, take shearTake, category int32) {
	s.broadcastEntitySoundID(w, nil, take.entityID, take.sound, category, take.x, take.y, take.z, 1.0, 1.0)
	r := s.popRng
	switch {
	case take.copper:
		for _, stack := range take.drops {
			s.spawnItem(w, stack, take.x, take.dropY, take.z,
				(r.Float64()-0.5)*0.2, 0.2, (r.Float64()-0.5)*0.2, entity.BreakPickupDelay)
		}
	case take.mooshroom:
		s.sendParticles(w, protocol.ParticleExplosion,
			take.x, (take.y+take.dropY)/2, take.z, 0, 0, 0, 0, 1)
		for _, stack := range take.drops {
			s.spawnItem(w, stack, take.x, take.dropY, take.z,
				(r.Float64()-0.5)*0.2, 0.2, (r.Float64()-0.5)*0.2, 0)
		}
	case take.sheep:
		for _, stack := range take.drops {
			vx, vy, vz := entity.PopVelocity(r)
			s.spawnItem(w, stack, take.x, take.dropY, take.z,
				vx+(r.Float64()-r.Float64())*0.1,
				vy+r.Float64()*0.05,
				vz+(r.Float64()-r.Float64())*0.1,
				entity.BreakPickupDelay)
		}
	default:
		for _, stack := range take.drops {
			vx, vy, vz := entity.PopVelocity(r)
			s.spawnItem(w, stack, take.x, take.dropY, take.z, vx, vy, vz, entity.BreakPickupDelay)
		}
	}
	if take.metadata != nil {
		s.broadcastWorld(w, protocol.IDPlayEntityMetadata, take.metadata)
	}
}

func (s *Server) mobsIn(w *world.World, minX, minY, minZ, maxX, maxY, maxZ float64) []*mobEntity {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	var in []*mobEntity
	for m, ent := range s.herdOf(w).book {
		hw := m.BbWidth() / 2
		if m.X-hw < maxX && m.X+hw > minX &&
			m.Z-hw < maxZ && m.Z+hw > minZ &&
			m.Y < maxY && m.Y+m.BbHeight() > minY {
			in = append(in, ent)
		}
	}
	return in
}

func (c *client) milkCow(ent *mobEntity, hand int32) error {
	return c.milkAnimal(ent, hand, registry.SoundEntityCowMilk)
}

func (c *client) milkAnimal(ent *mobEntity, hand int32, sound registry.Sound) error {
	c.srv.mobsMu.Lock()
	baby := ent.mob.IsBaby()
	x, y, z := ent.mob.X, ent.mob.Y, ent.mob.Z
	c.srv.mobsMu.Unlock()
	if baby {
		return nil
	}
	pos := c.player.Position()
	c.srv.broadcastSoundIDExcept(ent.w, c, sound, protocol.SoundCategoryPlayer, pos.X, pos.Y, pos.Z, 1.0, 1.0)
	c.filledResult(hand, protocol.ItemStack{ItemID: int32(registry.ItemMilkBucket), Count: 1}, true)
	c.srv.gameEvent(ent.w, rules.GameEventEntityInteract, x, y, z, c.gameEventContext(0))
	return nil
}

func (c *client) flowerToMooshroom(ent *mobEntity, hand int32, item registry.Item) (bool, error) {
	s := c.srv
	s.mobsMu.Lock()
	m := ent.mob
	handled, consumed := m.FeedMooshroomFlower(item)
	x, y, z, silent := m.X, m.Y, m.Z, m.Silent
	particle, count := int32(protocol.ParticleSmoke), 2
	var data protocol.Buffer
	if consumed {
		particle = protocol.ParticleEffect
		count = 4
		data.PutI32(-1)
		data.PutF32(1)
	}
	py := y + m.BbHeight()/2
	s.mobsMu.Unlock()
	if !handled {
		return false, nil
	}
	if consumed {
		if err := c.consumeHeldOutsideCreative(hand); err != nil {
			return true, err
		}
	}
	var pkt protocol.Buffer
	putParticle(&pkt, particle, data.Bytes(), false, false, x, py, z, 0.5, 0, 0.5, 0, 0.2, 0, int32(count), particleRandomAlternativeWithSpeed)
	s.sendParticlePayload(ent.w, pkt.Bytes(), x, py, z)
	if consumed && !silent {
		s.broadcastSoundID(ent.w, registry.SoundEntityMooshroomEat, protocol.SoundCategoryNeutral, x, y, z, 2, 1)
	}
	return true, nil
}

func beeFlowerEffect(held protocol.ItemStack) bool {
	_, ok := registry.Item(held.ItemID).BeeInteractionEffect()
	return ok && registry.Item(held.ItemID).InTag(registry.ItemTagIDBeeFood)
}

func (c *client) feedBeeFlower(ent *mobEntity, hand int32, held protocol.ItemStack) error {
	s := c.srv
	be, _ := registry.Item(held.ItemID).BeeInteractionEffect()
	if err := c.consumeHeldOutsideCreative(hand); err != nil {
		return err
	}
	s.mobsMu.Lock()
	ch, added := ent.mob.AddEffect(effect.New(be.Effect, be.Duration, 0, false, true, true))
	var tell splashMobTell
	var ok bool
	if added {
		tell, ok = mobEffectTell(s.dimensionOfWorld(ent.w), ent.mob, []effect.Change{ch})
	}
	s.mobsMu.Unlock()
	if ok {
		s.tellSplashMob(ent.w, tell)
	}
	return nil
}

func (c *client) stewFromMooshroom(ent *mobEntity, hand int32) error {
	c.srv.mobsMu.Lock()
	baby, silent := ent.mob.IsBaby(), ent.mob.Silent
	x, y, z := ent.mob.X, ent.mob.Y, ent.mob.Z
	effects := ent.mob.StewEffects
	if !baby {
		ent.mob.StewEffects = nil
	}
	c.srv.mobsMu.Unlock()
	if baby {
		return nil
	}
	stack := protocol.ItemStack{ItemID: int32(registry.ItemMushroomStew), Count: 1}
	sound := registry.SoundEntityMooshroomMilk
	if effects != nil {
		stack.ItemID = int32(registry.ItemSuspiciousStew)
		stack.SetSuspiciousStewEffects(effects)
		sound = registry.SoundEntityMooshroomSuspiciousMilk
	}
	c.filledResult(hand, stack, false)
	if !silent {
		c.srv.broadcastSoundID(ent.w,
			sound, protocol.SoundCategoryNeutral,
			x, y, z, 1.0, 1.0)
	}
	c.srv.gameEvent(ent.w, rules.GameEventEntityInteract, x, y, z, c.gameEventContext(0))
	return nil
}

func (c *client) feedMob(ent *mobEntity, hand int32) (bool, error) {
	s := c.srv
	held := c.heldItem(hand)
	s.mobsMu.Lock()
	m := ent.mob
	if !m.Alive() {
		s.mobsMu.Unlock()
		return false, nil
	}
	loved, grew := m.Feed()
	after := s.bodyInteraction(ent)
	x, y, z := m.X, m.Y, m.Z
	kind := m.Type
	ticks := m.InLove
	s.mobsMu.Unlock()
	if loved {
		if kept := c.loveAllowed(ent, ticks); kept != ticks {
			s.mobsMu.Lock()
			m.InLove = kept
			s.mobsMu.Unlock()
			loved = kept > 0
			grew = grew || !loved // the food is spent either way
		}
	}

	if !loved && !grew {
		if kind == entity.TypePanda {
			return c.pandaSnack(ent, hand)
		}
		return false, nil
	}
	if entity.IsNautilus(kind) {
		if err := c.consumeNautilusFood(hand, c.heldItem(hand)); err != nil {
			return true, err
		}
	} else if kind == entity.TypeAxolotl {
		c.filledResult(hand, protocol.ItemStack{ItemID: int32(registry.ItemWaterBucket), Count: 1}, true)
	} else if c.player.GameMode() != protocol.GameModeCreative {
		if err := c.consumeHeld(hand); err != nil {
			return true, err
		}
	}

	remaining := c.heldItem(hand)
	s.mobsMu.Lock()
	sounds := m.FeedSounds(remaining)
	s.mobsMu.Unlock()

	if loved {
		s.mobsMu.Lock()
		ent.mob.SetLoveCause(c.player.UUID)
		s.mobsMu.Unlock()
		s.broadcastWorld(ent.w, protocol.IDPlayEntityEvent,
			entityEventPayload(m.ID, protocol.EntityStatusLoveHearts))
	}
	for _, sound := range sounds {
		s.broadcastSoundID(ent.w,
			sound.Event, mobSoundCategory(kind), x, y, z, sound.Volume, sound.Pitch)
	}
	c.interactedWithEntityAdvancements(after, held)
	if !loved {
		c.useSwing = swingPredicted
		return true, nil
	}
	c.useSwing = swingServer
	return true, nil
}

func (s *Server) spawnTime() time.Time {
	if s.spawnNow != nil {
		return s.spawnNow()
	}
	return time.Now()
}

func nameIsJohnny(name nbt.Tag) bool {
	return name != nil && protocol.PlainTextOf(name) == "Johnny"
}

func (s *Server) nextMobEntity(kind entity.MobType) int32 {
	if kind == entity.TypeEnderDragon {
		return s.nextEntityID.Add(9) - 8
	}
	return s.nextEntity()
}

func (s *Server) mobAttackBox(ent *mobEntity, target int32) (float64, float64, float64, float64, float64, float64) {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	if ent.mob.Type == entity.TypeEnderDragon && target > ent.mob.ID && target <= ent.mob.ID+8 {
		b := ent.mob.DragonPartBox(int(target - ent.mob.ID - 1))
		return b.MinX, b.MinY, b.MinZ, b.MaxX, b.MaxY, b.MaxZ
	}
	return ent.mob.BlastBox()
}

func (s *Server) hatchTadpole(dim *dimension, h world.TadpoleHatch) {
	s.spawnMobArriving(dim, entity.TypeTadpole, h.X, h.Y, h.Z, 0, nil, false, "", false, func(ent *mobEntity) {
		ent.mob.Persistence = true
		ent.mob.Yaw, ent.mob.HeadYaw = h.Yaw, h.Yaw
	})
}

func (c *client) shearEquipment(ent *mobEntity, hand int32, shears protocol.ItemStack) bool {
	s := c.srv
	s.mobsMu.Lock()
	after := s.bodyInteraction(ent)
	taken, ok := ent.mob.ShearEquipment(c.player.UUID, c.player.Vitals().GameMode == protocol.GameModeCreative)
	x, y, z, silent := ent.mob.X, ent.mob.Y, ent.mob.Z, ent.mob.Silent
	s.mobsMu.Unlock()
	if !ok {
		return false
	}
	c.wearHeld(hand, 1)
	offset := taken.DropOffset
	s.spawnItemAtFeet(ent.w, taken.Stack, x+offset[0], y+offset[1], z+offset[2])
	if !silent {
		s.broadcastSoundHolder(ent.w, taken.Sound, protocol.SoundCategoryNeutral, x, y, z, 1, 1)
	}
	s.gameEvent(ent.w, rules.GameEventShear, x, y, z, c.gameEventContext(0))
	c.shearedEquipmentAdvancements(after, taken.Stack)
	c.interactedWithEntityAdvancements(after, shears)
	return true
}

// Call without mobsMu.
func (s *Server) mobAttackLoot(ent *mobEntity) *rules.LootEntity {
	s.mobsMu.Lock()
	defer s.mobsMu.Unlock()
	return s.mobLootLocked(ent)
}

func (s *Server) mobLootLocked(ent *mobEntity) *rules.LootEntity {
	e := mobLootEntity(ent.mob)
	m := ent.mob
	e.Place = &rules.LootPlace{X: m.X, Y: m.Y, Z: m.Z, OnGround: m.OnGround,
		OnPos: [3]int32{rules.BlockOf(m.X), int32(math.Floor(m.Y - 1e-5)), rules.BlockOf(m.Z)}}
	book := s.herdOf(ent.w).book
	e.NBT = func() nbt.Compound { return mobTagAs(ent, book, "", lootEntityTag).Entries() }
	return &e
}

func victimLoot(v *client) func() *rules.LootEntity {
	return func() *rules.LootEntity {
		e := v.LootEntity()
		return &e
	}
}
