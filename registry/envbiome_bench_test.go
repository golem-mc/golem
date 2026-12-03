package registry

import "testing"

const benchEnvAttr = "minecraft:gameplay/snow_golem_melts"

// BenchmarkEnvBiomeFloat is the per-tick positional lookup a snow golem makes,
// over the generated tables and over a pack override.
func BenchmarkEnvBiomeFloat(b *testing.B) {
	run := func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, ok := EnvBiomeFloat("minecraft:desert", benchEnvAttr); !ok {
				b.Fatal("no entry")
			}
		}
	}
	b.Run("default", run)
	b.Run("packed", func(b *testing.B) {
		ApplyPackBiomeEnvAttributes(map[string]map[string]EnvFloatEntry{
			"minecraft:desert": {benchEnvAttr: {Op: EnvOverride, Value: 1, Alpha: 1}},
		})
		b.Cleanup(func() { ApplyPackBiomeEnvAttributes(nil) })
		run(b)
	})
}
