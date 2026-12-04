package entity

import (
	"github.com/google/uuid"
	"math"
	"slices"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	spiderJockeyChance = 100
	chickenJockeyOdds  = 0.05
)

type JockeyKind uint8

const (
	JockeyNone JockeyKind = iota
	JockeyRider
	JockeyNearbyChicken
	JockeyFreshChicken
	JockeyZombieNautilus
	JockeyStructureNautilus
	JockeyBuiltRider
	JockeyCamelHusk
)

func Ride(vehicle, passenger *Mob) {
	passenger.Vehicle = vehicle
	passenger.Carrier = uuid.Nil
	passenger.StartRiding()
	vehicle.Passengers = append(vehicle.Passengers, passenger)
	x, y, z := riderSeat(vehicle, passenger)
	passenger.SetPos(x, y, z)
	passenger.VX, passenger.VY, passenger.VZ = 0, 0, 0
	passenger.FallDistance = 0
}

func (m *Mob) StartRiding() {
	m.RidesVehicle = true
	if m.IsShulker() {
		m.SetMetadataShulkerFace(faceDown)
	}
}

func (m *Mob) CanRide() bool { return m.Type != TypeWarden }

func Dismount(vehicle, passenger *Mob) (ok bool) {
	for i, p := range vehicle.Passengers {
		if p != passenger {
			continue
		}
		vehicle.Passengers = append(vehicle.Passengers[:i], vehicle.Passengers[i+1:]...)
		vehicle.clearHappyGhastHomeAfterDismount()
		passenger.Vehicle = nil
		passenger.RidesVehicle = false
		return true
	}
	return false
}

func ConvertMobRides(from, to *Mob) {
	if len(from.Passengers) > 0 && from.Horse.Rider == uuid.Nil {
		first := from.Passengers[0]
		Dismount(from, first)
		first.BoardingCooldown = 0
		if first.CanRide() {
			Ride(to, first)
		}
	}
	for len(from.Passengers) > 0 {
		Dismount(from, from.Passengers[0])
	}
	if vehicle := from.Vehicle; vehicle != nil {
		Dismount(vehicle, from)
		if to.CanRide() {
			Ride(vehicle, to)
		}
	}
}

func DismountMob(w rules.BoatWorld, vehicle, passenger *Mob) (ok bool) {
	if !Dismount(vehicle, passenger) {
		return false
	}
	dims := rules.PlayerDimensions{Width: passenger.BbWidth(), Height: passenger.BbHeight()}
	p := DismountSpot(w, vehicle, passenger.Yaw, dims.Width, dims.Height, []rules.DismountPose{{Dims: dims}})
	passenger.SetPos(p.X, p.Y, p.Z)
	return true
}

func animalDismountSpot(w rules.BoatWorld, vehicle *Mob, poses []rules.DismountPose) (x, y, z float64, ok bool) {
	if !IsAnimal(vehicle.Type) {
		return 0, 0, 0, false
	}
	steps := [4][2]int32{{0, 1}, {-1, 0}, {0, -1}, {1, 0}}
	d := steps[int32(math.Floor(float64(vehicle.Yaw)/90+0.5))&3]
	return rules.AnimalDismountSpot(w, vehicle.X, vehicle.Y, vehicle.Z, d[0], d[1], poses)
}

func DismountSpot(w rules.BoatWorld, m *Mob, riderYaw float32, riderWidth, riderHeight float64, poses []rules.DismountPose) player.Position {
	if m.Type == TypeHappyGhast {
		return player.Position{X: m.X, Y: m.Y + m.BbHeight(), Z: m.Z}
	}
	if IsEquine(m.Type) {
		return HorseDismountSpot(w, m, riderWidth, riderHeight)
	}
	if m.Type == TypeStrider {
		return StriderDismountSpot(w, m, riderYaw)
	}
	if x, y, z, ok := animalDismountSpot(w, m, poses); ok {
		return player.Position{X: x, Y: y, Z: z}
	}
	return player.Position{X: m.X, Y: m.Y + m.BbHeight(), Z: m.Z}
}

func PlayerDismountSpot(w rules.BoatWorld, m *Mob, riderYaw float32, riderWidth, riderHeight float64) player.Position {
	return DismountSpot(w, m, riderYaw, riderWidth, riderHeight, rules.PlayerDismountPoses)
}

func (m *Mob) RootVehicle() *Mob {
	if m.Vehicle != nil {
		return m.Vehicle.RootVehicle()
	}
	return m
}

func sameRideChain(a, b *Mob) bool {
	ra, rb := a.RootVehicle(), b.RootVehicle()
	if ra == rb {
		return true
	}
	return ra.RidesVehicle && rb.RidesVehicle && ra.Carrier != uuid.Nil && ra.Carrier == rb.Carrier
}

func (m *Mob) KnownSpeed() [3]float64 {
	return m.RootVehicle().motion.speed
}

func (m *Mob) controllingPassenger() *Mob {
	if m.NoAI || m.Horse.Rider != uuid.Nil || len(m.Passengers) == 0 ||
		m.Passengers[0].inTag(registry.EntityTypeTagIDNonControllingRider) {
		return nil
	}
	return m.Passengers[0]
}

func (m *Mob) isVehicle() bool {
	return m.Horse.Rider != uuid.Nil || len(m.Passengers) > 0 || len(m.Horse.ExtraRiderIDs) > 0
}

func (m *Mob) hasPlayerPassenger(id int32) bool {
	if id != 0 && (m.Horse.RiderID == id || slices.Contains(m.Horse.ExtraRiderIDs, id)) {
		return true
	}
	for _, p := range m.Passengers {
		if p.hasPlayerPassenger(id) {
			return true
		}
	}
	return false
}

func (m *Mob) PassengerIDs() []int32 {
	ids := make([]int32, 0, 1+len(m.Passengers)+len(m.Horse.ExtraRiderIDs))
	return m.AppendPassengerIDs(ids)
}

func (m *Mob) riderCount() int {
	n := len(m.Passengers) + len(m.Horse.ExtraRiderIDs)
	if m.Horse.Rider != uuid.Nil {
		n++
	}
	return n
}

func (m *Mob) AppendPassengerIDs(ids []int32) []int32 {
	if m.Horse.Rider != uuid.Nil {
		ids = append(ids, m.Horse.RiderID)
	}
	for _, p := range m.Passengers {
		ids = append(ids, p.ID)
	}
	return append(ids, m.Horse.ExtraRiderIDs...)
}

func riderSeat(vehicle, passenger *Mob) (x, y, z float64) {
	ax, ay, az := riderVehiclePoint(passenger, vehicle.BbWidth())
	index, animal := 0, false
	if IsCamel(vehicle.Type) || vehicle.Type == TypeHappyGhast {
		if index = slices.Index(vehicle.Passengers, passenger); index < 0 {
			index = 0
		} else if vehicle.Horse.Rider != uuid.Nil {
			index++
		}
		animal = IsCamel(vehicle.Type) && IsAnimal(passenger.Type)
	}
	return seatAt(vehicle, index, animal, ax, ay, az)
}

func MinecartMobSeat(m *Mob, x, y, z float64) (float64, float64, float64) {
	ax, ay, az := riderVehiclePoint(m, 2*MinecartHalfWidth)
	if m.Type == TypeVillager || m.Type == TypeWanderingTrader {
		return x - ax, y - ay, z - az
	}
	return x - ax, y + MinecartSeatY - ay, z - az
}

func FixtureMobSeat(m *Mob, x, y, z float64) (float64, float64, float64) {
	ax, ay, az := riderVehiclePoint(m, 0)
	return x - ax, y - ay, z - az
}

func PassengerPoint(m *Mob, index int) (x, y, z float64) {
	return seatAt(m, index+m.riderCount(), false, 0, 0, 0)
}

const playerVehicleY = 0.6

func CushionSeatY(y float64) float64 {
	return y + CushionHeight - playerVehicleY
}

func OffRemovedVehicle(w World, x, y, z, vehicleY, width, height float64) (float64, float64, float64) {
	y = max(y, vehicleY)
	if width > 4 || height > 4 {
		return x, y, z
	}
	half := height / 2
	allowed := NewAABB(x-width/2, y, z-width/2, x+width/2, y+height, z+width/2)
	if c, ok := findFreePosition(w, allowed, [3]float64{x, y + half, z}, width, height, width); ok {
		return c[0], c[1] - half, c[2]
	}
	return x, y, z
}

func PlayerSeat(m *Mob, index int) (x, y, z float64) {
	return seatAt(m, index, false, 0, playerVehicleY, 0)
}

func seatAt(vehicle *Mob, index int, animal bool, ax, ay, az float64) (x, y, z float64) {
	px, py, pz := vehiclePassengerPoint(vehicle, index, animal)
	dx, dy, dz := px-ax, py-ay, pz-az
	rad := float64(vehicle.Yaw) * math.Pi / 180
	sin, cos := math.Sin(rad), math.Cos(rad)
	return vehicle.X + dx*cos - dz*sin, vehicle.Y + dy, vehicle.Z + dx*sin + dz*cos
}

var passengerPoints = [registry.EntityTypeCount][3]float64{
	TypeZombieNautilus:  {0, f32(1.1375), 0},
	TypeNautilus:        {0, f32(1.1375), 0},
	TypeCow:             {0, f32(1.36875), 0},
	TypeMooshroom:       {0, f32(1.36875), 0},
	TypePig:             {0, f32(0.86875), 0},
	TypeSheep:           {0, 1.2375, 0},
	TypeChicken:         {0, 0.7, -0.1},
	TypeTurtle:          {0, 0.55625, -0.25},
	TypeHorse:           {0, f32(1.44375), 0},
	TypeDonkey:          {0, f32(1.1125), 0},
	TypeMule:            {0, f32(1.2125), 0},
	TypeLlama:           {0, 1.37, -0.3},
	TypeTraderLlama:     {0, 1.37, -0.3},
	TypeSkeletonHorse:   {0, f32(1.31875), 0},
	TypeZombieHorse:     {0, f32(1.31875), 0},
	TypeZombie:          {0, f32(2.0125), 0},
	TypeSpider:          {0, f32(0.765), 0},
	TypeEnderman:        {0, f32(2.80625), 0},
	TypeHusk:            {0, f32(2.075), 0},
	TypeDrowned:         {0, f32(2.0125), 0},
	TypeZombieVillager:  {0, 2.125, 0},
	TypePhantom:         {0, f32(0.3375), 0},
	TypeWolf:            {0, 0.81875, -0.0625},
	TypeFox:             {0, 0.6375, -0.25},
	TypeEndermite:       {0, 0.2375, 0},
	TypeCat:             {0, f32(0.5125), 0},
	TypeOcelot:          {0, f32(0.6375), 0},
	TypeParrot:          {0, f32(0.4625), 0},
	TypeFrog:            {0, 0.375, -0.25},
	TypeGoat:            {0, f32(1.1125), 0},
	TypeGuardian:        {0, f32(0.975), 0},
	TypeElderGuardian:   {0, f32(2.350625), 0},
	TypeGhast:           {0, f32(4.0625), 0},
	TypeHoglin:          {0, f32(1.49375), 0},
	TypeZoglin:          {0, f32(1.49375), 0},
	TypeSilverfish:      {0, f32(0.2375), 0},
	TypeSniffer:         {0, f32(2.09375), 0},
	TypeVex:             {0, f32(0.7375), 0},
	TypeWarden:          {0, f32(3.15), 0},
	TypeWitch:           {0, f32(2.2625), 0},
	TypeRavager:         {0, 2.2625, -0.0625},
	TypeEvoker:          {0, 2, 0},
	TypeIllusioner:      {0, 2, 0},
	TypePillager:        {0, 2, 0},
	TypeVindicator:      {0, 2, 0},
	TypePiglin:          {0, f32(2.0125), 0},
	TypePiglinBrute:     {0, f32(2.0125), 0},
	TypeZombifiedPiglin: {0, 2, 0},
	TypeEnderDragon:     {0, 3, 0},
}

func f32(v float32) float64 { return float64(v) }

var riderVehiclePoints = [registry.EntityTypeCount]float64{
	TypeZombie:          f32(0.7),
	TypeHusk:            f32(0.7),
	TypeDrowned:         f32(0.7),
	TypeZombieVillager:  f32(0.7),
	TypeZombifiedPiglin: f32(0.7),
	TypePiglin:          f32(0.7),
	TypePiglinBrute:     f32(0.7),
	TypeSkeleton:        f32(0.7),
	TypeStray:           f32(0.7),
	TypeBogged:          f32(0.7),
	TypeParched:         f32(0.7),
	TypeWitherSkeleton:  f32(0.875),
	TypePillager:        f32(0.6),
	TypeVindicator:      f32(0.6),
	TypeEvoker:          f32(0.6),
	TypeIllusioner:      f32(0.6),
	TypeGhast:           f32(-0.5),
	TypeHappyGhast:      f32(-0.5),
	TypeGiant:           f32(3.75),
	TypePhantom:         f32(0.125),
	TypeAllay:           f32(-0.04),
	TypeVex:             f32(-0.04),
}

var happyGhastSeats = [...][3]float64{{0, 4.0, 1.7}, {-1.7, 4.0, 0}, {0, 4.0, -1.7}, {1.7, 4.0, 0}}

func vehiclePassengerPoint(m *Mob, index int, animal bool) (x, y, z float64) {
	if IsCamel(m.Type) {
		return m.camelSeat(index, animal)
	}
	if p := m.passengerAttachment(index); p != ([3]float64{}) {
		scale := m.attrScale()
		return p[0] * scale, p[1] * scale, p[2] * scale
	}
	if m.isCube() {
		return 0, m.BbHeight() - 0.015625*float64(m.Size)*m.attrScale(), 0
	}
	return 0, m.BbHeight(), 0
}

func (m *Mob) passengerAttachment(index int) [3]float64 {
	baby := m.IsBaby()
	if baby {
		switch m.Type {
		case TypeNautilus, TypePig:
			return [3]float64{0, 0.5, 0}
		case TypeStrider:
			return [3]float64{0, 0.65625, 0}
		case TypeFox:
			return [3]float64{0, 0.375, 0}
		case TypeWolf:
			return [3]float64{0, 0.4375, 0}
		case TypeTurtle:
			return [3]float64{0, f32(0.4) * f32(0.3), -0.25 * f32(0.3)}
		case TypeLlama, TypeTraderLlama:
			return [3]float64{0, f32(float32(1.87)-0.25) * 0.5, f32(-0.3) * 0.5}
		case TypeHorse:
			return [3]float64{0, f32(float32(1.6)-0.125) * f32(0.7), 0}
		case TypeSkeletonHorse, TypeZombieHorse:
			return [3]float64{0, f32(float32(1.6)-0.25) * f32(0.7), 0}
		case TypeGoat:
			return [3]float64{0, 0.53125, 0}
		case TypeZombie, TypeHusk, TypeDrowned, TypeZombieVillager, TypeZombifiedPiglin, TypePiglin:
			return [3]float64{}
		}
	}
	var p [3]float64
	if m.Type == TypeHappyGhast {
		p = happyGhastSeats[min(max(index, 0), len(happyGhastSeats)-1)]
	} else if uint32(m.Type) < uint32(len(passengerPoints)) {
		p = passengerPoints[m.Type]
	}
	if !baby || p == ([3]float64{}) {
		return p
	}
	f := 1.0
	if m.Type == TypeHappyGhast {
		f = f32(0.2375)
	} else if k := m.kind(); k.babyHeight > 0 && k.height > 0 {
		f = k.babyHeight / k.height
	}
	return [3]float64{p[0] * f, p[1] * f, p[2] * f}
}

func (m *Mob) averagePassengerAttachment() (offset [3]float64) {
	if m.Sleeping && m.Type == TypeVillager {
		return [3]float64{0, f32(sleepingBox), 0}
	}
	scale := m.attrScale()
	count := 1
	if m.Type == TypeHappyGhast {
		count = len(happyGhastSeats)
	}
	for i := range count {
		p := m.passengerAttachment(i)
		if p == ([3]float64{}) {
			return [3]float64{0, f32(float32(m.poseHeight())) * scale, 0}
		}
		for axis, value := range p {
			offset[axis] += value * scale
		}
	}
	for axis := range offset {
		offset[axis] /= float64(count)
	}
	return offset
}

func riderVehiclePoint(m *Mob, vehicleWidth float64) (x, y, z float64) {
	if m.family() == TypeSpider && vehicleWidth <= m.BbWidth() {
		if m.Type == TypeCaveSpider {
			return 0, 0.21875 * m.attrScale(), 0
		}
		return 0, 0.3125 * m.attrScale(), 0
	}
	if m.family() == TypeZombie && m.IsBaby() {
		if m.Type == TypeZombieVillager {
			return 0, 0.125, 0
		}
		return 0, 0.1875, 0
	}
	if uint32(m.Type) < uint32(len(riderVehiclePoints)) {
		return 0, riderVehiclePoints[m.Type], 0
	}
	return 0, 0, 0
}

func (m *Mob) seatPassenger(p *Mob) {
	p.SetPos(riderSeat(m, p))
	p.FallDistance = 0
}

func (m *Mob) endSeats() []MobEvent {
	var events []MobEvent
	if veh := m.Vehicle; veh != nil {
		Dismount(veh, m)
		events = append(events, mountEvent(m, veh, MobDismounted), MobEvent{Mob: veh, Kind: MobPassengersChanged})
	}
	if len(m.Passengers) == 0 {
		return events
	}
	for _, p := range m.Passengers {
		events = append(events, mountEvent(p, m, MobDismounted))
		p.Vehicle = nil
		p.RidesVehicle = false
	}
	m.Passengers = nil
	return append(events, MobEvent{Mob: m, Kind: MobPassengersChanged})
}

func (m *Mob) rollJockey(group *SpawnGroup) {
	if m.Type == TypeZombieHorse {
		if group != nil && group.natural {
			m.Jockey, m.RiderKind = JockeyRider, TypeZombie
		}
		return
	}
	if m.Type == TypeSpider && m.Rand.Intn(spiderJockeyChance) == 0 {
		m.Jockey, m.RiderKind = JockeyRider, TypeSkeleton
	}
}

func (m *Mob) rollChickenJockey(dice Dice) {
	if !m.is(TypeZombie) || !m.IsBaby() {
		return
	}
	if float64(dice.NextFloat()) < chickenJockeyOdds {
		m.Jockey = JockeyNearbyChicken
	} else if float64(dice.NextFloat()) < chickenJockeyOdds {
		m.Jockey = JockeyFreshChicken
	}
}

func NearbyJockeyChicken(baby *Mob, herd []*Mob) *Mob {
	minX := baby.X - baby.BbWidth()/2 - 5
	maxX := baby.X + baby.BbWidth()/2 + 5
	minY := baby.Y - 3
	maxY := baby.Y + baby.BbHeight() + 3
	minZ := baby.Z - baby.BbWidth()/2 - 5
	maxZ := baby.Z + baby.BbWidth()/2 + 5
	for _, other := range herd {
		if other == baby || other.Type != TypeChicken || !other.Alive() ||
			len(other.Passengers) > 0 || other.RidesVehicle {
			continue
		}
		hw := other.BbWidth() / 2
		if other.X+hw <= minX || other.X-hw >= maxX ||
			other.Z+hw <= minZ || other.Z-hw >= maxZ ||
			other.Y+other.BbHeight() <= minY || other.Y >= maxY {
			continue
		}
		return other
	}
	return nil
}

const spiderEffectOdds = 0.1

func (m *Mob) finalizeSpiderEffect(group *SpawnGroup, local rules.LocalDifficulty) {
	if m.Type != TypeSpider {
		return
	}
	if group == nil {
		group = &SpawnGroup{rng: GoDice{m.Rand}}
	}
	if group.claimed && !group.spider {
		return
	}
	if !group.claimed {
		group.claimed, group.spider = true, true
		if local.Hard && group.rng.NextFloat() < spiderEffectOdds*local.Special {
			effects := [...]int32{registry.MobEffectSpeed, registry.MobEffectSpeed, registry.MobEffectStrength, registry.MobEffectRegeneration, registry.MobEffectInvisibility}
			group.spiderEffect = effects[group.rng.NextIntN(int32(len(effects)))]
			group.hasEffect = true
		}
	}
	if group.hasEffect {
		m.AddEffect(effect.New(group.spiderEffect, effect.Infinite, 0, false, true, true))
	}
}

func mountEvent(rider, vehicle *Mob, kind MobEventKind) MobEvent {
	return MobEvent{Mob: rider, Kind: kind, X: vehicle.X, Y: vehicle.Y, Z: vehicle.Z}
}

type Turn struct {
	Yaw, Pitch       float32
	RelYaw, RelPitch bool
}

func (t Turn) Apply(yaw, pitch float32) (float32, float32) {
	if !t.RelYaw {
		yaw = 0
	}
	if !t.RelPitch {
		pitch = 0
	}
	return yaw + t.Yaw, min(max(pitch+t.Pitch, -90), 90)
}

// Rotate passengers while the mount still has its pre-teleport rotation.
func TurnPassengers(m *Mob, t Turn, each func(*Mob)) {
	for _, p := range m.Passengers {
		pt := t
		if !t.RelYaw {
			pt.Yaw += p.Yaw - m.Yaw
		}
		if !t.RelPitch {
			pt.Pitch += p.Pitch - m.Pitch
		}
		TurnPassengers(p, pt, each)
		if each != nil {
			each(p)
		}
		p.Yaw, p.Pitch = pt.Apply(p.Yaw, p.Pitch)
		p.HeadYaw = p.Yaw
	}
}
