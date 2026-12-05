package rules

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/registry"
)

var infestedOf, hostOf = func() (*[registry.BlockCount]registry.Block, *[registry.BlockCount]registry.Block) {
	pairs := [...][2]registry.Block{
		{registry.BlockStone, registry.BlockInfestedStone},
		{registry.BlockCobblestone, registry.BlockInfestedCobblestone},
		{registry.BlockStoneBricks, registry.BlockInfestedStoneBricks},
		{registry.BlockMossyStoneBricks, registry.BlockInfestedMossyStoneBricks},
		{registry.BlockCrackedStoneBricks, registry.BlockInfestedCrackedStoneBricks},
		{registry.BlockChiseledStoneBricks, registry.BlockInfestedChiseledStoneBricks},
		{registry.BlockDeepslate, registry.BlockInfestedDeepslate},
	}
	infested, host := new([registry.BlockCount]registry.Block), new([registry.BlockCount]registry.Block)
	for _, p := range pairs {
		infested[p[0]], host[p[1]] = p[1]+1, p[0]+1
	}
	return infested, host
}()

func IsInfestedBlock(b registry.Block) bool { return b < registry.BlockCount && hostOf[b] != 0 }

func IsInfestableHost(state uint16) bool {
	b := registry.BlockOf(state)
	return b < registry.BlockCount && infestedOf[b] != 0
}

func InfestedStateByHost(host uint16) (uint16, bool) {
	return swapBlock(host, infestedOf)
}

func HostStateByInfested(infested uint16) (uint16, bool) {
	return swapBlock(infested, hostOf)
}

func swapBlock(state uint16, to *[registry.BlockCount]registry.Block) (uint16, bool) {
	b := registry.BlockOf(state)
	if b >= registry.BlockCount || to[b] == 0 {
		return 0, false
	}
	return registry.WithPropertiesOf(to[b]-1, state)
}

func InfestationSpawns(tool LootTool) bool {
	return tool.Enchantments["minecraft:silk_touch"] == 0
}

const InfestedChance = float32(0.1)

func InfestedCount(r *rand.Rand) int { return 1 + r.Intn(2) }

func InfestedLaunch(r *rand.Rand, lx, ly, lz float64) (vx, vy, vz float64) {
	const quarter = float32(1.5707964)
	angle := r.Float32()*(quarter-(-quarter)) + -quarter
	x, y, z := float64(float32(lx)*0.3), float64(float32(ly)*0.3*1.5), float64(float32(lz)*0.3)
	sin, cos := math.Sincos(float64(angle))
	return x*cos + z*sin, y, -x*sin + z*cos
}
