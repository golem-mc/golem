package items

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

var experienceNoise = servertest.Background.Or(servertest.ChunkStream).Or(servertest.EntityMoves).Or(servertest.BlockChanges).With(
	protocol.IDPlayAckBlockChange, protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityMetadata, protocol.IDPlayPickupItem, protocol.IDPlayPingResponse,
	protocol.IDPlayRemoveEntities, protocol.IDPlaySetEntityMotion, protocol.IDPlaySoundEffect,
	protocol.IDPlaySpawnEntity, protocol.IDPlaySystemChat, protocol.IDPlayWorldEvent)

func readExperience(t *testing.T, c *servertest.Client) servertest.ExperienceReport {
	t.Helper()
	for gotID, data := range c.Packets(servertest.ExpectTimeout) {
		t.Helper()
		if experienceNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlaySetExperience:
			r := protocol.NewReader(data)
			report := servertest.ExperienceReport{Progress: r.ReadF32(), Level: r.ReadVarInt(), Total: r.ReadVarInt()}
			if err := r.Err(); err != nil {
				t.Fatalf("set experience: %v", err)
			}
			if r.Remaining() != 0 {
				t.Errorf("set experience has %d bytes left over", r.Remaining())
			}
			return report
		default:
			t.Fatalf("unexpected packet 0x%02X while waiting for the experience", gotID)
		}
	}
	t.Fatal("no Set Experience packet arrived")
	return servertest.ExperienceReport{}
}

var deathNoise = servertest.Background.Or(servertest.ChunkStream).Or(servertest.EntityMoves).Or(servertest.BlockChanges).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayDamageEvent, protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntityEvent, protocol.IDPlayEntityMetadata, protocol.IDPlayHurtAnimation,
	protocol.IDPlayPickupItem, protocol.IDPlayRemoveEntities, protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySetHealth, protocol.IDPlaySoundEffect, protocol.IDPlaySpawnEntity,
	protocol.IDPlaySystemChat, protocol.IDPlayWorldEvent)

func awaitDeath(t *testing.T, c *servertest.Client) {
	t.Helper()
	for gotID := range c.Packets(servertest.ExpectTimeout) {
		t.Helper()
		if deathNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayCombatDeath:
			return
		default:
			t.Fatalf("unexpected packet 0x%02X while waiting for the death", gotID)
		}
	}
	t.Fatal("no Combat Death packet arrived")
}

func TestAKillingACowEndsInOrbsAndExperience(t *testing.T) {
	t.Parallel()
	cfg, _ := servertest.ExperienceSetup(t)

	srv, c, entityID := servertest.JoinAs(t, cfg, "Butcher")

	srv.GiveSlot("Butcher", player.HotbarSlot,
		servertest.EnchantedStack(t, "minecraft:netherite_sword", "minecraft:sharpness", 3))

	srv.SpawnMob("minecraft:cow", 1.5, 64, 0.5)
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)
	servertest.AwaitFullSwing(t, srv, "Butcher")
	c.Attack(cow.EntityID)

	w := servertest.NewOrbWatcher(t, c)
	w.ReadUntilTicks(srv, 200, func() bool {
		if len(w.OrbIDs) == 0 || len(w.Exps) == 0 || len(w.Takes) == 0 {
			return false
		}
		worth := 0
		for _, v := range w.OrbIDs {
			worth += v
		}
		return int(w.Exps[len(w.Exps)-1].Total) == worth && len(w.Takes) > 0
	})
	value := 0
	for _, v := range w.OrbValues() {
		if v < 1 || v > 3 {
			t.Errorf("the cow left an orb worth %d, want a piece of the Animal roll of one to three", v)
		}
		value += v
	}
	if value < 1 || value > 3 {
		t.Errorf("the cow's orbs are worth %d together, want the Animal roll of one to three", value)
	}
	if len(w.Takes) == 0 || len(w.Takes) > len(w.OrbIDs) {
		t.Fatalf("the orbs were taken %d times, want one to %d (merged orbs are taken once)", len(w.Takes), len(w.OrbIDs))
	}
	for _, got := range w.Takes {
		if got.Collector != entityID || got.Count != 1 {
			t.Errorf("take = orb %d by %d x%d, want the orb by the killer x1",
				got.Orb, got.Collector, got.Count)
		}
	}
	report := w.LastExperience()
	if report.Total != int32(value) {
		t.Errorf("experience total = %d, want the orbs' %d", report.Total, value)
	}
	if report.Level != 0 {
		t.Errorf("experience level = %d, want 0 (a value under the seven a level takes)", report.Level)
	}
	if math.Abs(float64(report.Progress)-float64(value)/7) > 0.02 {
		t.Errorf("experience progress = %g, want the orbs' share of the seven a level takes", report.Progress)
	}
}

func TestAnOrbFollowsAPlayerWithinEightBlocks(t *testing.T) {
	t.Parallel()
	cfg, setup := servertest.ExperienceSetup(t, "Caller")

	srv, c, _ := servertest.JoinAs(t, cfg, "Caller", setup)

	c.ChatCommand("summon minecraft:experience_orb 5.5 64 0.5")

	w := servertest.NewOrbWatcher(t, c)
	w.ReadUntilTicks(srv, 60, func() bool { return len(w.OrbIDs) > 0 })
	if len(w.OrbIDs) != 1 {
		t.Fatalf("the summon left %d orbs, want the one it stood up", len(w.OrbIDs))
	}
	var orbID int32
	for id := range w.OrbIDs {
		orbID = id
	}

	moved := c.ReadTicksSkipping(srv, 200, nil, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayEntityPosition:
			return r.ReadVarInt() == orbID && r.ReadVarInt() >= 0 && r.ReadI16() < 0
		case protocol.IDPlayTeleportEntity:
			return r.ReadVarInt() == orbID && r.ReadVarInt() == 0 && r.ReadF64() < 5.4
		}
		return false
	})
	if !moved {
		t.Error("the orb never moved toward the player standing five blocks away")
	}
}

func TestMiningDiamondOreDropsExperience(t *testing.T) {
	t.Parallel()
	cfg, _ := servertest.ExperienceSetup(t)

	srv, c, _ := servertest.JoinAs(t, cfg, "Miner")

	pick, ok := registry.ItemID("minecraft:iron_pickaxe")
	if !ok {
		t.Fatal("the item registry has no iron pickaxe")
	}
	srv.GiveSlot("Miner", player.HotbarSlot, protocol.ItemStack{ItemID: pick, Count: 1})

	c.MoveToGround(1.5, 64, 1.5, true)

	ore, ok := registry.FindState("minecraft:diamond_ore", nil)
	if !ok {
		t.Fatal("the block registry has no diamond ore")
	}
	if !srv.SetBlock(2, 63, 2, ore) {
		t.Fatal("the ore's chunk was not loaded")
	}
	c.Settle()

	c.BreakBlock(2, 63, 2)

	w := servertest.NewOrbWatcher(t, c)
	w.ReadUntilTicks(srv, 200, func() bool {
		return len(w.OrbIDs) > 0 &&
			len(w.Takes) >= len(w.OrbIDs) && len(w.Exps) >= len(w.OrbIDs)
	})
	values := w.OrbValues()
	if len(values) == 0 {
		t.Fatal("the broken ore left no orbs")
	}
	total := 0
	for _, v := range values {
		total += v
	}
	if total < 3 || total > 7 {
		t.Errorf("the ore's orbs are worth %d together, want the DropExperienceBlock range of three to seven", total)
	}
	report := w.LastExperience()
	if report.Total < 3 || report.Total > 7 {
		t.Errorf("experience total = %d, want the ore's three to seven", report.Total)
	}
	if want := report.Total / 7; report.Level != want {
		t.Errorf("experience level = %d, want %d", report.Level, want)
	}
}

func TestXpCommandsGiveVanillasNumbers(t *testing.T) {
	t.Parallel()
	cfg, setup := servertest.ExperienceSetup(t, "Charter")

	_, c, _ := servertest.JoinAs(t, cfg, "Charter", setup)

	c.ChatCommand("xp add @s 30 points")
	report := readExperience(t, c)
	thirty := int64(30)
	c.ExpectCommandFeedbackText("commands.experience.add.points.success.single",
		protocol.Text{Number: &thirty}, servertest.PlayerDisplayComponent("Charter"))
	if report.Total != 30 || report.Level != 3 {
		t.Errorf("after 30 points: total=%d level=%d, want 30 and 3", report.Total, report.Level)
	}
	if math.Abs(float64(report.Progress)-3.0/13.0) > 0.02 {
		t.Errorf("after 30 points: progress = %g, want the three points left of the crossing", report.Progress)
	}

	c.ChatCommand("xp add @s 2 levels")
	report = readExperience(t, c)
	twoLevels := int64(2)
	c.ExpectCommandFeedbackText("commands.experience.add.levels.success.single",
		protocol.Text{Number: &twoLevels}, servertest.PlayerDisplayComponent("Charter"))
	if report.Total != 30 || report.Level != 5 || math.Abs(float64(report.Progress)-3.0/13.0) > 0.02 {
		t.Errorf("after 2 levels: total=%d level=%d progress=%g, want 30, 5 and the fill unchanged",
			report.Total, report.Level, report.Progress)
	}

	c.ChatCommand("xp set @s 3 levels")
	report = readExperience(t, c)
	threeLevels := int64(3)
	c.ExpectCommandFeedbackText("commands.experience.set.levels.success.single",
		protocol.Text{Number: &threeLevels}, servertest.PlayerDisplayComponent("Charter"))
	if report.Total != 30 || report.Level != 3 {
		t.Errorf("after set 3 levels: total=%d level=%d, want 30 and 3", report.Total, report.Level)
	}

	c.ChatCommand("xp query @s levels")
	threeQueried := int64(3)
	c.ExpectCommandFeedbackText("commands.experience.query.levels",
		servertest.PlayerDisplayComponent("Charter"), protocol.Text{Number: &threeQueried})
	c.ChatCommand("xp query @s points")
	twoQueried := int64(2)
	c.ExpectCommandFeedbackText("commands.experience.query.points",
		servertest.PlayerDisplayComponent("Charter"), protocol.Text{Number: &twoQueried})

	c.ChatCommand("xp set @s 5 points")
	report = readExperience(t, c)
	fivePoints := int64(5)
	c.ExpectCommandFeedbackText("commands.experience.set.points.success.single",
		protocol.Text{Number: &fivePoints}, servertest.PlayerDisplayComponent("Charter"))
	if report.Level != 3 || report.Total != 30 {
		t.Errorf("after set 5 points: level=%d total=%d, want 3 and 30", report.Level, report.Total)
	}
	if math.Abs(float64(report.Progress)-5.0/13.0) > 0.02 {
		t.Errorf("after set 5 points: progress = %g, want five thirteenths", report.Progress)
	}
	c.ChatCommand("xp set @s 13 points")
	servertest.ExpectCommandError(t, c, "commands.experience.set.points.invalid")

	c.ChatCommand("xp set @s 0 levels")
	readExperience(t, c)
	zeroLevels := int64(0)
	c.ExpectCommandFeedbackText("commands.experience.set.levels.success.single",
		protocol.Text{Number: &zeroLevels}, servertest.PlayerDisplayComponent("Charter"))
	c.ChatCommand("xp set @s 1 points")
	readExperience(t, c)
	onePoint := int64(1)
	c.ExpectCommandFeedbackText("commands.experience.set.points.success.single",
		protocol.Text{Number: &onePoint}, servertest.PlayerDisplayComponent("Charter"))
	c.ChatCommand("xp set @s 477218605 levels")
	readExperience(t, c)
	wrapLevel := int64(477218605)
	c.ExpectCommandFeedbackText("commands.experience.set.levels.success.single",
		protocol.Text{Number: &wrapLevel}, servertest.PlayerDisplayComponent("Charter"))
	c.ChatCommand("xp query @s points")
	negTwo := int64(-2)
	c.ExpectCommandFeedbackText("commands.experience.query.points",
		servertest.PlayerDisplayComponent("Charter"), protocol.Text{Number: &negTwo})

	c.Disconnect()
}

func TestXpAddZeroPointsSkipsExperienceUpdate(t *testing.T) {
	t.Parallel()
	cfg, setup := servertest.ExperienceSetup(t, "Charter")

	srv, c, entityID := servertest.JoinAs(t, cfg, "Charter", setup)
	c.Settle()

	c.ChatCommand("xp add @s 0 points")
	var feedback []byte
	var sawExp, sawScoreMeta bool
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySetExperience:
			sawExp = true
		case protocol.IDPlayEntityMetadata:
			if protocol.NewReader(data).ReadVarInt() == entityID {
				sawScoreMeta = true
			}
		case protocol.IDPlaySystemChat:
			feedback = append([]byte(nil), data...)
		}
	})
	if sawExp {
		t.Error("xp add @s 0 points sent a Set Experience packet, want none")
	}
	if sawScoreMeta {
		t.Error("xp add @s 0 points sent player metadata, want none")
	}
	if feedback == nil {
		t.Fatal("xp add @s 0 points sent no command feedback")
	}
	zero := int64(0)
	servertest.CheckCommandFeedback(t, feedback, "commands.experience.add.points.success.single",
		protocol.Text{Number: &zero}, servertest.PlayerDisplayComponent("Charter"))

	c.ChatCommand("xp add @s 5 points")
	var scores []int32
	c.ReadTicks(srv, 3, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		if id != protocol.IDPlayEntityMetadata || r.ReadVarInt() != entityID {
			return false
		}
		fields, _ := servertest.ReadMetadata(r)
		for _, e := range fields {
			if e.Index == protocol.MetadataIndexScore {
				scores = append(scores, e.VarintVal)
			}
		}
		return false
	})
	if len(scores) != 1 || scores[0] != 5 {
		t.Errorf("xp add @s 5 points sent score updates %v, want exactly one to 5", scores)
	}

	c.Disconnect()
}

func enterWorldReadingExperience(t *testing.T, c *servertest.Client, name string) servertest.ExperienceReport {
	t.Helper()
	var entityID int32
	var found bool
	var report servertest.ExperienceReport
	for packetID, data := range c.Packets(servertest.JoinTimeout) {
		t.Helper()
		switch {
		case packetID == protocol.IDPlayLogin && entityID == 0:
			entityID = protocol.NewReader(data).ReadI32()
		case packetID == protocol.IDPlaySetExperience:
			r := protocol.NewReader(data)
			report = servertest.ExperienceReport{Progress: r.ReadF32(), Level: r.ReadVarInt(), Total: r.ReadVarInt()}
			if err := r.Err(); err != nil {
				t.Fatalf("set experience: %v", err)
			}
			if r.Remaining() != 0 {
				t.Errorf("set experience has %d bytes left over", r.Remaining())
			}
			found = true
		case packetID == protocol.IDPlayChunkBatchFinished:
			if entityID == 0 {
				t.Fatal("login (play) never arrived")
			}
			if !found {
				t.Fatal("the join carried no Set Experience packet")
			}
			c.MarkLoaded()
			return report
		}
	}
	t.Fatalf("the join did not finish within %s", servertest.JoinTimeout)
	return servertest.ExperienceReport{}
}

func TestExperienceSurvivesARejoin(t *testing.T) {
	t.Parallel()
	cfg, setup := servertest.ExperienceSetup(t, "Returnee")

	srv, connect := servertest.Start(t, cfg, setup)
	c := connect()
	c.JoinAs("Returnee")

	c.ChatCommand("xp add @s 2 levels")
	readExperience(t, c)
	c.Disconnect()

	srv.FlushSaves()
	again := connect()
	again.Login("Returnee")
	again.Configure()
	report := enterWorldReadingExperience(t, again, "Returnee")
	if report.Level != 2 || report.Total != 0 || report.Progress != 0 {
		t.Errorf("the rejoin read level=%d total=%d progress=%g, want 2, 0 and 0",
			report.Level, report.Total, report.Progress)
	}
	again.Disconnect()
}

func TestADeathDropsItsExperienceAndRespawnsWithoutIt(t *testing.T) {
	t.Parallel()
	cfg, setup := servertest.ExperienceSetup(t, "Taker", "Dier")

	srv, connect := servertest.Start(t, cfg, setup)
	taker := connect()
	taker.JoinAs("Taker")

	dier := connect()
	dier.JoinAs("Dier")
	dier.MoveTo(1.5, 64, 0.5, 0, 0)
	taker.Settle()
	dier.Settle()

	taker.ChatCommand("xp set Dier 2 levels")
	taker.Settle()
	dier.Settle()

	taker.ChatCommand("kill Dier")

	w := servertest.NewOrbWatcher(t, taker)
	w.ReadUntilTicks(srv, 240, func() bool {
		return len(w.Takes) >= 2 && len(w.Exps) >= 2
	})
	values := w.OrbValues()
	if len(values) != 1 && len(values) != 2 {
		t.Fatalf("the death left %d orbs, want the two sevens the award split fourteen into", len(values))
	}
	for _, v := range values {
		if v != 7 {
			t.Errorf("the death left an orb worth %d, want the seven of the split", v)
		}
	}
	if len(w.Takes) < 2 {
		t.Fatalf("the orbs were taken %d times, want both sevens", len(w.Takes))
	}
	report := w.LastExperience()
	if report.Total != 14 || report.Level != 1 || math.Abs(float64(report.Progress)-7.0/9.0) > 0.02 {
		t.Errorf("after both orbs: total=%d level=%d progress=%g, want 14, 1 and seven-ninths",
			report.Total, report.Level, report.Progress)
	}

	awaitDeath(t, dier)
	dier.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.ClientCommandPerformRespawn)
	})
	awaitRespawn(t, dier)
	dier.ExpectHealth()
	respawned := readExperience(t, dier)
	if respawned.Total != 0 || respawned.Level != 0 || respawned.Progress != 0 {
		t.Errorf("the respawn read total=%d level=%d progress=%g, want the empty bar",
			respawned.Total, respawned.Level, respawned.Progress)
	}
	dier.Disconnect()
	taker.Disconnect()
}

func TestHighLevelDeathOrbs(t *testing.T) {
	t.Parallel()
	cfg, setup := servertest.ExperienceSetup(t, "Taker", "HighDier", "ControlDier")
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance

	srv, connect := servertest.Start(t, cfg, setup)
	taker := connect()
	taker.JoinAs("Taker")

	highDier := connect()
	highDier.JoinAs("HighDier")

	controlDier := connect()
	controlDier.JoinAs("ControlDier")
	servertest.HoldTicks(t, srv)

	highDier.MoveTo(1.5, 64, 0.5, 0, 0)
	controlDier.MoveTo(1.5, 64, 0.5, 0, 0)

	taker.Settle()
	highDier.Settle()
	controlDier.Settle()

	taker.ChatCommand("gamerule keep_inventory false")
	taker.ChatCommand("xp set HighDier 500000000 levels")
	taker.ChatCommand("xp set ControlDier 30 levels")
	taker.Settle()
	highDier.Settle()
	controlDier.Settle()

	w := servertest.NewOrbWatcher(t, taker)
	taker.ChatCommand("kill HighDier")
	taker.SettleAndCollect(w.See)
	awaitDeath(t, highDier)
	if len(w.OrbIDs) != 0 {
		t.Errorf("death at level 500000000 spawned %d orbs (%v), want 0", len(w.OrbIDs), w.OrbValues())
	}

	control := servertest.NewOrbWatcher(t, taker)
	taker.ChatCommand("kill ControlDier")
	taker.SettleAndCollect(control.See)
	awaitDeath(t, controlDier)
	var total int
	for _, v := range control.OrbValues() {
		total += v
	}
	if len(control.OrbIDs) != 4 || total != 100 {
		t.Errorf("death at level 30 spawned %d orbs worth %d (%v), want 4 orbs worth 100",
			len(control.OrbIDs), total, control.OrbValues())
	}

	controlDier.Disconnect()
	highDier.Disconnect()
	taker.Disconnect()
}

var respawnNoise = servertest.Background.Or(servertest.ChunkStream).Or(servertest.EntityMoves).Or(servertest.BlockChanges).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlayEntityEvent,
	protocol.IDPlayEntityMetadata, protocol.IDPlayPickupItem, protocol.IDPlayRemoveEntities,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySoundEffect, protocol.IDPlaySpawnEntity,
	protocol.IDPlaySystemChat, protocol.IDPlayWorldEvent)

func awaitRespawn(t *testing.T, c *servertest.Client) {
	t.Helper()
	for gotID := range c.Packets(servertest.ExpectTimeout) {
		t.Helper()
		if respawnNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayRespawn:
			return
		default:
			t.Fatalf("unexpected packet 0x%02X while waiting for the respawn", gotID)
		}
	}
	t.Fatal("no Respawn packet arrived")
}

func TestTwoOrbsNextToEachOtherMerge(t *testing.T) {
	t.Parallel()
	cfg, _ := servertest.ExperienceSetup(t)

	srv, c, _ := servertest.JoinAs(t, cfg, "Watcher")

	w := servertest.NewOrbWatcher(t, c)
	first := srv.SpawnOrb(8, 64, 8, 1)
	for range 39 {
		srv.SpawnOrb(300, 64, 300, 1)
	}
	second := srv.SpawnOrb(8.2, 64, 8, 1)

	removed := int32(0)
	w.ReadUntilTicks(srv, 120, func() bool { return len(w.Removed) > 0 })
	for _, id := range w.Removed {
		if id == first || id == second {
			removed = id
		}
	}
	if removed == 0 {
		t.Logf("removed=%v orbIDs=%v takes=%v", w.Removed, w.OrbIDs, w.Takes)
		t.Fatal("neither of the pair was merged away within the scan's rhythm")
	}

	c.MoveTo(8.5, 64, 8.5, 0, 0)
	w.ReadUntilTicks(srv, 240, func() bool {
		return len(w.Takes) >= 2 && len(w.Exps) >= 2
	})
	if len(w.Takes) < 2 {
		t.Fatalf("the merged orb was taken %d times, want the two pickups of the merged count", len(w.Takes))
	}
	report := w.LastExperience()
	if report.Total != 2 {
		t.Errorf("experience total after both pickups = %d, want the merged pair's two", report.Total)
	}
}
