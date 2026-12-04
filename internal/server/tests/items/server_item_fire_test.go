package items

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

// vanilla: SummonCommand.createEntity, Entity.load, Entity.baseTick, Entity.saveWithoutId
func TestSummonedItemAndTNTRetainEntityFireData(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, spillConfig(), "Burner", servertest.OpsListing(t, "Burner"))
	servertest.HoldTicks(t, srv)

	run := func(line, want string) {
		t.Helper()
		if out := srv.RunRconLine(line); len(out) != 1 || out[0].Translate != want {
			t.Fatalf("%s = %+v, want %s", line, out, want)
		}
	}
	check := func(target, field, want string) {
		t.Helper()
		line := "data get entity " + target + " " + field
		out := srv.RunRconLine(line)
		if len(out) != 1 || out[0].Translate != "commands.data.entity.query" || len(out[0].With) != 2 {
			t.Errorf("%s = %+v, want %s", line, out, want)
		} else if got := out[0].With[1].Plain(); got != want {
			t.Errorf("%s = %s, want %s", line, got, want)
		}
	}

	const stone = `Item:{id:"minecraft:stone",count:1},NoGravity:1b,PickupDelay:32767s`
	const burning = "@e[type=item,tag=burning,limit=1]"
	run(`summon item 4.5 68 4.5 {`+stone+`,Fire:100s,Tags:["burning"]}`, "commands.summon.success")
	check(burning, "Fire", "100s")
	servertest.RunTicks(t, srv, 1)
	check(burning, "Fire", "99s")
	check(burning, "Health", "4s")
	check(burning, "PickupDelay", "32767s")
	servertest.RunTicks(t, srv, 85)
	if alive(srv, "burning") {
		t.Error("the burning item survived 86 ticks")
	}

	run("setblock 6 65 4 lava", "commands.setblock.success")
	run(`summon item 6.5 65 4.5 {`+stone+`,Tags:["in_lava"]}`, "commands.summon.success")
	servertest.RunTicks(t, srv, 1)
	check("@e[type=item,tag=in_lava,limit=1]", "Fire", "300s")

	const frozen = "@e[type=item,tag=frozen,limit=1]"
	run(`summon item 8.5 68 4.5 {`+stone+`,Pos:[0d,0d,0d],TicksFrozen:30,PortalCooldown:40,Tags:["frozen"]}`, "commands.summon.success")
	check(frozen, "Fire", "0s")
	check(frozen, "Pos[0]", "8.5d")
	check(frozen, "TicksFrozen", "30")
	check(frozen, "PortalCooldown", "40")

	run("summon tnt 10.5 68 4.5 {Fire:100s,fuse:200}", "commands.summon.success")
	check("@e[type=tnt,limit=1]", "Fire", "100s")

	servertest.RunTicks(t, srv, 1)
	check(frozen, "PortalCooldown", "39")
	check("@e[type=tnt,limit=1]", "Fire", "100s")

	run("data merge entity "+frozen+" {Fire:60s}", "commands.data.entity.modified")
	check(frozen, "Fire", "60s")
}
