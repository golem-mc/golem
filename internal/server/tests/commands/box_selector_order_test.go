package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// TestBoxSelectorListsEntitiesInSectionOrder: a selector with a position box
// visits entities section by section, not in entity ID order.
// vanilla: EntitySectionStorage.forEachAccessibleNonEmptySection
func TestBoxSelectorListsEntitiesInSectionOrder(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Op", servertest.OpsListing(t, "Op"))
	srv.RunLine("forceload add 384 1136 424 1160")
	for i, e := range []struct {
		typ  string
		x, z int
	}{
		{"zombie", 400, 1150}, {"minecart", 399, 1150}, {"pig", 398, 1151}, {"armor_stand", 401, 1149},
		{"item", 402, 1150}, {"cow", 400, 1146}, {"marker", 399, 1146}, {"zombie", 395, 1152},
		{"oak_boat", 400, 1152}, {"chicken", 416, 1150}, {"arrow", 400, 1150},
	} {
		nbt := fmt.Sprintf(`Tags:["q"],CustomName:"n%d"`, i)
		switch e.typ {
		case "item":
			nbt += `,Item:{id:"minecraft:stone",count:1}`
		case "marker", "item_display":
		default:
			nbt += `,NoAI:1b,NoGravity:1b`
		}
		srv.RunLine(fmt.Sprintf(`summon minecraft:%s %d.5 -60 %d.5 {%s}`, e.typ, e.x, e.z, nbt))
	}
	servertest.HoldTicks(t, srv)
	list := func(sel string) string {
		srv.RunLine("data remove storage a:o l")
		srv.RunLine("execute as " + sel + " run data modify storage a:o l append from entity @s CustomName")
		var out string
		for _, line := range srv.RunLine("data get storage a:o l") {
			out += line.Plain()
		}
		var names []string
		for _, f := range strings.FieldsFunc(out, func(r rune) bool { return r == ' ' || r == '[' || r == ']' || r == ',' || r == '"' || r == '\'' }) {
			if strings.HasPrefix(f, "n") && len(f) <= 3 {
				names = append(names, f)
			}
		}
		return strings.Join(names, " ")
	}
	const at = "x=400,y=-60,z=1150"
	for _, tc := range []struct{ sel, want string }{
		{"@e[tag=q," + at + ",distance=..20]", "n1 n2 n6 n7 n0 n3 n4 n5 n10 n8 n9"},
		{"@e[tag=q,x=390,y=-61,z=1140,dx=30,dy=3,dz=20]", "n1 n2 n6 n7 n0 n3 n4 n5 n10 n8 n9"},
		{"@e[tag=q," + at + ",distance=..20,limit=2]", "n1 n2"},
	} {
		if got := list(tc.sel); got != tc.want {
			t.Errorf("%s listed %q, want %q", tc.sel, got, tc.want)
		}
	}
}
