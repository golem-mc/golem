package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestInlinePredicatesIgnoreUnknownRecordFields(t *testing.T) {
	cfg := packWorld(t)
	srv, c := joinPacks(t, cfg)
	servertest.HoldTicks(t, srv)

	for _, tc := range []struct {
		predicate string
		want      string
	}{
		{`{type:"entity_properties",entity:"this",predicate:{"minecraft:flags":{is_on_fire:false,zz:1}}}`, "pass"},
		{`{type:"match_tool",predicate:{items:"stone",zz:1}}`, "fail"},
		{`{type:"location_check",predicate:{position:{y:{min:-100},zz:1},zz:1}}`, "pass"},
		{`{type:"entity_properties",entity:"this",predicate:{"minecraft:type_specific/sheep":{sheared:false,zz:1},"minecraft:equipment":{zz:1}}}`, "fail"},
		{`{type:"match_block",blocks:"stone",zz:1}`, "fail"},
		{`{type:"entity_properties",entity:"this",predicate:{"minecraft:zz":1}}`, "error"},
	} {
		command := "execute if predicate " + tc.predicate
		if tc.want == "pass" {
			command += " run say hi"
		}
		c.ChatCommand(command)
		switch tc.want {
		case "pass":
			if got := c.ExpectPlay(protocol.IDPlayDisguisedChat); !bytes.Equal(got, sayPayloadForTest("Testificate", "hi")) {
				t.Errorf("%s said % X, want the say", tc.predicate, got)
			}
		default:
			failed := bytes.Equal(c.ExpectPlay(protocol.IDPlaySystemChat), servertest.CommandErrorMessageForTest("commands.execute.conditional.fail"))
			if failed != (tc.want == "fail") {
				t.Errorf("%s: conditional failure = %v, want %s", tc.predicate, failed, tc.want)
			}
		}
	}
}
