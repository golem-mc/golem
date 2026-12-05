package commands

import (
	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func TestSummonFeedbackKeepsObjectName(t *testing.T) {
	t.Parallel()
	c := dataWorld(t, "Testificate")
	for _, tc := range []struct{ name, want string }{
		{`{player:"Steve"}`, "Steve"},
		{`[{player:"Alex"}]`, "Alex"},
		{`{text:"",extra:[{sprite:"item/diamond"}]}`, "item/diamond"},
		{`{player:"Steve",bold:1b}`, "Steve"},
		{`{object:"bogus"}`, ""},
		{`{player:5}`, ""},
		{`{sprite:"nonsense!!"}`, ""},
	} {
		c.ChatCommand(`summon minecraft:marker 2.5 64 2.5 {CustomName:` + tc.name + `}`)
		feedback := c.ExpectPlay(protocol.IDPlaySystemChat)
		if tc.want == "" {
			if !bytes.Contains(feedback, []byte("entity.minecraft.marker")) {
				t.Errorf("summon %s feedback = % X, want the entity type name", tc.name, feedback)
			}
			continue
		}
		if bytes.Contains(feedback, []byte("entity.minecraft.marker")) || !bytes.Contains(feedback, []byte(tc.want)) {
			t.Errorf("summon %s feedback = % X, want %q", tc.name, feedback, tc.want)
		}
	}
	c.Disconnect()
}
