package rules

func UnderSpawnProtection(x, z, spawnX, spawnZ int32, radius int) bool {
	if radius <= 0 {
		return false
	}
	dx := max(x-spawnX, spawnX-x)
	dz := max(z-spawnZ, spawnZ-z)
	return int64(max(dx, dz)) <= int64(radius)
}
