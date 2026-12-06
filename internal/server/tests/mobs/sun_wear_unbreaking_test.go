package mobs

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestUnbreakingCancelsTheSunsWearOnAMobsHelmet(t *testing.T) {
	t.Parallel()
	srv, c, _ := servertest.JoinAs(t, servertest.MobTestConfig(), "Sunwatcher",
		servertest.OpsListing(t, "Sunwatcher"))
	servertest.HoldTicks(t, srv)
	srv.SetDayTime(6000)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.Settle()

	const head = `{NoAI:1b,equipment:{head:{id:"minecraft:diamond_sword",count:1%s}}}`
	srv.RunLine(`summon minecraft:zombie 20.5 64 20.5 ` + fmt.Sprintf(head, `,components:{"minecraft:enchantments":{"minecraft:unbreaking":255}}`))
	srv.RunLine(`summon minecraft:zombie 30.5 64 30.5 ` + fmt.Sprintf(head, ""))
	servertest.RunTicks(t, srv, 600)

	damage := map[int]int32{}
	for _, id := range srv.MobIDsOfKind("minecraft:zombie") {
		x, _, _, _ := srv.MobPos(id)
		damage[int(x)] = srv.MobHeadStack(id).Damage
	}
	if got := damage[20]; got > 1 {
		t.Errorf("unbreaking head damage %d, want at most 1", got)
	}
	if got := damage[30]; got < 5 {
		t.Errorf("plain head damage %d, want about 10", got)
	}
}
