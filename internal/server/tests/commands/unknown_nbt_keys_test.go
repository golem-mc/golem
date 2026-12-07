package commands

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestSummonedEntitiesDropKeysVanillaDoesNotRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, nbt, real string }{
		{"pig", `NoAI:1b,saddle:1b,foo:1b`, "NoAI"},
		{"zombie", `NoAI:1b,foo:1b,saddle:1b`, "NoAI"},
		{"marker", `data:{a:1b},foo:1b,saddle:1b`, "data"},
		{"item_display", `billboard:"center",foo:1b,saddle:1b`, "billboard"},
		{"text_display", `billboard:"center",foo:1b,saddle:1b`, "billboard"},
		{"interaction", `width:2f,foo:1b,saddle:1b`, "width"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			cfg := servertest.BlockTestConfig()
			cfg.LevelName = t.TempDir()
			srv, c := servertest.Join(t, cfg, "Op", servertest.OpsListing(t, "Op"))
			servertest.HoldTicks(t, srv)
			c.ChatCommand(fmt.Sprintf(`summon minecraft:%s 5.5 64 5.5 {Tags:["uk"],%s}`, tc.kind, tc.nbt))
			c.ExpectPlay(protocol.IDPlaySystemChat)
			found := func(key string) bool {
				c.ChatCommand("execute if data entity @e[tag=uk,limit=1] " + key)
				msg, ok := protocol.ReadText(protocol.NewReader(c.ExpectPlay(protocol.IDPlaySystemChat)))
				if !ok {
					t.Fatalf("unreadable feedback for %s", key)
				}
				return len(msg.Extra) == 0
			}
			if !found(tc.real) {
				t.Errorf("%s lost its key %s", tc.kind, tc.real)
			}
			for _, key := range []string{"foo", "saddle"} {
				if found(key) {
					t.Errorf("%s kept the key %s that vanilla drops", tc.kind, key)
				}
			}
		})
	}
}
