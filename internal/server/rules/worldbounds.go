package rules

func InWorldBoundsHorizontal(x, z int32) bool {
	return x >= -worldBorderLimit && z >= -worldBorderLimit && x < worldBorderLimit && z < worldBorderLimit
}
