package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestEntityComponentsPredicateMatchesEnumVariantsAndCustomData(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, _ := servertest.Join(t, cfg, "Alice")
	servertest.HoldTicks(t, srv)

	for _, summon := range []string{
		`fox 6.5 -60 6.5 {Tags:[zs],Type:"snow"}`,
		`parrot 8.5 -60 6.5 {Tags:[zp],Variant:2}`,
		`horse 10.5 -60 6.5 {Tags:[zh],Variant:2}`,
		`llama 12.5 -60 6.5 {Tags:[zl],Variant:1}`,
		`pig 14.5 -60 6.5 {Tags:[zg],data:{a:1b,b:"x"}}`,
	} {
		srv.RunRconLine("summon " + summon)
	}

	for _, tc := range []struct {
		tag, predicate string
		want           bool
	}{
		{"zs", `components:{"minecraft:fox/variant":"snow"}`, true},
		{"zs", `components:{"minecraft:fox/variant":"red"}`, false},
		{"zp", `components:{"minecraft:parrot/variant":"green"}`, true},
		{"zh", `components:{"minecraft:horse/variant":"chestnut"}`, true},
		{"zl", `components:{"minecraft:llama/variant":"white"}`, true},
		{"zg", `components:{"minecraft:custom_data":{a:1b,b:"x"}}`, true},
		{"zg", `components:{"minecraft:custom_data":{a:1,b:"x"}}`, false},
		{"zg", `predicates:{"minecraft:custom_data":{a:1b}}`, true},
		{"zg", `predicates:{"minecraft:custom_data":{a:1}}`, false},
		{"zg", `predicates:{"minecraft:custom_data":"{b:\"x\"}"}`, true},
	} {
		out := srv.RunRconLine(`execute as @e[tag=` + tc.tag + `,limit=1] if predicate {type:"minecraft:entity_properties",entity:"this",predicate:{` + tc.predicate + `}}`)
		passed := len(out) == 1 && out[0].Translate == "commands.execute.conditional.pass"
		if passed != tc.want {
			t.Errorf("%s %s: passed %v, want %v (%+v)", tc.tag, tc.predicate, passed, tc.want, out)
		}
	}
}
