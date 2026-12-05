package entity

import (
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type World interface {
	BlockAt(x, y, z int32) uint16
	BlocksIn(x0, y0, z0, x1, y1, z1 int32, buf []uint16) []uint16
	MovingPistonBoxes(x, y, z int32) []world.CollisionBox
	ShulkerBoxBoxes(state uint16, x, y, z int32) []world.CollisionBox
	PlacementSurvives(state uint16, x, y, z int32) bool
	DimensionName() string
	MinY() int32
	InBorder(x, z int32) bool
	InBorderBox(minX, minZ, maxX, maxZ float64) bool
	BorderEdges() (minX, minZ, maxX, maxZ float64, ok bool)
	MaxY() int32
	SkyLightAt(x, y, z int32) uint8
	MaxLocalRawLightAt(x, y, z int32) uint8
	AmbientLight() float32
	IsRaining() bool
	BoolRule(id world.GameRuleIndex) bool
	RainingAt(x, y, z int32) bool
	PrecipitatesAt(x, y, z int32) bool
	InClouds(x, y, z, height float64) bool
	BrightOutside() bool
	DarkOutside() bool
	IsThundering() bool
	ClockTime(clock string) (worldAge, total int64, ok bool)
	EnvironmentFloat(attribute string, x, y, z float64) float32
	EnvironmentColor(attribute string, x, y, z float64) registry.EnvColor
	LootReads() world.LootReads
	MonstersBurn(x, y, z float64) bool
	PiglinsZombify(x, y, z float64) bool
	SnowGolemMelts(x, y, z int32) bool
	SnowLayerSurvives(x, y, z int32) bool
	IsAirAt(x, y, z int32) bool
	MobGriefing() bool
	TurtleEggsIn(x0, y0, z0, x1, y1, z1 int32) bool
	Survives(x, y, z int32, state uint16) bool
	MaxEntityCramming() int32
	Difficulty() uint8
	FastLava() bool
	SeaLevel() int32
	NoLeavesHeight(x, z int32) int32
	MotionBlockingHeight(x, z int32) int32
	BeesStayInHive(x, y, z int32) bool
	CatGiftChance(x, y, z float64) float32
	BeehiveOccupants(x, y, z int32) (n int, ok bool)
	BeehiveCells(x, y, z, r int32) [][3]int32
}

type BodyWorld interface {
	World
	BodyBoxes(box AABB) []AABB
}
