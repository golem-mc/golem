package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestAirItemsPredicateMatchesEmptyStack(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, _ := servertest.Join(t, cfg, "Alice")
	servertest.HoldTicks(t, srv)

	srv.RunRconLine("setblock 4 -60 4 chest")
	srv.RunRconLine("item replace block 4 -60 4 container.0 with stone")
	srv.RunRconLine("summon armor_stand 6.5 -60 6.5 {Tags:[zs]}")

	const stand = "execute as @e[tag=zs,limit=1] if predicate {type:\"minecraft:entity_properties\",entity:\"this\",predicate:{equipment:{mainhand:{items:%s}}}}"
	for _, items := range []string{`"minecraft:air"`, `["minecraft:air","minecraft:stone"]`} {
		out := srv.RunRconLine(fmt.Sprintf(stand, items))
		if len(out) != 1 || out[0].Translate != "commands.execute.conditional.pass" {
			t.Errorf("items %s: %+v", items, out)
		}
	}
	out := srv.RunRconLine(`item replace block 4 -60 4 {type:"filtered",slot_source:{type:"slot_range",slots:"container.*"},item_filter:{items:"minecraft:air"}} with gold_ingot`)
	if len(out) != 1 || out[0].Translate != "commands.item.block.replace.success.known_item" {
		t.Fatalf("filtered replace: %+v", out)
	}
	out = srv.RunRconLine("data get block 4 -60 4 Items[{Slot:1b}].id")
	if len(out) != 1 || out[0].Translate != "commands.data.block.query" {
		t.Errorf("slot 1 should hold the ingot: %+v", out)
	}
}
