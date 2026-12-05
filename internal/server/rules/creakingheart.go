package rules

import (
	"math"
	"math/rand"
)

const (
	CreakingPlayerRange = 32.0

	CreakingTooFar = 34.0

	CreakingGraceTicks = 30

	CreakingTrailTicks  = 100
	CreakingTrailStream = 50

	CreakingHurtParticles = 20

	CreakingTrailOrange int32 = 16545810
	CreakingTrailGray   int32 = 0x5F5F5F

	creakingTrailBase     = 10
	creakingTrailVariance = 40
)

func CreakingHeartOutput(distance float64) int {
	return 15 - int(math.Floor(math.Min(math.Max(distance, 0), CreakingPlayerRange)/CreakingPlayerRange*15))
}

func CreakingProtectorKept(nightActive, persistent bool, distance float64, stuck bool) bool {
	return (nightActive || persistent) && distance <= CreakingTooFar && !stuck
}

func CreakingMaySpawn(awake, spawningMonsters, peaceful bool) bool {
	return awake && spawningMonsters && !peaceful
}

type CreakingTrailPoint struct {
	X, Y, Z, ToX, ToY, ToZ float64
	Ticks                  int32
}

func CreakingTrail(rng *rand.Rand, boxMin, boxMax, heart [3]float64, towardsCreaking bool) CreakingTrailPoint {
	var from, to [3]float64
	for i := range 3 {
		from[i] = boxMin[i] + rng.Float64()*(boxMax[i]-boxMin[i])
	}
	for i := range 3 {
		to[i] = heart[i] + rng.Float64()
	}
	ticks := int32(rng.Intn(creakingTrailVariance) + creakingTrailBase)
	if towardsCreaking {
		from, to = to, from
	}
	return CreakingTrailPoint{from[0], from[1], from[2], to[0], to[1], to[2], ticks}
}

func CreakingHurtSound(emitter int32, target, heart [3]float64) (x, y, z int32, volume float32) {
	progress := 0.2 + 0.8*float64(CreakingTrailTicks-emitter)/CreakingTrailTicks
	at := [3]float64{}
	for i := range 3 {
		at[i] = (heart[i]-target[i])*progress + target[i]
	}
	volume = float32(emitter)/2/CreakingTrailTicks + 0.5
	return int32(math.Floor(at[0])), int32(math.Floor(at[1])), int32(math.Floor(at[2])), volume
}
