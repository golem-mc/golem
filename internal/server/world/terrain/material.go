package terrain

type Material uint8

const (
	Air Material = iota
	Water
	Lava
	Stone
	Bedrock
	Deepslate
	Granite
	Tuff
	CopperOre
	RawCopperBlock
	DeepslateIronOre
	RawIronBlock
	Sulfur
	Cinnabar
	Netherrack
	Basalt
	Blackstone
	SoulSand
	SoulSoil
	Gravel
	WarpedWartBlock
	WarpedNylium
	NetherWartBlock
	CrimsonNylium
	EndStone
	GrassBlock
	Dirt
	CoarseDirt
	Podzol
	Mycelium
	Mud
	Sand
	Sandstone
	RedSand
	RedSandstone
	Terracotta
	WhiteTerracotta
	OrangeTerracotta
	YellowTerracotta
	BrownTerracotta
	RedTerracotta
	LightGrayTerracotta
	PackedIce
	Ice
	SnowBlock
	PowderSnow
	Calcite
	materialCount
)

var materialNames = [materialCount]string{
	"air", "water", "lava", "stone", "bedrock", "deepslate", "granite", "tuff", "copper_ore", "raw_copper_block",
	"deepslate_iron_ore", "raw_iron_block", "sulfur", "cinnabar", "netherrack", "basalt", "blackstone", "soul_sand",
	"soul_soil", "gravel", "warped_wart_block", "warped_nylium", "nether_wart_block", "crimson_nylium", "end_stone",
	"grass_block", "dirt", "coarse_dirt", "podzol", "mycelium", "mud", "sand", "sandstone", "red_sand", "red_sandstone",
	"terracotta", "white_terracotta", "orange_terracotta", "yellow_terracotta", "brown_terracotta", "red_terracotta",
	"light_gray_terracotta", "packed_ice", "ice", "snow_block", "powder_snow", "calcite",
}

func (m Material) Name() string { return materialNames[m] }

func (m Material) IsFluid() bool { return m == Water || m == Lava }

type ColumnBlock uint8

const (
	ColumnAir ColumnBlock = iota
	ColumnFluid
	ColumnDefault
	ColumnOther
)

type SurfaceChunk interface {
	MinY() int32
	MaxY() int32
	Height(localX, localZ int32) int32
	TopFilledY() int32
	Block(x, y, z int32) ColumnBlock
	Set(x, y, z int32, m Material)
}

type Biomes interface {
	Index(path string) int
	At(x, y, z int32) int
	Temperature(biome int, x, y, z, seaLevel int32) float32
}
