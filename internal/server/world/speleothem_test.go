package world

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

func TestSpeleothemProviders(t *testing.T) {
	for _, tc := range []struct {
		name, doc string
		integer   bool
		want      float32
	}{
		{"constant", `{"value":0.25}`, false, .25},
		{"normal lower clamp", `{"value":{"type":"clamped_normal","mean":-20,"deviation":0,"min":0.2,"max":0.8}}`, false, .2},
		{"normal upper clamp", `{"value":{"type":"clamped_normal","mean":20,"deviation":0,"min":0.2,"max":0.8}}`, false, .8},
		{"normal interior", `{"value":{"type":"clamped_normal","mean":0.45,"deviation":0,"min":0.2,"max":0.8}}`, false, .45},
		{"integer truncates", `{"value":{"type":"clamped_normal","mean":-1.75,"deviation":0,"min_inclusive":-3,"max_inclusive":3}}`, true, -1},
		{"integer lower clamp", `{"value":{"type":"clamped_normal","mean":-20,"deviation":0,"min_inclusive":-3,"max_inclusive":3}}`, true, -3},
		{"integer upper clamp", `{"value":{"type":"clamped_normal","mean":20,"deviation":0,"min_inclusive":-3,"max_inclusive":3}}`, true, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rng, reference := levelgen.NewWorldgenRandom(42), levelgen.NewWorldgenRandom(42)
			v := parseJSON(tc.doc)["value"]
			var got float32
			if tc.integer {
				got = float32(compileInt(v)(rng))
			} else {
				got = compileFloatIn(v, 0, 2)(rng)
			}
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			if tc.name != "constant" {
				reference.NextGaussian()
			}
			if rng.NextLong() != reference.NextLong() {
				t.Fatal("provider consumed the wrong random draws")
			}
		})
	}
}

func TestInlineFeatureProviderSamples(t *testing.T) {
	// Vanilla 26.3's providers on WorldgenRandom(XoroshiroRandomSource(42)).
	rng := levelgen.NewWorldgenRandom(42)
	integer := parseJSON(`{"type":"very_biased_to_bottom","min_inclusive":1,"max_inclusive":16}`)
	sampleInt := compileIntIn(integer, 1, 16)
	for i, want := range []int32{9, 4, 3, 2, 1, 1, 2, 1} {
		if got := sampleInt(rng); got != want {
			t.Fatalf("very_biased_to_bottom sample %d = %d, want %d", i, got, want)
		}
	}
	if got := rng.NextLong(); got != 4201280759376602848 {
		t.Fatalf("random stream after integer samples yielded %d", got)
	}

	rng = levelgen.NewWorldgenRandom(42)
	float := parseJSON(`{"type":"trapezoid","min":0,"max":2,"plateau":0.5}`)
	sampleFloat := compileFloatIn(float, 0, 2)
	for i, want := range []uint32{0x3f9d7a06, 0x3f700a26, 0x3f873e62, 0x3f50a379} {
		if got := math.Float32bits(sampleFloat(rng)); got != want {
			t.Fatalf("trapezoid float sample %d = %#x, want %#x", i, got, want)
		}
	}
	if got := rng.NextLong(); got != -9216016241610066487 {
		t.Fatalf("random stream after float samples yielded %d", got)
	}
}
