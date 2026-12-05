package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"bytes"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func healthsWhileTicking(c *servertest.Client, srv *server.Server, entityID int32, ticks int) []float32 {
	c.T.Helper()
	var healths []float32
	bodies := map[int32]bool{entityID: true}
	for range ticks {
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) {
			if id != protocol.IDPlayEntityMetadata {
				return
			}
			if m, mine := servertest.ReadBodyMetadata(c, data, bodies); mine && m.HasHealth {
				healths = append(healths, m.Health)
			}
		})
	}
	return healths
}

func summonedNoAI(c *servertest.Client, kind string, entityType int32, where string) servertest.SpawnedMob {
	c.T.Helper()
	c.ChatCommand("summon " + kind + " " + where + " {NoAI:1b}")
	return c.ExpectMobSpawn(entityType)
}

func TestEffectGivePoisonsAMobOnItsRhythm(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Poisoner", servertest.OpsListing(t, "Poisoner"))
	c.Settle()
	srv.SetDayTime(midnight)

	cow := srv.SpawnMob("minecraft:cow", 4.5, 64, 0.5)
	cowSpawn := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if cowSpawn.EntityID != cow || cowSpawn.Health != 10 {
		t.Fatalf("the planted cow spawned as %+v (id %d), want the ten of health it was planted with", cowSpawn, cow)
	}
	zombie := summonedNoAI(c, "minecraft:zombie", protocol.EntityTypeZombie, "12.5 64 0.5")
	srv.StopTick()
	c.Settle()

	refused := c.Give("effect give @e[type=minecraft:zombie] minecraft:poison 10", zombie.EntityID)
	if !bytes.Contains(refused.Chat, []byte("commands.effect.give.failed")) {
		t.Errorf("giving poison to a zombie answered % X, want commands.effect.give.failed", refused.Chat)
	}
	if len(refused.Effects) != 0 || len(refused.Particles) != 0 {
		t.Errorf("the zombie that refused its poison was sent %d effect packets and %d particle metadata",
			len(refused.Effects), len(refused.Particles))
	}
	if got := healthsWhileTicking(c, srv, zombie.EntityID, 10); len(got) != 0 {
		t.Errorf("the zombie that refused its poison lost health %v over 10 ticks", got)
	}

	given := c.Give("effect give @e[type=minecraft:cow] minecraft:poison 60", cow)
	if !bytes.Contains(given.Chat, []byte("commands.effect.give.success")) {
		t.Errorf("giving poison to a cow answered % X, want the give's success", given.Chat)
	}
	if len(given.Effects) != 0 {
		t.Errorf("the poisoned cow was sent %d effect packets, which a mob's riders alone would hear", len(given.Effects))
	}
	if got := given.Particles[cow]; len(got) != 1 || got[0] != servertest.PoisonParticles[0] {
		t.Errorf("the poisoned cow's particles = %v, want %v", got, servertest.PoisonParticles)
	}

	healths := healthsWhileTicking(c, srv, cow, 225)
	if len(healths) != 9 {
		t.Fatalf("the poisoned cow's health over 225 ticks = %v, want nine bites", healths)
	}
	if healths[0] != 9 || healths[8] != 1 {
		t.Errorf("the poisoned cow's healths = %v, want it bitten from 10 down to 1", healths)
	}
	if more := healthsWhileTicking(c, srv, cow, 50); len(more) != 0 {
		t.Errorf("the poisoned cow at one heart kept losing health %v", more)
	}
}

func TestMobEffectAmbienceSurvivesClearing(t *testing.T) {
	t.Parallel()
	const name = "Observer"
	srv, c := servertest.Join(t, servertest.MobTestConfig(), name, servertest.OpsListing(t, name))
	servertest.HoldTicks(t, srv)
	cow := summonedNoAI(c, "minecraft:cow", protocol.EntityTypeCow, "4.5 64 0.5")
	c.Settle()
	bodies := map[int32]bool{cow.EntityID: true}
	for _, step := range []struct {
		command                 string
		ambient, hasAmbient     bool
		particles, hasParticles bool
	}{
		{"effect give @e[type=cow,limit=1] poison 60 0 true", true, true, false, false},
		{"effect clear @e[type=cow,limit=1]", false, false, false, false},
		{`data merge entity @e[type=cow,limit=1] {active_effects:[{id:"minecraft:poison",duration:1200,ambient:1b}]}`, false, false, true, true},
		{"effect clear @e[type=cow,limit=1]", false, false, false, true},
		{"effect give @e[type=cow,limit=1] poison 60", false, true, true, true},
		{`data merge entity @e[type=cow,limit=1] {active_effects:[{id:"minecraft:poison",duration:1200,show_particles:0b}]}`, true, true, false, true},
	} {
		var ambient, hasAmbient, particles, hasParticles bool
		record := func(id int32, data []byte) {
			if id != protocol.IDPlayEntityMetadata {
				return
			}
			if m, ok := servertest.ReadBodyMetadata(c, data, bodies); ok {
				if m.HasAmbient {
					ambient, hasAmbient = m.Ambient, true
				}
				if m.HasParticles {
					particles, hasParticles = len(m.Particles) > 0, true
				}
			}
		}
		c.ChatCommand(step.command)
		c.SettleAndCollect(record)
		servertest.RunTicks(t, srv, 1)
		c.SettleAndCollect(record)
		if ambient != step.ambient || hasAmbient != step.hasAmbient || particles != step.particles || hasParticles != step.hasParticles {
			t.Errorf("/%s sent ambience %t (present %t), nonempty particles %t (present %t); want %t (%t), %t (%t)",
				step.command, ambient, hasAmbient, particles, hasParticles, step.ambient, step.hasAmbient, step.particles, step.hasParticles)
		}
	}
}

func TestInstantHealthAndHarmTurnOnTheUndead(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Alchemist", servertest.OpsListing(t, "Alchemist"))
	c.Settle()
	srv.SetDayTime(midnight)

	zombie := summonedNoAI(c, "minecraft:zombie", protocol.EntityTypeZombie, "4.5 64 0.5")
	srv.StopTick()
	c.Settle()

	magic := registry.MustID("minecraft:damage_type", "minecraft:magic")
	zombieRefuses := func(w *servertest.EffectsWitness, effect string) {
		t.Helper()
		if !bytes.Contains(w.Chat, []byte("commands.effect.give.failed")) {
			t.Errorf("giving %s to the zombie answered % X, want commands.effect.give.failed", effect, w.Chat)
		}
		if len(w.Effects) != 0 {
			t.Errorf("the zombie that refused %s was sent %d effect packets", effect, len(w.Effects))
		}
	}
	for _, give := range []struct {
		effect   string
		refused  bool
		want     float32
		wantBite bool
	}{
		{"minecraft:regeneration", true, 20, false},
		{"minecraft:instant_health", false, 14, true},
		{"minecraft:instant_damage", false, 18, false},
	} {
		w := c.Give("effect give @e[type=minecraft:zombie] " + give.effect)
		if give.refused {
			zombieRefuses(w, give.effect)
			continue
		}
		if !bytes.Contains(w.Chat, []byte("commands.effect.give.success")) {
			t.Errorf("giving %s to the zombie answered % X, want the give's success", give.effect, w.Chat)
		}
		if len(w.Effects) != 0 {
			t.Errorf("giving %s to the zombie sent %d effect packets, which a mob never gets", give.effect, len(w.Effects))
		}
		var healths []float32
		bitten := false
		zombieBodies := map[int32]bool{zombie.EntityID: true}
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayDamageEvent:
				r := protocol.NewReader(data)
				if victim, kind := r.ReadVarInt(), r.ReadVarInt(); victim == zombie.EntityID && kind == magic {
					bitten = true
				}
			case protocol.IDPlayEntityMetadata:
				if m, mine := servertest.ReadBodyMetadata(c, data, zombieBodies); mine && m.HasHealth {
					healths = append(healths, m.Health)
				}
			}
		})
		if len(healths) != 1 || healths[0] != give.want {
			t.Errorf("%s left the zombie's health at %v, want %v", give.effect, healths, give.want)
		}
		if give.wantBite && !bitten {
			t.Error("the instant health the zombie took as a bite sent no magic damage")
		}
	}
}

func TestAMobsEffectIsSavedIntoItsFile(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.LevelName = t.TempDir()
	srv, connect := servertest.Start(t, cfg, servertest.OpsListing(t, "Keeper"))
	c := connect().Join("Keeper")
	c.Settle()

	cow := srv.SpawnMob("minecraft:cow", 4.5, 64, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	srv.StopTick()
	c.Settle()
	if w := c.Give("effect give @e[type=minecraft:cow] minecraft:poison 60 2", cow); len(w.Effects) != 0 {
		t.Fatalf("giving the cow a poison sent %d effect packets, which a mob never gets", len(w.Effects))
	}

	srv.FlushMobs()
	servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, "minecraft:cow", func(compound nbt.Compound) {
		list, ok := nbt.Get[nbt.List](compound, "active_effects")
		if !ok || len(list.Items) != 1 {
			t.Fatalf("the saved cow's active_effects = %v, %v; want one effect", list, ok)
		}
		saved := list.Items[0].(nbt.Compound)
		if saved["id"] != nbt.String("minecraft:poison") || saved["amplifier"] != nbt.Byte(2) ||
			saved["duration"] != nbt.Int(1200) || saved["show_icon"] != nbt.Byte(1) || len(saved) != 4 {
			t.Errorf("the saved cow's effect = %v, want a poison III of 1200 ticks with its icon shown", saved)
		}
	})
	srv.Shutdown()

	restarted, reconnect := servertest.Start(t, cfg, func(s *server.Server) {
		servertest.FreezeUntilHeld(t, s)
	})
	c = reconnect()
	c.Login("Loader")
	c.Configure()
	var woken int32
	w := servertest.NewEffectsWitness()
	c.ReadJoin(func(packetID int32, data []byte) {
		w.NoteCow(c, packetID, data, &woken)
	})
	c.MarkLoaded()
	servertest.HoldTicks(t, restarted)
	servertest.UntilTicks(t, restarted, 200, "the reloaded cow spawned", func() bool {
		c.SettleAndCollect(func(id int32, data []byte) { w.NoteCow(c, id, data, &woken) })
		return woken != 0
	})
	if len(w.Effects) != 0 {
		t.Errorf("the woken cow was sent %d effect packets, which a mob never gets", len(w.Effects))
	}
	if got := w.Particles[woken]; len(got) != 1 || got[0] != servertest.PoisonParticles[0] {
		t.Errorf("the woken cow's particles = %v, want %v", got, servertest.PoisonParticles)
	}
}

func TestATippedArrowBitesItsEffectOntoAMob(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.PlantChunkEntities(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0},
		nbt.Compound{
			"id":                  nbt.String("minecraft:cow"),
			"UUID":                servertest.UuidWords(servertest.FixtureUUID(3, 1, 4, 1)),
			"Pos":                 nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(8.5), nbt.Double(64), nbt.Double(0.5)}},
			"Health":              nbt.Float(10),
			"NoAI":                nbt.Byte(1),
			"PersistenceRequired": nbt.Byte(1),
		},
		nbt.Compound{
			"id":   nbt.String("minecraft:arrow"),
			"UUID": servertest.UuidWords(servertest.FixtureUUID(5, 9, 2, 6)),
			"Pos": nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{
				nbt.Double(4.5), nbt.Double(64.7), nbt.Double(0.5),
			}},
			"Motion": nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{
				nbt.Double(3.0), nbt.Double(0.0), nbt.Double(0.0),
			}},
			"Rotation": nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(0), nbt.Float(0)}},
			"pickup":   nbt.Byte(0),
			"item": nbt.Compound{
				"id":    nbt.String("minecraft:arrow"),
				"count": nbt.Int(1),
				"components": nbt.Compound{
					"minecraft:potion_contents": nbt.Compound{
						"custom_effects": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
							nbt.Compound{"id": nbt.String("minecraft:poison"), "duration": nbt.Int(600)},
						}},
					},
				},
			},
		},
	)

	srv, connect := servertest.Start(t, cfg)
	c := connect()
	c.Login("Archer")
	c.Configure()
	var woken int32
	w := servertest.NewEffectsWitness()
	c.ReadJoin(func(packetID int32, data []byte) {
		w.NoteCow(c, packetID, data, &woken)
	})
	c.MarkLoaded()
	servertest.UntilTicks(t, srv, 200, "condition", func() bool {
		if woken == 0 || len(w.Particles[woken]) == 0 {
			c.SettleAndCollect(func(id int32, data []byte) { w.NoteCow(c, id, data, &woken) })
		}
		return len(w.Particles[woken]) > 0
	})
	if len(w.Effects) != 0 {
		t.Errorf("the tipped arrow's poison was sent to the cow's trackers in %d effect packets, which a mob never gets", len(w.Effects))
	}
	if got := w.Particles[woken]; len(got) != 1 || got[0] != servertest.PoisonParticles[0] {
		t.Errorf("the poisoned cow's particles = %v, want %v", got, servertest.PoisonParticles)
	}

	srv.StopTick()
	c.Settle()
	magic := registry.MustID("minecraft:damage_type", "minecraft:magic")
	biteWindow := map[int32]bool{woken: true}
	var bitten, told int
	for range 50 {
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayDamageEvent:
				r := protocol.NewReader(data)
				if victim, kind := r.ReadVarInt(), r.ReadVarInt(); victim == woken && kind == magic {
					bitten++
				}
			case protocol.IDPlayEntityMetadata:
				if m, mine := servertest.ReadBodyMetadata(c, data, biteWindow); mine && m.HasHealth {
					told++
				}
			}
		})
	}
	if bitten == 0 || told == 0 {
		t.Errorf("the poison the arrow left bit %d times and told %d healths, want the tip's bite to land", bitten, told)
	}
}

func TestAWitherRoseWithersAMob(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Gardener", servertest.OpsListing(t, "Gardener"))
	c.Settle()
	srv.SetDayTime(midnight)

	cow := srv.SpawnMob("minecraft:cow", 4.5, 64, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	srv.StopTick()
	c.Settle()
	if !srv.SetMobNoAI(cow) {
		t.Fatal("the cow could not be held in the flower")
	}

	rose := servertest.BlockState(t, "minecraft:wither_rose")
	if !srv.SetBlock(4, 64, 0, rose) {
		t.Fatal("the wither rose's chunk was not loaded")
	}

	wither := registry.MustID("minecraft:damage_type", "minecraft:wither")
	bodies := map[int32]bool{cow: true}
	var withered bool
	var bites int
	step := func() {
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayEntityMetadata:
				if m, mine := servertest.ReadBodyMetadata(c, data, bodies); mine && m.HasParticles && len(m.Particles) > 0 {
					withered = true
				}
			case protocol.IDPlayDamageEvent:
				r := protocol.NewReader(data)
				victim, kind := r.ReadVarInt(), r.ReadVarInt()
				if victim == cow && kind == wither {
					bites++
				}
			}
		})
	}

	step()
	if !withered {
		t.Error("the cow standing in the wither rose never took the wither")
	}
	if bites != 0 {
		t.Errorf("the wither bit the cow %d times on the tick it was planted, want the bite a tick later", bites)
	}

	step()
	if bites != 1 {
		t.Errorf("the wither bit the cow %d times over two ticks, want the first bite a tick after it was planted", bites)
	}
}

func TestInvisibilityAndGlowingFlagsReachAMobsTrackers(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Vanisher", servertest.OpsListing(t, "Vanisher"))
	c.Settle()
	srv.SetDayTime(midnight)

	cow := srv.SpawnMob("minecraft:cow", 4.5, 64, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	srv.StopTick()
	c.Settle()

	if got, ok := c.MobFlagsFromTell("effect give @e[type=minecraft:cow] minecraft:invisibility 600", cow); !ok ||
		got&protocol.EntityFlagInvisible == 0 {
		t.Errorf("the cow's flags from the invisibility = %#02x (told %v), want the invisible bit", got, ok)
	}
	if got, ok := c.MobFlagsFromTell("effect give @e[type=minecraft:cow] minecraft:glowing 600", cow); !ok ||
		got&protocol.EntityFlagInvisible == 0 || got&protocol.EntityFlagGlowing == 0 {
		t.Errorf("the cow's flags from the glowing = %#02x (told %v), want both bits", got, ok)
	}

	if got, ok := c.MobFlagsFromTell("effect clear @e[type=minecraft:cow] minecraft:invisibility", cow); !ok ||
		got&protocol.EntityFlagInvisible != 0 {
		t.Errorf("the cow's flags after clearing invisibility = %#02x (told %v), want the invisible bit clear", got, ok)
	}
	if got, ok := c.MobFlagsFromTell("effect clear @e[type=minecraft:cow] minecraft:glowing", cow); !ok ||
		got&protocol.EntityFlagGlowing != 0 {
		t.Errorf("the cow's flags after clearing glowing = %#02x (told %v), want the glowing bit clear", got, ok)
	}
}

func TestAbsorptionOnAMobIsNeverTold(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()
	cfg.LevelName = t.TempDir()
	srv, c := servertest.Join(t, cfg, "Padder", servertest.OpsListing(t, "Padder"))
	c.Settle()
	srv.SetDayTime(midnight)

	zombie := summonedNoAI(c, "minecraft:zombie", protocol.EntityTypeZombie, "12.5 64 0.5")
	srv.StopTick()
	c.Settle()

	bodies := map[int32]bool{zombie.EntityID: true}
	told, seen := 0, 0
	collect := func(id int32, data []byte) {
		if id != protocol.IDPlayEntityMetadata {
			return
		}
		if m, mine := servertest.ReadBodyMetadata(c, data, bodies); mine {
			seen++
			if m.HasAbsorb {
				told++
			}
		}
	}
	c.ChatCommand("effect give @e[type=minecraft:zombie] minecraft:absorption 600 1")
	srv.TickMobs(1)
	c.SettleAndCollect(collect)
	if seen == 0 {
		t.Fatal("no metadata told for the effect, so the check proved nothing")
	}
	if told != 0 {
		t.Errorf("%d absorption entries told for a mob, want none", told)
	}

	srv.FlushMobs()
	servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, "minecraft:zombie", func(compound nbt.Compound) {
		if compound["AbsorptionAmount"] != nbt.Float(8) {
			t.Errorf("the saved zombie's AbsorptionAmount = %v, want 8f", compound["AbsorptionAmount"])
		}
	})
}

func TestExtendingColoredMobEffectResendsParticles(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Watcher", servertest.OpsListing(t, "Watcher"))
	c.Settle()

	cow := srv.SpawnMob("minecraft:cow", 4.5, 64, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)
	srv.StopTick()
	c.Settle()

	wantSpeed := [2]int32{protocol.ParticleEntityEffect, -0x1000000 | int32(registry.MobEffectOf(registry.MobEffectSpeed).Color)}
	first := c.Give("effect give @e[type=minecraft:cow] minecraft:speed 30 0", cow)
	if got := first.Particles[cow]; len(got) != 1 || got[0] != wantSpeed {
		t.Fatalf("initial speed particles = %v, want [%v]", got, wantSpeed)
	}

	extended := c.Give("effect give @e[type=minecraft:cow] minecraft:speed 60 0", cow)
	if got := extended.Particles[cow]; len(got) != 1 || got[0] != wantSpeed {
		t.Errorf("extended speed particles = %v, want [%v]", got, wantSpeed)
	}

	bodies := map[int32]bool{cow: true}
	var afterTick [][][2]int32
	srv.TickMobs(1)
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayEntityMetadata {
			return
		}
		if m, mine := servertest.ReadBodyMetadata(c, data, bodies); mine && m.HasParticles {
			afterTick = append(afterTick, m.Particles)
		}
	})
	if len(afterTick) != 0 {
		t.Errorf("next tick resent particles = %v, want none", afterTick)
	}

	var merged [][][2]int32
	c.ChatCommand(`data merge entity @e[type=minecraft:cow,limit=1] {active_effects:[{id:"minecraft:speed",duration:2400,amplifier:0b}]}`)
	c.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayEntityMetadata {
			return
		}
		if m, mine := servertest.ReadBodyMetadata(c, data, bodies); mine && m.HasParticles {
			merged = append(merged, m.Particles)
		}
	})
	if len(merged) != 1 || len(merged[0]) != 1 || merged[0][0] != wantSpeed {
		t.Errorf("data merge speed particles = %v, want [[%v]]", merged, wantSpeed)
	}

	c.Give("effect clear @e[type=minecraft:cow]", cow)
	wantInfested := [2]int32{protocol.ParticleInfested, 0}
	infested := c.Give("effect give @e[type=minecraft:cow] minecraft:infested 30 0", cow)
	if got := infested.Particles[cow]; len(got) != 1 || got[0] != wantInfested {
		t.Fatalf("initial infested particles = %v, want [%v]", got, wantInfested)
	}
	refreshedInfested := c.Give("effect give @e[type=minecraft:cow] minecraft:infested 60 0", cow)
	if got := refreshedInfested.Particles[cow]; len(got) != 0 {
		t.Errorf("extended infested particles = %v, want none", got)
	}
}
