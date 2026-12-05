package levelgen

type NetherBiome uint8

const (
	NetherWastes NetherBiome = iota
	SoulSandValley
	CrimsonForest
	WarpedForest
	BasaltDeltas
)

func quantizeCoord(v float32) int64 {
	return int64(float32(v * 10000))
}
