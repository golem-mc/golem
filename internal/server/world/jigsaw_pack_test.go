package world

import (
	"bytes"
	"compress/gzip"
	"testing"

	"github.com/golem-mc/golem/nbt"
)

func packTestTemplate(t *testing.T, height int32) []byte {
	t.Helper()
	raw, err := nbt.Encode("", nbt.Compound{
		"size":    nbt.List{Elem: nbt.TypeInt, Items: []nbt.Tag{nbt.Int(1), nbt.Int(height), nbt.Int(1)}},
		"palette": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{nbt.Compound{"Name": nbt.String("minecraft:gold_block")}}},
		"blocks": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{nbt.Compound{
			"pos": nbt.List{Elem: nbt.TypeInt, Items: []nbt.Tag{nbt.Int(0), nbt.Int(0), nbt.Int(0)}}, "state": nbt.Int(0)}}},
		"DataVersion": nbt.Int(4440),
	})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return buf.Bytes()
}

// TestPackTemplatePoolReplacesVanillaPool checks that a pack's template pool
// of a vanilla id is what a vanilla structure starts from, and that removing
// the pack brings the vanilla pool back.
func TestPackTemplatePoolReplacesVanillaPool(t *testing.T) {
	const pool = "minecraft:village/plains/town_centers"
	start := func() string {
		def := jigsawStructureNamed("minecraft:village_plains")
		if def == nil || len(def.startPool.templates) == 0 {
			t.Fatal("the plains village has no start templates")
		}
		return def.startPool.templates[0].template.id
	}
	before := start()
	tiny := packTestTemplate(t, 1)
	t.Cleanup(func() { ApplyPackWorldgen(PackWorldgen{}) })
	ApplyPackWorldgen(PackWorldgen{
		TemplatePools: map[string][]byte{pool: []byte(`{"fallback":"minecraft:empty","elements":[{"weight":1,"element":{
			"element_type":"minecraft:single_pool_element","location":"test:tiny","processors":{"processors":[]},"projection":"rigid"}}]}`)},
		Template: func(id string) ([]byte, bool) { return tiny, id == "test:tiny" },
	})
	if got := start(); got != "test:tiny" {
		t.Errorf("the plains village starts from %s with the pack's pool, want test:tiny", got)
	}
	ApplyPackWorldgen(PackWorldgen{})
	if got := start(); got != before {
		t.Errorf("the plains village starts from %s without the pack, want %s", got, before)
	}
}

func TestPackTemplatePoolMaximumHeight(t *testing.T) {
	templates := map[string][]byte{
		"test:short":    packTestTemplate(t, 1),
		"test:medium":   packTestTemplate(t, 3),
		"test:tall":     packTestTemplate(t, 5),
		"test:excluded": packTestTemplate(t, 9),
	}
	t.Cleanup(func() { ApplyPackWorldgen(PackWorldgen{}) })
	ApplyPackWorldgen(PackWorldgen{
		TemplatePools: map[string][]byte{
			"test:pool": []byte(`{"fallback":"test:fallback","elements":[
				{"weight":1,"element":{"element_type":"minecraft:empty_pool_element"}},
				{"weight":3,"element":{"element_type":"minecraft:list_pool_element","projection":"rigid","elements":[
					{"element_type":"minecraft:single_pool_element","location":"test:short","processors":{"processors":[]}},
					{"element_type":"minecraft:single_pool_element","location":"test:medium","processors":{"processors":[]}}]}},
				{"weight":0,"element":{"element_type":"minecraft:single_pool_element","location":"test:excluded","processors":{"processors":[]},"projection":"rigid"}}
			]}`),
			"test:fallback": []byte(`{"fallback":"test:pool","elements":[
				{"weight":1,"element":{"element_type":"minecraft:single_pool_element","location":"test:tall","processors":{"processors":[]},"projection":"rigid"}}
			]}`),
			"test:feature": []byte(`{"fallback":"minecraft:empty","elements":[
				{"weight":1,"element":{"element_type":"minecraft:feature_pool_element","feature":"minecraft:pile_hay","projection":"rigid"}}
			]}`),
		},
		Template: func(id string) ([]byte, bool) {
			data, ok := templates[id]
			return data, ok
		},
	})
	for id, want := range map[string]int32{"test:pool": 3, "test:fallback": 5, "test:feature": 0} {
		pool, _, err := jigsawPoolGraph(id)
		if err != nil {
			t.Fatal(err)
		}
		if got := pool.maxSize(); got != want {
			t.Errorf("%s max height = %d, want %d", id, got, want)
		}
	}
}

// TestPackStructureSetRefusesConcentricRings checks that a pack set other
// than random_spread is skipped with an error rather than read.
func TestPackStructureSetRefusesConcentricRings(t *testing.T) {
	_, err := packStructureSet("test:rings", []byte(`{"structures":[{"structure":"minecraft:village_plains","weight":1}],
		"placement":{"type":"minecraft:concentric_rings","distance":32,"spread":3,"count":128}}`), func(string) bool { return true })
	if err == nil {
		t.Fatal("a concentric_rings pack set was read")
	}
}
