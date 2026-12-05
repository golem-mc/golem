package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"math"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func TestASpawnedCowIsShownWithTypeAndState(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()

	srv, connect := servertest.Start(t, cfg)
	c := connect()
	c.Login("Farmer")
	c.Configure()
	c.EnterWorld("Farmer")

	mobID := srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)

	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if cow.EntityID != mobID {
		c.T.Errorf("spawned cow's entity ID = %d, want the one SpawnMob reported (%d)", cow.EntityID, mobID)
	}
	if want := float32(10.0); cow.Health != want {
		c.T.Errorf("spawned cow's health = %v, want the vanilla %v", cow.Health, want)
	}
	if want := float64(float32(0.2)); cow.SpeedAttribute != want {
		c.T.Errorf("spawned cow's movement speed = %v, want the vanilla %v", cow.SpeedAttribute, want)
	}
	if cow.HasSheepByte {
		c.T.Error("a cow's metadata carried the sheep's colour byte")
	}
	if got := math.Hypot(cow.X-5.5, cow.Z-5.5); got > 0.01 {
		c.T.Errorf("spawned cow stands at (%.2f %.2f), want the spawn site", cow.X, cow.Z)
	}

	late := connect()
	late.Login("Latecomer")
	late.Configure()
	cowLate, saw := late.EnterWorldSeeingMob("Latecomer", protocol.EntityTypeCow)
	if !saw {
		t.Fatal("the late joiner was shown no cow at all")
	}
	if cowLate.Uuid != cow.Uuid {
		t.Errorf("the late joiner was shown cow %s, want the one standing there (%s)", cowLate.Uuid, cow.Uuid)
	}
	if got, want := cowLate.Health, cow.Health; got != want {
		t.Errorf("the late joiner's cow has health %v, want %v", got, want)
	}
}

var cowDyingNoise = servertest.Background.Or(servertest.ChunkStream).Or(servertest.EntityMoves).Or(servertest.BlockChanges).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlayEntityMetadata,
	protocol.IDPlayHurtAnimation, protocol.IDPlayLevelParticles, protocol.IDPlayPickupItem,
	protocol.IDPlaySetEntityMotion, protocol.IDPlaySetExperience, protocol.IDPlaySoundEffect,
	protocol.IDPlayWorldEvent)

var cowRemovedNoise = servertest.Background.Or(servertest.EntityMoves).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlayEntityEvent,
	protocol.IDPlayEntityMetadata, protocol.IDPlayHurtAnimation, protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySetExperience, protocol.IDPlaySoundEffect, protocol.IDPlayUnloadChunk)

func TestHittingACowHurtsKnocksAndEventuallyKillsIt(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()

	srv, c := servertest.Dial(t, cfg)
	entityID := c.JoinAs("Fighter")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()
	servertest.HoldTicks(t, srv)

	sword, ok := registry.ItemID("minecraft:diamond_sword")
	if !ok {
		t.Fatal("the item registry has no diamond sword")
	}
	srv.GiveSlot("Fighter", player.HotbarSlot, protocol.ItemStack{ItemID: sword, Count: 1})
	damage := servertest.FistDamageTestBase + float64(registry.AttackDamage(sword))
	servertest.AwaitFullSwing(t, srv, "Fighter")

	srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)

	c.Attack(cow.EntityID)
	c.ExpectMobDamageEvent(cow.EntityID, "minecraft:player_attack", entityID+1)

	hurtAnim := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlayHurtAnimation))
	if got := hurtAnim.ReadVarInt(); got != cow.EntityID {
		c.T.Errorf("hurt animation for entity %d, want %d", got, cow.EntityID)
	}
	hurtAnim.ReadF32() // yaw of the tilt, whatever way the attacker stood
	if err := hurtAnim.Err(); err != nil {
		c.T.Fatalf("hurt animation: %v", err)
	}

	motion := protocol.NewReader(c.ExpectMobPacket(protocol.IDPlaySetEntityMotion))
	if got := motion.ReadVarInt(); got != cow.EntityID {
		c.T.Fatalf("velocity for entity %d, want %d", got, cow.EntityID)
	}
	vx, vy, vz := motion.ReadLpVec3()
	if err := motion.Err(); err != nil {
		c.T.Fatalf("set entity velocity: %v", err)
	}
	if vx <= 0 || vz != 0 {
		c.T.Errorf("knockback = (%v %v %v), wanted east and no south (the cow stands east)", vx, vy, vz)
	}
	if math.Abs(vy-0.4) > 0.1 {
		c.T.Errorf("knockback lift = %v, want the vanilla 0.4", vy)
	}

	hurtMeta, ok := servertest.MetadataFor(c.T, c.ExpectMobPacket(protocol.IDPlayEntityMetadata), cow.EntityID)
	if !ok || len(hurtMeta) != 1 || hurtMeta[0].Index != protocol.MetadataIndexLivingHealth || hurtMeta[0].Typ != protocol.MetadataFloat {
		c.T.Fatalf("health metadata for entity %d = %+v, want the health alone", cow.EntityID, hurtMeta)
	}
	if got, want := hurtMeta[0].FloatVal, float32(10-damage); got != want {
		c.T.Errorf("cow health after one hit = %v, want %v", got, want)
	}

	c.ExpectMobMovement(srv, 20)

	servertest.AwaitFullSwing(t, srv, "Fighter")
	cx, _, cz, ok := srv.MobPos(cow.EntityID)
	if !ok {
		t.Fatal("the cow is gone before the killing hit")
	}
	c.MoveToGround(cx, 64, cz-1.5, true)
	c.Attack(cow.EntityID)
	c.ExpectMobDamageEvent(cow.EntityID, "minecraft:player_attack", entityID+1)

	c.MoveToGround(cx, 64, cz-4, true)

	dead := false
	c.ReadTicks(srv, 5, func(gotID int32, data []byte) bool {
		if cowDyingNoise.Has(gotID) {
			return dead
		}
		switch gotID {
		case protocol.IDPlayEntityEvent:
			died := protocol.NewReader(data)
			if got := died.ReadI32(); got != cow.EntityID {
				c.T.Fatalf("death status for entity %d, want %d", got, cow.EntityID)
			}
			switch got := died.ReadU8(); got {
			case protocol.EntityStatusDeath:
				dead = true
			default:
				c.T.Fatalf("entity status %d, want the death's %d", got, protocol.EntityStatusDeath)
			}
			if died.Remaining() != 0 {
				c.T.Errorf("entity status has %d bytes left over", died.Remaining())
			}
		default:
			c.T.Fatalf("unexpected packet 0x%02X while the cow was dying", gotID)
		}
		return dead
	})
	if !dead {
		c.T.Fatal("reading the death: not within 5 ticks")
	}

	var drops []servertest.ItemDrop
	removed := false
	c.ReadTicks(srv, 30, func(gotID int32, data []byte) bool {
		if cowRemovedNoise.Has(gotID) {
			return removed
		}
		switch gotID {
		case protocol.IDPlaySpawnEntity:
			drop := servertest.ParseItemSpawn(data)
			if drop.EntityID == 0 {
				c.SkipOrbSpawn(data)
				return false
			}
			c.ReadDropStack(&drop)
			drops = append(drops, drop)
		case protocol.IDPlayPickupItem:
			return false
		case protocol.IDPlayRemoveEntities:
			ids := protocol.NewReader(data)
			for range ids.ReadVarInt() {
				if ids.ReadVarInt() == cow.EntityID {
					removed = true
				}
			}
		default:
			c.T.Fatalf("unexpected packet 0x%02X while the cow was dying", gotID)
		}
		return removed
	})
	if !removed {
		c.T.Fatal("reading the corpse's removal: not within 30 ticks")
	}

	beef, _ := registry.ItemID("minecraft:beef")
	leather, _ := registry.ItemID("minecraft:leather")
	var beefs, leathers int
	for _, drop := range drops {
		if drop.Stack.ItemID == beef {
			beefs += int(drop.Stack.Count)
		}
		if drop.Stack.ItemID == leather {
			leathers += int(drop.Stack.Count)
		}
	}
	if beefs < 1 || beefs > 3 {
		t.Errorf("the dead cow dropped %d beef, want the table's 1 to 3", beefs)
	}
	if leathers > 2 {
		t.Errorf("the dead cow dropped %d leather, want the table's 0 to 2", leathers)
	}

	for _, drop := range srv.ItemsInDimension(world.DimensionName) {
		if drop.Stack.ItemID != beef {
			continue
		}
		c.MoveToGround(drop.X, world.GroundLevel, drop.Z, true)
		c.Settle()
		servertest.RunTicks(t, srv, 1)
		for slot := range 46 {
			stack := srv.InventorySlot("Fighter", slot)
			if stack.ItemID == beef && stack.Count >= drop.Count {
				return
			}
		}
		t.Fatalf("Fighter did not pick up beef entity %d on contact", drop.ID)
	}
	t.Fatal("no beef on the ground after the cow's removal")
}

var shearSoundNoise = servertest.Background.Or(servertest.EntityMoves).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment,
	protocol.IDPlayEntitySoundEffect, protocol.IDPlaySetEntityMotion, protocol.IDPlaySoundEffect,
	protocol.IDPlayUnloadChunk)

var secondShearNoise = servertest.ChunkStream.Or(servertest.EntityMoves).Or(servertest.BlockChanges).With(
	protocol.IDPlayContainerSlot,
	protocol.IDPlayEntityEquipment,
	protocol.IDPlaySetEntityMotion,
	protocol.IDPlaySoundEffect,
	protocol.IDPlayUpdateLight,
	protocol.IDPlayWorldEvent)

func TestShearingASheepDropsWoolAndMarksItSheared(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()

	srv, c := servertest.Dial(t, cfg)
	c.Login("Shearer")
	c.Configure()
	c.EnterWorld("Shearer")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	shears, ok := registry.ItemID("minecraft:shears")
	if !ok {
		t.Fatal("the item registry has no shears")
	}
	srv.GiveSlot("Shearer", player.HotbarSlot, protocol.ItemStack{ItemID: shears, Count: 1})

	srv.SpawnMob("minecraft:sheep", 5.5, 64, 5.5)
	sheep := c.ExpectMobSpawn(protocol.EntityTypeSheep)
	if sheep.HasSheepByte && sheep.SheepByte&0x10 != 0 {
		t.Errorf("the sheep arrived sheared (%#02x), want a fleece on it", sheep.SheepByte)
	}

	c.UseOn(sheep.EntityID)

	var wool []servertest.ItemDrop
	sheared := false
	shearedBefore := sheep.SheepByte
	for gotID, data := range c.Stream() {
		if shearSoundNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlaySpawnEntity:
			drop := servertest.ParseItemSpawn(data)
			c.ReadDropStack(&drop)
			wool = append(wool, drop)
		case protocol.IDPlayEntityMetadata:
			meta, ok := servertest.MetadataFor(c.T, data, sheep.EntityID)
			if !ok {
				c.T.Fatalf("metadata while the sheep was being sheared was for another entity")
			}
			for _, e := range meta {
				if e.Index != protocol.MetadataIndexSheepColour || e.Typ != protocol.MetadataByte {
					c.T.Fatalf("the sheep's update carried field %d of type %d, want the colour byte", e.Index, e.Typ)
				}
				if e.ByteVal != shearedBefore|0x10 {
					c.T.Errorf("the sheared byte = %#02x, want the colour's %#02x with the sheared bit", e.ByteVal, shearedBefore|0x10)
				}
				sheared = true
			}
		default:
			c.T.Fatalf("unexpected packet 0x%02X from a shearing", gotID)
		}
		if sheared && len(wool) >= 1 {
			break
		}
	}
	if !sheared {
		t.Error("the sheep was never marked sheared on the wire")
	}

	if got := len(wool); got < 1 || got > 3 {
		t.Errorf("the shearing dropped %d wool, want vanilla's 1 to 3", got)
	}
	for _, drop := range wool {
		name, known := registry.ItemName(drop.Stack.ItemID)
		if !known || !strings.HasSuffix(name, "_wool") {
			t.Errorf("a shearing drop = %+v, want wool", drop.Stack)
		}
	}

	after := srv.InventorySlot("Shearer", player.HotbarSlot)
	if after.ItemID != shears {
		t.Errorf("the held slot holds item %d after the shearing, want the shears", after.ItemID)
	}

	c.MoveToGround(wool[0].X, 63, wool[0].Z, true)
	servertest.UntilTicks(t, srv, 100, "condition", func() bool {
		for slot := range 46 {
			stack := srv.InventorySlot("Shearer", slot)
			name, known := registry.ItemName(stack.ItemID)
			if known && strings.HasSuffix(name, "_wool") && stack.Count >= 1 {
				return true
			}
		}
		return false
	})

	c.UseOn(sheep.EntityID)
	c.Settle()
	for range 2 {
		c.SettleAndCollect(func(gotID int32, data []byte) {
			if secondShearNoise.Has(gotID) {
				return
			}
			switch gotID {
			case protocol.IDPlaySpawnEntity:
				t.Error("a second shearing dropped wool off a sheared sheep")
				drop := servertest.ParseItemSpawn(data)
				c.ReadDropStack(&drop)
			case protocol.IDPlayEntityMetadata:
				meta := protocol.NewReader(data)
				meta.ReadVarInt() // whichever entity this was about
			default:
				c.T.Fatalf("unexpected packet 0x%02X after a shearing that gave nothing", gotID)
			}
		})
	}
}

var shearNoise = servertest.Background.Or(servertest.EntityMoves).With(
	protocol.IDPlayContainerSlot, protocol.IDPlayEntityEquipment, protocol.IDPlayEntityMetadata,
	protocol.IDPlaySetEntityMotion, protocol.IDPlayUnloadChunk)

func TestTheShearReachesOnlyThePlayersWithinEarshot(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()

	srv, connect := servertest.Start(t, cfg)
	shearer := connect()
	shearer.Login("Shearer")
	shearer.Configure()
	shearer.EnterWorldAs("Shearer")
	shearer.MoveToGround(0.5, 64, 0.5, true)

	far := connect()
	far.Login("Far")
	far.Configure()
	far.EnterWorldAs("Far")
	far.MoveToGround(40.5, 64, 0.5, true)

	shearer.Settle()
	far.Settle()

	shears, ok := registry.ItemID("minecraft:shears")
	if !ok {
		t.Fatal("the item registry has no shears")
	}
	srv.GiveSlot("Shearer", player.HotbarSlot, protocol.ItemStack{ItemID: shears, Count: 1})

	srv.SpawnMob("minecraft:sheep", 1.5, 64, 0.5)
	sheep := shearer.ExpectMobSpawn(protocol.EntityTypeSheep)

	shearer.UseOn(sheep.EntityID)

	heard := false
	for gotID, data := range shearer.Stream() {
		if shearNoise.Has(gotID) {
			continue
		}
		switch gotID {
		case protocol.IDPlayEntitySoundEffect:
			if servertest.SoundIs(data, "minecraft:entity.sheep.shear") {
				heard = true
			}
		case protocol.IDPlaySpawnEntity:
			drop := servertest.ParseItemSpawn(data)
			shearer.ReadDropStack(&drop)
		default:
			t.Fatalf("unexpected packet 0x%02X at the shearing", gotID)
		}
		if heard {
			break
		}
	}
	if !heard {
		t.Fatal("the player at the sheep never heard the shear")
	}

	farHeard := false
	far.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlayEntitySoundEffect {
			if servertest.SoundIs(data, "minecraft:entity.sheep.shear") {
				farHeard = true
			}
		}
	})
	if farHeard {
		t.Error("the shear reached a player forty blocks away, want it inside the sound's sixteen-block range")
	}
}

func TestMilkingACowFillsTheBucket(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()

	srv, c := servertest.Dial(t, cfg)
	c.Login("Milker")
	c.Configure()
	c.EnterWorld("Milker")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	bucket, ok := registry.ItemID("minecraft:bucket")
	if !ok {
		t.Fatal("the item registry has no bucket")
	}
	milk, ok := registry.ItemID("minecraft:milk_bucket")
	if !ok {
		t.Fatal("the item registry has no milk bucket")
	}
	srv.GiveSlot("Milker", player.HotbarSlot, protocol.ItemStack{ItemID: bucket, Count: 1})

	srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)

	c.UseOn(cow.EntityID)
	slot, stack := c.ExpectContainerSlot()
	if slot < int16(player.HotbarSlot) || slot > int16(player.HotbarSlot+8) {
		c.T.Errorf("the milk went to slot %d, want a hotbar slot", slot)
	}
	if stack.ItemID != milk || stack.Count != 1 {
		c.T.Errorf("the filled bucket = %+v, want one milk bucket (item %d)", stack, milk)
	}
	if got := srv.InventorySlot("Milker", player.HotbarSlot); got.ItemID != milk {
		c.T.Errorf("the server's slot holds item %d, want the milk bucket %d", got.ItemID, milk)
	}
	if got := srv.MobCount(); got != 1 {
		c.T.Errorf("the mob count after the milking = %d, want the one cow", got)
	}
}

func TestMobsAreSavedWithTheirChunkAndReturn(t *testing.T) {
	t.Parallel()
	cfg := servertest.MobTestConfig()

	srv, connect := servertest.Start(t, cfg)
	c := connect()
	c.Login("Keeper")
	c.Configure()
	c.EnterWorld("Keeper")

	srv.SpawnMob("minecraft:cow", 5.5, 64, 5.5)
	cow := c.ExpectMobSpawn(protocol.EntityTypeCow)

	c.Disconnect()
	servertest.UntilTicks(t, srv, 100, "condition", func() bool { return srv.MobCount() == 0 })
	srv.FlushMobs()

	second := connect()
	second.Login("Keeper")
	second.Configure()
	returned, back := second.EnterWorldSeeingMob("Keeper", protocol.EntityTypeCow)
	if !back {
		t.Fatal("the cow was not restored with its chunk")
	}
	if returned.Uuid != cow.Uuid {
		t.Errorf("the returned cow = %s, want the one that was saved (%s)", returned.Uuid, cow.Uuid)
	}
	if got := math.Hypot(returned.X-cow.X, returned.Z-cow.Z); got > 8 {
		t.Errorf("the returned cow stands %.1f blocks from where it was saved, want it where it stood", got)
	}
}

func TestFreshOverworldChunksGrowMobs(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()
	cfg.LevelSeed = "31"

	srv, err := server.NewSeeded(cfg, servertest.RootSeed(t, cfg))
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	srv.SetUsercacheFile(filepath.Join(t.TempDir(), "usercache.json"))
	srv.SetSpawning(false)
	t.Cleanup(srv.FlushSaves)
	srv.StartTick()
	t.Cleanup(srv.StopTick)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	served := make(chan struct{})
	go func() {
		defer close(served)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		srv.HandleConnection(conn)
	}()
	conn, err := net.DialTimeout("tcp", listener.Addr().String(), 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() {
		conn.Close()
		<-served
	})
	c := &servertest.Client{T: t, Conn: protocol.NewConn(conn), Served: served, ViewAsk: 4}

	c.Login("Walker")
	c.Configure()
	mob, saw := c.EnterWorldSeeingMob("Walker", 0)
	if !saw {
		servertest.UntilTicks(t, srv, 300, "condition", func() bool { return srv.MobCount() >= 1 })
		return
	}
	switch mob.TypeID {
	case protocol.EntityTypeChicken, protocol.EntityTypeCow,
		protocol.EntityTypePig, protocol.EntityTypeSheep:
	default:
		t.Errorf("the fresh chunk grew a mob of type %d, want one of the passive four", mob.TypeID)
	}
	if mob.Health <= 0 {
		t.Errorf("the grown mob's health = %v, want a live one's", mob.Health)
	}
	servertest.UntilTicks(t, srv, 300, "condition", func() bool { return srv.MobCount() >= 1 })
}

func TestGeneratedAnimalsRespectTheSpawnMobsRule(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false
	cfg.LevelName = t.TempDir()
	cfg.LevelSeed = "3"

	srv, err := server.New(cfg)
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	srv.SetSpawning(false)
	t.Cleanup(srv.FlushSaves)
	srv.StartTick()
	t.Cleanup(srv.StopTick)

	srv.SetGameRule(world.RuleSpawnMobs.String(), false)
	for _, at := range [][2]int32{{-60, -60}, {-30, 48}} {
		t.Cleanup(srv.HoldChunk(at[0], at[1]))
	}
	ruleOffUntil := srv.TicksRun() + 40
	servertest.UntilTicks(t, srv, 200, "condition", func() bool { return srv.TicksRun() >= ruleOffUntil })
	if n := srv.MobCount(); n != 0 {
		t.Errorf("the rule-off chunks grew %d animals, want the rule's none", n)
	}

	srv.SetGameRule(world.RuleSpawnMobs.String(), true)
	t.Cleanup(srv.HoldChunk(16, -32))
	servertest.UntilTicks(t, srv, 400, "condition", func() bool { return srv.MobCount() > 0 })
	for _, m := range srv.Mobs() {
		switch m.Kind {
		case "minecraft:chicken", "minecraft:cow", "minecraft:pig", "minecraft:sheep":
		default:
			t.Errorf("the rule-on chunk grew %s, want one of the passive four", m.Kind)
		}
	}
}

func TestAFallingCowIsSeenToMove(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	c := connect()
	c.Login("Watcher")
	c.Configure()
	c.EnterWorld("Watcher")

	mobID := srv.SpawnMob("minecraft:cow", 5.5, 70, 5.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)

	for id, data := range c.Stream() {
		switch id {
		case protocol.IDPlayEntityPosition, protocol.IDPlayEntityPositionRot, protocol.IDPlayTeleportEntity:
			if protocol.NewReader(data).ReadVarInt() == mobID {
				return
			}
		}
	}
	t.Fatal("no movement packet for the falling cow arrived")
}

func TestAChickenLandsItsFallUnhurt(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	c := connect()
	c.Login("Henhouse")
	c.Configure()
	c.EnterWorld("Henhouse")

	stone := servertest.BlockState(t, "minecraft:stone")
	for x := int32(-1); x <= 1; x++ {
		for z := int32(-1); z <= 1; z++ {
			srv.SetBlock(x, 63, z, stone)
			if x != 0 || z != 0 {
				srv.SetBlock(x, 64, z, stone)
				srv.SetBlock(x, 65, z, stone)
			}
		}
	}

	srv.StopTick()
	chickenID := srv.SpawnMob("minecraft:chicken", 0.5, 68, 0.5)
	chicken := c.ExpectMobSpawn(protocol.EntityTypeChicken)
	if chicken.Health != 4 {
		t.Fatalf("the summoned chicken's health = %v, want the chicken's four", chicken.Health)
	}

	healths, events := []float32{}, []int32{}
	landed := false
	lowest := 69.0
	for range 120 {
		srv.TickMobs(1)
		if _, y, _, ok := srv.MobPos(chickenID); ok {
			if y < lowest {
				lowest = y
			}
			if y <= 64.01 {
				landed = true
			}
		}
		c.SettleAndCollect(func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayDamageEvent:
				r := protocol.NewReader(data)
				if victim, kind := r.ReadVarInt(), r.ReadVarInt(); victim == chicken.EntityID {
					events = append(events, kind)
				}
			case protocol.IDPlayEntityMetadata:
				if id := protocol.NewReader(data).ReadVarInt(); id != chicken.EntityID {
					return
				}
				m := servertest.ReadZombieMetadata(c, data)
				if m.EntityID == chicken.EntityID && m.HasHealth {
					healths = append(healths, m.Health)
				}
			}
		})
	}
	if !landed {
		t.Fatalf("the chicken never landed, the lowest it came %v", lowest)
	}
	if len(events) != 0 {
		t.Errorf("a chicken's landing sent %d damage events, want none, the tag having spared the kind the fall", len(events))
	}
	for _, h := range healths {
		if h != 4 {
			t.Errorf("the chicken's health was told as %v, want the fall to leave the four it was born with", h)
		}
	}
}

func TestAFireACowStandsInHurtsItAndLightsItsBurn(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Kindling"))
	c := connect()
	c.Login("Kindling")
	c.Configure()
	c.EnterWorld("Kindling")

	stone := servertest.BlockState(t, "minecraft:stone")
	fire := servertest.BlockState(t, "minecraft:fire")
	soul := servertest.BlockState(t, "minecraft:soul_fire")
	pen := func(cx, cz int32, flame uint16) {
		for x := int32(-1); x <= 1; x++ {
			for z := int32(-1); z <= 1; z++ {
				srv.SetBlock(cx+x, 63, cz+z, stone)
				if x != 0 || z != 0 {
					srv.SetBlock(cx+x, 64, cz+z, stone)
					srv.SetBlock(cx+x, 65, cz+z, stone)
				}
			}
		}
		srv.SetBlock(cx, 64, cz, flame)
	}
	pen(4, 4, fire)
	pen(12, 4, soul)

	srv.StopTick()
	c.ChatCommand("summon minecraft:cow 4.5 64 4.5 {NoAI:1b}")
	fired := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if fired.Health != 10 {
		t.Fatalf("the summoned cow's health = %v, want the cow's ten", fired.Health)
	}
	c.ChatCommand("summon minecraft:cow 12.5 64 4.5 {NoAI:1b}")
	souled := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if souled.Health != 10 {
		t.Fatalf("the summoned cow's health = %v, want the cow's ten", souled.Health)
	}

	inFireID := registry.MustID("minecraft:damage_type", "minecraft:in_fire")
	damage, onFire := false, false
	firstHealth := map[int32]float32{}
	for tick := 0; tick < 6 && len(firstHealth) < 2; tick++ {
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayDamageEvent:
				r := protocol.NewReader(data)
				if victim, kind := r.ReadVarInt(), r.ReadVarInt(); victim == fired.EntityID && kind == inFireID {
					damage = true
				}
			case protocol.IDPlayEntityMetadata:
				m := servertest.ReadZombieMetadata(c, data)
				if m.EntityID == fired.EntityID && m.HasFire && m.OnFire {
					onFire = true
				}
				if (m.EntityID == fired.EntityID || m.EntityID == souled.EntityID) && m.HasHealth {
					if _, seen := firstHealth[m.EntityID]; !seen {
						firstHealth[m.EntityID] = m.Health
					}
				}
			}
		})
	}
	if got := firstHealth[fired.EntityID]; got != 9 {
		t.Errorf("the cow over the fire's first hurt left %v, want %v (the fire's one point)", got, 9.0)
	}
	if got := firstHealth[souled.EntityID]; got != 8 {
		t.Errorf("the cow over the soul fire's first hurt left %v, want %v (the soul fire's double)", got, 8.0)
	}
	if !damage {
		t.Error("the fire's bite sent no in_fire damage event for the cow standing in it")
	}
	if !onFire {
		t.Error("the fire the cow stands in left its on-fire bit down")
	}
}

func TestALavaACowStandsInBurnsAndBitesIt(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig(), servertest.OpsListing(t, "Scalded"))
	c := connect()
	c.Login("Scalded")
	c.Configure()
	c.EnterWorld("Scalded")

	stone := servertest.BlockState(t, "minecraft:stone")
	lava := servertest.BlockState(t, "minecraft:lava")
	for x := int32(-2); x <= 6; x++ {
		for z := int32(-2); z <= 6; z++ {
			srv.SetBlock(x, 63, z, stone)
		}
	}
	srv.SetBlock(4, 64, 4, lava)

	srv.StopTick()
	c.ChatCommand("summon minecraft:cow 4.5 64 4.5 {NoAI:1b}")
	laved := c.ExpectMobSpawn(protocol.EntityTypeCow)
	if laved.Health != 10 {
		t.Fatalf("the summoned cow's health = %v, want the cow's ten", laved.Health)
	}

	lavaID := registry.MustID("minecraft:damage_type", "minecraft:lava")
	onFireID := registry.MustID("minecraft:damage_type", "minecraft:on_fire")
	inPool := []int32{}
	firstHealth := float32(-1)
	onFire := false
	burnSounds := 0
	for range 6 {
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayDamageEvent:
				r := protocol.NewReader(data)
				if victim, kind := r.ReadVarInt(), r.ReadVarInt(); victim == laved.EntityID {
					inPool = append(inPool, kind)
				}
			case protocol.IDPlaySoundEffect:
				if name := servertest.SoundOf(data); name == "minecraft:entity.generic.burn" {
					burnSounds++
				}
			case protocol.IDPlayEntityMetadata:
				if id := protocol.NewReader(data).ReadVarInt(); id != laved.EntityID {
					return
				}
				m := servertest.ReadZombieMetadata(c, data)
				if m.HasFire && m.OnFire {
					onFire = true
				}
				if m.HasHealth && firstHealth < 0 {
					firstHealth = m.Health
				}
			}
		})
	}
	if len(inPool) != 1 || inPool[0] != lavaID {
		t.Errorf("the lava the cow stands in told %d hurts (%v), want its own four told once as the lava damage", len(inPool), inPool)
	}
	if firstHealth != 6 {
		t.Errorf("the lava's first bite left %v, want %v (the lava's four off the ten)", firstHealth, 6.0)
	}
	if !onFire {
		t.Error("the lava the cow stands in left its on-fire bit down")
	}
	if burnSounds != 1 {
		t.Errorf("the lava's bite played the generic burn %d times, want the one fizz beside the bite", burnSounds)
	}

	srv.MoveMob(laved.EntityID, 6.5, 4.5)
	after := []int32{}
	lastHealth := float32(-1)
	for range 30 {
		srv.TickMobs(1)
		c.SettleAndCollect(func(id int32, data []byte) {
			switch id {
			case protocol.IDPlayDamageEvent:
				r := protocol.NewReader(data)
				if victim, kind := r.ReadVarInt(), r.ReadVarInt(); victim == laved.EntityID {
					after = append(after, kind)
				}
			case protocol.IDPlayEntityMetadata:
				if id := protocol.NewReader(data).ReadVarInt(); id != laved.EntityID {
					return
				}
				m := servertest.ReadZombieMetadata(c, data)
				if m.HasHealth {
					lastHealth = m.Health
				}
			}
		})
	}
	if len(after) != 1 || after[0] != onFireID {
		t.Errorf("the burn the cow left the lava with told %d hurts (%v), want the carried burn's one on_fire bite", len(after), after)
	}
	if lastHealth != 5 {
		t.Errorf("the carried bite left %v, want %v (the burn's one off the six the lava left)", lastHealth, 5.0)
	}
}

func penInMidAir(srv *server.Server, t *testing.T) {
	t.Helper()
	stone := servertest.BlockState(t, "minecraft:stone")
	for x := int32(-3); x <= 3; x++ {
		for z := int32(-3); z <= 3; z++ {
			srv.SetBlock(x, 73, z, stone)
		}
	}
	for x := int32(-4); x <= 4; x++ {
		for z := int32(-4); z <= 4; z++ {
			if max(x, -x) <= 3 && max(z, -z) <= 3 {
				continue
			}
			srv.SetBlock(x, 74, z, stone)
			srv.SetBlock(x, 75, z, stone)
		}
	}
}

func TestABurningCowRunsIntoTheWaterNearIt(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	c := connect()
	c.Login("Bather")
	c.Configure()
	c.EnterWorld("Bather")
	c.MoveToGround(0.5, 64, 10.5, true)
	c.Settle()

	penInMidAir(srv, t)
	stone := servertest.BlockState(t, "minecraft:stone")
	water := servertest.BlockState(t, "minecraft:water")
	for _, cell := range [][2]int32{{2, 0}, {3, 0}, {2, 1}, {3, 1}} {
		srv.SetBlock(cell[0], 72, cell[1], stone)
		srv.SetBlock(cell[0], 73, cell[1], water)
	}
	srv.SetBlock(0, 74, 0, servertest.BlockState(t, "minecraft:fire"))
	cowID := srv.SpawnMob("minecraft:cow", 0.5, 74, 0.5)
	c.ExpectMobSpawn(protocol.EntityTypeCow)

	servertest.UntilTicks(t, srv, 60, "the burning cow by its pond never waded in, want the panic's water run", func() bool {
		x, y, z, ok := srv.MobPos(cowID)
		if !ok {
			t.Fatal("the cow left the herd before it left the fire")
		}
		return y < 73.5 && int32(math.Floor(x)) >= 2 && int32(math.Floor(x)) <= 3 &&
			int32(math.Floor(z)) <= 1
	})
}

var sheepTemperatePalette = map[uint8]bool{
	0:  true, // white
	6:  true, // pink
	7:  true, // gray
	8:  true, // light gray
	12: true, // brown
	15: true, // black
}

func TestSheepColoursFollowTheBiomeTheyWereBornIn(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	c := connect()
	c.Login("Shepherd")
	c.Configure()
	c.EnterWorld("Shepherd")
	c.MoveToGround(2.5, 64, 5.5, true)
	c.Settle()

	const herd = 80
	whites := 0
	for i := range herd {
		srv.SpawnMob("minecraft:sheep", 3.5+float64(i%16), 64, 5.5+float64(i/16)*2)
		sheep := c.ExpectMobSpawn(protocol.EntityTypeSheep)
		colour := sheep.SheepByte & 0x0f
		if !sheep.HasSheepByte {
			colour = 0
		}
		if !sheepTemperatePalette[colour] {
			t.Fatalf("a plains sheep wore %s, which the temperate palette does not offer", servertest.SheepDyeNameOf(colour))
		}
		if colour == 0 {
			whites++
		}
	}
	if whites*5 < herd*3 {
		t.Errorf("%d of %d plains sheep wore white, want the common colour's share", whites, herd)
	}

	srv.MovePlayerToDimension("Shepherd", world.NetherName, 8, 77, 8)
	c.Settle()

	obsidian := registry.BlockStates["minecraft:obsidian"]
	servertest.PollUntil(t, servertest.ChunksSettledTimeout, func() bool {
		return srv.ChunkLoadedInDimension(world.NetherName, 1, 1)
	})
	servertest.UntilTicks(t, srv, 200, "condition", func() bool {
		srv.SetBlockInDimension(world.NetherName, 1, 69, 1, obsidian)
		return srv.BlockInDimension(world.NetherName, 1, 69, 1) == obsidian
	})
	for x := int32(1); x <= 13; x++ {
		for z := int32(1); z <= 10; z++ {
			for y := int32(69); y <= 73; y++ {
				state := uint16(0)
				if x == 1 || x == 13 || z == 1 || z == 10 || y == 69 || y == 73 {
					state = obsidian
				}
				srv.SetBlockInDimension(world.NetherName, x, y, z, state)
				if got := srv.BlockInDimension(world.NetherName, x, y, z); got != state {
					t.Fatalf("the pen's block at (%d, %d, %d) is %d, want %d", x, y, z, got, state)
				}
			}
		}
	}

	srv.SetTickFrozen(true)
	c.ReadTicks(srv, 2, func(int32, []byte) bool { return false })

	const flock = 40
	browns := 0
	for i := range flock {
		x, z := 2.5+float64(i%10), 2.5+float64(i/10)*2
		srv.SpawnMobInDimension("minecraft:sheep", world.NetherName, x, 70, z)
		sheep := c.ExpectMobSpawn(protocol.EntityTypeSheep)
		colour := sheep.SheepByte & 0x0f
		if !sheep.HasSheepByte {
			colour = 0
		}
		if !sheepTemperatePalette[colour] {
			t.Fatalf("a nether sheep wore %s, which no palette of the spawn rules offers", servertest.SheepDyeNameOf(colour))
		}
		if colour == 12 {
			browns++
		}
	}
	if browns*5 < flock*3 {
		t.Errorf("%d of %d nether sheep wore brown, want the warm palette's common colour to carry the herd", browns, flock)
	}
}

func TestATemptedCowFollowsWheatInTheOffhand(t *testing.T) {
	t.Parallel()
	srv, connect := servertest.Start(t, servertest.MobTestConfig())
	c := connect()
	c.Login("Herder")
	c.Configure()
	c.EnterWorld("Herder")

	pos := srv.PlayerPosition("Herder")
	if pos == (player.Position{}) {
		t.Fatal("the player never arrived in the world")
	}
	srv.GiveSlot("Herder", player.OffHandSlot, protocol.ItemStack{ItemID: servertest.ItemIDOrDie(t, "minecraft:wheat"), Count: 1})

	cowID := srv.SpawnMob("minecraft:cow", pos.X+8, pos.Y, pos.Z)
	c.ExpectMobSpawn(protocol.EntityTypeCow)

	if !c.PumpTicks(srv, 400, func(int32, []byte) bool {
		x, _, z, ok := srv.MobPos(cowID)
		return ok && math.Hypot(x-pos.X, z-pos.Z) < 4
	}) {
		x, y, z, _ := srv.MobPos(cowID)
		t.Fatalf("the cow never followed the off-hand wheat; it stands at %.2f,%.2f,%.2f", x, y, z)
	}
}
