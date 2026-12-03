package world

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// placeEndSpike builds the pillars whose centre lies in the origin's chunk,
// each with its crystal. An empty spike list is the level's own ten.
// vanilla: EndSpikeFeature.place
func (r *decorRegion) placeEndSpike(p [3]int32, spikes []endPillar, invulnerable bool, beamTarget *[3]int32) bool {
	if len(spikes) == 0 {
		t, ok := r.src.(*liveTerrain)
		if !ok {
			panic(unported("end_spike outside a live region"))
		}
		all := endSpikes(t.w.SeedValue())
		spikes = all[:]
	}
	for _, s := range spikes {
		if s.x>>4 != p[0]>>4 || s.z>>4 != p[2]>>4 {
			continue
		}
		placeSpike(s, r.minY, r.set)
		pos := func(x, y, z float64) nbt.List {
			return nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(x), nbt.Double(y), nbt.Double(z)}}
		}
		crystal := nbt.Compound{
			"id":  nbt.String("minecraft:end_crystal"),
			"Pos": pos(float64(s.x)+0.5, float64(s.top+1), float64(s.z)+0.5),
			"Rotation": nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{
				nbt.Float(r.rng.NextFloat() * 360), nbt.Float(0),
			}},
			"ShowBottom": nbt.Byte(1),
		}
		if invulnerable {
			crystal["Invulnerable"] = nbt.Byte(1)
		}
		if beamTarget != nil {
			crystal["beam_target"] = nbt.IntArray{beamTarget[0], beamTarget[1], beamTarget[2]}
		}
		pr := r.protoAt(s.x, s.z)
		pr.entities = append(pr.entities, protoEntity{x: s.x & 15, y: s.top + 1 - r.minY, z: s.z & 15, tag: crystal})
	}
	return true
}

// parseEndSpike reads EndSpikeFeature's configuration.
func parseEndSpike(cfg jobj) featureFn {
	jonly(cfg, "spikes", "crystal_invulnerable", "crystal_beam_target")
	var spikes []endPillar
	for _, v := range cfg.arr("spikes") {
		s := jobjOf(v)
		jonly(s, "centerX", "centerZ", "radius", "height", "guarded")
		spikes = append(spikes, endPillar{
			x: jint(s["centerX"]), z: jint(s["centerZ"]), radius: jint(s["radius"]),
			top: jint(s["height"]), guarded: s.flagOr("guarded", false),
		})
	}
	invulnerable := cfg.flagOr("crystal_invulnerable", false)
	var beam *[3]int32
	if cfg.has("crystal_beam_target") {
		v := jvecAt(cfg, "crystal_beam_target")
		beam = &v
	}
	return func(r *decorRegion, p [3]int32) bool { return r.placeEndSpike(p, spikes, invulnerable, beam) }
}

// parseEndGateway reads EndGatewayFeature's configuration and places the
// gateway with its cage of bedrock.
// vanilla: EndGatewayFeature.place
func parseEndGateway(cfg jobj) featureFn {
	jonly(cfg, "exit", "exact")
	var exit *[3]int32
	if cfg.has("exit") {
		v := jvecAt(cfg, "exit")
		exit = &v
	}
	exact := cfg.flag("exact")
	return func(r *decorRegion, p [3]int32) bool {
		for _, c := range EndGatewayPortalCells(p[0], p[1], p[2]) {
			r.set(c.X, c.Y, c.Z, c.State)
		}
		r.placeBlockEntity(p[0], p[1], p[2], EndGatewayState, endGatewayTag(p[0], p[1], p[2], exit, exact))
		return true
	}
}

func placeEndIsland(r *decorRegion, p [3]int32) bool {
	endStone := registry.BlockEndStone.DefaultState()
	endIslandCells(r.rng, p[0], p[1], p[2], func(x, y, z int32) { r.set(x, y, z, endStone) })
	return true
}

func placeEndPlatformAt(r *decorRegion, p [3]int32) bool {
	placeEndPlatform(p[0], p[1], p[2], registry.BlockObsidian.DefaultState(), r.set)
	return true
}

func parseEndPodium(cfg jobj) featureFn {
	jonly(cfg, "active")
	active := cfg.flagOr("active", false)
	return func(r *decorRegion, p [3]int32) bool {
		PlaceEndPodium(p[0], p[1], p[2], active, r.set)
		return true
	}
}
