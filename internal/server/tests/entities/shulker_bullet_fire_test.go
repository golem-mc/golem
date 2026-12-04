package entities

import (
	"maps"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

func TestBurningShulkerBulletIsDestroyedByFireDamage(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance = config.MinDistance
	cfg.SimulationDistance = config.MinDistance
	srv, c := servertest.Join(t, cfg, "Tester", servertest.OpsListing(t, "Tester"))
	servertest.HoldTicks(t, srv)
	moving := "@e[type=shulker_bullet,tag=moving,limit=1]"
	silent := "@e[type=shulker_bullet,tag=silent,limit=1]"
	lava := "@e[type=shulker_bullet,tag=lava,limit=1]"
	water := "@e[type=shulker_bullet,tag=water,limit=1]"
	c.ChatCommand(`summon shulker_bullet 0.5 64 12.5 {Tags:[water],NoGravity:1b}`)
	c.Settle()
	servertest.RunTicks(t, srv, 1)
	srv.SetBlock(0, 64, 12, registry.BlockWater.DefaultState())
	c.ChatCommand("data merge entity " + water + " {Fire:40s,Motion:[1.0d,0.0d,0.0d]}")

	c.ChatCommand(`summon shulker_bullet 0.5 64 4.5 {Tags:[moving],NoGravity:1b,Fire:40s,Motion:[2.0d,0.0d,0.0d]}`)
	c.ChatCommand(`summon shulker_bullet 0.5 64 8.5 {Tags:[silent],NoGravity:1b,Fire:40s,Silent:1b}`)
	srv.SetBlock(0, 64, 10, registry.BlockLava.DefaultState())
	c.ChatCommand(`summon shulker_bullet 0.5 64 10.5 {Tags:[lava],NoGravity:1b,Fire:40s,Motion:[2.0d,0.0d,0.0d]}`)
	c.Settle()
	selectors := []string{moving, silent, lava, water}
	for _, sel := range selectors {
		if got := awaitEntityDataCompound(t, srv, c, sel, "Fire"); got != "40s" {
			t.Fatalf("Fire of %s before the step = %s, want 40s", sel, got)
		}
	}
	hurts := make(map[[3]int32]int)
	crits := make(map[[3]float64]int32)
	waterSoundPos := [3]int32{4, 512, 100}
	splashes := 0
	servertest.RunTicks(t, srv, 1)
	c.SettleAndCollect(func(pid int32, data []byte) {
		switch pid {
		case protocol.IDPlaySoundEffect:
			name, _, x, y, z, volume, _ := servertest.ReadAmbient(t, data)
			pos := [3]int32{x, y, z}
			switch name {
			case "minecraft:entity.generic.splash":
				if pos != waterSoundPos || volume <= 0 {
					t.Errorf("splash sound at %v with volume %v, want %v and positive volume", pos, volume, waterSoundPos)
				}
				splashes++
			case "minecraft:entity.shulker_bullet.hurt":
				if pos == waterSoundPos && splashes != 1 {
					t.Errorf("water bullet broke after %d splash sounds, want one", splashes)
				}
				hurts[pos]++
			}
		case protocol.IDPlayLevelParticles:
			r := protocol.NewReader(data)
			if r.ReadVarInt() == protocol.ParticleCrit {
				p := servertest.ReadParticleTail(t, r)
				crits[[3]float64{p.X, p.Y, p.Z}] += p.Count
			}
		}
	})
	if splashes != 1 {
		t.Errorf("splash sounds = %d, want one", splashes)
	}
	wantHurts := map[[3]int32]int{{4, 512, 36}: 1, {4, 512, 84}: 1, waterSoundPos: 1}
	if !maps.Equal(hurts, wantHurts) {
		t.Errorf("hurt sounds by position in eighths of a block = %v, want %v", hurts, wantHurts)
	}
	wantCrits := map[[3]float64]int32{{0.5, 64, 4.5}: 15, {0.5, 64, 8.5}: 15, {0.5, 64, 10.5}: 15, {0.5, 64, 12.5}: 15}
	if !maps.Equal(crits, wantCrits) {
		t.Errorf("crit particles by position = %v, want %v", crits, wantCrits)
	}
	for _, sel := range selectors {
		c.ChatCommand("data get entity " + sel + " Pos")
		if line := servertest.FeedbackComponent(t, c); !namesTranslation(line, "argument.entity.notfound.entity") {
			t.Errorf("bullet %s survived or answered otherwise: %+v", sel, line)
		}
	}
}
