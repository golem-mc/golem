package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestInlineLocationPredicateReadsEveryPart(t *testing.T) {
	cfg := packWorld(t)
	srv, c := joinPacks(t, cfg)
	servertest.HoldTicks(t, srv)

	state := func(name string, props map[string]string) uint16 {
		t.Helper()
		s, ok := registry.FindState(name, props)
		if !ok {
			t.Fatalf("no state %s %v", name, props)
		}
		return s
	}
	const y = 290
	srv.SetBlock(20, y, 20, state("minecraft:glowstone", nil))
	srv.SetBlock(20, y, 24, state("minecraft:campfire", map[string]string{"lit": "true"}))
	srv.SetBlock(21, y, 24, state("minecraft:campfire", map[string]string{"lit": "false"}))
	srv.SetBlock(20, y+10, 28, state("minecraft:stone", nil))
	srv.SetBlock(20, y, 32, state("minecraft:water", nil))
	srv.SetBlock(21, y, 32, state("minecraft:water", map[string]string{"level": "1"}))
	srv.SetBlock(20, y, 36, state("minecraft:chest", nil))
	srv.SetBlockEntityTagAt(20, y, 36, "minecraft:chest", nbt.Compound{
		"CustomName": nbt.String("Stash"),
		"components": nbt.Compound{"minecraft:custom_data": nbt.Compound{"a": nbt.Int(1)}},
		"Items": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
			nbt.Compound{"Slot": nbt.Byte(0), "id": nbt.String("minecraft:stick"), "count": nbt.Int(3)},
		}},
	})
	srv.SetBlock(28, y+10, 28, state("minecraft:glass", nil))
	srv.RelightAt(20, 20)

	says := func(at string, predicate string, want bool) {
		t.Helper()
		command := "execute positioned " + at + " if predicate {type:\"minecraft:location_check\",predicate:{" + predicate + "}}"
		if want {
			command += " run say hi"
		}
		c.ChatCommand(command)
		if want {
			if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
				t.Errorf("%q said % X, want the tail's say", command, got)
			}
			return
		}
		if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
			t.Errorf("%q answered % X, want the conditional failure", command, got)
		}
	}

	says("20.5 150 20.5", "", true)
	says("20.5 150 20.5", `dimension:"minecraft:overworld"`, true)
	says("20.5 150 20.5", `dimension:"minecraft:the_nether"`, false)
	says("20.5 150 20.5", `position:{y:{min:100}}`, true)
	says("20.5 50 20.5", `position:{y:{min:100}}`, false)
	says("20.5 50 20.5", `position:{x:{min:20,max:21},y:{max:60}}`, true)

	says("20.5 290.5 20.5", `light:{light:{min:15}}`, true)
	says("20.5 300.5 28.5", `light:{light:{max:7}}`, true)
	says("20.5 290.5 20.5", `light:{light:{max:7}}`, false)

	says("20.5 295.5 28.5", `can_see_sky:false`, true)
	says("20.5 305.5 28.5", `can_see_sky:true`, true)
	says("20.5 295.5 28.5", `can_see_sky:true`, false)
	says("24.5 295.5 28.5", `can_see_sky:true`, true)
	says("28.5 295.5 28.5", `can_see_sky:true`, true)

	c.ChatCommand("execute in minecraft:the_nether run setblock 0 200 0 minecraft:stone")
	c.ExpectPlay(protocol.IDPlaySystemChat)
	c.ChatCommand("execute in minecraft:the_nether positioned 0.5 201 0.5 unless predicate {type:\"minecraft:location_check\",predicate:{can_see_sky:true}} run say hi")
	if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
		t.Errorf("nether can_see_sky said % X, want the tail's say", got)
	}

	says("20.5 291.5 24.5", `smokey:true`, true)
	says("22.5 291.5 24.5", `smokey:true`, false)
	says("22.5 291.5 24.5", `smokey:false`, true)

	says("20.5 290.5 32.5", `fluid:{fluids:"minecraft:water"}`, true)
	says("20.5 290.5 32.5", `fluid:{fluids:"minecraft:lava"}`, false)
	says("20.5 290.5 32.5", `fluid:{fluids:"#minecraft:water"}`, true)
	says("20.5 292.5 32.5", `fluid:{fluids:"minecraft:water"}`, false)
	says("21.5 290.5 32.5", `fluid:{fluids:"minecraft:flowing_water",state:{level:"7"}}`, true)
	says("21.5 290.5 32.5", `fluid:{fluids:"minecraft:water"}`, false)

	says("20.5 290.5 36.5", `block:{blocks:"minecraft:chest",nbt:"{Items:[{id:\"minecraft:stick\"}]}"}`, true)
	says("20.5 290.5 36.5", `block:{nbt:"{Items:[{id:\"minecraft:stone\"}]}"}`, false)
	says("20.5 290.5 32.5", `block:{nbt:"{Items:[{id:\"minecraft:stick\"}]}"}`, false)

	says("20.5 290.5 20.5", `block:{blocks:["minecraft:stone","minecraft:glowstone"]}`, true)
	says("20.5 290.5 24.5", `block:{blocks:["minecraft:stone","minecraft:glowstone"]}`, false)
	says("20.5 290.5 20.5", `block:{blocks:[]}`, false)

	says("20.5 290.5 24.5", `block:{state:{lit:"true"}}`, true)
	says("21.5 290.5 24.5", `block:{state:{lit:"true"}}`, false)
	says("20.5 290.5 20.5", `block:{state:{lit:"true"}}`, false)

	says("20.5 290.5 36.5", `block:{components:{"minecraft:custom_name":"Stash"}}`, true)
	says("20.5 290.5 36.5", `block:{components:{"minecraft:custom_name":"Other"}}`, false)
	says("20.5 290.5 36.5", `block:{components:{"minecraft:custom_data":{a:1}}}`, true)
	says("20.5 290.5 36.5", `block:{components:{"minecraft:custom_data":{a:2}}}`, false)
	says("20.5 290.5 36.5", `block:{predicates:{"minecraft:container":{items:{contains:[{items:"minecraft:stick"}]}}}}`, true)
	says("20.5 290.5 36.5", `block:{predicates:{"minecraft:container":{items:{contains:[{items:"minecraft:diamond"}]}}}}`, false)
	says("20.5 290.5 20.5", `block:{components:{"minecraft:custom_name":"Stash"}}`, false)
	says("20.5 290.5 20.5", `block:{predicates:{"minecraft:container":{}}}`, false)
	says("20.5 290.5 20.5", `block:{components:{},predicates:{}}`, true)

	says("200000.5 150 20.5", `light:{}`, false)
	says("200000.5 150 20.5", `dimension:"minecraft:overworld"`, true)

	for _, tc := range []struct {
		predicate string
		want      bool
	}{
		{`{"minecraft:location":{dimension:"minecraft:overworld"}}`, true},
		{`{"minecraft:entity_type":["minecraft:player","minecraft:zombie"]}`, true},
		{`{"minecraft:entity_type":["minecraft:zombie","minecraft:skeleton"]}`, false},
		{`{"minecraft:entity_type":[]}`, false},
	} {
		command := `execute if predicate {type:"minecraft:entity_properties",entity:"this",predicate:` + tc.predicate + `}`
		if tc.want {
			command += " run say hi"
		}
		c.ChatCommand(command)
		if tc.want {
			if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
				t.Errorf("%q said % X, want the tail's say", command, got)
			}
			continue
		}
		if got := c.ExpectPlay(protocol.IDPlaySystemChat); !bytes.Equal(got, servertest.CommandErrorMessageForTest("commands.execute.conditional.fail")) {
			t.Errorf("%q answered % X, want the conditional failure", command, got)
		}
	}
	c.Disconnect()
}
