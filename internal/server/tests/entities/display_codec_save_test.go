package entities

import (
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestDisplayEntitiesSaveTheirFieldsThroughTheCodecs(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Summoner", servertest.OpsListing(t, "Summoner"))

	cases := []struct{ kind, tag, key, want string }{
		{"item_display", `{item_display:"HEAD"}`, "item_display", `"none"`},
		{"item_display", `{item_display:"bogus"}`, "item_display", `"none"`},
		{"text_display", `{alignment:"LEFT"}`, "alignment", `"center"`},
		{"text_display", `{alignment:"bogus"}`, "alignment", `"center"`},
		{"text_display", `{background:"red"}`, "background", `1073741824`},
		{"block_display", `{billboard:"CENTER"}`, "billboard", `"fixed"`},
		{"block_display", `{brightness:{sky:20,block:5}}`, "brightness", ""},
		{"block_display", `{brightness:{sky:5}}`, "brightness", ""},
		{"block_display", `{brightness:{sky:15,block:5}}`, "brightness", `{sky: 15, block: 5}`},
	}
	for i, tc := range cases {
		id := "case" + strconv.Itoa(i)
		tag := "{Tags:[\"" + id + "\"]," + strings.TrimPrefix(tc.tag, "{")
		c.ChatCommand("summon " + tc.kind + " ~ ~ ~ " + tag)
	}
	for i, tc := range cases {
		sel := `@e[tag=case` + strconv.Itoa(i) + `,limit=1]`
		if tc.want == "" {
			if got := awaitEntityDataCompound(t, srv, c, sel); strings.Contains(got, "brightness") {
				t.Errorf("%s %s saved brightness: %s", tc.kind, tc.tag, got)
			}
			continue
		}
		if got := awaitEntityDataCompound(t, srv, c, sel, tc.key); got != tc.want {
			t.Errorf("%s %s: %s = %s, want %s", tc.kind, tc.tag, tc.key, got, tc.want)
		}
	}
}
