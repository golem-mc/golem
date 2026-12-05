package raid

import (
	"math"
	"math/rand"
	"slices"

	"github.com/google/uuid"
)

const (
	difficultyPeaceful = 0
	difficultyEasy     = 1
	difficultyNormal   = 2
	difficultyHard     = 3
)

const (
	preRaidTicks      = 300
	timeoutTicks      = 48000
	postRaidTickLimit = 40
	celebrationTicks  = 600
	maxNoActionTicks  = 2400
	outsideTimeout    = 30
	MaxOmenLevel      = 5
	HeroDuration      = 48000
	validRadiusSqr    = 9216
	removalSqr        = 12544
	spawnAttempts     = 5
)

const (
	Vindicator = "minecraft:vindicator"
	Evoker     = "minecraft:evoker"
	Pillager   = "minecraft:pillager"
	Witch      = "minecraft:witch"
	Ravager    = "minecraft:ravager"
)

var spawnsPerWave = []struct {
	kind  string
	count [8]int
}{
	{Vindicator, [8]int{0, 0, 2, 0, 1, 4, 2, 5}},
	{Evoker, [8]int{0, 0, 0, 0, 0, 1, 1, 2}},
	{Pillager, [8]int{0, 4, 3, 3, 4, 4, 4, 2}},
	{Witch, [8]int{0, 0, 0, 0, 3, 0, 0, 1}},
	{Ravager, [8]int{0, 0, 0, 1, 0, 1, 0, 2}},
}

type Pos struct{ X, Y, Z int }

func (p Pos) distSqr(o Pos) float64 {
	dx, dy, dz := float64(p.X-o.X), float64(p.Y-o.Y), float64(p.Z-o.Z)
	return dx*dx + dy*dy + dz*dz
}

type Player struct {
	UUID      uuid.UUID
	EntityID  int32
	Alive     bool
	Spectator bool
	X, Y, Z   float64
}

func (p Player) viewer() Viewer { return Viewer{UUID: p.UUID, EntityID: p.EntityID} }

type Raider interface {
	UUID() uuid.UUID
	Alive() bool
	Health() float64
	Position() (x, y, z float64)
	Age() int
	NoActionTicks() int
	TicksOutside() int
	SetTicksOutside(n int)
	Enlist(r *Raid, wave int)
	Leave()
}

type Level interface {
	Difficulty() uint8
	ChunkLoaded(x, z int) bool
	EntityTicking(x, z int) bool
	IsVillage(x, y, z int) bool
	SurfaceY(x, z int) int
	CanSpawnAt(x, y, z int) bool
	Players() []Player
	Spawn(kind string, x, y, z, wave int, leader bool, enchantOdds float32) Raider
	Ride(vehicle, rider Raider)
	Hero(id uuid.UUID, amplifier int)
	Omen(id uuid.UUID)
	Horn(id uuid.UUID, x, z float64, seed int64)
	Bar
}

type Stage int

const (
	Trigger Stage = iota
	Wave
	Won
	Lost
	Ended
)

type Observer interface {
	Observe(r *Raid, stage Stage, wave int, player uuid.UUID)
}

func (r *Raid) note(stage Stage, wave int, player uuid.UUID) {
	if o, ok := r.level.(Observer); ok {
		o.Observe(r, stage, wave, player)
	}
}

func (r *Raid) Heroes() []uuid.UUID { return slices.Clone(r.heroes) }

type Raid struct {
	level   Level
	owner   *Raids
	rng     *rand.Rand
	groups  map[int][]Raider
	leaders map[int]Raider
	heroes  []uuid.UUID

	id            int
	center        Pos
	started       bool
	active        bool
	ticksActive   int64
	omenLevel     int
	groupsSpawned int
	cooldown      int
	postRaid      int
	celebration   int
	totalHealth   float32
	numGroups     int
	status        Status
	waveSpawn     *Pos
	bar           *bossBar
}

type Status int

const (
	Ongoing Status = iota
	Victory
	Loss
	Stopped
)

var statusNames = []string{"ongoing", "victory", "loss", "stopped"}

func (s Status) String() string { return statusNames[s] }

func NumGroups(difficulty uint8) int {
	switch difficulty {
	case difficultyEasy:
		return 3
	case difficultyNormal:
		return 5
	case difficultyHard:
		return 7
	}
	return 0
}

func newRaid(level Level, owner *Raids, center Pos, seed int64) *Raid {
	r := &Raid{
		level: level, owner: owner, rng: rand.New(rand.NewSource(seed)),
		groups: map[int][]Raider{}, leaders: map[int]Raider{},
		active: true, cooldown: preRaidTicks, center: center,
		numGroups: NumGroups(level.Difficulty()),
	}
	r.bar = newBossBar(level, uuid.New())
	return r
}

func (r *Raid) Center() Pos { return r.center }

func (r *Raid) OmenLevel() int { return r.omenLevel }

func (r *Raid) Started() bool { return r.started }

func (r *Raid) Status() Status { return r.status }

func (r *Raid) GroupsSpawned() int { return r.groupsSpawned }

func (r *Raid) Preparing() bool {
	return r.groupsSpawned == 0 || r.Alive() == 0 && r.cooldown > 0
}

func (r *Raid) Active() bool { return r.active }

func (r *Raid) Progress() float32 { return r.bar.progress }

func (r *Raid) BarTitle() Title { return r.bar.title }

func (r *Raid) BarPlayers() []Viewer { return slices.Clone(r.bar.players) }

func (r *Raid) BarWire() uuid.UUID { return r.bar.wire }

func (r *Raid) Alive() int {
	n := 0
	for _, g := range r.groups {
		n += len(g)
	}
	return n
}

func (r *Raid) isOver() bool    { return r.status == Victory || r.status == Loss }
func (r *Raid) isStopped() bool { return r.status == Stopped }

func (r *Raid) hasBonusWave() bool     { return r.omenLevel > 1 }
func (r *Raid) hasSpawnedBonus() bool  { return r.groupsSpawned > r.numGroups }
func (r *Raid) isFinalWave() bool      { return r.groupsSpawned == r.numGroups }
func (r *Raid) shouldSpawnBonus() bool { return r.isFinalWave() && r.Alive() == 0 && r.hasBonusWave() }

func (r *Raid) hasMoreWaves() bool {
	if r.hasBonusWave() {
		return !r.hasSpawnedBonus()
	}
	return !r.isFinalWave()
}

func (r *Raid) shouldSpawnGroup() bool {
	return r.cooldown == 0 && (r.groupsSpawned < r.numGroups || r.shouldSpawnBonus()) && r.Alive() == 0
}

func (r *Raid) AbsorbOmen(id uuid.UUID, amplifier int, has bool) bool {
	if !has {
		return false
	}
	r.omenLevel = min(max(r.omenLevel+amplifier+1, 0), MaxOmenLevel)
	if r.groupsSpawned == 0 {
		r.level.Omen(id)
	}
	return true
}

func (r *Raid) Stop() {
	r.active = false
	r.bar.removeAll()
	r.status = Stopped
	r.note(Ended, 0, uuid.Nil)
}

func (r *Raid) AddHero(id uuid.UUID) {
	if !slices.Contains(r.heroes, id) {
		r.heroes = append(r.heroes, id)
	}
}

func (r *Raid) RemoveLeader(wave int) { delete(r.leaders, wave) }

func (r *Raid) SetLeader(wave int, raider Raider) { r.leaders[wave] = raider }

func (r *Raid) Over() bool { return r.status == Victory || r.status == Loss }

func (r *Raid) Leader(wave int) Raider { return r.leaders[wave] }

func (r *Raid) Join(wave int, raider Raider) {
	r.addWaveMob(wave, raider, true)
}

func (r *Raid) Restore(wave int, raider Raider) {
	r.addWaveMob(wave, raider, false)
}

func (r *Raid) addWaveMob(wave int, raider Raider, updateHealth bool) {
	group := r.groups[wave]
	id := raider.UUID()
	if i := slices.IndexFunc(group, func(existing Raider) bool { return existing.UUID() == id }); i >= 0 {
		group[i] = raider
	} else {
		group = append(group, raider)
	}
	r.groups[wave] = group
	raider.Enlist(r, wave)
	if updateHealth {
		r.totalHealth += float32(raider.Health())
	}
	r.UpdateBar()
}

func (r *Raid) RemoveFromRaid(wave int, raider Raider, removeHealth bool) {
	group := r.groups[wave]
	i := slices.Index(group, raider)
	if i < 0 {
		return
	}
	r.groups[wave] = slices.Delete(group, i, i+1)
	if removeHealth {
		r.totalHealth -= float32(raider.Health())
	}
	raider.Leave()
	r.UpdateBar()
}

func (r *Raid) UpdateBar() {
	r.bar.setProgress(clamp01(float32(r.healthOfLiving()) / r.totalHealth))
}

func (r *Raid) healthOfLiving() float64 {
	var h float64
	for _, g := range r.groups {
		for _, raider := range g {
			h += raider.Health()
		}
	}
	return h
}

func clamp01(f float32) float32 {
	if f != f {
		return 0
	}
	return min(max(f, 0), 1)
}

func (r *Raid) EnchantOdds() float32 {
	return [...]float32{0, 0, 0.1, 0.25, 0.5, 0.75}[min(r.omenLevel, MaxOmenLevel)]
}

func (r *Raid) validPlayer(p Player) bool {
	return p.Alive && r.owner.RaidAt(blockOf(p.X, p.Y, p.Z)) == r
}

func blockOf(x, y, z float64) Pos {
	return Pos{int(math.Floor(x)), int(math.Floor(y)), int(math.Floor(z))}
}

func (r *Raid) updatePlayers() {
	var valid []Viewer
	for _, p := range r.level.Players() {
		if r.validPlayer(p) {
			valid = append(valid, p.viewer())
		}
	}
	for _, id := range valid {
		r.bar.addPlayer(id)
	}
	for _, id := range slices.Clone(r.bar.players) {
		if !slices.Contains(valid, id) {
			r.bar.removePlayer(id)
		}
	}
}

func (r *Raid) Tick() {
	if r.isStopped() {
		return
	}
	if r.status == Ongoing {
		r.tickOngoing()
	} else if r.isOver() {
		r.celebration++
		if r.celebration >= celebrationTicks {
			r.Stop()
			return
		}
		if r.celebration%20 == 0 {
			r.updatePlayers()
			r.bar.setVisible(true)
			if r.status == Victory {
				r.bar.setProgress(0)
				r.bar.setTitle(Title{Kind: TitleVictory})
			} else {
				r.bar.setTitle(Title{Kind: TitleDefeat})
			}
		}
	}
}

func (r *Raid) tickOngoing() {
	was := r.active
	r.active = r.level.ChunkLoaded(r.center.X, r.center.Z)
	if r.level.Difficulty() == difficultyPeaceful {
		r.Stop()
		return
	}
	if was != r.active {
		r.bar.setVisible(r.active)
	}
	if !r.active {
		return
	}
	if !r.level.IsVillage(r.center.X, r.center.Y, r.center.Z) {
		r.moveCenterToVillage()
	}
	if !r.level.IsVillage(r.center.X, r.center.Y, r.center.Z) {
		if r.groupsSpawned > 0 {
			r.status = Loss
			r.note(Lost, r.groupsSpawned, uuid.Nil)
		} else {
			r.Stop()
		}
	}
	r.ticksActive++
	if r.ticksActive >= timeoutTicks {
		r.Stop()
		return
	}
	alive := r.Alive()
	if alive > 0 {
		r.UpdateBar()
	}
	if alive == 0 && r.hasMoreWaves() {
		if r.cooldown > 0 {
			find := r.waveSpawn == nil && r.cooldown%5 == 0
			if r.waveSpawn != nil && !r.level.EntityTicking(r.waveSpawn.X, r.waveSpawn.Z) {
				find = true
			}
			if find {
				r.waveSpawn = r.findSpawnPos(8)
			}
			if r.cooldown == preRaidTicks || r.cooldown%20 == 0 {
				r.updatePlayers()
			}
			r.cooldown--
			r.bar.setProgress(clamp01(float32(preRaidTicks-r.cooldown) / preRaidTicks))
		} else if r.cooldown == 0 && r.groupsSpawned > 0 {
			r.cooldown = preRaidTicks
			r.bar.setTitle(Title{Kind: TitleRaid})
			return
		}
	}
	if r.ticksActive%20 == 0 {
		r.updatePlayers()
		r.updateRaiders()
		if alive > 0 && alive <= 2 {
			r.bar.setTitle(Title{Kind: TitleRaid, Remaining: alive})
		} else {
			r.bar.setTitle(Title{Kind: TitleRaid})
		}
	}
	r.spawnDueGroups()
	if r.started && !r.hasMoreWaves() && alive == 0 {
		if r.postRaid < postRaidTickLimit {
			r.postRaid++
		} else {
			r.status = Victory
			r.note(Won, r.groupsSpawned, uuid.Nil)
			for _, id := range r.heroes {
				r.level.Hero(id, r.omenLevel-1)
			}
		}
	}
}

func (r *Raid) spawnDueGroups() {
	horn, attempt := false, 0
	for r.shouldSpawnGroup() {
		pos := r.waveSpawn
		if pos == nil {
			pos = r.findSpawnPos(20)
		}
		if pos != nil {
			r.started = true
			r.spawnGroup(*pos)
			if !horn {
				r.playHorn(*pos)
				horn = true
			}
		} else {
			attempt++
		}
		if attempt > spawnAttempts {
			r.Stop()
			return
		}
	}
}

func (r *Raid) moveCenterToVillage() {
	cx, cy, cz := r.center.X>>4, r.center.Y>>4, r.center.Z>>4
	best, bestDist := Pos{}, math.MaxFloat64
	for dx := -2; dx <= 2; dx++ {
		for dy := -2; dy <= 2; dy++ {
			for dz := -2; dz <= 2; dz++ {
				c := Pos{(cx+dx)<<4 + 8, (cy+dy)<<4 + 8, (cz+dz)<<4 + 8}
				if r.level.IsVillage(c.X, c.Y, c.Z) {
					if d := c.distSqr(r.center); d < bestDist {
						best, bestDist = c, d
					}
				}
			}
		}
	}
	if bestDist != math.MaxFloat64 {
		r.center = best
	}
}

func (r *Raid) updateRaiders() {
	type gone struct {
		wave   int
		raider Raider
	}
	var out []gone
	for wave, group := range r.groups {
		for _, raider := range group {
			x, y, z := raider.Position()
			pos := blockOf(x, y, z)
			if !raider.Alive() || r.center.distSqr(pos) >= removalSqr {
				out = append(out, gone{wave, raider})
				continue
			}
			if raider.Age() <= 600 {
				continue
			}
			if !r.level.IsVillage(pos.X, pos.Y, pos.Z) && raider.NoActionTicks() > maxNoActionTicks {
				raider.SetTicksOutside(raider.TicksOutside() + 1)
			}
			if raider.TicksOutside() >= outsideTimeout {
				out = append(out, gone{wave, raider})
			}
		}
	}
	for _, g := range out {
		r.RemoveFromRaid(g.wave, g.raider, true)
		if r.leaders[g.wave] == g.raider {
			r.RemoveLeader(g.wave)
		}
	}
}

func (r *Raid) playHorn(at Pos) {
	seed := r.rng.Int63()
	for _, p := range r.level.Players() {
		dx, dz := float64(at.X)+0.5-p.X, float64(at.Z)+0.5-p.Z
		dist := math.Sqrt(dx*dx + dz*dz)
		if dist > 64 && !slices.Contains(r.bar.players, p.viewer()) {
			continue
		}
		r.level.Horn(p.UUID, p.X+13/dist*dx, p.Z+13/dist*dz, seed)
	}
}

func (r *Raid) spawnGroup(at Pos) {
	leaderSet := false
	wave := r.groupsSpawned + 1
	r.totalHealth = 0
	bonus := r.shouldSpawnBonus()
	for i, t := range spawnsPerWave {
		n := r.defaultSpawns(i, wave, bonus) + r.bonusSpawns(i, wave, bonus)
		ravagers := 0
		for range n {
			raider := r.level.Spawn(t.kind, at.X, at.Y+1, at.Z, wave, !leaderSet && canLead(t.kind), r.EnchantOdds())
			if raider == nil {
				continue
			}
			if !leaderSet && canLead(t.kind) {
				r.leaders[wave] = raider
				leaderSet = true
			}
			r.Join(wave, raider)
			if t.kind == Ravager {
				r.spawnRavagerRider(at, wave, raider, ravagers)
				ravagers++
			}
		}
	}
	r.waveSpawn = nil
	r.groupsSpawned++
	r.note(Wave, r.groupsSpawned, uuid.Nil)
	r.UpdateBar()
}

func (r *Raid) spawnRavagerRider(at Pos, wave int, ravager Raider, index int) {
	kind := ""
	switch {
	case wave == NumGroups(difficultyNormal):
		kind = Pillager
	case wave >= NumGroups(difficultyHard):
		kind = Vindicator
		if index == 0 {
			kind = Evoker
		}
	}
	if kind == "" {
		return
	}
	rider := r.level.Spawn(kind, at.X, at.Y+1, at.Z, wave, false, r.EnchantOdds())
	if rider == nil {
		return
	}
	r.Join(wave, rider)
	r.level.Ride(ravager, rider)
}

func canLead(kind string) bool { return kind != Witch && kind != Ravager }

func (r *Raid) defaultSpawns(typeIndex, wave int, bonus bool) int {
	if bonus {
		return spawnsPerWave[typeIndex].count[r.numGroups]
	}
	return spawnsPerWave[typeIndex].count[wave]
}

func (r *Raid) bonusSpawns(typeIndex, wave int, bonus bool) int {
	d := r.level.Difficulty()
	easy, normal := d == difficultyEasy, d == difficultyNormal
	var n int
	switch spawnsPerWave[typeIndex].kind {
	case Witch:
		if easy || wave <= 2 || wave == 4 {
			return 0
		}
		n = 1
	case Vindicator, Pillager:
		switch {
		case easy:
			n = r.rng.Intn(2)
		case normal:
			n = 1
		default:
			n = 2
		}
	case Ravager:
		if !easy && bonus {
			n = 1
		}
	default:
		return 0
	}
	if n > 0 {
		return r.rng.Intn(n + 1)
	}
	return 0
}

func (r *Raid) findSpawnPos(tries int) *Pos {
	seconds := r.cooldown / 20
	howFar := 0.22*float32(seconds) - 0.24
	start := r.rng.Float32() * (math.Pi * 2)
	for i := range tries {
		angle := start + math.Pi*float32(i)/8
		x := r.center.X + int(math.Floor(float64(float32(math.Cos(float64(angle)))*32*howFar))) + r.rng.Intn(3)*int(math.Floor(float64(howFar)))
		z := r.center.Z + int(math.Floor(float64(float32(math.Sin(float64(angle)))*32*howFar))) + r.rng.Intn(3)*int(math.Floor(float64(howFar)))
		y := r.level.SurfaceY(x, z)
		if abs(y-r.center.Y) > 96 {
			continue
		}
		if r.level.IsVillage(x, y, z) && seconds > 7 {
			continue
		}
		if !r.level.CanSpawnAt(x, y, z) {
			continue
		}
		return &Pos{x, y, z}
	}
	return nil
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
