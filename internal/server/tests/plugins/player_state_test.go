package plugins_test

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

// statePlugin joins the named players on a held loop and returns their handles.
func statePlugin(t *testing.T, names ...string) (*server.Server, plugin.Server, func(func()), []*servertest.Client) {
	t.Helper()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	var host plugin.Server
	srv := servertest.NewTestServerWithPlugins(t, cfg, []plugin.Registration{{Name: "state", Plugin: &testPlugin{enable: func(s plugin.Server) error { host = s; return nil }}}})
	var clients []*servertest.Client
	for _, name := range names {
		c := servertest.DialServer(t, srv)
		c.ViewAsk = config.MinDistance
		c.Join(name)
		clients = append(clients, c)
	}
	servertest.HoldTicks(t, srv)
	run := func(f func()) {
		t.Helper()
		ran := false
		host.Scheduler().RunTask(func() { f(); ran = true })
		servertest.RunTicks(t, srv, 1)
		if !ran {
			t.Fatal("plugin task did not complete")
		}
	}
	for _, c := range clients {
		c.ReadTicks(srv, 2, func(int32, []byte) bool { return false })
	}
	return srv, host, run, clients
}

// lastPacket is the newest packet of id the client was sent so far.
func lastPacket(c *servertest.Client, srv *server.Server, id int32) (got []byte) {
	c.ReadTicks(srv, 0, func(gotID int32, data []byte) bool {
		if gotID == id {
			got = data
		}
		return false
	})
	return got
}

func handle(t *testing.T, h plugin.Server, name string) plugin.Player {
	t.Helper()
	p, ok := h.PlayerNamed(name)
	if !ok {
		t.Fatalf("player %s missing", name)
	}
	return p
}

// vanilla: ClientboundSetHealthPacket, ClientboundSetExperiencePacket
func TestPluginPlayerFoodAndExperience(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Eater")
	c, p := cs[0], handle(t, h, "Eater")
	run(func() { p.SetFood(7); p.SetSaturation(3); p.SetExhaustion(1.5) })
	r := protocol.NewReader(lastPacket(c, srv, protocol.IDPlaySetHealth))
	if r.ReadF32() <= 0 || r.ReadVarInt() != 7 || r.ReadF32() != 3 {
		t.Fatal("health packet food or saturation")
	}
	if p.Food() != 7 || p.Saturation() != 3 || p.Exhaustion() != 1.5 {
		t.Fatalf("food %d saturation %v exhaustion %v", p.Food(), p.Saturation(), p.Exhaustion())
	}
	run(func() { p.SetLevel(5) })
	r = protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlaySetExperience))
	if r.ReadF32() != 0 || r.ReadVarInt() != 5 {
		t.Fatal("experience packet level")
	}
	run(func() { p.SetProgress(0.5) })
	r = protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlaySetExperience))
	if r.ReadF32() != 0.5 || p.Progress() != 0.5 || p.Level() != 5 {
		t.Fatal("experience progress")
	}
	before := p.TotalExperience()
	run(func() { p.GiveExperience(10) })
	r = protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlaySetExperience))
	r.ReadF32()
	r.ReadVarInt()
	if total := r.ReadVarInt(); int(total) != before+10 || p.TotalExperience() != before+10 {
		t.Fatalf("total experience = %d, want %d", total, before+10)
	}
	run(func() { p.GiveExperience(1 << 31) })
	if got, want := p.TotalExperience(), before+10+(1<<31); got != want {
		t.Fatalf("total experience after GiveExperience(1<<31) = %d, want %d", got, want)
	}
	run(func() { p.SetTotalExperience(1 << 31) })
	if got := p.TotalExperience(); got != 1<<31 {
		t.Fatalf("total experience after SetTotalExperience(1<<31) = %d", got)
	}
}

// vanilla: ClientboundPlayerAbilitiesPacket, ServerPlayer.setGameMode
func TestPluginPlayerAbilitiesAndGameMode(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Flyer", "Watcher")
	c, w, p := cs[0], cs[1], handle(t, h, "Flyer")
	run(func() { p.SetGameMode(plugin.Survival) })
	if p.GameMode() != plugin.Survival || p.AllowFlight() || p.Flying() {
		t.Fatal("survival player able to fly")
	}
	c.ReadTicks(srv, 0, func(int32, []byte) bool { return false })
	abilities := func() (flags uint8, fly, walk float32) {
		r := protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlayAbilities))
		return r.ReadU8(), r.ReadF32(), r.ReadF32()
	}
	run(func() { p.SetFlying(true) })
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayAbilities))
	run(func() { p.SetAllowFlight(true) })
	if flags, _, _ := abilities(); flags&protocol.AbilityAllowFlying == 0 || !p.AllowFlight() {
		t.Fatalf("allow flight flags %x", flags)
	}
	// A new player answers Bukkit's defaults, twice vanilla's ability values.
	if p.FlySpeed() != 0.1 || p.WalkSpeed() != 0.2 {
		t.Fatalf("new player fly %v walk %v, want 0.1 and 0.2", p.FlySpeed(), p.WalkSpeed())
	}
	// Setting the defaults back changes nothing on the wire or the attribute.
	run(func() { p.SetFlySpeed(0.1); p.SetWalkSpeed(0.2) })
	c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
		if id == protocol.IDPlayAbilities {
			r := protocol.NewReader(data)
			r.ReadU8()
			if fly, walk := r.ReadF32(), r.ReadF32(); fly != 0.05 || walk != 0.1 {
				t.Fatalf("defaults sent as fly %v walk %v, want vanilla's 0.05 and 0.1", fly, walk)
			}
		}
		return false
	})
	var base float64
	run(func() {
		if a, ok := p.Attribute(registry.AttributeMovementSpeed); ok {
			base = a.Base()
		}
	})
	if base != float64(float32(0.1)) {
		t.Fatalf("movement speed base %v after SetWalkSpeed(0.2), want 0.1", base)
	}
	run(func() { p.SetFlying(true); p.SetFlySpeed(0.4); p.SetWalkSpeed(0.6) })
	var flags uint8
	var fly, walk float32
	c.ReadTicks(srv, 0, func(id int32, data []byte) bool {
		if id == protocol.IDPlayAbilities {
			r := protocol.NewReader(data)
			flags, fly, walk = r.ReadU8(), r.ReadF32(), r.ReadF32()
		}
		return false
	})
	if flags&protocol.AbilityFlying == 0 || fly != 0.2 || walk != 0.3 || !p.Flying() || p.FlySpeed() != 0.4 || p.WalkSpeed() != 0.6 {
		t.Fatalf("abilities flags %x fly %v walk %v", flags, fly, walk)
	}
	run(func() { p.SetAllowFlight(false) })
	if flags, _, _ := abilities(); flags&(protocol.AbilityAllowFlying|protocol.AbilityFlying) != 0 || p.Flying() {
		t.Fatalf("revoked flight flags %x", flags)
	}

	w.ReadTicks(srv, 0, func(int32, []byte) bool { return false })
	run(func() { p.SetGameMode(plugin.Creative) })
	r := protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlayGameEvent))
	if r.ReadU8() != protocol.GameEventChangeGameMode || r.ReadF32() != float32(plugin.Creative) || p.GameMode() != plugin.Creative {
		t.Fatal("game event")
	}
	if flags, _, _ := abilities(); flags&protocol.AbilityAllowFlying == 0 {
		t.Fatalf("creative flags %x", flags)
	}
	w.ExpectWithinTicks(srv, 0, protocol.IDPlayPlayerInfoUpdate)
	if p.Sneaking() || p.Sprinting() {
		t.Fatal("idle player sneaking or sprinting")
	}
}

// vanilla: ServerGamePacketListenerImpl.handleChat, handleChatCommand
func TestPluginPlayerChat(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Talker", "Hearer")
	hearer, p := cs[1], handle(t, h, "Talker")
	run(func() { p.Chat("hello there") })
	r := protocol.NewReader(hearer.ExpectWithinTicks(srv, 0, protocol.IDPlaySystemChat))
	text, ok := protocol.ReadText(r)
	if !ok || text.Translate != "chat.type.text" || len(text.With) != 2 || text.With[1].Plain() != "hello there" {
		t.Fatalf("chat = %+v", text)
	}
	run(func() { p.Chat("/me waves") })
	hearer.ExpectWithinTicks(srv, 0, protocol.IDPlayDisguisedChat)
}

// vanilla: ServerStatsCounter.setValue, PlayerAdvancements.award, revoke
func TestPluginPlayerStatisticsAndAdvancements(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Scorer")
	c, p := cs[0], handle(t, h, "Scorer")
	jump, ok := h.Registries().Statistic(plugin.MinecraftKey("jump"))
	if !ok {
		t.Fatal("jump statistic")
	}
	run(func() { p.SetStatistic(jump, 5) })
	if p.Statistic(jump) != 5 {
		t.Fatalf("statistic = %d", p.Statistic(jump))
	}
	run(func() { p.SetStatistic(jump, 2) })
	if p.Statistic(jump) != 2 {
		t.Fatalf("statistic = %d", p.Statistic(jump))
	}
	run(func() { p.SetStatistic(jump, 0) })
	if p.Statistic(jump) != 0 {
		t.Fatal("statistic not reset")
	}

	adv, ok := h.Advancement(plugin.MinecraftKey("story/mine_stone"))
	if !ok {
		t.Fatal("advancement")
	}
	progress := p.Advancements(adv)
	c.WatchAdvancements = true
	criterion := adv.Criteria()[0]
	if progress.Done() || len(progress.Awarded()) != 0 || len(progress.Remaining()) != len(adv.Criteria()) {
		t.Fatal("fresh progress")
	}
	c.ReadTicks(srv, 1, func(int32, []byte) bool { return false })
	run(func() {
		if !progress.Award(criterion) || progress.Award(criterion) {
			t.Error("award result")
		}
	})
	if !progress.Done() || len(progress.Awarded()) != 1 || len(progress.Remaining()) != 0 {
		t.Fatal("progress after award")
	}
	c.ExpectWithinTicks(srv, 0, protocol.IDPlayUpdateAdvancements)
	run(func() {
		if !progress.Revoke(criterion) || progress.Revoke(criterion) {
			t.Error("revoke result")
		}
	})
	if progress.Done() {
		t.Fatal("progress after revoke")
	}
	c.ExpectWithinTicks(srv, 0, protocol.IDPlayUpdateAdvancements)
}

// vanilla: PlayerAdvancements.award, revoke
func TestPluginSetAwardedIsSilent(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Silent")
	c, p := cs[0], handle(t, h, "Silent")
	keys := map[string]bool{}
	for _, a := range h.Advancements() {
		keys[a.Key().String()] = true
	}
	if !keys["minecraft:story/root"] || !keys["minecraft:story/mine_stone"] {
		t.Fatal("Advancements misses story advancements")
	}
	adv, _ := h.Advancement(plugin.MinecraftKey("story/mine_stone"))
	progress := p.Advancements(adv)
	events := 0
	// Only the two advancements SetAwarded touches: standing in a biome
	// grants adventuring_time on its own.
	ours := func(a plugin.Advancement) bool {
		k := a.Key().String()
		return k == "minecraft:story/mine_stone" || k == "minecraft:adventure/arbalistic"
	}
	plugin.Listen(h, func(e *plugin.PlayerAdvancementDoneEvent) {
		if ours(e.Advancement) {
			events++
		}
	})
	plugin.Listen(h, func(e *plugin.PlayerAdvancementCriterionGrantEvent) {
		if ours(e.Advancement) {
			events++
		}
	})
	rich, ok := h.Advancement(plugin.MinecraftKey("adventure/arbalistic"))
	if !ok {
		t.Fatal("adventure/arbalistic")
	}
	richProgress := p.Advancements(rich)
	c.WatchAdvancements = true
	c.ReadTicks(srv, 2, func(int32, []byte) bool { return false })
	var shows []bool
	collect := func(id int32, data []byte) bool {
		if id == protocol.IDPlayUpdateAdvancements && len(data) > 0 {
			shows = append(shows, data[len(data)-1] == 1)
		}
		return id == protocol.IDPlaySystemChat || id == protocol.IDPlaySetExperience
	}
	run(func() { progress.SetAwarded([]string{"get_stone"}) })
	run(func() { richProgress.SetAwarded(rich.Criteria()) })
	if !progress.Done() || !richProgress.Done() {
		t.Fatal("not done after SetAwarded")
	}
	if c.ReadTicks(srv, 3, collect) {
		t.Fatal("SetAwarded sent chat or experience")
	}
	if len(shows) == 0 {
		t.Fatal("SetAwarded sent no advancement update")
	}
	for _, show := range shows {
		if show {
			t.Fatal("SetAwarded update has show advancements set")
		}
	}
	if events != 0 {
		t.Fatalf("SetAwarded fired %d plugin events", events)
	}
	run(func() { progress.SetAwarded(nil) })
	if progress.Done() {
		t.Fatal("done after SetAwarded(nil)")
	}
	run(func() { progress.SetAwarded([]string{"get_stone"}) })
	if !progress.Done() {
		t.Fatal("not done again")
	}
	c.ExpectNoneWithinTicks(srv, 5, func(id int32, _ []byte) bool {
		return id == protocol.IDPlaySystemChat || id == protocol.IDPlaySetExperience
	})
	if events != 0 {
		t.Fatalf("SetAwarded fired %d plugin events", events)
	}
}

// vanilla: ServerPlayer.setCamera
func TestPluginPlayerSpectating(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Viewer", "Target")
	c, p, target := cs[0], handle(t, h, "Viewer"), handle(t, h, "Target")
	if _, ok := p.Spectating(); ok {
		t.Fatal("spectating from the start")
	}
	run(func() { p.SetSpectating(target) })
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlaySetCamera))
	run(func() { p.SetGameMode(plugin.Spectator); p.SetSpectating(target) })
	r := protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlaySetCamera))
	if r.ReadVarInt() != target.ID() {
		t.Fatal("camera target")
	}
	if got, ok := p.Spectating(); !ok || got.UUID() != target.UUID() {
		t.Fatalf("Spectating = %v, %v", got, ok)
	}
	run(func() { p.SetSpectating(nil) })
	r = protocol.NewReader(c.ExpectWithinTicks(srv, 0, protocol.IDPlaySetCamera))
	if r.ReadVarInt() != p.ID() {
		t.Fatal("camera not returned to the player")
	}
	if _, ok := p.Spectating(); ok {
		t.Fatal("still spectating")
	}
}

// vanilla: ChunkMap.TrackedEntity.removePlayer/updatePlayer,
// ClientboundPlayerInfoRemovePacket
func TestPluginPlayerHideShow(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Looker", "Hidden")
	looker, hidden := cs[0], cs[1]
	p, target := handle(t, h, "Looker"), handle(t, h, "Hidden")
	if !p.CanSee(target) || !target.CanSee(p) {
		t.Fatal("players start hidden from each other")
	}
	run(func() { p.Hide(target) })
	if p.CanSee(target) || !target.CanSee(p) {
		t.Fatal("CanSee after Hide")
	}
	var removed, unlisted bool
	looker.ReadTicks(srv, 0, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayRemoveEntities:
			removed = r.ReadVarInt() == 1 && r.ReadVarInt() == target.ID()
		case protocol.IDPlayPlayerInfoRemove:
			unlisted = r.ReadVarInt() == 1 && r.ReadUUID() == [16]byte(target.UUID())
		}
		return removed && unlisted
	})
	if !removed || !unlisted {
		t.Fatalf("hide sent removal %v, tab removal %v", removed, unlisted)
	}
	// The tracker must not bring the body back, and the hidden player's own view is untouched.
	looker.ExpectNoneWithinTicks(srv, 30, servertest.PacketAbout(target.ID(), protocol.IDPlaySpawnEntity))
	hidden.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayRemoveEntities, protocol.IDPlayPlayerInfoRemove))

	run(func() { p.Show(target) })
	looker.ExpectWithinTicks(srv, 0, protocol.IDPlayPlayerInfoUpdate)
	if !looker.ReadTicks(srv, 5, func(id int32, data []byte) bool {
		return id == protocol.IDPlaySpawnEntity && protocol.NewReader(data).ReadVarInt() == target.ID()
	}) {
		t.Fatal("shown player was not drawn again")
	}
	if !p.CanSee(target) {
		t.Fatal("CanSee after Show")
	}
}

// Two players standing still: hiding one from the other removes it for that
// viewer alone, and showing it spawns it again, though neither moved.
// vanilla: ChunkMap.TrackedEntity.updatePlayer
func TestPluginPlayerHideShowStandingStill(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Looker", "Hidden")
	looker := cs[0]
	p, target := handle(t, h, "Looker"), handle(t, h, "Hidden")
	servertest.HoldTicks(t, srv)
	looker.ExpectNoneWithinTicks(srv, 20, servertest.PacketIs(protocol.IDPlayRemoveEntities, protocol.IDPlaySpawnEntity))
	run(func() { p.Hide(target) })
	looker.ExpectWithinTicks(srv, 2, protocol.IDPlayRemoveEntities)
	looker.ExpectNoneWithinTicks(srv, 20, servertest.PacketAbout(target.ID(), protocol.IDPlaySpawnEntity))
	run(func() { p.Show(target) })
	if !looker.ReadTicks(srv, 5, func(id int32, data []byte) bool {
		return id == protocol.IDPlaySpawnEntity && protocol.NewReader(data).ReadVarInt() == target.ID()
	}) {
		t.Fatal("shown player was not spawned again")
	}
}

// vanilla: ServerPlayer.awardRecipes, resetRecipes; ClientboundRecipeBookAddPacket,
// ClientboundRecipeBookRemovePacket
func TestPluginPlayerRecipeBook(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	cfg.LevelName = t.TempDir()
	var host plugin.Server
	srv := servertest.NewTestServerWithPlugins(t, cfg, []plugin.Registration{
		{Name: "recipes", Plugin: &testPlugin{enable: func(s plugin.Server) error { host = s; return nil }}},
	})
	c := servertest.DialServer(t, srv)
	c.ViewAsk = config.MinDistance
	c.WatchBook = true
	c.Join("Crafter")
	servertest.HoldTicks(t, srv)
	run := func(f func()) {
		t.Helper()
		ran := false
		host.Scheduler().RunTask(func() { f(); ran = true })
		servertest.RunTicks(t, srv, 1)
		if !ran {
			t.Fatal("plugin task did not complete")
		}
	}
	c.ReadTicks(srv, 2, func(int32, []byte) bool { return false })

	p := handle(t, host, "Crafter")
	oakPlanks := plugin.MinecraftKey("oak_planks")
	oakBoat := plugin.MinecraftKey("oak_boat")
	unknown := plugin.MinecraftKey("no_such_recipe")
	oakPlanksID := registry.CraftingDisplayOfName(oakPlanks.String()).ID
	oakBoatID := registry.CraftingDisplayOfName(oakBoat.String()).ID

	if slices.Contains(p.Recipes(), oakPlanks) {
		t.Fatal("new player already knows oak_planks")
	}

	// Silent unlock: returns 1, Recipes() contains it, toast flag (0x01) is off.
	var added int
	run(func() { added = p.UnlockRecipes([]plugin.Key{oakPlanks}, true) })
	if added != 1 {
		t.Fatalf("UnlockRecipes(oak_planks, silent=true) = %d, want 1", added)
	}
	if !slices.Contains(p.Recipes(), oakPlanks) {
		t.Fatal("Recipes() missing oak_planks after unlock")
	}
	addPkt := c.ExpectWithinTicks(srv, 0, protocol.IDPlayRecipeBookAdd)
	r := protocol.NewReader(addPkt)
	if n, id := r.ReadVarInt(), r.ReadVarInt(); n != 1 || id != oakPlanksID {
		t.Fatalf("add = %d entries, first display %d, want 1 entry for %d", n, id, oakPlanksID)
	}
	if replace := addPkt[len(addPkt)-1]; replace != 0 {
		t.Errorf("add replace flag = %d, want 0", replace)
	}
	if flags := addPkt[len(addPkt)-2]; flags&0x01 != 0 {
		t.Errorf("silent unlock entry flags = %#x, want toast bit 0x01 off", flags)
	}

	// Repeated unlock and unknown keys change nothing and send no packet.
	run(func() { added = p.UnlockRecipes([]plugin.Key{oakPlanks, unknown}, true) })
	if added != 0 {
		t.Fatalf("repeated/unknown UnlockRecipes = %d, want 0", added)
	}
	if slices.Contains(p.Recipes(), unknown) {
		t.Fatal("unknown recipe was added to Recipes()")
	}
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayRecipeBookAdd))

	// Non-silent unlock: toast flag (0x01) is on.
	run(func() { added = p.UnlockRecipes([]plugin.Key{oakBoat}, false) })
	if added != 1 {
		t.Fatalf("UnlockRecipes(oak_boat, silent=false) = %d, want 1", added)
	}
	addPkt = c.ExpectWithinTicks(srv, 0, protocol.IDPlayRecipeBookAdd)
	r = protocol.NewReader(addPkt)
	if n, id := r.ReadVarInt(), r.ReadVarInt(); n != 1 || id != oakBoatID {
		t.Fatalf("add = %d entries, first display %d, want 1 entry for %d", n, id, oakBoatID)
	}
	if flags := addPkt[len(addPkt)-2]; flags&0x01 == 0 {
		t.Errorf("non-silent unlock entry flags = %#x, want toast bit 0x01 on", flags)
	}

	// Lock removes it, returns 1, sends Recipe Book Remove; second Lock returns 0.
	var removed int
	run(func() { removed = p.LockRecipes([]plugin.Key{oakPlanks}) })
	if removed != 1 {
		t.Fatalf("LockRecipes(oak_planks) = %d, want 1", removed)
	}
	if slices.Contains(p.Recipes(), oakPlanks) {
		t.Fatal("Recipes() still contains oak_planks after lock")
	}
	remPkt := c.ExpectWithinTicks(srv, 0, protocol.IDPlayRecipeBookRemove)
	r = protocol.NewReader(remPkt)
	if n, id := r.ReadVarInt(), r.ReadVarInt(); n != 1 || id != oakPlanksID {
		t.Fatalf("remove = %d entries, first display %d, want 1 entry for %d", n, id, oakPlanksID)
	}
	run(func() { removed = p.LockRecipes([]plugin.Key{oakPlanks}) })
	if removed != 0 {
		t.Fatalf("second LockRecipes(oak_planks) = %d, want 0", removed)
	}
	c.ExpectNoneWithinTicks(srv, 0, servertest.PacketIs(protocol.IDPlayRecipeBookRemove))

	// Unlock oak_planks again and verify unlocked recipes survive rejoin.
	run(func() { added = p.UnlockRecipes([]plugin.Key{oakPlanks}, true) })
	if added != 1 {
		t.Fatalf("re-unlock oak_planks = %d, want 1", added)
	}
	c.ExpectWithinTicks(srv, 0, protocol.IDPlayRecipeBookAdd)
	c.Disconnect()

	// Release ticks for rejoin and verify unlocked recipes survive.
	servertest.ReleaseTicks(t, srv)
	c2 := servertest.DialServer(t, srv)
	c2.ViewAsk = config.MinDistance
	c2.WatchBook = true
	c2.Join("Crafter")
	p2 := handle(t, host, "Crafter")
	got := p2.Recipes()
	if !slices.Contains(got, oakPlanks) || !slices.Contains(got, oakBoat) {
		t.Fatalf("rejoined Recipes() = %v, want oak_planks and oak_boat", got)
	}
	c2.Disconnect()
}

// vanilla: Abilities.addSaveData/loadSaveData, Player.readAdditionalSaveData
func TestPluginAbilitySpeedsSurviveRejoin(t *testing.T) {
	t.Parallel()
	srv, h, run, cs := statePlugin(t, "Flyer")
	run(func() {
		p := handle(t, h, "Flyer")
		p.SetGameMode(plugin.Survival)
		p.SetFlySpeed(0.4)
		p.SetWalkSpeed(0.6)
	})
	// The second round keeps what the file holds when nobody touches the speeds.
	for range 2 {
		cs[0].Conn.Close()
		cs[0].AwaitServed()
		servertest.RunTicks(t, srv, 1)
		c := servertest.DialServer(t, srv)
		c.ViewAsk = config.MinDistance
		var abilities []byte
		c.JoinKeeping("Flyer")
		cs[0] = c
		servertest.HoldTicks(t, srv)
		c.ReadTicks(srv, 2, func(id int32, data []byte) bool {
			if id == protocol.IDPlayAbilities {
				abilities = data
			}
			return false
		})
		p := handle(t, h, "Flyer")
		if p.FlySpeed() != 0.4 || p.WalkSpeed() != 0.6 {
			t.Fatalf("rejoined fly %v walk %v, want 0.4 and 0.6", p.FlySpeed(), p.WalkSpeed())
		}
		var base float64
		run(func() {
			if a, ok := p.Attribute(registry.AttributeMovementSpeed); ok {
				base = a.Base()
			}
		})
		if base != float64(float32(0.3)) {
			t.Fatalf("movement speed base %v, want 0.3", base)
		}
		r := protocol.NewReader(abilities)
		if flags := r.ReadU8(); flags&protocol.AbilityAllowFlying != 0 {
			t.Fatalf("mayfly restored: flags %x", flags)
		}
		if fly, walk := r.ReadF32(), r.ReadF32(); fly != 0.2 || walk != 0.3 {
			t.Fatalf("join abilities fly %v walk %v, want 0.2 and 0.3", fly, walk)
		}
	}
}
