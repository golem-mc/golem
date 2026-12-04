package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// TestBurningShulkerBulletIsDestroyedByFireDamage: a bullet whose fire counter
// stands on a multiple of 20 takes the periodic fire damage in its base tick,
// before it moves, and any damage destroys it; a silent bullet breaks without
// the sound.
// vanilla: Entity.baseTick, ShulkerBullet.hurtServer, Entity.playSound
func TestBurningShulkerBulletIsDestroyedByFireDamage(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)
	moving := "@e[type=shulker_bullet,x=0.5,y=64,z=4.5,distance=..1,limit=1]"
	silent := "@e[type=shulker_bullet,x=0.5,y=64,z=8.5,distance=..1,limit=1]"
	c.ChatCommand("summon shulker_bullet 0.5 64 4.5 {NoGravity:1b,Fire:40s,Motion:[2.0d,0.0d,0.0d]}")
	c.ChatCommand("summon shulker_bullet 0.5 64 8.5 {NoGravity:1b,Fire:40s,Silent:1b}")
	c.Settle()
	for _, sel := range []string{moving, silent} {
		if got := awaitEntityDataCompound(t, srv, c, sel, "Fire"); got != "40s" {
			t.Fatalf("Fire of %s before the step = %s, want 40s", sel, got)
		}
	}
	var sounds []int32
	crits := 0
	crit, _, ok := registry.ParticleID("minecraft:crit")
	if !ok {
		t.Fatal("no crit particle")
	}
	servertest.RunTicks(t, srv, 1)
	c.SettleAndCollect(func(pid int32, data []byte) {
		switch pid {
		case protocol.IDPlaySoundEffect:
			if name, _, x, _, _, _, _ := servertest.ReadAmbient(t, data); name == "minecraft:entity.shulker_bullet.hurt" {
				sounds = append(sounds, x)
			}
		case protocol.IDPlayLevelParticles:
			r := protocol.NewReader(data)
			if kind := r.ReadVarInt(); kind == crit {
				crits += int(servertest.ReadParticleTail(t, r).Count)
			}
		}
	})
	// The position is in eighths of a block: 0.5 is 4, the end of the move 2.5 is 20.
	if len(sounds) != 1 || sounds[0] != 4 {
		t.Errorf("break sounds at x = %v, want one at 4 (the start of the move)", sounds)
	}
	if crits != 30 {
		t.Errorf("crit particles = %d, want 15 from each bullet", crits)
	}
	for _, sel := range []string{moving, silent} {
		c.ChatCommand("data get entity " + sel + " Pos")
		if line := servertest.FeedbackComponent(t, c); !namesTranslation(line, "argument.entity.notfound.entity") {
			t.Errorf("bullet %s survived or answered otherwise: %+v", sel, line)
		}
	}
}
