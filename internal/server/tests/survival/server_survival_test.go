package survival

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestPlayerJoinsInConfiguredMode(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.GameMode = "creative"

	_, c := servertest.Dial(t, cfg)
	c.Login("Testificate")
	c.Configure()

	var sawAbilities bool
	for packetID, data := range c.Packets(servertest.JoinTimeout) {
		switch packetID {
		case protocol.IDPlayAbilities:
			if got := protocol.NewReader(data).ReadI8(); got != servertest.AbilityFlagsFor(protocol.GameModeCreative) {
				t.Errorf("abilities flags = %#04x, want the creative set", got)
			}
			sawAbilities = true
		case protocol.IDPlayChunkBatchFinished:
			if !sawAbilities {
				t.Fatal("the join sequence ended before abilities arrived")
			}
			return
		}
	}
	t.Fatalf("the join did not finish within %s", servertest.JoinTimeout)
}

func TestGameModeCommand(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, c := servertest.Dial(t, cfg, servertest.OpsListing(t, "Testificate"))
	playerUUID := c.Login("Testificate")
	c.Configure()
	c.EnterWorldAs("Testificate")

	for _, tc := range []struct {
		word string
		mode uint8
	}{
		{"creative", protocol.GameModeCreative},
		{"spectator", protocol.GameModeSpectator},
		{"adventure", protocol.GameModeAdventure},
		{"survival", protocol.GameModeSurvival},
	} {
		c.ChatCommand("gamemode " + tc.word)
		c.ExpectModePackets(playerUUID, tc.mode, true)
	}

	c.ChatCommand("gamemode 1")
	c.Settle()
	c.Disconnect()

	root := servertest.ReadPlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Testificate"))
	if got, ok := nbt.Get[nbt.Int](root, "playerGameType"); !ok || got != nbt.Int(protocol.GameModeSurvival) {
		t.Errorf("playerGameType = %v, %v; want %d (survival, the last named mode)", got, ok, protocol.GameModeSurvival)
	}
}

func TestFallDamage(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	watcher := connect()
	watcher.JoinAs("Watcher")

	faller := connect()
	fallerID := faller.JoinAs("Faller")

	watcher.ExpectPlayerAdded("Faller")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Faller")

	srv.StopTick()

	faller.MoveToGround(0.5, 70, 0.5, false)
	faller.MoveToGround(0.5, 67, 0.5, false)
	faller.MoveToGround(0.5, 64, 0.5, true)

	faller.AwaitPlay(protocol.IDPlayLevelParticles)
	got := faller.ExpectHealth()
	if wantHealth, wantFood, wantSat := float32(17.0), int32(20), float32(5.0); got.Health != wantHealth || got.Food != wantFood || got.Saturation != wantSat {
		t.Errorf("after the fall: health=%v food=%v saturation=%v, want %v/%v/%v",
			got.Health, got.Food, got.Saturation, wantHealth, wantFood, wantSat)
	}
	faller.ExpectDamageEvent(fallerID, "minecraft:fall", 0)

	watcher.AwaitPlay(protocol.IDPlayLevelParticles)
	watcher.ExpectDamageEvent(fallerID, "minecraft:fall", 0)

	faller.Disconnect()
	root := servertest.ReadPlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Faller"))
	if health, ok := nbt.Get[nbt.Float](root, "Health"); !ok || health != 17 {
		t.Errorf("player file Health = %v, %v; want 17, true", health, ok)
	}
	if food, ok := nbt.Get[nbt.Int](root, "foodLevel"); !ok || food != 20 {
		t.Errorf("player file foodLevel = %v, %v; want 20, true", food, ok)
	}
	if sat, ok := nbt.Get[nbt.Float](root, "foodSaturationLevel"); !ok || sat != 5 {
		t.Errorf("player file foodSaturationLevel = %v, %v; want 5, true", sat, ok)
	}
	if mode, ok := nbt.Get[nbt.Int](root, "playerGameType"); !ok || mode != 0 {
		t.Errorf("player file playerGameType = %v, %v; want 0 (survival)", mode, ok)
	}
}

func TestHoneyLandingPlaysTheSlideAndTheFall(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg, func(s *server.Server) {
		s.SetLoadedBlock(0, 63, 0, servertest.BlockState(t, "minecraft:honey_block"))
	})
	watcher := connect()
	watcher.JoinAs("Watcher")

	c := connect()
	playerID := c.JoinAs("Faller")
	watcher.ExpectPlayerAdded("Faller")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Faller")
	srv.StopTick()

	c.MoveToGround(0.5, 75, 0.5, false)
	c.MoveToGround(0.5, 64, 0.5, true)

	slide, _ := registry.SoundEventID("minecraft:block.honey_block.slide")
	fall, _ := registry.SoundEventID("minecraft:block.honey_block.fall")

	landedEvent := false
	c.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySoundEffect:
			switch protocol.NewReader(data).ReadVarInt() - 1 {
			case slide:
				t.Error("the honey landing sent the lander its own slide sound")
			case fall:
				t.Error("the honey landing sent the lander its own fall sound")
			}
		case protocol.IDPlayEntityEvent:
			r := protocol.NewReader(data)
			if r.ReadI32() == playerID && r.ReadU8() == protocol.EntityEventHoneySlide {
				landedEvent = true
			}
		}
	})

	var sawSlide, sawFall, sawEvent bool
	watcher.SettleAndCollect(func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySoundEffect:
			switch protocol.NewReader(data).ReadVarInt() - 1 {
			case slide:
				sawSlide = true
			case fall:
				sawFall = true
			}
		case protocol.IDPlayEntityEvent:
			r := protocol.NewReader(data)
			if r.ReadI32() == playerID && r.ReadU8() == protocol.EntityEventHoneySlide {
				sawEvent = true
			}
		}
	})

	if got := srv.PlayerHealth("Faller"); math.Abs(got-19) > 1e-3 {
		t.Errorf("health after the eleven-block fall onto honey = %v, want 19", got)
	}
	if !landedEvent {
		t.Error("the honey landing did not tell the lander of the slide event")
	}
	if !sawEvent {
		t.Error("the honey landing broadcast no slide event to a watcher")
	}
	if !sawSlide {
		t.Error("the honey landing sent no slide sound to a watcher")
	}
	if !sawFall {
		t.Error("the honey landing that damaged sent no fall sound to a watcher")
	}
}

func testFallResettingEffect(t *testing.T, effectName string) {
	t.Helper()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)
	plain := connect()
	plain.JoinAs("Plain")

	under := connect()
	under.JoinAs("Under")

	srv.GiveEffect("Under", effectName, 600, 0, false)
	under.AwaitMobEffect()

	srv.StopTick()
	plain.FallSix(0.5)
	under.FallSix(20.5)

	if got := srv.PlayerHealth("Plain"); got != 17 {
		t.Errorf("health of the plain faller = %v, want 17, the fall having cost the three past the safe distance", got)
	}
	if got := srv.PlayerHealth("Under"); got != 20 {
		t.Errorf("health of the faller under %s = %v, want 20, the effect having reset the fall", effectName, got)
	}
}

func jumpSteps() []float64 {
	step := func(v float64) float64 { return (v - 0.08) * 0.98 }
	steps := []float64{}
	for v := 0.42; len(steps) < 25; v = step(v) {
		steps = append(steps, v)
	}
	return steps
}

func TestDeathEmptiesTheSlotsOnTheDeathScreen(t *testing.T) {
	t.Parallel()
	cfg := servertest.SurvivalConfig()

	srv, c, entityID := servertest.JoinAs(t, cfg, "Dier")

	diamond, _ := registry.ItemID("minecraft:diamond")
	stone, _ := registry.ItemID("minecraft:stone")
	srv.GiveSlot("Dier", player.HotbarSlot, protocol.ItemStack{ItemID: diamond, Count: 7})
	srv.GiveSlot("Dier", 9, protocol.ItemStack{ItemID: stone, Count: 3})

	c.MoveStep(0.5, 94, 0.5, false)
	c.MoveStep(0.5, 64, 0.5, true)

	gotDiamond, gotStone := false, false
	for !gotDiamond || !gotStone {
		item := c.ExpectDroppedItem()
		switch {
		case item.Stack.ItemID == diamond && item.Stack.Count == 7:
			gotDiamond = true
		case item.Stack.ItemID == stone && item.Stack.Count == 3:
			gotStone = true
		default:
			c.T.Errorf("death dropped an unexpected %+v", item.Stack)
		}
	}

	fellMessage := protocol.Text{
		Translate: "death.fell.accident.generic",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Dier")},
	}
	c.ExpectCombatDeath(entityID, fellMessage)
	if got := servertest.ExpectEmptiedSlot(c); got != 9 {
		t.Errorf("the first emptied slot = %d, want 9, the main inventory's stone", got)
	}
	if got := servertest.ExpectEmptiedSlot(c); got != 36 {
		t.Errorf("the second emptied slot = %d, want 36, the hotbar's diamond", got)
	}
	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayContainerSlot))
}

func ladderColumn(t *testing.T, srv *server.Server, top int32) {
	t.Helper()
	ladder := servertest.BlockStateWith(t, "minecraft:ladder", "facing=east,waterlogged=false")
	servertest.PollUntil(t, 10*time.Second, func() bool { return srv.BlockAt(10, 63, 10) != 0 })
	for y := int32(64); y <= top; y++ {
		if !srv.SetBlock(10, y, 10, ladder) {
			t.Fatal("the ladder column's chunk was not loaded")
		}
	}
}

func climbFall(c *servertest.Client, x, y, z float64, slide int, drift float64) {
	c.MoveToGround(x, y, z, false)
	for range slide {
		y -= 0.15
		x += drift
		c.MoveToGround(x, y, z, false)
	}
}

func TestALadderCatchesAFallUnhurt(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c, _ := servertest.JoinAs(t, cfg, "Catcher")

	ladderColumn(t, srv, 71)

	c.MoveToGround(10.5, 74, 10.5, false)
	climbFall(c, 10.5, 68.8, 10.5, 32, 0)
	c.MoveToGround(10.5, 64, 10.5, true)

	c.ExpectNoneWithinTicks(srv, 6, servertest.PacketIs(protocol.IDPlayDamageEvent, protocol.IDPlaySetHealth))
}

func TestVoidDamage(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c, entityID := servertest.JoinAs(t, cfg, "Testificate")
	servertest.HoldTicks(t, srv)

	c.MoveToGround(0.5, -129, 0.5, false)
	c.Settle()

	var hits int
	first := float32(-1)
	c.PumpTicks(srv, 25, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayDamageEvent:
			hits++
			if got := r.ReadVarInt(); got != entityID {
				t.Errorf("damage landed on entity %d, want %d", got, entityID)
			}
			if got, want := r.ReadVarInt(), registry.MustID("minecraft:damage_type", "minecraft:out_of_world"); got != want {
				t.Errorf("damage type ID = %d, want %d (out_of_world)", got, want)
			}
		case protocol.IDPlaySetHealth:
			if first < 0 {
				first = r.ReadF32()
			}
		}
		return false
	})
	if hits != 3 {
		t.Errorf("%d void hits in 25 ticks, want 3", hits)
	}
	if want := float32(16.0); first != want {
		t.Errorf("health = %v after the first hit, want %v", first, want)
	}
}

func TestStarvation(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	root := nbt.Compound{
		"playerGameType":      nbt.Int(0),
		"Health":              nbt.Float(20),
		"foodLevel":           nbt.Int(0),
		"foodSaturationLevel": nbt.Float(0),
		"foodExhaustionLevel": nbt.Float(0),
	}
	data, err := nbt.Encode("", root)
	if err != nil {
		t.Fatalf("encode player file: %v", err)
	}
	path := servertest.PlayerFile(cfg.LevelName, "Hungry")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create player directory: %v", err)
	}
	if err := servertest.WriteGzip(path, data); err != nil {
		t.Fatalf("write player file: %v", err)
	}

	_, c, entityID := servertest.JoinAs(t, cfg, "Hungry")

	got := c.ExpectHealth()
	if got.Health >= 20 {
		t.Fatalf("health = %v, want a bite of starvation taken out of it", got.Health)
	}
	if got.Health < 1 {
		t.Errorf("health = %v, starvation stops at half a heart on normal difficulty", got.Health)
	}
	if got.Food != 0 {
		t.Errorf("food = %d, want 0", got.Food)
	}
	c.ExpectDamageEvent(entityID, "minecraft:starve", 0)
}

func TestPvPDamage(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	victim := connect()
	victimID := victim.JoinAs("Victim")

	attacker := connect()
	attackerID := attacker.JoinAs("Attacker")

	victim.ExpectPlayerAdded("Attacker")
	victim.ExpectAnnouncement("multiplayer.player.joined", "Attacker")

	attacker.MoveToGround(0.5, 64, 0.5, true)
	victim.MoveToGround(3.5, 64, 0.5, true)
	attacker.Settle()
	victim.Settle()
	srv.SetFood("Victim", 17)

	servertest.AwaitFullSwing(t, srv, "Attacker")
	attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(victimID) })

	got := victim.ExpectHealth()
	if got.Health == 20 && got.Food == 17 {
		got = victim.ExpectHealth()
	}
	if want := float32(19.0); got.Health != want {
		t.Errorf("victim health = %v, want %v", got.Health, want)
	}
	victim.ExpectDamageEvent(victimID, "minecraft:player_attack", attackerID+1)
	victim.ExpectHurtAnimation(victimID)

	motion := protocol.NewReader(victim.ExpectSurvival(protocol.IDPlaySetEntityMotion))
	if got := motion.ReadVarInt(); got != victimID {
		t.Errorf("velocity for entity %d, want %d", got, victimID)
	}
	vx, vy, vz := motion.ReadLpVec3()
	if err := motion.Err(); err != nil {
		victim.T.Fatalf("set entity velocity: %v", err)
	}
	if vx <= 0 || vz != 0 {
		t.Errorf("knockback = (%v, %v, %v), wanted east and no south (the victim stands east of the attacker)", vx, vy, vz)
	}
	if math.Abs(vy-0.4) > 0.1 {
		t.Errorf("knockback lift = %v, want 0.4", vy)
	}

	attacker.ExpectDamageEvent(victimID, "minecraft:player_attack", attackerID+1)

	attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(victimID) })
	attacker.Settle()
	servertest.AwaitTicks(t, srv, 12) // the window is 10 game ticks
	attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(victimID) })

	got = victim.ExpectHealth()
	if want := float32(18.0); got.Health != want {
		t.Errorf("victim health after the third hit = %v, want %v (the second, inside the window, must not have landed)", got.Health, want)
	}
	victim.ExpectDamageEvent(victimID, "minecraft:player_attack", attackerID+1)
	victim.ExpectHurtAnimation(victimID)
	victim.ExpectSurvival(protocol.IDPlaySetEntityMotion) // the push, again

	attacker.ExpectDamageEvent(victimID, "minecraft:player_attack", attackerID+1)
}

func TestDeathAndRespawn(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	watcher := connect()
	watcher.JoinAs("Watcher")

	dier := connect()
	dierID := dier.JoinAs("Dier")

	if got := watcher.ExpectPlayerAdded("Dier"); got != dierID {
		t.Fatalf("entity ID disagreement: watcher saw %d, dier is %d", got, dierID)
	}
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Dier")

	dier.MoveToGround(0.5, 94, 0.5, false)
	dier.MoveToGround(0.5, 64, 0.5, true)

	dier.AwaitPlay(protocol.IDPlayLevelParticles)
	if got := dier.ExpectHealth(); got.Health != 0 {
		t.Fatalf("health after the fall = %v, want 0", got.Health)
	}
	dier.ExpectDamageEvent(dierID, "minecraft:fall", 0)
	fellMessage := protocol.Text{
		Translate: "death.fell.accident.generic",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Dier")},
	}
	dier.ExpectCombatDeath(dierID, fellMessage)
	dier.ExpectDeathMessage(fellMessage)

	watcher.AwaitPlay(protocol.IDPlayLevelParticles)
	watcher.ExpectDamageEvent(dierID, "minecraft:fall", 0)
	watcher.ExpectDeathMessage(fellMessage)
	watcher.ExpectEntityEvent(dierID, protocol.EntityStatusDeath)
	watcher.ExpectDeathMetadata(dierID)

	dier.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) { b.PutVarInt(protocol.ClientCommandPerformRespawn) })

	respawnData, ok := servertest.ReadUntil(t, dier, servertest.ExpectTimeout, protocol.IDPlayRespawn)
	if !ok {
		t.Fatal("no respawn packet arrived")
	}
	r := protocol.NewReader(respawnData)
	if got := r.ReadVarInt(); got != registry.MustID("minecraft:dimension_type", "minecraft:overworld") {
		t.Errorf("respawn dimension type = %d, want the overworld", got)
	}
	if got := r.ReadString(32767); got != "minecraft:overworld" {
		t.Errorf("respawn dimension = %q, want minecraft:overworld", got)
	}
	r.ReadI64() // hashed seed
	if got := uint8(r.ReadVarInt()); got != protocol.GameModeSurvival {
		t.Errorf("respawn game mode = %d, want %d (the mode survived the death)", got, protocol.GameModeSurvival)
	}
	if got := r.ReadVarInt(); got != 0 {
		t.Errorf("respawn previous game mode = %d, want 0 (absent)", got)
	}
	if r.ReadBool() {
		t.Error("respawn flags a debug world")
	}
	if !r.ReadBool() {
		t.Error("respawn does not flag its superflat world")
	}
	if !r.ReadBool() {
		t.Error("respawn carries no death location")
	} else {
		r.ReadString(32767) // death dimension
		r.ReadPosition()
	}
	if got := r.ReadVarInt(); got != 0 {
		t.Errorf("respawn portal cooldown = %d, want 0", got)
	}
	if got := r.ReadVarInt(); got != -63 {
		t.Errorf("respawn sea level = %d, want -63", got)
	}
	if got := r.ReadU8(); got != 0 {
		t.Errorf("respawn data kept = %#02x, want 0 (a normal respawn keeps nothing)", got)
	}
	if err := r.Err(); err != nil {
		t.Fatalf("respawn: %v", err)
	}
	if r.Remaining() != 0 {
		t.Errorf("respawn packet has %d bytes left over", r.Remaining())
	}

	alive := dier.ExpectHealth()
	if alive.Health != 20 || alive.Food != 20 || alive.Saturation != 5 {
		t.Errorf("after the respawn: health=%v food=%v saturation=%v, want 20/20/5", alive.Health, alive.Food, alive.Saturation)
	}
	if got := dier.Expect(protocol.IDPlaySetExperience); len(got) == 0 {
		t.Error("no experience packet after the respawn")
	}
	if got := protocol.NewReader(dier.Expect(protocol.IDPlayAbilities)).ReadI8(); got != 0 {
		t.Errorf("abilities flags after respawn = %#04x, want 0 (survival)", got)
	}

	sync := protocol.NewReader(dier.Expect(protocol.IDPlaySyncPosition))
	sync.ReadVarInt() // teleport ID
	if x, y, z := sync.ReadF64(), sync.ReadF64(), sync.ReadF64(); x != 0.5 || y != 64 || z != 0.5 {
		t.Errorf("respawn position = (%v, %v, %v), want the world spawn (0.5, 64, 0.5)", x, y, z)
	}
	if got := protocol.NewReader(dier.ExpectWithinTicks(srv, 100, protocol.IDPlayGameEvent)).ReadU8(); got != protocol.GameEventStartWaitingForChunks {
		t.Errorf("game event after the respawn = %d, want %d (start waiting for level chunks)", got, protocol.GameEventStartWaitingForChunks)
	}

	remove := protocol.NewReader(watcher.ExpectSurvival(protocol.IDPlayRemoveEntities))
	if got := remove.ReadVarInt(); got != 1 {
		t.Fatalf("removed entities = %d, want 1", got)
	}
	if got := remove.ReadVarInt(); got != dierID {
		t.Errorf("removed entity = %d, want %d", got, dierID)
	}
	spawn := protocol.NewReader(watcher.ExpectSurvival(protocol.IDPlaySpawnEntity))
	if got := spawn.ReadVarInt(); got != dierID {
		t.Errorf("respawned entity = %d, want %d", got, dierID)
	}
	if got := spawn.ReadUUID(); got != protocol.OfflineUUID("Dier") {
		t.Errorf("respawned entity UUID = %s, want Dier's", got)
	}
	if got := spawn.ReadVarInt(); got != protocol.EntityTypePlayer {
		t.Errorf("respawned entity type = %d, want a player", got)
	}
	if err := spawn.Err(); err != nil {
		t.Fatalf("spawn entity: %v", err)
	}
	watcher.ExpectMetadata()
	watcher.ExpectPairingEquipment(dierID)
}

func TestADeathFallsOverForTheWatchers(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg)

	watcher := connect()
	watcher.JoinAs("Watcher")

	dier := connect()
	dierID := dier.JoinAs("Dier")

	if got := watcher.ExpectPlayerAdded("Dier"); got != dierID {
		t.Fatalf("entity ID disagreement: watcher saw %d, dier is %d", got, dierID)
	}
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Dier")

	dier.MoveToGround(0.5, 94, 0.5, false)
	dier.MoveToGround(0.5, 64, 0.5, true)

	fellMessage := protocol.Text{
		Translate: "death.fell.accident.generic",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Dier")},
	}

	watcher.AwaitPlay(protocol.IDPlayLevelParticles)
	watcher.ExpectDamageEvent(dierID, "minecraft:fall", 0)
	watcher.ExpectDeathMessage(fellMessage)
	watcher.ExpectEntityEvent(dierID, protocol.EntityStatusDeath)
	watcher.ExpectDeathMetadata(dierID)

	watcher.ExpectEntityEvent(dierID, protocol.EntityStatusDeathPoof)
	remove := protocol.NewReader(watcher.ExpectSurvival(protocol.IDPlayRemoveEntities))
	if got := remove.ReadVarInt(); got != 1 {
		t.Fatalf("removed entities = %d, want just the dead one", got)
	}
	if got := remove.ReadVarInt(); got != dierID {
		t.Errorf("removed entity = %d, want the corpse's %d", got, dierID)
	}
	if err := remove.Err(); err != nil {
		t.Fatalf("remove entities: %v", err)
	}

	dier.Send(protocol.IDPlayClientCommandIn, func(b *protocol.Buffer) { b.PutVarInt(protocol.ClientCommandPerformRespawn) })
	watcher.ExpectSurvival(protocol.IDPlayRemoveEntities)
	spawn := protocol.NewReader(watcher.ExpectSurvival(protocol.IDPlaySpawnEntity))
	if got := spawn.ReadVarInt(); got != dierID {
		t.Errorf("respawned entity = %d, want %d", got, dierID)
	}
}

func TestSurvivalDiggingChecksTheMode(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c, _ := servertest.JoinAs(t, cfg, "Digger", servertest.OpsListing(t, "Digger"))
	c.MoveToGround(0.5, 64, 10.5, true)
	c.Settle()
	ice, ok := registry.FindState("minecraft:ice", nil)
	if !ok {
		t.Fatal("the registry holds no ice")
	}
	if !srv.SetBlock(0, 63, 12, ice) {
		t.Fatal("could not stand the ice")
	}
	srv.GiveSlot("Digger", player.HotbarSlot, servertest.EnchantedStack(t, "minecraft:diamond_pickaxe", "minecraft:efficiency", 2))
	ground := srv.BlockAt(0, 63, 12)
	if ground == 0 {
		t.Fatal("the block to dig is already air")
	}

	c.StartDigging(0, 63, 12)
	c.StopDigging(0, 63, 12)
	change := c.ExpectBlockChange()
	water := registry.BlockWater.DefaultState()
	if change.State != water {
		t.Errorf("block after the finished dig = %d, want water (%d)", change.State, water)
	}
	if got := srv.BlockAt(0, 63, 12); got != water {
		t.Errorf("block after the finished dig in the world = %d, want water (%d)", got, water)
	}

	c.ChatCommand("gamemode creative")
	c.ExpectModePackets(protocol.OfflineUUID("Digger"), protocol.GameModeCreative, true)

	ground = srv.BlockAt(0, 63, 13)
	if ground == 0 {
		t.Fatal("the block to click away is already air")
	}
	c.StartDigging(0, 63, 13)
	change = c.ExpectBlockUpdate()
	for change.X != 0 || change.Y != 63 || change.Z != 13 {
		change = c.ExpectBlockUpdate()
	}
	if change.State != 0 {
		t.Errorf("block after a creative click = %d, want air", change.State)
	}
}

func TestAdventureAndSpectatorCannotBuild(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c, _ := servertest.JoinAs(t, cfg, "Wanderer", servertest.OpsListing(t, "Wanderer"))

	c.ChatCommand("gamemode adventure")
	c.ExpectModePackets(protocol.OfflineUUID("Wanderer"), protocol.GameModeAdventure, true)

	stone, _ := registry.ItemID("minecraft:stone")
	ground := srv.BlockAt(0, 63, 12)
	if ground == 0 {
		t.Fatal("the block to break at is already air")
	}

	c.StartDigging(0, 63, 12)
	c.StopDigging(0, 63, 12)
	if seq := c.ExpectBlockAck(); seq != 1 {
		t.Errorf("acknowledged sequence = %d, want 1", seq)
	}
	if got := srv.BlockAt(0, 63, 12); got != ground {
		t.Errorf("block after an adventure dig = %d, want it still standing (%d)", got, ground)
	}

	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: stone, Count: 1})
	c.PlaceBlock(0, 63, 12, protocol.FaceTop)
	if seq := c.ExpectBlockAck(); seq != 1 {
		t.Errorf("acknowledged sequence = %d, want 1", seq)
	}
	if got := srv.BlockAt(0, 64, 12); got != 0 {
		t.Errorf("block after an adventure placement = %d, want the spot still empty", got)
	}

	c.ChatCommand("gamemode spectator")
	c.ExpectModePackets(protocol.OfflineUUID("Wanderer"), protocol.GameModeSpectator, true)

	c.BreakBlock(0, 63, 12)
	if seq := c.ExpectBlockAck(); seq != 1 {
		t.Errorf("acknowledged sequence = %d, want 1", seq)
	}
	if got := srv.BlockAt(0, 63, 12); got != ground {
		t.Errorf("block after a spectator dig = %d, want it still standing", got)
	}
}

func TestALoadingPlayerCannotBeHurt(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, connect := servertest.Start(t, cfg)
	srv.StopTick()

	c := connect()
	c.Login("Loader")
	c.Configure()
	c.EnterWorldLoading("Loader")

	c.MoveToGround(0.5, 94, 0.5, false)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlaySetHealth))

	c.Send(protocol.IDPlayLoaded, func(*protocol.Buffer) {})
	c.MoveToGround(0.5, 94, 0.5, false)
	c.MoveToGround(0.5, 64, 0.5, true)
	c.AwaitPlay(protocol.IDPlayLevelParticles)
	if got := c.ExpectHealth(); got.Health != 0 {
		t.Errorf("a loaded player's thirty-block fall left %v health, want the fall to kill", got.Health)
	}
}

func TestBreakingABlockInSurvivalCostsExhaustion(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c, _ := servertest.JoinAs(t, cfg, "Digger", servertest.OpsListing(t, "Digger"))
	c.MoveToGround(0.5, 64, 10.5, true)
	c.Settle()
	ice, ok := registry.FindState("minecraft:ice", nil)
	if !ok {
		t.Fatal("the registry holds no ice")
	}
	if !srv.SetBlock(0, 63, 12, ice) {
		t.Fatal("could not stand the ice")
	}
	srv.GiveSlot("Digger", player.HotbarSlot, servertest.EnchantedStack(t, "minecraft:diamond_pickaxe", "minecraft:efficiency", 2))

	c.StartDigging(0, 63, 12)
	c.BreakBlock(0, 63, 12)
	c.ExpectBlockChange()
	if got := srv.PlayerExhaustion("Digger"); math.Abs(got-0.005) > 1e-9 {
		t.Errorf("exhaustion after a survival break = %v, want 0.005", got)
	}
	c.Settle()

	c.ChatCommand("gamemode creative")
	c.ExpectModePackets(protocol.OfflineUUID("Digger"), protocol.GameModeCreative, true)
	c.StartDigging(0, 63, 13)
	c.ExpectBlockChange()
	if got := srv.PlayerExhaustion("Digger"); math.Abs(got-0.005) > 1e-9 {
		t.Errorf("exhaustion after a creative break = %v, want the survival break's 0.005 alone", got)
	}
}

func TestDeathDestroysItemsWithTheVanishingCurse(t *testing.T) {
	t.Parallel()
	srv, c, entityID := servertest.JoinAs(t, servertest.SurvivalConfig(), "Dier")

	cursed := servertest.EnchantedStack(t, "minecraft:diamond_sword", "minecraft:vanishing_curse", 1)
	plain := protocol.ItemStack{ItemID: cursed.ItemID, Count: 1}
	srv.GiveSlot("Dier", 9, cursed)
	srv.GiveSlot("Dier", 10, plain)

	c.MoveStep(0.5, 94, 0.5, false)
	c.MoveStep(0.5, 64, 0.5, true)

	item := c.ExpectDroppedItem()
	if item.Stack.ItemID != plain.ItemID || len(item.Stack.Enchantments) != 0 {
		t.Errorf("death dropped %+v, want the plain sword", item.Stack)
	}
	fellMessage := protocol.Text{
		Translate: "death.fell.accident.generic",
		With:      []protocol.Text{servertest.PlayerDisplayComponent("Dier")},
	}
	c.ExpectCombatDeath(entityID, fellMessage)
}
