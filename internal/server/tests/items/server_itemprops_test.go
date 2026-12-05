package items

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"maps"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestEnderPearlsStackToSixteen(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Collector", servertest.OpsListing(t, "Collector"))

	pearl := servertest.MustItemID(t, "minecraft:ender_pearl")
	if got := registry.MaxStackSize(pearl); got != 16 {
		t.Fatalf("ender pearls stack to %d in this version's components, want 16", got)
	}

	c.ChatCommand("give @s minecraft:ender_pearl 20")
	updates, _ := servertest.AwaitSlotUpdates(t, c, 1)
	if updates[0].Stack.ItemID != pearl || updates[0].Stack.Count != 16 {
		t.Errorf("the given pearls = %+v, want one stack of sixteen", updates[0].Stack)
	}
	c.DrainSurvivalTraffic()
	if got := srv.InventorySlot("Collector", player.HotbarSlot); got.ItemID != pearl || got.Count != 16 {
		t.Errorf("the collector's hotbar = %+v, want sixteen ender pearls", got)
	}

	c.Settle()
	stack := srv.InventorySlot("Collector", player.HotbarSlot+1)
	if stack.Empty() || stack.ItemID != pearl || stack.Count != 4 {
		t.Fatal("the four pearls that did not fit wait on the ground for their pickup")
	}

	c.DrainSurvivalTraffic()
	if got := srv.InventorySlot("Collector", player.HotbarSlot); got.Count != 16 {
		t.Errorf("the first stack = %+v, wanted still the full sixteen after the pickup", got)
	}
}

func TestGoldenPickaxeBreaksAfterItsMaxDamage(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Miner")

	pickaxe := servertest.MustItemID(t, "minecraft:golden_pickaxe")
	if got := registry.MaxDamage(pickaxe); got != 32 {
		t.Fatalf("a golden pickaxe takes %d damage in this version's components, want 32", got)
	}
	if got := registry.DamagePerBlock(pickaxe); got != 1 {
		t.Fatalf("a golden pickaxe wears %d per block, want 1", got)
	}
	srv.GiveSlot("Miner", player.HotbarSlot, protocol.ItemStack{ItemID: pickaxe, Count: 1})

	const y, z = int32(63), int32(6)
	for i := int32(1); i <= 31; i++ {
		c.MoveToGround(float64(i)+0.5, 64, 8, true)
		if got := srv.BlockAt(i, y, z); got == 0 {
			t.Fatalf("the block (1, 63, 6) became air before the %dth break", i)
		}
		c.BreakBlock(i, y, z)
		c.WaitBlockChanged()
		got := srv.InventorySlot("Miner", player.HotbarSlot)
		if got.ItemID != pickaxe || got.Damage != i {
			t.Fatalf("the pickaxe after %d breaks = %+v, want wear %d", i, got, i)
		}
	}

	c.BreakBlock(32, y, z)
	c.WaitBlockChanged()
	if got := srv.BlockAt(32, y, z); got != 0 {
		t.Errorf("block after the last break = %d, want air", got)
	}
	if got := srv.InventorySlot("Miner", player.HotbarSlot); !got.Empty() {
		t.Errorf("the hand after the last break = %+v, want it empty; the pickaxe is broken", got)
	}
}

func TestTheToolDecidesTheDrops(t *testing.T) {
	t.Parallel()
	clock := servertest.NewStepClock()
	cfg := config.Default()
	cfg.OnlineMode = false
	srv, c := servertest.Join(t, cfg, "Miner", func(s *server.Server) {
		s.SetTickClock(clock, nil)
		s.SetKeepAlive(time.Hour, time.Hour)
	})
	c.MoveToGround(0.5, 64, 0.5, true)

	stone := registry.BlockStates["minecraft:stone"]
	if stone == 0 {
		t.Fatal("the block registry has no stone")
	}
	ironOre := registry.BlockStates["minecraft:iron_ore"]
	if ironOre == 0 {
		t.Fatal("the block registry has no iron ore")
	}
	woodenPickaxe := servertest.MustItemID(t, "minecraft:wooden_pickaxe")
	stonePickaxe := servertest.MustItemID(t, "minecraft:stone_pickaxe")
	srv.GiveSlot("Miner", player.HotbarSlot, protocol.ItemStack{ItemID: woodenPickaxe, Count: 1})

	c.BreakBlock(2, 63, 3)
	c.Settle()
	servertest.StepTicks(t, srv, clock, 40)
	_, drop := c.WaitBreakSettled()
	cobblestone := servertest.MustItemID(t, "minecraft:cobblestone")
	if drop.Stack.ItemID != cobblestone || drop.Stack.Count != 1 {
		t.Errorf("stone under a wooden pickaxe dropped %+v, want one cobblestone", drop.Stack)
	}

	if !srv.SetBlock(3, 63, 3, ironOre) {
		t.Fatal("the world did not take the iron ore")
	}
	c.BreakBlock(3, 63, 3)
	c.Settle()
	servertest.StepTicks(t, srv, clock, 170)
	if change := c.WaitBlockChanged(); change.State != 0 {
		t.Errorf("block after the bare-handed break = %d, want air", change.State)
	}
	c.ExpectNothingDroppedish()

	srv.GiveSlot("Miner", player.HotbarSlot, protocol.ItemStack{ItemID: stonePickaxe, Count: 1})
	if !srv.SetBlock(3, 63, 3, ironOre) {
		t.Fatal("the world did not take the iron ore back")
	}
	c.BreakBlock(3, 63, 3)
	c.Settle()
	servertest.StepTicks(t, srv, clock, 40)
	_, drop = c.WaitBreakSettled()
	rawIron := servertest.MustItemID(t, "minecraft:raw_iron")
	if drop.Stack.ItemID != rawIron || drop.Stack.Count != 1 {
		t.Errorf("iron ore under a stone pickaxe dropped %+v, want one raw iron", drop.Stack)
	}
}

func TestSwordDamageByTheComponents(t *testing.T) {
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

	sword := servertest.MustItemID(t, "minecraft:iron_sword")
	srv.GiveSlot("Attacker", player.HotbarSlot, protocol.ItemStack{ItemID: sword, Count: 1})
	servertest.AwaitFullSwing(t, srv, "Attacker")

	damage := servertest.FistDamageTestBase + float64(registry.AttackDamage(sword))
	attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(victimID) })

	got := victim.ExpectHealth()
	if want := float32(servertest.MaxHealthTestBase - damage); math.Abs(float64(got.Health-want)) > 0.01 {
		t.Errorf("victim health after the sword = %v, want %v (a fist's one plus the sword's %v)",
			got.Health, want, registry.AttackDamage(sword))
	}
	victim.ExpectDamageEvent(victimID, "minecraft:player_attack", attackerID+1)

	attacker.DrainSurvivalTraffic()
	worn := srv.InventorySlot("Attacker", player.HotbarSlot)
	if worn.ItemID != sword || worn.Damage != registry.ItemWeapon(sword).DamagePerAttack {
		t.Errorf("the sword after one landed hit = %+v, want wear %d", worn, registry.ItemWeapon(sword).DamagePerAttack)
	}
}

func TestArmourReducesTheBlow(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	victim := connect()
	victimID := victim.JoinAs("Victim")

	attacker := connect()
	attacker.JoinAs("Attacker")

	victim.ExpectPlayerAdded("Attacker")
	victim.ExpectAnnouncement("multiplayer.player.joined", "Attacker")

	attacker.MoveToGround(0.5, 64, 0.5, true)
	victim.MoveToGround(3.5, 64, 0.5, true)
	attacker.Settle()

	chestplate := servertest.MustItemID(t, "minecraft:iron_chestplate")
	points, toughness := registry.ArmorOf(chestplate)
	srv.GiveSlot("Victim", player.ArmorSlot+1, protocol.ItemStack{ItemID: chestplate, Count: 1})

	sword := servertest.MustItemID(t, "minecraft:iron_sword")
	srv.GiveSlot("Attacker", player.HotbarSlot, protocol.ItemStack{ItemID: sword, Count: 1})
	servertest.AwaitFullSwing(t, srv, "Attacker")

	damage := servertest.FistDamageTestBase + float64(registry.AttackDamage(sword))
	reduction := math.Min(20, math.Max(float64(points)/5, float64(points)-4*damage/(float64(toughness)+8))) / 25
	surviving := damage * (1 - reduction)

	attacker.Send(protocol.IDPlayAttackIn, func(b *protocol.Buffer) { b.PutVarInt(victimID) })
	got := victim.ExpectHealthish()
	if want := float32(servertest.MaxHealthTestBase - surviving); math.Abs(float64(got.Health-want)) > 0.01 {
		t.Errorf("victim health behind the chestplate = %v, want %v (the sword's %v less the armour's share)",
			got.Health, want, damage)
	}
	if !(got.Health > float32(servertest.MaxHealthTestBase-damage)) {
		t.Errorf("the armour reduced nothing: health %v is a whole sword's worth of %v", got.Health, damage)
	}

	victim.DrainSurvivalTraffic()
	worn := srv.InventorySlot("Victim", player.ArmorSlot+1)
	perPiece := max(1, int(math.Floor(damage/4)))
	if worn.ItemID != chestplate || worn.Damage != int32(perPiece) {
		t.Errorf("the chestplate after one turned blow = %+v, want wear %d", worn, perPiece)
	}
}

func TestEatingBreadRestoresTheFoodBar(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()

	root := nbt.Compound{
		"playerGameType":      nbt.Int(0),
		"Health":              nbt.Float(20),
		"foodLevel":           nbt.Int(10),
		"foodSaturationLevel": nbt.Float(0),
		"foodExhaustionLevel": nbt.Float(0),
	}
	data, err := nbt.Encode("", root)
	if err != nil {
		t.Fatalf("encode player file: %v", err)
	}
	path := servertest.PlayerFile(cfg.LevelName, "Eater")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create player directory: %v", err)
	}
	if err := servertest.WriteGzip(path, data); err != nil {
		t.Fatalf("write player file: %v", err)
	}

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	eater := connect()
	eaterID := eater.JoinAs("Eater")

	watcher.ExpectPlayerAdded("Eater")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Eater")

	servertest.HoldTicks(t, srv)

	bread := servertest.MustItemID(t, "minecraft:bread")
	food, ok := registry.FoodOf(bread)
	if !ok {
		t.Fatal("bread is not food in this version's components")
	}
	srv.GiveSlot("Eater", player.HotbarSlot, protocol.ItemStack{ItemID: bread, Count: 1})

	eater.UseItemRightClicks(protocol.HandMain)
	eater.Settle()
	if !srv.Eating("Eater") {
		t.Fatal("the meal begins with the Use Item packet")
	}
	watcher.ExpectHandState(eaterID, protocol.EntityFlagHandActive)

	servertest.UntilTicks(t, srv, 32+5, "the meal completes", func() bool { return !srv.Eating("Eater") })
	got := eater.ExpectHealthish()
	if got.Food != 10+food.Nutrition {
		t.Errorf("food level after the meal = %d, want %d (ten plus the bread's %d)",
			got.Food, 10+food.Nutrition, food.Nutrition)
	}
	wantSat := min(float64(food.Saturation), float64(10+food.Nutrition))
	if math.Abs(float64(got.Saturation)-wantSat) > 0.01 {
		t.Errorf("saturation after the meal = %v, want %v (the bread's %v, capped by the food bar)",
			got.Saturation, wantSat, food.Saturation)
	}
	if got.Health != 20 {
		t.Errorf("health after the meal = %v, want it untouched at 20", got.Health)
	}

	eater.DrainSurvivalTraffic()
	if srv.Eating("Eater") {
		t.Error("the meal is still in progress after the bread should have been eaten")
	}
	if eaten := srv.InventorySlot("Eater", player.HotbarSlot); !eaten.Empty() {
		t.Errorf("the bread after the meal = %+v, want it eaten", eaten)
	}
}

func mealedPlayerFile(t *testing.T, cfg *config.Config, name string) {
	t.Helper()
	root := nbt.Compound{
		"playerGameType":      nbt.Int(0),
		"Health":              nbt.Float(20),
		"foodLevel":           nbt.Int(10),
		"foodSaturationLevel": nbt.Float(0),
		"foodExhaustionLevel": nbt.Float(0),
	}
	data, err := nbt.Encode("", root)
	if err != nil {
		t.Fatalf("encode player file: %v", err)
	}
	path := servertest.PlayerFile(cfg.LevelName, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create player directory: %v", err)
	}
	if err := servertest.WriteGzip(path, data); err != nil {
		t.Fatalf("write player file: %v", err)
	}
}

func TestHoldingTheUseFinishesTheMeal(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()
	mealedPlayerFile(t, cfg, "Eater")

	srv, connect := servertest.Start(t, cfg)
	tick := servertest.StopTicking(t, srv)

	watcher := connect().Join("Watcher")

	eater := connect()
	eaterID := eater.JoinAs("Eater")

	watcher.ExpectPlayerAdded("Eater")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Eater")

	bread := servertest.MustItemID(t, "minecraft:bread")
	srv.GiveSlot("Eater", player.HotbarSlot, protocol.ItemStack{ItemID: bread, Count: 2})

	eater.UseItemRightClicks(protocol.HandMain)
	eater.Settle()
	if !srv.Eating("Eater") {
		t.Fatal("the meal begins with the Use Item packet")
	}
	watcher.ExpectHandState(eaterID, protocol.EntityFlagHandActive)

	tick(35)

	eater.ExpectEventOn(eaterID, protocol.EntityStatusUseFinished)

	heard, counts, _ := servertest.CollectSoundsSettled(eater)
	if n := servertest.CountSounds(heard, "minecraft:entity.generic.eat", protocol.SoundCategoryNeutral); n != 1 {
		t.Errorf("the eater heard %d neutral-voiced eat sounds at the meal's end, want the one the food's completion plays", n)
	}
	if n := servertest.CountSounds(heard, "minecraft:entity.player.burp", protocol.SoundCategoryPlayer); n != 1 {
		t.Errorf("the eater heard %d burps, want the one a finished meal ends in", n)
	}
	if n := servertest.CountSounds(heard, "minecraft:entity.generic.eat", protocol.SoundCategoryPlayer); n != 0 {
		t.Errorf("the eater heard %d of the meal's bites in the players' voice, want none: those are played at the eating body, whose own client makes them for itself", n)
	}
	if counts[protocol.IDPlayContainerSlot] == 0 {
		t.Errorf("no container slot arrived for the eaten bread")
	}
	if got := srv.InventorySlot("Eater", player.HotbarSlot); got.ItemID != bread || got.Count != 1 {
		t.Errorf("the bread after the meal = %+v, want one of the two eaten", got)
	}

	heard, _, handStates := servertest.CollectSoundsSettled(watcher)
	if n := servertest.CountSounds(heard, "minecraft:entity.generic.eat", protocol.SoundCategoryPlayer); n < 6 {
		t.Errorf("the watcher heard %d players-voiced eat sounds, want the six bites and the meal's last one", n)
	}
	for _, s := range heard {
		if s.Name == "minecraft:entity.generic.eat" && s.Category == protocol.SoundCategoryPlayer {
			if s.Volume != 0.5 && s.Volume != 1.0 {
				t.Errorf("a bite played at volume %v, want the half or the whole the dice make it", s.Volume)
			}
		}
	}
	if n := servertest.CountSounds(heard, "minecraft:entity.generic.eat", protocol.SoundCategoryNeutral); n != 1 {
		t.Errorf("the watcher heard %d neutral-voiced eat sounds, want one at the meal's end", n)
	}
	if n := servertest.CountSounds(heard, "minecraft:entity.player.burp", protocol.SoundCategoryPlayer); n != 1 {
		t.Errorf("the watcher heard %d burps, want the one a finished meal ends in", n)
	}

	if got := handStates[eaterID]; got != 0 {
		t.Errorf("the watcher was left with the eater's hand state %#02x, want it sent back down to nothing", got)
	}
}

func TestBucketPicksUpAndPlacesTheWater(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Join(t, cfg, "Pourer")

	bucket := servertest.MustItemID(t, "minecraft:bucket")
	waterBucket := servertest.MustItemID(t, "minecraft:water_bucket")
	water, hasWater := registry.FindState("minecraft:water", nil)
	if !hasWater {
		t.Fatal("the block registry has no water")
	}
	if name, props, _ := registry.BlockStateName(water); name != "minecraft:water" ||
		registry.ParseStateProps(props)["level"] != "0" {
		t.Fatal("the block registry's water default is not a source")
	}
	srv.GiveSlot("Pourer", player.HotbarSlot, protocol.ItemStack{ItemID: bucket, Count: 1})

	if !srv.SetBlock(4, 63, 4, water) {
		t.Fatal("the world did not take the water")
	}
	c.Settle() // the water's own update crosses the wire before the uses read it
	c.MoveStep(4.5, 64, 4.5, true)
	c.PlaceBlock(4, 63, 4, protocol.FaceTop)
	c.ExpectUseEchoes(4, 63, 4, protocol.FaceTop)
	if got := srv.BlockAt(4, 63, 4); got != water {
		t.Errorf("the water after a Use Item On = %d, want it still there", got)
	}
	if held := srv.InventorySlot("Pourer", player.HotbarSlot); held.ItemID != bucket {
		t.Errorf("the hand after a Use Item On = %+v, want the empty bucket still", held)
	}

	servertest.UseHeld(c, 0, 90)
	got := c.ExpectBucketUseResult()
	if got.Update.X != 4 || got.Update.Y != 63 || got.Update.Z != 4 {
		t.Errorf("the scoop changed block (%d, %d, %d), want the water itself", got.Update.X, got.Update.Y, got.Update.Z)
	}
	if got.Update.State != 0 {
		t.Errorf("block after the scoop = %d, want air; the source left with the bucket", got.Update.State)
	}
	if got.Slot.ItemID != waterBucket || got.Slot.Count != 1 {
		t.Errorf("the hand after the scoop = %+v, want one water bucket", got.Slot)
	}
	if held := srv.InventorySlot("Pourer", player.HotbarSlot); held.ItemID != waterBucket || held.Count != 1 {
		t.Errorf("the server's hand after the scoop = %+v, want one water bucket", held)
	}

	c.MoveStep(5.5, 64, 4.5, true)
	servertest.UseHeld(c, 0, 90)
	got = c.ExpectBucketUseResult()
	if got.Update.X != 5 || got.Update.Y != 64 || got.Update.Z != 4 {
		t.Errorf("the pour changed block (%d, %d, %d), want the block over the face the ray stopped on", got.Update.X, got.Update.Y, got.Update.Z)
	}
	if got.Update.State != water {
		t.Errorf("block after the pour = %d, want %d (a water source)", got.Update.State, water)
	}
	if got.Slot.ItemID != bucket || got.Slot.Count != 1 {
		t.Errorf("the hand after the pour = %+v, want the empty bucket back", got.Slot)
	}
	if held := srv.InventorySlot("Pourer", player.HotbarSlot); held.ItemID != bucket || held.Count != 1 {
		t.Errorf("the server's hand after the pour = %+v, want the empty bucket back", held)
	}
}

func TestThePourWaterlogsTheHitBlock(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, c := servertest.Dial(t, cfg)
	srv.StopTick()
	c.Join("Pourer")

	bucket := servertest.MustItemID(t, "minecraft:bucket")
	waterBucket := servertest.MustItemID(t, "minecraft:water_bucket")
	slab := registry.MustState("minecraft:oak_slab", nil)
	waterlogged, ok := registry.FindState("minecraft:oak_slab", map[string]string{"waterlogged": "true"})
	if !ok {
		t.Fatal("the block registry has no waterlogged oak slab")
	}
	srv.GiveSlot("Pourer", player.HotbarSlot, protocol.ItemStack{ItemID: waterBucket, Count: 1})
	if !srv.SetBlock(4, 63, 4, slab) {
		t.Fatal("the world did not take the slab")
	}
	c.Settle()
	c.MoveStep(4.5, 64, 4.5, true)

	servertest.UseHeld(c, 0, 90)
	got := c.ExpectBucketUseResult()
	if got.Update.X != 4 || got.Update.Y != 63 || got.Update.Z != 4 || got.Update.State != waterlogged {
		t.Errorf("the pour changed block (%d,%d,%d) = %d, want the waterlogged slab at (4,63,4) = %d",
			got.Update.X, got.Update.Y, got.Update.Z, got.Update.State, waterlogged)
	}
	if state := srv.BlockAt(4, 63, 4); state != waterlogged {
		t.Errorf("the slab after the pour = %d, want the waterlogged state %d", state, waterlogged)
	}
	if above := srv.BlockAt(4, 64, 4); above != 0 {
		t.Errorf("the cell over the slab = %d, want air; the water went into the slab", above)
	}
	if held := srv.InventorySlot("Pourer", player.HotbarSlot); held.ItemID != bucket || held.Count != 1 {
		t.Errorf("the hand after the pour = %+v, want the empty bucket", held)
	}
}

func TestTheScoopDrainsAWaterloggedBlock(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		block    string
		dry      map[string]string
		creative bool
	}{
		{name: "minecraft:oak_slab", block: "minecraft:oak_slab"},
		{name: "minecraft:oak_stairs", block: "minecraft:oak_stairs"},
		{name: "minecraft:chest", block: "minecraft:chest"},
		{name: "minecraft:oak_fence", block: "minecraft:oak_fence"},
		{name: "minecraft:oak_trapdoor", block: "minecraft:oak_trapdoor"},
		{
			name:  "minecraft:oak_slab_double",
			block: "minecraft:oak_slab",
			dry:   map[string]string{"type": "double"},
		},
		{name: "creative_slab", block: "minecraft:oak_slab", creative: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			cfg.OnlineMode = false
			if tc.creative {
				cfg.GameMode = "creative"
			}

			srv, c := servertest.Dial(t, cfg)
			srv.StopTick()
			c.Join("Scooper")

			bucket := servertest.MustItemID(t, "minecraft:bucket")
			waterBucket := servertest.MustItemID(t, "minecraft:water_bucket")
			wet := map[string]string{"waterlogged": "true"}
			maps.Copy(wet, tc.dry)
			dry := registry.MustState(tc.block, tc.dry)
			waterlogged := registry.MustState(tc.block, wet)
			srv.GiveSlot("Scooper", player.HotbarSlot, protocol.ItemStack{ItemID: bucket, Count: 1})
			if !srv.SetBlock(4, 63, 4, waterlogged) {
				t.Fatalf("the world did not take the waterlogged %s", tc.block)
			}
			c.Settle()
			c.MoveStep(4.5, 64, 4.5, true)

			wantSlot := player.HotbarSlot
			if tc.creative {
				wantSlot = player.HotbarSlot + 1
			}
			servertest.UseHeld(c, 0, 90)
			got := c.CollectBucketResult(wantSlot)
			if got.Update.X != 4 || got.Update.Y != 63 || got.Update.Z != 4 || got.Update.State != dry {
				t.Errorf("the scoop changed block (%d,%d,%d) = %d, want the dry %s at (4,63,4) = %d",
					got.Update.X, got.Update.Y, got.Update.Z, got.Update.State, tc.block, dry)
			}
			if state := srv.BlockAt(4, 63, 4); state != dry {
				t.Errorf("the %s after the scoop = %d, want the dry state %d", tc.block, state, dry)
			}
			if tc.creative {
				if held := srv.InventorySlot("Scooper", player.HotbarSlot); held.ItemID != bucket || held.Count != 1 {
					t.Errorf("the hand after the creative scoop = %+v, want the bucket kept", held)
				}
				if added := got.Slots[int16(player.HotbarSlot+1)]; added.ItemID != waterBucket || added.Count != 1 {
					t.Errorf("the filled result = %+v, want one water bucket in the next slot", added)
				}
				return
			}
			if held := srv.InventorySlot("Scooper", player.HotbarSlot); held.ItemID != waterBucket || held.Count != 1 {
				t.Errorf("the hand after the scoop = %+v, want one water bucket", held)
			}
		})
	}
}

func TestAWaterPourEvaporatesInTheNether(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	pourer := connect().Join("Pourer")

	watcher := connect().Join("Watcher")
	pourer.ExpectPlayerAdded("Watcher")
	pourer.ExpectAnnouncement("multiplayer.player.joined", "Watcher")

	waterBucket := servertest.MustItemID(t, "minecraft:water_bucket")
	bucket := servertest.MustItemID(t, "minecraft:bucket")
	water, ok := registry.FindState("minecraft:water", nil)
	if !ok {
		t.Fatal("the block registry has no water")
	}
	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the block registry has no stone")
	}
	extinguish, ok := registry.SoundEventID("minecraft:block.fire.extinguish")
	if !ok {
		t.Fatal("the sound registry has no block.fire.extinguish")
	}

	carryIntoNether(t, srv, pourer, "Pourer", 8, 8)
	carryIntoNether(t, srv, watcher, "Watcher", 10, 10)

	if !srv.SetBlockInDimension(world.NetherName, 8, 39, 8, stone) {
		t.Fatal("the nether did not take the stone")
	}
	srv.SetBlockInDimension(world.NetherName, 8, 40, 8, 0)
	srv.GiveSlot("Pourer", player.HotbarSlot, protocol.ItemStack{ItemID: waterBucket, Count: 1})
	pourer.Settle()
	watcher.Settle()

	servertest.UseHeld(pourer, 0, 90)
	got := servertest.CollectBucketPourEffects(pourer)

	for _, pos := range [][3]int32{{8, 39, 8}, {8, 40, 8}} {
		if state := srv.BlockInDimension(world.NetherName, pos[0], pos[1], pos[2]); state == water {
			t.Errorf("the nether pour left water at (%d,%d,%d); the dimension should evaporate it", pos[0], pos[1], pos[2])
		}
	}
	if held := srv.InventorySlot("Pourer", player.HotbarSlot); held.ItemID != bucket || held.Count != 1 {
		t.Errorf("the hand after the nether pour = %+v, want the empty bucket", held)
	}
	if got.Particles != 1 {
		t.Errorf("the pourer saw %d particle packets, want the one large smoke", got.Particles)
	}
	if got.Slots[player.HotbarSlot].ItemID != bucket {
		t.Errorf("the pourer's slot correction = %+v, want the empty bucket", got.Slots[player.HotbarSlot])
	}
	if n := servertest.CountSound(got, extinguish); n != 0 {
		t.Errorf("the pourer heard %d extinguish hisses, want none: its own client predicts the sound", n)
	}

	heard := servertest.CollectBucketPourEffects(watcher)
	if n := servertest.CountSound(heard, extinguish); n != 1 {
		t.Errorf("the watcher heard %d extinguish hisses, want one; sounds %v", n, heard.Sounds)
	}
	if heard.Particles != 1 {
		t.Errorf("the watcher saw %d particle packets, want the one large smoke", heard.Particles)
	}

	pourer.Disconnect()
	watcher.Disconnect()
}

func scoopScene(t *testing.T, srv *server.Server, c *servertest.Client, poolX int32) uint16 {
	t.Helper()
	water, ok := registry.FindState("minecraft:water", nil)
	if !ok {
		t.Fatal("the block registry has no water")
	}
	if !srv.SetBlock(poolX, 63, 4, water) {
		t.Fatal("the world did not take the pool")
	}
	c.Settle() // the pool's own update crosses the wire before the looks read it
	c.MoveStep(4.5, 64, 4.5, true)
	return water
}

func sawBlockChange(c *servertest.Client) bool {
	c.T.Helper()
	saw := false
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayBlockUpdate {
			saw = true
		}
	})
	return saw
}

func carryIntoNether(t *testing.T, srv *server.Server, c *servertest.Client, name string, x, z float64) {
	t.Helper()
	t.Cleanup(srv.HoldChunkInDimension(world.NetherName, int32(x), int32(z)))
	for _, cell := range [][2]int32{{0, 0}, {-1, 0}, {0, -1}, {-1, -1}} {
		for y := int32(40); y <= 41; y++ {
			srv.SetBlockInDimension(world.NetherName, int32(x)+cell[0], y, int32(z)+cell[1], 0)
		}
	}
	srv.MovePlayerToDimension(name, world.NetherName, x, 40, z)
	if !c.Pump(servertest.JoinTimeout, nil, func(int32, []byte) bool {
		return srv.PlayerDimension(name) == world.NetherName &&
			srv.ChunkLoadedInDimension(world.NetherName, int32(x), int32(z))
	}) {
		t.Fatalf("%s never arrived in the nether", name)
	}
}

func TestMealClampsNegativeSaturation(t *testing.T) {
	t.Parallel()
	srv, w := givenWindowed(t, servertest.SurvivalTestConfig(), `apple[food={nutrition:0,saturation:-25,can_always_eat:true}]`)
	eat := func(want float32) {
		t.Helper()
		w.UseItemRightClicks(protocol.HandMain)
		data := w.ExpectWithinTicks(srv, 32, protocol.IDPlaySetHealth)
		if got := servertest.ExpectHealthReport(w.Client, data).Saturation; got != want {
			t.Errorf("saturation after the meal = %v, want %v", got, want)
		}
	}
	eat(0)

	w.ChatCommand("give @s apple[food={nutrition:0,saturation:3,can_always_eat:true}]")
	servertest.AwaitSlotUpdates(t, w.Client, 1)
	eat(3)
}
