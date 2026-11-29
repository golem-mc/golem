package world

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

// blockBlobConfig is BlockBlobFeature's configuration.
type blockBlobConfig struct {
	state    uint16
	canPlace blockPred
}

// placeBlockBlob sinks the origin to the first column the predicate accepts,
// then stamps three drifting blobs of the state.
// vanilla: BlockBlobFeature.place
func (r *decorRegion) placeBlockBlob(p [3]int32, c *blockBlobConfig) bool {
	x, y, z := p[0], p[1], p[2]
	for y > r.minY+3 && !c.canPlace(r, [3]int32{x, y - 1, z}) {
		y--
	}
	if y <= r.minY+3 {
		return false
	}
	for range 3 {
		xr, yr, zr := r.rng.NextIntN(2), r.rng.NextIntN(2), r.rng.NextIntN(2)
		tr := float32(float32(xr+yr+zr)*0.333) + 0.5
		for dx := -xr; dx <= xr; dx++ {
			for dy := -yr; dy <= yr; dy++ {
				for dz := -zr; dz <= zr; dz++ {
					if float64(dx*dx+dy*dy+dz*dz) <= float64(tr*tr) {
						r.set(x+dx, y+dy, z+dz, c.state)
					}
				}
			}
		}
		x += -1 + r.rng.NextIntN(2)
		y -= r.rng.NextIntN(2)
		z += -1 + r.rng.NextIntN(2)
	}
	return true
}

// replaceBlobsConfig is ReplaceBlobsConfiguration: target is the state a blob
// replaces, by block.
type replaceBlobsConfig struct {
	target, state uint16
	radius        intProvider
}

// placeReplaceBlobs replaces every target block within a Manhattan ball
// around the first one below the origin.
// vanilla: ReplaceBlobsFeature.place
func (r *decorRegion) placeReplaceBlobs(p [3]int32, c *replaceBlobsConfig) bool {
	x, z := p[0], p[2]
	y := min(max(p[1], r.minY+1), r.minY+r.height-1)
	target := registry.BlockOf(c.target)
	for ; y > r.minY+1; y-- {
		if registry.BlockOf(r.get(x, y, z)) == target {
			break
		}
	}
	if y <= r.minY+1 {
		return false
	}
	rx, ry, rz := c.radius(r.rng), c.radius(r.rng), c.radius(r.rng)
	limit := max(rx, ry, rz)
	placed := false
	for dx := -rx; dx <= rx; dx++ {
		for dy := -ry; dy <= ry; dy++ {
			for dz := -rz; dz <= rz; dz++ {
				if absInt32(dx)+absInt32(dy)+absInt32(dz) > limit {
					continue
				}
				if registry.BlockOf(r.get(x+dx, y+dy, z+dz)) == target {
					r.set(x+dx, y+dy, z+dz, c.state)
					placed = true
				}
			}
		}
	}
	return placed
}

// placeScatteredOre tries up to size tries around the origin, each placing
// the first target that accepts the block, with the air-exposure roll.
// vanilla: ScatteredOreFeature.place
func (r *decorRegion) placeScatteredOre(p [3]int32, c *oreConfig) bool {
	rng := r.rng
	tries := rng.NextIntN(c.size + 1)
	offset := func(reach int32) int32 {
		return int32(math.Floor(float64((rng.NextFloat()-rng.NextFloat())*float32(reach)) + 0.5))
	}
	placed := false
	for i := range tries {
		reach := min(i, 7)
		x, y, z := p[0]+offset(reach), p[1]+offset(reach), p[2]+offset(reach)
		if r.tryOre(x, y, z, c) {
			placed = true
		}
	}
	return placed
}

// placeVoidStartPlatform is the void world's spawn platform: a stone square
// of radius 16 around (8, y+3, 8) with cobblestone at its centre, only in the
// chunks within one of chunk (0, 0); elsewhere it succeeds and writes nothing.
// vanilla: VoidStartPlatformFeature.place
func (r *decorRegion) placeVoidStartPlatform(p [3]int32) bool {
	cx, cz := p[0]>>4, p[2]>>4
	if max(absInt32(cx), absInt32(cz)) > 1 {
		return true
	}
	y := p[1] + 3
	stone, cobble := registry.BlockStone.DefaultState(), registry.BlockCobblestone.DefaultState()
	for z := cz * 16; z <= cz*16+15; z++ {
		for x := cx * 16; x <= cx*16+15; x++ {
			if max(absInt32(8-x), absInt32(8-z)) > 16 {
				continue
			}
			if x == 8 && z == 8 {
				r.set(x, y, z, cobble)
			} else {
				r.set(x, y, z, stone)
			}
		}
	}
	return true
}

func parseBlockBlob(cfg jobj) featureFn {
	jonly(cfg, "state", "can_place_on")
	c := &blockBlobConfig{state: compileBlockState(cfg["state"]), canPlace: compilePred(cfg["can_place_on"])}
	return func(r *decorRegion, p [3]int32) bool { return r.placeBlockBlob(p, c) }
}

func parseReplaceBlobs(cfg jobj) featureFn {
	jonly(cfg, "radius", "state", "target")
	c := &replaceBlobsConfig{target: compileBlockState(cfg["target"]), state: compileBlockState(cfg["state"]), radius: compileInt(cfg["radius"])}
	return func(r *decorRegion, p [3]int32) bool { return r.placeReplaceBlobs(p, c) }
}

func parseDelta(cfg jobj) featureFn {
	jonly(cfg, "contents", "rim", "size", "rim_size")
	c := &deltaConfig{
		contents: compileBlockState(cfg["contents"]), rim: compileBlockState(cfg["rim"]),
		size: compileInt(cfg["size"]), rimSize: compileInt(cfg["rim_size"]),
	}
	return func(r *decorRegion, p [3]int32) bool { return r.placeDelta(p, c) }
}

// parseScatteredOre reads ScatteredOreConfiguration.
func parseScatteredOre(cfg jobj) featureFn {
	jonly(cfg, "size", "discard_chance_on_air_exposure", "targets")
	c := &oreConfig{size: cfg.integer("size"), discard: float32(cfg.num("discard_chance_on_air_exposure"))}
	for _, t := range cfg.arr("targets") {
		t := jobjOf(t)
		c.targets = append(c.targets, oreTarget{test: compileOreRule(t.obj("target")), state: compileBlockState(t["state"])})
	}
	return func(r *decorRegion, p [3]int32) bool { return r.placeScatteredOre(p, c) }
}

// featureClimate is the climate of the biome at a block, in a live region or
// the overworld's decoration.
func featureClimate(r *decorRegion, x, y, z int32) registry.BiomeClimate {
	if t, ok := r.src.(*liveTerrain); ok {
		return t.w.Biome(x, y, z).Climate()
	}
	return overworldBiomeIDs[r.src.biomeIndex(r, x, y, z)].Climate()
}
