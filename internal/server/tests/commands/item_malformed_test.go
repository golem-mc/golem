package commands

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"
)

func TestItemArgumentsRefuseDamageableStackableItems(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelType = "minecraft:flat"
	srv, _ := servertest.Join(t, cfg, "Testificate")
	servertest.HoldTicks(t, srv)
	srv.RunRconLine("setblock 4 -60 4 chest")

	const want = "Malformed item: 'Item cannot be both damageable and stackable'"
	for _, line := range []string{
		"item replace block 4 -60 4 container.0 with stone[max_damage=1]",
		"item replace entity Testificate weapon.mainhand with diamond_sword[max_stack_size=99]",
		"loot give Testificate mine 4 -60 4 stone[max_damage=1]",
	} {
		out := srv.RunRconLine(line)
		if len(out) != 1 || out[0].Plain() != want {
			t.Errorf("%s: got %v, want %q", line, out, want)
		}
	}
}
