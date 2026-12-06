package entities

import (
	"strconv"
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
)

func entityDataValue(t *testing.T, c *servertest.Client, selector, path string) (string, bool) {
	t.Helper()
	c.ChatCommand("data get entity " + selector + " " + path)
	text, ok := protocol.ReadText(protocol.NewReader(c.ExpectPlay(protocol.IDPlaySystemChat)))
	if !ok {
		t.Fatalf("%s %s: unreadable feedback", selector, path)
	}
	if text.Translate != "commands.data.entity.query" || len(text.With) != 2 {
		return "", false
	}
	return strings.TrimRight(text.With[1].Plain(), "dDfF"), true
}

func TestProjectilesStopAtPrimedTntAndFallingBlocks(t *testing.T) {
	targets := map[string]string{
		"tnt":           "{fuse:300,NoGravity:1b}",
		"falling_block": `{BlockState:{Name:"sand"},NoGravity:1b,Time:1}`,
	}
	for target, tag := range targets {
		for _, proj := range []string{"arrow", "snowball"} {
			t.Run(proj+"/"+target, func(t *testing.T) {
				t.Parallel()
				srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Shooter", servertest.OpsListing(t, "Shooter"))
				servertest.HoldTicks(t, srv)
				c.ChatCommand("summon minecraft:" + target + " 8.5 64 8.5 " + tag)
				c.ChatCommand("summon minecraft:" + proj + " 8.5 64.3 4.5 {Motion:[0d,0d,1.0d],NoGravity:1b}")
				c.Settle()
				servertest.RunTicks(t, srv, 12)
				c.Settle()
				if _, ok := entityDataValue(t, c, "@e[type=minecraft:"+target+",limit=1]", "Pos[2]"); !ok {
					t.Fatalf("%s vanished", target)
				}
				z, ok := entityDataValue(t, c, "@e[type=minecraft:"+proj+",limit=1]", "Pos[2]")
				if proj == "snowball" {
					if ok {
						t.Fatalf("snowball survived at z=%s, want gone", z)
					}
					return
				}
				mz, _ := entityDataValue(t, c, "@e[type=minecraft:arrow,limit=1]", "Motion[2]")
				zf, _ := strconv.ParseFloat(z, 64)
				mzf, _ := strconv.ParseFloat(mz, 64)
				if !ok || zf >= 8.5 || mzf >= 0 {
					t.Fatalf("arrow z=%s motion z=%s, want behind the target moving back", z, mz)
				}
			})
		}
	}
}
