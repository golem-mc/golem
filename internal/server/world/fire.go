package world

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const (
	fireDelayBase = 30
	fireDelayDice = 10

	fireMaxAge = 15

	fireLingerAge = 3

	fireDouseBase   = 0.2
	fireDousePerAge = 0.03

	fireBurnSideChance = 300
	fireBurnCapChance  = 250

	fireSpreadOddsBase      = 40
	fireSpreadPerDifficulty = 7

	fireSpreadRate = 100

	fireOutDice = 4
)

var increasedFireBurnoutBiomes = [registry.BiomeCount]bool{
	registry.BiomeJungle:         true,
	registry.BiomeBambooJungle:   true,
	registry.BiomeMushroomFields: true,
	registry.BiomeSwamp:          true,
	registry.BiomeMangroveSwamp:  true,
	registry.BiomeFrozenPeaks:    true,
	registry.BiomeJaggedPeaks:    true,
	registry.BiomeSnowySlopes:    true,
}

const fireBurnoutHastenedBy = 50

func fireAgeOf(state uint16) int {
	age, _ := registry.StateInt(state, registry.PropAge)
	return age
}

type TNTPrime struct {
	X, Y, Z int32
	Asked   bool
}

// Deliberately unlike vanilla, stops after removing an unsupportable fire instead of aging it first.
func (p *Physics) fireTick(x, y, z int32, state uint16, changes *[]BlockChange, primes *[]TNTPrime) {
	p.schedule(x, y, z, p.now+int64(fireDelayBase+p.rng.Intn(fireDelayDice)))

	if p.spreader != nil && !p.spreader.FireCanSpread(x, y, z) {
		return
	}

	age := fireAgeOf(state)
	if !p.fireCanSurvive(x, y, z) {
		p.setShaped(x, y, z, airState, changes)
		return
	}

	infiniburn := p.burnsForever(p.w.BlockAt(x, y-1, z))
	if !infiniburn && p.fireNearRain(x, y, z) &&
		p.rng.Float64() < fireDouseBase+fireDousePerAge*float64(age) {
		p.fireGoesOut(x, y, z, changes)
		return
	}

	newAge := min(age+p.rng.Intn(3)/2, fireMaxAge)
	if newAge != age {
		p.writeBlockShaped(x, y, z, fireStateWithAge(state, newAge), changes)
	}

	if !infiniburn {
		if !blocklogic.FireHasFuel(p.w, x, y, z) {
			if !blocklogic.FireSupported(p.w.BlockAt(x, y-1, z), y, p.w.MinY()) || age > fireLingerAge {
				p.fireGoesOut(x, y, z, changes)
			}
			return
		}
		if age == fireMaxAge && !blocklogic.FireCanBurn(p.w.BlockAt(x, y-1, z)) &&
			p.rng.Intn(fireOutDice) == 0 {
			p.fireGoesOut(x, y, z, changes)
			return
		}
	}

	b := p.w.NoiseBiome(x, y, z)
	increased := b >= 0 && b < registry.BiomeCount && increasedFireBurnoutBiomes[b]
	side, capChance := fireBurnSideChance, fireBurnCapChance
	if increased {
		side -= fireBurnoutHastenedBy
		capChance -= fireBurnoutHastenedBy
	}
	src := [3]int32{x, y, z}
	p.burnOut(x+1, y, z, side, age, src, changes, primes)
	p.burnOut(x-1, y, z, side, age, src, changes, primes)
	p.burnOut(x, y-1, z, capChance, age, src, changes, primes)
	p.burnOut(x, y+1, z, capChance, age, src, changes, primes)
	p.burnOut(x, y, z-1, side, age, src, changes, primes)
	p.burnOut(x, y, z+1, side, age, src, changes, primes)

	difficulty := int(p.w.Difficulty())
	for xx := int32(-1); xx <= 1; xx++ {
		for zz := int32(-1); zz <= 1; zz++ {
			for yy := int32(-1); yy <= 4; yy++ {
				if xx == 0 && yy == 0 && zz == 0 {
					continue
				}
				tx, ty, tz := x+xx, y+yy, z+zz
				rate := fireSpreadRate
				if yy > 1 {
					rate += int(yy-1) * fireSpreadRate
				}
				igniteOdds := p.spreadIgniteOdds(tx, ty, tz)
				if igniteOdds <= 0 {
					continue
				}
				odds := (igniteOdds + fireSpreadOddsBase + difficulty*fireSpreadPerDifficulty) / (age + fireDelayBase)
				if increased {
					odds /= 2
				}
				if odds <= 0 || p.rng.Intn(rate) > odds {
					continue
				}
				if p.fireNearRain(tx, ty, tz) {
					continue
				}
				spreadAge := min(age+p.rng.Intn(5)/4, fireMaxAge)
				p.igniteTo(tx, ty, tz, p.fireStateFor(tx, ty, tz, spreadAge), HookCauseSpread, [3]int32{x, y, z}, changes)
			}
		}
	}
}

func (p *Physics) burnOut(x, y, z int32, chance, age int, from [3]int32, changes *[]BlockChange, primes *[]TNTPrime) {
	if p.rng.Intn(chance) >= registry.FireBurnOdds(p.w.BlockAt(x, y, z)) {
		return
	}
	keeps := p.rng.Intn(age+10) < 5 && !p.w.RainingAt(x, y, z)
	burned := p.w.BlockAt(x, y, z)
	tnt := registry.BlockOf(burned) == registry.BlockTnt
	if tnt && p.w.TNTExplodes() && p.tntPrimeVetoed(x, y, z) {
		return
	}
	if p.listens(HookBurn) {
		d := HookDecision{Kind: HookBurn, X: x, Y: y, Z: z, Old: burned, From: from}
		if p.ask(&d) {
			return
		}
	}
	if p.w.BlockEntity(x, y, z) != nil {
		p.effects = append(p.effects, Effect{RemovedEntity: burned, X: x, Y: y, Z: z})
	}
	if keeps {
		newAge := min(age+p.rng.Intn(5)/4, fireMaxAge)
		p.igniteTo(x, y, z, p.fireStateFor(x, y, z, newAge), HookCauseSpread, from, changes)
	} else {
		p.setShaped(x, y, z, airState, changes)
	}
	if registry.BlockOf(burned) == registry.BlockTnt {
		*primes = append(*primes, TNTPrime{X: x, Y: y, Z: z, Asked: p.listens(HookTNTPrime)})
	}
}

func (p *Physics) spreadIgniteOdds(x, y, z int32) int {
	if state := p.w.BlockAt(x, y, z); !IsKnownAirState(state) {
		return 0
	}
	odds := 0
	for _, d := range [6][3]int32{
		{0, -1, 0}, {0, 1, 0}, {-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 0, 1},
	} {
		if n := registry.FireIgniteOdds(p.w.BlockAt(x+d[0], y+d[1], z+d[2])); n > odds {
			odds = n
		}
	}
	return odds
}

func (p *Physics) fireCanSurvive(x, y, z int32) bool {
	return blocklogic.FireSurvivesAt(p.w, x, y, z, p.w.VoidY(), p.w.MinY())
}

func (p *Physics) fireNearRain(x, y, z int32) bool {
	return p.w.RainingAt(x, y, z) || p.w.RainingAt(x-1, y, z) || p.w.RainingAt(x+1, y, z) ||
		p.w.RainingAt(x, y, z-1) || p.w.RainingAt(x, y, z+1)
}

func (p *Physics) burnsForever(state uint16) bool {
	return registry.BlockOf(state).InTag(p.w.dim.infiniburn)
}

func (p *Physics) fireStateFor(x, y, z int32, age int) uint16 {
	return blocklogic.FireStateAt(p.w, x, y, z, p.w.MinY(), age)
}

func fireStateWithAge(state uint16, age int) uint16 {
	if registry.BlockOf(state) != registry.BlockFire {
		return state
	}
	if aged, ok := registry.WithInt(state, registry.PropAge, age); ok {
		return aged
	}
	return blocklogic.Fire
}

func (p *Physics) scheduleFire(x, y, z int32) {
	p.schedule(x, y, z, p.now+int64(fireDelayBase+p.rng.Intn(fireDelayDice)))
}

func (p *Physics) lavaTick(x, y, z int32, changes *[]BlockChange) {
	if p.spreader != nil && !p.spreader.FireCanSpread(x, y, z) {
		return
	}
	if passes := p.rng.Intn(3); passes > 0 {
		tx, ty, tz := x, y, z
		for range passes {
			tx += int32(p.rng.Intn(3) - 1)
			ty++
			tz += int32(p.rng.Intn(3) - 1)
			if !p.w.ChunkLoadedAt(tx, tz) || p.outsideBuildHeight(ty) {
				return
			}
			if state := p.w.BlockAt(tx, ty, tz); p.airAt(tx, ty, tz) {
				if !p.lavaFlammableNeighbours(tx, ty, tz) {
					continue
				}
				p.igniteTo(tx, ty, tz, p.fireStateFor(tx, ty, tz, 0), HookCauseLava, [3]int32{x, y, z}, changes)
				return
			} else if !registry.BlockOf(state).InTag(registry.TagIDBlocksLavaFireSpread) {
				continue
			} else {
				return
			}
		}
	} else {
		for range 3 {
			tx, tz := x+int32(p.rng.Intn(3)-1), z+int32(p.rng.Intn(3)-1)
			if !p.w.ChunkLoadedAt(tx, tz) {
				return
			}
			if !p.airAt(tx, y+1, tz) || !p.lavaFlammable(tx, y, tz) {
				continue
			}
			p.igniteTo(tx, y+1, tz, p.fireStateFor(tx, y, tz, 0), HookCauseLava, [3]int32{x, y, z}, changes)
		}
	}
}

func (p *Physics) lavaFlammable(x, y, z int32) bool {
	if p.outsideBuildHeight(y) {
		return false
	}
	if !p.w.ChunkLoadedAt(x, z) {
		return false
	}
	return registry.IgnitedByLava(p.w.BlockAt(x, y, z))
}

func (p *Physics) lavaFlammableNeighbours(x, y, z int32) bool {
	for _, d := range [6][3]int32{
		{0, -1, 0}, {0, 1, 0}, {-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 0, 1},
	} {
		if p.lavaFlammable(x+d[0], y+d[1], z+d[2]) {
			return true
		}
	}
	return false
}

func (p *Physics) SetSeed(seed int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rng = rand.New(rand.NewSource(seed))
}

func (p *Physics) fireGoesOut(x, y, z int32, changes *[]BlockChange) {
	if state, ok := p.veto(HookFade, x, y, z, airState, [3]int32{}); ok {
		p.setShaped(x, y, z, state, changes)
	}
}

func (p *Physics) igniteTo(x, y, z int32, fire uint16, cause uint8, from [3]int32, changes *[]BlockChange) {
	if p.listens(HookIgnite) {
		d := HookDecision{Kind: HookIgnite, X: x, Y: y, Z: z, Old: p.w.BlockAt(x, y, z), New: fire, From: from, Cause: cause}
		if p.ask(&d) {
			if d.Cancel && cause == HookCauseSpread && !IsKnownAirState(p.w.BlockAt(x, y, z)) {
				p.setShaped(x, y, z, airState, changes)
			}
			return
		}
	}
	if cause == HookCauseSpread {
		var ok bool
		if fire, ok = p.veto(HookSpread, x, y, z, fire, from); !ok {
			return
		}
	}
	p.setShaped(x, y, z, fire, changes)
}
