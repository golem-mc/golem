package commands

import (
	"fmt"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestBoxSelectorListsEntitiesInSectionOrder(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Op", servertest.OpsListing(t, "Op"))
	servertest.HoldTicks(t, srv)
	for i, e := range []struct {
		typ  string
		x, z int
	}{
		{"zombie", 16, 14}, {"minecart", 15, 14}, {"pig", 14, 15}, {"armor_stand", 17, 13},
		{"item", 18, 14}, {"cow", 16, 10}, {"marker", 15, 10}, {"zombie", 11, 16},
		{"oak_boat", 16, 16}, {"chicken", 32, 14}, {"arrow", 16, 14},
	} {
		nbt := fmt.Sprintf(`Tags:["q"],CustomName:"n%d"`, i)
		switch e.typ {
		case "item":
			nbt += `,Item:{id:"minecraft:stone",count:1}`
		case "marker", "item_display":
		default:
			nbt += `,NoAI:1b,NoGravity:1b`
		}
		srv.RunLine(fmt.Sprintf(`summon minecraft:%s %d.5 68 %d.5 {%s}`, e.typ, e.x, e.z, nbt))
	}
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
	const at = "x=16,y=68,z=14"
	for _, tc := range []struct{ sel, want string }{
		{"@e[tag=q," + at + ",distance=..20]", "n1 n2 n6 n7 n0 n3 n4 n5 n10 n8 n9"},
		{"@e[tag=q,x=6,y=67,z=4,dx=30,dy=3,dz=20]", "n1 n2 n6 n7 n0 n3 n4 n5 n10 n8 n9"},
		{"@e[tag=q," + at + ",distance=..20,limit=2]", "n1 n2"},
		{"@e[tag=q,x=16,y=68,z=14.5,distance=..1,sort=nearest,limit=1]", "n1"},
	} {
		if got := list(tc.sel); got != tc.want {
			t.Errorf("%s listed %q, want %q", tc.sel, got, tc.want)
		}
	}
}
