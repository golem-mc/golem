package server

import (
	"cmp"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"log/slog"
	"math"
	"math/rand"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type minecartEntity struct {
	cart *entity.Minecart
	w    *world.World
	uuid uuid.UUID
	// minecartsMu guards order.
	order uint64

	bodyTrack[minecartMeta]
	bodySeat

	portal rules.EntityPortal

	// minecartsMu guards scoresSettled.
	scoresSettled bool

	passengers []*client
	mobs       []*mobEntity
	// Keep a crossing's empty twin alive until its riders board.
	boarding    bool
	tags        nbt.StringSet
	custom      customName
	look        entityLook
	spawnReason uint8 // plugin.SpawnReason+1; 0 means SpawnDefault

	kind  registry.EntityType
	cargo vehicleCargo

	enabled bool

	tnt entity.TNTCart
	rng *rand.Rand

	command *entity.CommandCart

	spawner *world.BlockEntity

	displayState  int32
	displayOffset int32

	carriedPassengers []nbt.Tag
}

var minecartTracker = trackedKind[*minecartEntity, minecartMeta]{
	admitsType:       func(typ string) bool { _, ok := entity.MinecartKindOf(typ); return ok },
	invalidatePiston: func(dim *dimension) { dim.pistons.minecarts.built = false },
	pistonBit:        pistonMinecarts,

	rangeChunks: registry.EntityTypeMinecart.Size().TrackingRange,
	passengerRange: func(it *minecartEntity) int {
		if len(it.passengers) > 0 {
			return registry.EntityTypePlayer.Size().TrackingRange
		}
		return 0
	},
	interval: registry.EntityTypeMinecart.Size().UpdateInterval,
	lock:     func(s *Server) *sync.Mutex { return &s.minecartsMu },
	listed:   func(s *Server, it *minecartEntity) { s.cartOrder++; it.order = s.cartOrder },
	list:     func(s *Server) *[]*minecartEntity { return &s.minecarts },
	chunks:   func(s *Server) *entity.ChunkIndex[*minecartEntity] { return &s.minecartChunks },
	filing:   func(it *minecartEntity) *entity.Filing { return &it.cart.Filing },
	uuid:     func(it *minecartEntity) uuid.UUID { return it.uuid },
	track:    func(it *minecartEntity) *bodyTrack[minecartMeta] { return &it.bodyTrack },
	world:    func(it *minecartEntity) *world.World { return it.w },
	id:       func(it *minecartEntity) int32 { return it.cart.ID },
	dead:     func(it *minecartEntity) bool { return it.cart.Dead },
	crossed: func(_ *Server, it *minecartEntity, at player.Position) {
		it.cart.VX, it.cart.VY, it.cart.VZ = 0, 0, 0
		it.cart.Yaw = at.Yaw
	},
	box: func(it *minecartEntity) [6]float64 { return corners(it.cart.BlastBox()) },
	portalDimensions: func(*minecartEntity) (float64, float64) {
		return 2 * entity.MinecartHalfWidth, entity.MinecartHeight
	},
	portalCentered: true,
	pose: func(it *minecartEntity) bodyPose {
		m := it.cart
		return bodyPose{x: m.X, y: m.Y, z: m.Z, yaw: m.Yaw, onGround: m.OnGround}
	},
	pairing: minecartPairing,
	seat:    (*minecartEntity).riderSeat,
	own:     minecartMetaOf,
}

func (s *Server) newMinecart(w *world.World, kind string, identity uuid.UUID, x, y, z float64) *minecartEntity {
	typ, _ := registry.EntityTypeByName(kind)
	info, _ := entity.MinecartKindForType(typ)
	id := s.nextEntity()
	it := &minecartEntity{
		cart:          entity.NewMinecart(id, x, y, z),
		tnt:           entity.NewTNTCart(),
		uuid:          identity,
		w:             w,
		kind:          typ,
		enabled:       true,
		cargo:         newVehicleCargo(info.Slots),
		displayOffset: info.DisplayOffset,
	}
	if kind == entity.MinecartTNT {
		it.rng = s.newCartRng(id)
	}
	if kind == entity.MinecartFurnace {
		it.cart.Furnace = &entity.FurnaceCart{}
	}
	if kind == entity.MinecartCommand {
		it.command = entity.NewCommandCart()
	}
	if kind == entity.MinecartSpawner {
		it.spawner = world.NewSpawnerState()
	}
	return it
}

func (s *Server) spawnMinecart(w *world.World, kind string, x, y, z float64) *minecartEntity {
	it, _ := s.spawnMinecartFromItem(w, kind, x, y, z, protocol.ItemStack{}, plugin.SpawnDefault)
	return it
}

func (s *Server) spawnMinecartFromItem(w *world.World, kind string, x, y, z float64, stack protocol.ItemStack, reason plugin.SpawnReason) (*minecartEntity, bool) {
	it := s.newMinecart(w, kind, uuid.New(), x, y, z)
	if stack.CustomName != nil || len(stack.Raw) != 0 {
		if tag := itemEntityTag(minecartTag(it).Entries(), stack, it.entityTypeID()); tag != nil {
			applyMinecartTag(it, tag)
		}
	}
	it.spawnReason = spawnReasonCode(reason)
	s.registerMinecart(it)
	return it, s.bodySpawned(it.uuid, reason)
}

func (s *Server) summonMinecart(w *world.World, reason plugin.SpawnReason, kind string, x, y, z float64, tag nbt.Compound) (int32, uuid.UUID, error) {
	compound := summonTag(tag, kind, x, y, z)
	it, err := summonLoaded(s, w, x, z, compound, minecartOfTag, func(it *minecartEntity) uuid.UUID { return it.uuid })
	if err != nil {
		return 0, uuid.Nil, err
	}
	it.cart.SetPos(x, y, z)
	it.spawnReason = spawnReasonCode(reason)
	if err := s.registerSummonedVehicle(w, compound, vehicleSeat{cart: it}, reason); err != nil {
		return 0, uuid.Nil, err
	}
	return it.cart.ID, it.uuid, nil
}

func (s *Server) registerMinecart(it *minecartEntity) {
	minecartTracker.register(s, it)
	s.minecartsMu.Lock()
	if s.cartCols != nil {
		s.cartCols.add(it)
		if len(s.cartCols.cols) > 0 {
			s.cartColsEmptyWorld.Store(nil)
		}
	}
	s.minecartsMu.Unlock()
}

func minecartPairing(it *minecartEntity) []outbound {
	packets := pairing(outbound{id: protocol.IDPlaySpawnEntity, data: minecartSpawnPayload(it)},
		outbound{id: protocol.IDPlayEntityMetadata, data: minecartSpawnMetadataPayload(it)})
	if ids := it.passengerIDs(); len(ids) > 0 {
		packets = append(packets, outbound{id: protocol.IDPlaySetPassengers, data: setPassengersPayload(it.cart.ID, ids)})
	}
	return bundle(it.mountPairing(packets))
}

func (it *minecartEntity) passengerIDs() []int32 {
	ids := make([]int32, 0, len(it.passengers)+len(it.mobs))
	return it.appendPassengerIDs(ids)
}

func (it *minecartEntity) appendPassengerIDs(ids []int32) []int32 {
	for _, p := range it.passengers {
		ids = append(ids, p.player.EntityID)
	}
	for _, ent := range it.mobs {
		ids = append(ids, ent.mob.ID)
	}
	return ids
}

func minecartSpawnPayload(it *minecartEntity) []byte {
	m := it.cart
	return spawnEntityPayload(spawnEntity{
		id: m.ID, uuid: it.uuid, typ: it.entityTypeID(),
		x: m.X, y: m.Y, z: m.Z,
		vx: m.VX, vy: m.VY, vz: m.VZ,
		yaw: encodeAngle(m.Yaw),
	})
}

func (it *minecartEntity) entityTypeID() int32 {
	return int32(it.kind)
}

func (it *minecartEntity) kindInfo() entity.MinecartKind {
	info, _ := entity.MinecartKindForType(it.kind)
	return info
}

func (it *minecartEntity) windowKind() windowKind {
	if it.kind == registry.EntityTypeHopperMinecart {
		return windowHopper
	}
	return windowChest
}

func (it *minecartEntity) slowdown() float64 {
	if it.cargo.slots == nil {
		return 0
	}
	return entity.ContainerSlowdown(it.cargo.slots, it.cargo.lootTable != "")
}

func (s *Server) tickMinecarts() {
	s.mu.RLock()
	clients := s.clientsLocked()
	s.mu.RUnlock()

	gate := s.newEntityGateOf(clients)
	pushes := s.minecartPushInputs(clients, gate)
	var held []*minecartEntity
	defer func() { minecartTracker.dormantPass(s, held) }()
	s.lockTick(&s.minecartsMu)
	if len(s.minecarts) == 0 {
		s.unlockTick(&s.minecartsMu)
		return
	}

	runs := s.tickRate.Running()
	type seat struct {
		c          *client
		it         *minecartEntity
		x, y, z    float64
		dismount   bool
		dx, dz     int32
		cx, cy, cz float64
	}
	var (
		removals     = make(map[*world.World][]int32)
		splashes     []projectileSplash
		movements    vehicleMovements
		bounces      []bodyBounce
		burns        []burnSpot
		fizzles      []burnSpot
		cauldrons    []cellSpot
		snows        []cellSpot
		slides       []honeySlide
		breaks       []minecartBreak
		seats        []seat
		news         []seatNews
		suckers      []*minecartEntity
		tntFx        tntCartEffects
		falls        []cartFall
		bodyLandings []bodyLanding
		groundSteps  []groundStep
		spawners     []*minecartEntity
		gates        []gatewayTouch
		travels      []portalTravel[*minecartEntity]
		flakes       []snowflakeSpot
		mobSeats     []minecartMobSeat
		pickups      []minecartPickup

		commandRuns []*minecartEntity
	)
	eject := func(it *minecartEntity) {
		if len(it.passengers) == 0 && len(it.mobs) == 0 {
			return
		}
		news = append(news, seatNews{w: it.w, vehicle: it.cart.ID, ids: nil})
		sdx, sdz := it.cart.MotionDir()
		for _, c := range it.passengers {
			news[len(news)-1].event(rules.GameEventEntityDismount, it.cart.X, it.cart.Y, it.cart.Z, c.gameEventContext(0))
			c.minecart.Store(nil)
			seats = append(seats, seat{c: c, dismount: true,
				cx: it.cart.X, cy: it.cart.Y, cz: it.cart.Z, dx: sdx, dz: sdz})
		}
		it.passengers = nil
		hullRidersChanged()
		for _, ent := range it.mobs {
			news[len(news)-1].event(rules.GameEventEntityDismount, it.cart.X, it.cart.Y, it.cart.Z, rules.GameEventContext{Mob: ent.uuid})
			mobSeats = append(mobSeats, minecartMobSeat{ent: ent, it: it, w: it.w,
				x: it.cart.X, y: it.cart.Y, z: it.cart.Z, dismount: true, dx: sdx, dz: sdz})
		}
		it.mobs = nil
	}
	served := func(it *minecartEntity) {
		removals[it.w] = append(removals[it.w], it.cart.ID)
		if !it.scoresSettled {
			s.entityDestroyed(it.uuid)
		}
		breaks = append(breaks, s.minecartBreakOf(it))
		eject(it)
	}
	alive := s.minecarts[:0]
	for _, it := range s.minecarts {
		if it.cart.Dead {
			minecartTracker.unfile(it)
			served(it)
			continue
		}
		if pos := (world.ChunkPos{X: world.ChunkOf(it.cart.X), Z: world.ChunkOf(it.cart.Z)}); !it.w.ChunkLoaded(pos) || !gate.ticks(it.w, it.cart.X, it.cart.Z) {
			held = append(held, it)
			alive = append(alive, it)
			continue
		}
		ridden := len(it.passengers) > 0
		if !runs && !ridden {
			alive = append(alive, it)
			continue
		}
		state := it.w.BlockAt(rules.BlockOf(it.cart.X), rules.BlockOf(it.cart.Y), rules.BlockOf(it.cart.Z))
		s.notePortalTouch(nil, it.uuid, it.w, it.cart.X, it.cart.Y, it.cart.Z, state)
		if kind, due := it.portal.Step(state, rules.PortalTransitionTime, vehiclePortalCooldownTicks); due && !ridden {
			minecartTracker.unfile(it)
			travels = append(travels, portalTravel[*minecartEntity]{it: it, kind: kind})
			continue
		}
		from := entity.NewAABB(it.cart.Box())
		it.cart.Slowdown = it.slowdown()
		it.cart.ShakesOnActivator = it.kind == registry.EntityTypeMinecart
		if it.command != nil {
			it.command.Age++
		}
		pushes.pushedByBodies(it)
		it.cart.IntentX, it.cart.IntentZ = 0, 0
		if ridden {
			it.cart.IntentX, it.cart.IntentZ = it.passengers[0].moveIntent()
		}
		if it.kind == registry.EntityTypeTntMinecart {
			it.cart.StepWithHurt(pushes.bodyWorld(it), ridden || len(it.mobs) > 0, func(amount float64, damageType registry.DamageType, creative bool) bool {
				return s.tntCartHurt(it, amount, creative, entity.TNTCartHit{DamageType: damageType,
					Ignites: damageIgnitesTNTCart(damageType)}, &tntFx)
			})
		} else {
			it.cart.Step(pushes.bodyWorld(it), ridden || len(it.mobs) > 0)
		}
		it.look.pitch = 0 // vanilla: OldMinecartBehavior.tick
		if it.cart.OnGround && !it.cart.Dead {
			if st, ok := groundStepOf(it.w, it.cart.X, it.cart.Y, it.cart.Z, entity.MinecartHalfWidth, true); ok {
				groundSteps = append(groundSteps, st)
			}
		}
		movements.add(it.w, it.uuid, it.cart.Movement)
		if it.cart.TakeBounceEffect() {
			bounces = append(bounces, bodyBounce{w: it.w, source: it.uuid, x: it.cart.X, y: it.cart.Y, z: it.cart.Z, halfWidth: entity.MinecartHalfWidth})
		}
		for range it.cart.LavaHurts {
			burns = append(burns, burnSpot{it.w, it.cart.X, it.cart.Y, it.cart.Z})
		}
		slides = appendSlides(slides, honeySlide{it.w, it.cart.ID, it.cart.X, it.cart.Y, it.cart.Z}, it.cart.Slides)
		for range it.cart.Extinguishes {
			fizzles = append(fizzles, burnSpot{it.w, it.cart.X, it.cart.Y, it.cart.Z})
		}
		cauldrons = appendCells(cauldrons, it.w, it.cart.DousedCauldrons)
		snows = appendCells(snows, it.w, it.cart.MeltedSnow)
		if sp := it.cart.Splash; sp != nil {
			splashes = append(splashes, projectileSplash{w: it.w, x: sp.X, y: sp.Y, z: sp.Z, volume: sp.Volume, pitch: sp.Pitch})
		}
		for _, y := range it.cart.Snowflakes {
			flakes = append(flakes, snowflakeSpot{it.w, it.cart.X, float64(y + 1), it.cart.Z})
		}
		if it.cart.Furnace != nil && !it.cart.Dead {
			it.cart.Furnace.Tick()
		}
		landed := it.cart.LandedFall
		if it.kind == registry.EntityTypeTntMinecart {
			s.tntCartTick(it, &tntFx)
		}
		it.cart.LandedFall = 0
		if landed > 0 && !it.cart.Dead {
			bodyLandings = append(bodyLandings, bodyLanding{w: it.w, x: it.cart.X, y: it.cart.Y, z: it.cart.Z, halfWidth: entity.MinecartHalfWidth, fall: landed})
		}
		if landed > 0 && !it.cart.Dead && (len(it.passengers) > 0 || len(it.mobs) > 0) {
			if effect := rules.FallOn(rules.OnPosFall(it.w, it.cart.X, it.cart.Y, it.cart.Z, 0.49, landed)); !effect.Powder {
				falls = append(falls, cartFall{
					w: it.w, landed: landed, effect: effect,
					riders: slices.Clone(it.passengers), mobs: slices.Clone(it.mobs),
				})
			}
		}
		if it.spawner != nil && !it.cart.Dead {
			spawners = append(spawners, it)
		}
		if it.cart.Dead {
			minecartTracker.unfile(it)
			served(it)
			continue
		}
		pushes.pushOut(it)
		if gx, gy, gz, ok := entity.EndGatewayInside(it.w, from, entity.NewAABB(it.cart.Box())); ok {
			gates = append(gates, gatewayTouch{
				w: it.w, x: gx, y: gy, z: gz, mu: &s.minecartsMu,
				portal: &it.portal, cooldown: vehiclePortalCooldownTicks,
				move: func(to player.Position) { s.gatewayMoveMinecart(it, to) },
			})
		}
		if it.cart.Activated {
			it.cart.Activated = false
			eject(it)
		}
		if it.cart.OnActivator {
			it.cart.OnActivator = false
			if it.kind == registry.EntityTypeHopperMinecart {
				it.enabled = !it.cart.ActivatorPowered // vanilla: MinecartHopper.activateMinecart
			}
			if it.command != nil && it.cart.ActivatorPowered && it.command.Activate() {
				commandRuns = append(commandRuns, it)
			}
		}
		if it.kind == registry.EntityTypeHopperMinecart && it.enabled {
			suckers = append(suckers, it)
		}
		if it.kind == registry.EntityTypeMinecart && len(it.passengers) == 0 && len(it.mobs) == 0 {
			if box, ok := it.cart.PickupBox(); ok {
				pickups = append(pickups, minecartPickup{it: it, box: box})
			}
		}
		// Recheck the seat under the teleport lock before writing its position.
		for _, c := range it.passengers {
			seats = append(seats, seat{c: c, it: it,
				x: it.cart.X, y: it.cart.Y + entity.MinecartSeatY, z: it.cart.Z})
		}
		for _, ent := range it.mobs {
			mobSeats = append(mobSeats, minecartMobSeat{ent: ent, it: it, w: it.w,
				x: it.cart.X, y: it.cart.Y, z: it.cart.Z})
		}
		alive = append(alive, it)
	}
	s.minecarts = alive
	s.unlockTick(&s.minecartsMu)
	s.applyMobShares(pushes.mobs)
	s.applyStandShares(pushes.stands)
	for _, f := range falls {
		s.fallOntoCartRiders(f)
	}
	s.runBodyLandings(bodyLandings)
	s.runGroundSteps(groundSteps)

	for w, ids := range removals {
		s.broadcastWorld(w, protocol.IDPlayRemoveEntities, removeEntitiesPayload(ids))
	}
	s.sendSeatNews(news)
	movements.apply(s)
	s.runBodyBounces(bounces)
	applyEach(s, splashes, (*Server).splashProjectile)
	applyEach(s, burns, (*Server).burnVehicle)
	applyEach(s, fizzles, (*Server).fizzleVehicle)
	applyEach(s, cauldrons, (*Server).douseCellCauldron)
	applyEach(s, snows, (*Server).meltCellSnow)
	applyEach(s, slides, (*Server).slideHoney)
	s.rollSnowflakes(flakes)
	for _, st := range seats {
		if st.dismount {
			st.c.dismountMinecartTo(st.cx, st.cy, st.cz, st.dx, st.dz)
			continue
		}
		st.c.tp.mu.Lock()
		if st.c.minecart.Load() != st.it {
			st.c.tp.mu.Unlock()
			continue // a dismount between the snapshot and this write
		}
		look := st.c.player.Position()
		st.c.moveHeld(player.Position{X: st.x, Y: st.y, Z: st.z, Yaw: look.Yaw, Pitch: look.Pitch}, false)
		st.c.tp.mu.Unlock()
	}
	s.seatMinecartMobs(mobSeats)
	s.pickUpMobs(pickups)
	for _, it := range suckers {
		s.hopperCartSuck(it)
	}
	s.touchGateways(gates)
	for _, it := range commandRuns {
		s.runCommandCart(it)
	}
	s.runTNTCartEffects(tntFx)
	var hosts map[*dimension]*spawnerHost
	for _, it := range spawners {
		dim := s.dimensionOfWorld(it.w)
		if hosts == nil {
			hosts = map[*dimension]*spawnerHost{}
		}
		host := hosts[dim]
		if host == nil {
			host = &spawnerHost{s: s, dim: dim}
			hosts[dim] = host
		}
		s.tickSpawnerCart(it, host)
	}
	for _, br := range breaks {
		if br.died {
			s.nonLivingDied(br.w, br.x, br.y, br.z, rules.GameEventContext{})
		}
		s.breakMinecart(br)
	}
	for _, tr := range travels {
		s.finishMinecartTravel(tr.it, tr.kind)
	}
}

func (s *Server) finishMinecartTravel(it *minecartEntity, kind rules.PortalKind) {
	var turn float32
	minecartTracker.crossPortal(s, it, kind, func(twin *minecartEntity) {
		s.registerMinecart(twin)
		s.carryMinecartMobs(it, twin, turn)
	}, func(to *world.World, at player.Position) (*minecartEntity, bool) {
		twin := minecartOfTag(s, to, minecartTag(it).Entries())
		if twin == nil {
			return nil, false
		}
		twin.carriedPassengers = it.carriedPassengers
		turn = at.Yaw - twin.cart.Yaw
		twin.cart.SetPos(at.X, at.Y, at.Z)
		twin.cart.Yaw = at.Yaw
		return twin, true
	}, nil)
}

type minecartBreak struct {
	w        *world.World
	id       int32
	name     string
	x, y, z  float64
	withLoot bool
	itemName *protocol.Text
	cargo    []protocol.ItemStack

	died bool
}

func (s *Server) minecartBreakOf(it *minecartEntity) minecartBreak {
	s.unpackVehicleLoot(it.w, it.cart.X, it.cart.Y, it.cart.Z, &it.cargo, lootOpener{})
	cargo := it.cargo.slots
	if cargo != nil {
		it.cargo.slots = make([]protocol.ItemStack, len(cargo))
	}
	return minecartBreak{
		w:    it.w,
		id:   it.cart.ID,
		name: cmp.Or(it.kindInfo().Drop, it.kind.Name()),
		x:    it.cart.X, y: it.cart.Y, z: it.cart.Z,
		withLoot: !it.cart.NoLoot,
		itemName: customNameText(it.custom.tag()),
		cargo:    cargo,
		died:     !it.scoresSettled,
	}
}

func (s *Server) breakMinecart(br minecartBreak) {
	s.spillContainer(br.w, int32(math.Floor(br.x)), int32(math.Floor(br.y)), int32(math.Floor(br.z)), br.cargo)
	if !br.withLoot || !br.w.BoolRule(world.RuleEntityDrops) {
		return
	}
	if id, ok := registry.ItemID(br.name); ok {
		s.spawnItemAtFeet(br.w, protocol.ItemStack{ItemID: id, Count: 1, CustomName: br.itemName}, br.x, br.y, br.z)
	}
}

func (s *Server) killMinecart(it *minecartEntity) {
	s.minecartsMu.Lock()
	if !it.cart.Dead {
		it.cart.Dead = true
		it.cart.NoLoot = true
		it.scoresSettled = true
		s.entityDestroyed(it.uuid)
	}
	s.minecartsMu.Unlock()
}

func (s *Server) teleportMinecart(it *minecartEntity, to player.Position, yaw float32, by string, move command.Move) {
	var riders []*client
	minecartTracker.teleport(s, it, func() {
		it.cart.SetPos(to.X, to.Y, to.Z)
		it.cart.Yaw, it.look.pitch = yaw, to.Pitch
		it.cart.VX, it.cart.VY, it.cart.VZ = move.Carry(it.cart.VX, it.cart.VY, it.cart.VZ)
		if move.Command {
			it.cart.OnGround = true
		}
		riders = slices.Clone(it.passengers)
		s.invalidateCartColumnsLocked()
	})
	for _, r := range riders {
		pos := r.player.Position()
		pos.X, pos.Y, pos.Z = to.X, to.Y+entity.MinecartSeatY, to.Z
		r.move(pos, false)
	}
	logTeleported("minecart", to, by)
}

func (s *Server) minecartTwinAt(src *minecartEntity, to *dimension, pos player.Position) *minecartEntity {
	twin := s.newMinecart(to.w, src.kind.Name(), src.uuid, pos.X, pos.Y, pos.Z)
	twin.tags = nbt.NewStringSet(src.tags.Values())
	twin.cargo = src.cargo
	twin.custom = src.custom
	twin.look = src.look
	twin.enabled = src.enabled
	twin.tnt = src.tnt
	if src.command != nil {
		cc := *src.command
		twin.command = &cc
	}
	if src.spawner != nil {
		twin.spawner.LoadSpawnerTag(src.spawner.SpawnerTag())
	}
	if src.cart.Furnace != nil {
		furnace := *src.cart.Furnace
		twin.cart.Furnace = &furnace
	}
	twin.displayState, twin.displayOffset = src.displayState, src.displayOffset
	twin.cart.NoGravity = src.cart.NoGravity
	twin.cart.Invulnerable = src.cart.Invulnerable
	twin.cart.FireTicks = src.cart.FireTicks
	twin.cart.TicksFrozen = src.cart.TicksFrozen
	twin.portal.Cooldown = src.portal.Cooldown
	twin.cart.Flipped = src.cart.Flipped
	twin.cart.FirstTick = src.cart.FirstTick
	return twin
}

func (s *Server) minecartSnapshots(reach *thrownReach) (byWorld map[*world.World][]entity.ArrowTarget, ids map[int32]bool, roots map[int32]int32) {
	s.minecartsMu.Lock()
	defer s.minecartsMu.Unlock()
	for it := range reachedBodies(reach, s.minecarts, &s.minecartChunks, func(e *minecartEntity) *world.World { return e.w }) {
		if it.cart.Dead {
			continue
		}
		if byWorld == nil {
			byWorld = make(map[*world.World][]entity.ArrowTarget)
			ids = make(map[int32]bool)
			roots = make(map[int32]int32)
		}
		byWorld[it.w] = append(byWorld[it.w], entity.MinecartTarget(it.cart.ID, it.entityTypeID(), it.cart))
		ids[it.cart.ID] = true
		for _, p := range it.passengers {
			roots[p.player.EntityID] = it.cart.ID
		}
	}
	for _, ts := range byWorld {
		sortReached(reach, ts)
	}
	return byWorld, ids, roots
}

func (s *Server) minecartProjectileHit(blow boatProjectileBlow) bool {
	it := minecartTracker.byID(s, blow.w, blow.boatID)
	if it == nil {
		return false
	}
	return s.minecartHurtBy(it, blow.w, blow.damage, blow.dropless, entity.TNTCartHit{
		OwnerID: blow.ownerID, Ignites: blow.fire,
		FireArrow: blow.fire && blow.arrow != nil, FireArrowSpeedSq: blow.speedSq,
	})
}

func (s *Server) minecartHurtBy(it *minecartEntity, w *world.World, damage float64, dropless bool, hit entity.TNTCartHit) bool {
	var metadata []byte
	var fx tntCartEffects
	s.minecartsMu.Lock()
	var landed bool
	if it.kind == registry.EntityTypeTntMinecart {
		landed = s.tntCartHurt(it, damage, dropless, hit, &fx)
	} else {
		landed = it.cart.Hurt(damage, hit.DamageType, dropless)
	}
	if landed && !it.cart.Dead {
		now := minecartMetaOf(it)
		for _, was := range it.tracked.all() {
			was.own.hurtTime, was.own.hurtDir, was.own.hurtDamage = now.hurtTime, now.hurtDir, now.hurtDamage
		}
		metadata = minecartShakeMetadata(it.cart)
	}
	x, y, z := it.cart.X, it.cart.Y, it.cart.Z
	s.minecartsMu.Unlock()
	if landed {
		s.gameEvent(w, rules.GameEventEntityDamage, x, y, z, s.attackerEventContext(hit.OwnerID))
	}
	if metadata != nil {
		s.broadcastWorld(w, protocol.IDPlayEntityMetadata, metadata)
	}
	s.runTNTCartEffects(fx)
	return landed
}

func (c *client) useOnMinecart(it *minecartEntity, hand int32, sneaking bool) error {
	pos := c.player.Position()
	c.srv.minecartsMu.Lock()
	minX, minY, minZ, maxX, maxY, maxZ := it.cart.Box()
	c.srv.minecartsMu.Unlock()
	if !rules.WithinEntityInteractionRange(c.entityRange(),
		pos.X, pos.Y+c.dims(c.player.Appearance().Pose).EyeHeight, pos.Z,
		minX, minY, minZ, maxX, maxY, maxZ) {
		return nil
	}
	spectator := c.player.GameMode() == protocol.GameModeSpectator
	if it.kindInfo().Slots > 0 {
		c.srv.minecartsMu.Lock()
		pending := it.cargo.lootTable != ""
		c.srv.minecartsMu.Unlock()
		if spectator && pending {
			return nil
		}
		if !spectator {
			c.useSwing = swingPredicted
		}
		return c.openCartCargo(it)
	}
	if it.cart.Furnace != nil {
		if spectator {
			return nil
		}
		c.useSwing = swingPredicted
		return c.fuelFurnaceCart(it, hand)
	}
	if it.command != nil {
		if c.canUseGameMasterBlocks() {
			c.useSwing = swingPredicted
		}
		return nil // the edit screen is the client's; no hand mounts it
	}
	if sneaking || spectator {
		return nil // a sneaking hand mounts nothing, vanilla's !isSecondaryUseActive
	}
	if c.srv.mountMinecart(c, it, false) {
		c.useSwing = swingServer
	}
	return nil
}

func (c *client) fuelFurnaceCart(it *minecartEntity, hand int32) error {
	held := c.heldItem(hand)
	if held.Empty() || !registry.Item(held.ItemID).InTag(registry.ItemTagIDFurnaceMinecartFuel) {
		return nil
	}
	pos := c.player.Position()
	c.srv.minecartsMu.Lock()
	taken := it.cart.Furnace.AddFuel(it.cart.X, it.cart.Z, pos.X, pos.Z)
	c.srv.minecartsMu.Unlock()
	if !taken || c.player.GameMode() == protocol.GameModeCreative {
		return nil
	}
	return c.consumeHeld(hand)
}

func (s *Server) mountMinecart(rider *client, it *minecartEntity, force bool) bool {
	if !force && !rider.mountAllowed(it.uuid, true) {
		return false
	}
	oldBoat, oldCart := rider.vehicle.Load(), rider.minecart.Load()
	if oldBoat != nil || oldCart != nil || rider.ridingMob() || rider.ridingCushion() {
		s.minecartsMu.Lock()
		ok := oldCart != it && !rider.player.Vitals().Dead && !it.cart.Dead &&
			(force || len(it.passengers) == 0 && len(it.mobs) == 0)
		s.minecartsMu.Unlock()
		if !ok {
			return false
		}
		rider.dismountBoat(false)
		rider.dismountMinecart(false)
		rider.dismountCushion(false)
	}
	s.minecartsMu.Lock()
	if rider.vehicle.Load() != nil || rider.minecart.Load() != nil || rider.ridingCushion() ||
		rider.player.Vitals().Dead || it.cart.Dead || (!force && (len(it.passengers) > 0 || len(it.mobs) > 0)) {
		s.minecartsMu.Unlock()
		return false
	}
	it.passengers = append(it.passengers, rider)
	hullRidersChanged()
	rider.minecart.Store(it)
	vehicleID := it.cart.ID
	w := it.w
	bx, by, bz := it.cart.X, it.cart.Y, it.cart.Z
	x, y, z := bx, by+entity.MinecartSeatY, bz
	ids := it.passengerIDs()
	s.minecartsMu.Unlock()

	s.gameEvent(w, rules.GameEventEntityMount, bx, by, bz, rider.gameEventContext(0))
	s.broadcastWorld(w, protocol.IDPlaySetPassengers, setPassengersPayload(vehicleID, ids))
	pos := rider.player.Position()
	pos.X, pos.Y, pos.Z = x, y, z
	rider.move(pos, false)
	startedRidingAdvancements([]*client{rider})
	return true
}

func (s *Server) moveMinecartWithRider(it *minecartEntity, to *dimension, pos player.Position) {
	s.minecartsMu.Lock()
	old := it.w
	it.w = to.w
	it.cart.SetPos(pos.X, pos.Y, pos.Z)
	minecartTracker.invalidatePistonGrid(s, it)
	it.tracked = nil
	s.minecartsMu.Unlock()
	s.broadcastWorld(old, protocol.IDPlayRemoveEntities, removeEntitiesPayload([]int32{it.cart.ID}))
	s.carryMinecartMobs(it, it, 0)
}

func (c *client) ridingMinecart() bool {
	return c.minecart.Load() != nil
}

func (c *client) moveIntent() (x, z float64) {
	keys := c.moveKeys.Load()
	axis := func(pos, neg uint32) float64 {
		switch keys & (pos | neg) {
		case pos:
			return 1
		case neg:
			return -1
		}
		return 0
	}
	left := axis(protocol.InputLeft, protocol.InputRight)
	forward := axis(protocol.InputForward, protocol.InputBackward)
	if left == 0 && forward == 0 {
		return 0, 0
	}
	if length := left*left + forward*forward; length > 1 {
		left, forward = left/math.Sqrt(length), forward/math.Sqrt(length)
	}
	rad := float64(c.player.Position().Yaw * (math.Pi / 180))
	sin, cos := float64(levelgen.MthSin(rad)), float64(levelgen.MthCos(rad))
	return left*cos - forward*sin, forward*cos + left*sin
}

func (c *client) dismountMinecart(step bool) {
	it := c.minecart.Load()
	if it == nil {
		return
	}
	s := c.srv
	var (
		vehicleID int32
		ids       []int32
		broadcast bool
	)
	w := it.w
	var (
		sdx, sdz   int32
		cx, cy, cz float64
	)
	s.minecartsMu.Lock()
	if i := slices.Index(it.passengers, c); i >= 0 {
		it.passengers = slices.Delete(it.passengers, i, i+1)
		hullRidersChanged()
		c.minecart.Store(nil)
		vehicleID = it.cart.ID
		ids = it.passengerIDs()
		broadcast = true
	}
	sdx, sdz = it.cart.MotionDir()
	cx, cy, cz = it.cart.X, it.cart.Y, it.cart.Z
	s.minecartsMu.Unlock()
	if step {
		c.stepOffMinecart(cx, cy, cz, sdx, sdz)
	}
	if broadcast {
		s.gameEvent(w, rules.GameEventEntityDismount, cx, cy, cz, c.gameEventContext(0))
		s.broadcastWorld(w, protocol.IDPlaySetPassengers, setPassengersPayload(vehicleID, ids))
	}
}

func (c *client) dismountMinecartTo(x, y, z float64, dx, dz int32) {
	sx, sy, sz := rules.MinecartDismountSpot(c.theWorld(), x, y, z, dx, dz, rules.PlayerDismountPoses)
	if c.player.Vitals().Dead {
		return
	}
	seat := player.Position{X: sx, Y: sy, Z: sz}
	seat.Yaw, seat.Pitch = c.player.Position().Yaw, c.player.Position().Pitch
	c.move(seat, false)
	c.dismountTo(seat)
}

func (c *client) stepOffMinecart(x, y, z float64, dx, dz int32) {
	c.dismountMinecartTo(x, y, z, dx, dz)
	c.updateAppearance(func(*player.Appearance) {})
}

func (c *client) attackMinecart(target int32) {
	it := minecartTracker.byID(c.srv, c.theWorld(), target)
	if it == nil || c.minecart.Load() == it {
		return
	}
	pos := c.player.Position()
	c.srv.minecartsMu.Lock()
	minX, minY, minZ, maxX, maxY, maxZ := it.cart.Box()
	snap := c.srv.snapshotOf(&minecartEntityOps, it, nil)
	c.srv.minecartsMu.Unlock()
	if !c.withinAttackRange(minX, minY, minZ, maxX, maxY, maxZ) {
		return
	}
	held := c.heldItem(protocol.HandMain)
	blow, ok := c.prepareAttack(held, it.entityTypeID(), false, snapshotLoot(snap))
	if !ok {
		return
	}

	s := c.srv
	creative := c.player.GameMode() == protocol.GameModeCreative
	if !s.minecartHurtBy(it, c.theWorld(), blow.damage, creative, entity.TNTCartHit{OwnerID: c.player.EntityID}) {
		return
	}
	if it.cargo.slots != nil && !creative {
		s.minecartsMu.Lock()
		dead := it.cart.Dead
		s.minecartsMu.Unlock()
		if dead {
			c.angerPiglinsOnChestVehicleBreak(c.theWorld())
		}
	}
	extra := rules.AttackKnockback(rules.EnchantedKnockback(held, &blow.context, c.attackKnockbackBase()), blow.feedback.Knockback)
	if extra > 0 {
		vx, vy, vz := rules.ExtraKnockbackPush(float64(pos.Yaw), extra)
		s.pushMinecart(it, vx, vy, vz)
	}
	c.endSprintAfterKnockback(extra)
	if blow.feedback.Sweep {
		c.sweepHurt(c.theWorld(), held, blow.baseDamage, it.cart.ID, minX, minY, minZ, maxX, maxY, maxZ, blow.strength)
	}
	c.landedBlowFeedback(blow.feedback, it.cart.ID)
	c.finishMeleeItemEffects(held, blow.context, c.player.Vitals().FallDistance, false)
	c.exhaust(rules.AttackExhaustion)
}

func (s *Server) pushMinecart(it *minecartEntity, vx, vy, vz float64) {
	s.minecartsMu.Lock()
	if !it.cart.Dead {
		it.cart.VX, it.cart.VY, it.cart.VZ = it.cart.VX+vx, it.cart.VY+vy, it.cart.VZ+vz
	}
	s.minecartsMu.Unlock()
}

func (c *client) placeMinecart(hand, x, y, z int32) (useOnResult, error) {
	held := c.heldItem(hand)
	kind, cart := entity.MinecartOfItem(registry.Item(held.ItemID))
	if !cart {
		return useOnPass, nil
	}
	w := c.theWorld()
	state := w.BlockAt(x, y, z)
	if !registry.BlockOf(state).InTag(registry.TagIDRails) {
		return useOnRejected, nil
	}
	if mode := c.player.GameMode(); mode != protocol.GameModeSurvival && mode != protocol.GameModeCreative {
		return useOnRejected, nil
	}
	shape := registry.StateValue(state, registry.PropShape)
	sx, sy, sz := rules.MinecartRailSpot(x, y, z, shape)
	if (kind == entity.MinecartCommand || kind == entity.MinecartSpawner) && !c.srv.ops.listed(c.player.UUID) {
		held.Raw = nil
	}
	if _, ok := c.srv.spawnMinecartFromItem(w, kind, sx, sy, sz, held, plugin.SpawnDefault); !ok {
		c.resyncHand(hand)
		return useOnRejected, nil
	}
	c.gameEventAt(rules.GameEventEntityPlace, float64(x)+0.5, float64(y)+0.5, float64(z)+0.5, w.BlockAt(x, y-1, z))
	slog.Debug("minecart stood", "kind", kind, "x", sx, "y", sy, "z", sz, "by", c.player.Name)
	c.awardUsedHeld(hand)
	return useOnConsumed, c.consumeHeldOutsideCreative(hand)
}

// A detector-rail query can call this with the engine lock held.
type railCarts struct {
	s   *Server
	dim *dimension
}

func (t railCarts) CartCrossing(box world.Box) bool {
	t.s.minecartsMu.Lock()
	defer t.s.minecartsMu.Unlock()
	b := entity.NewAABB(box.MinX, box.MinY, box.MinZ, box.MaxX, box.MaxY, box.MaxZ)
	for _, it := range t.s.minecarts {
		if it.w != t.dim.w || it.cart.Dead {
			continue
		}
		if it.cart.Crosses(b) {
			return true
		}
	}
	return false
}

func (t railCarts) CartContainerSignal(box world.Box) (int, bool) {
	t.s.minecartsMu.Lock()
	defer t.s.minecartsMu.Unlock()
	b := entity.NewAABB(box.MinX, box.MinY, box.MinZ, box.MaxX, box.MaxY, box.MaxZ)
	var container *minecartEntity
	for _, it := range t.s.minecarts {
		if it.w != t.dim.w || it.cart.Dead || (it.command == nil && it.cargo.slots == nil) || !it.cart.Crosses(b) {
			continue
		}
		if it.command != nil {
			return it.command.SuccessCount, true
		}
		if container == nil && it.cargo.slots != nil {
			container = it
		}
	}
	if container == nil {
		return 0, false
	}
	t.s.unpackVehicleLoot(container.w, container.cart.X, container.cart.Y, container.cart.Z, &container.cargo, lootOpener{})
	return entity.ContainerSignal(container.cargo.slots), true
}

type cartFall struct {
	w      *world.World
	landed float64
	effect rules.FallEffect
	riders []*client
	mobs   []*mobEntity
}

// Release minecartsMu before hurting riders.
func (s *Server) fallOntoCartRiders(f cartFall) {
	for _, c := range f.riders {
		c.fallOnto(f.landed, f.effect)
	}
	for _, ent := range f.mobs {
		s.mobsMu.Lock()
		m := ent.mob
		if s.herdOf(f.w).book[m] != ent || m.Dead {
			s.mobsMu.Unlock()
			continue
		}
		damage, hurt, soft := m.LandOnCart(f.landed, f.effect)
		var health []byte
		var fx mobEffects
		if hurt {
			health = ent.syncHealth()
		}
		if hurt || (entity.IsEquine(m.Type) && f.landed > 1) {
			t := mobDimTick{s: s, w: f.w}
			t.landed(&fx, entity.MobEvent{
				Mob: m, Kind: entity.MobLanded, Softened: soft,
				Damage: damage, DamageType: f.effect.DamageType, Fall: f.landed,
			})
		}
		protection := s.takeMobProtection()
		s.mobsMu.Unlock()
		if hurt {
			s.broadcastWorld(f.w, protocol.IDPlayEntityMetadata, health)
		}
		s.sendMobSends(fx.sends)
		protection.tell()
	}
}

func isMinecartTag(id nbt.String) bool {
	_, ok := entity.MinecartKindOf(string(id))
	return ok
}

func (s *Server) remountSavedMinecart(c *client, w *world.World, tag nbt.Compound, identity, attach uuid.UUID) {
	s.minecartsMu.Lock()
	var standing *minecartEntity
	for _, it := range s.minecarts {
		if it.w == w && it.uuid == identity && !it.cart.Dead {
			standing = it
			break
		}
	}
	s.minecartsMu.Unlock()
	if standing == nil {
		if standing = minecartOfTag(s, w, tag); standing == nil {
			return
		}
		var woken wakeResult
		woken.collectTeam(tag)
		list, _ := nbt.Get[nbt.List](tag, "Passengers")
		var mobs []nbt.Compound
		for _, item := range list.Items {
			if p, ok := nbt.CompoundView(item); ok {
				if id, _ := nbt.Get[nbt.String](p, "id"); isMobTag(id) {
					mobs = append(mobs, p)
				} else {
					woken.collectTeams(p, nil)
					standing.carriedPassengers = append(standing.carriedPassengers, withoutTeam(p))
				}
			}
		}
		s.registerMinecart(standing)
		for _, t := range woken.teams {
			s.joinTagTeam(t)
		}
		for _, p := range mobs {
			if ent := s.raiseSavedMob(w, p); ent != nil {
				s.mountMobOnMinecart(ent, standing, true)
			}
		}
	}
	if attach == identity {
		s.mountMinecart(c, standing, true)
		return
	}
	s.seatOnSavedMob(c, w, attach)
}
