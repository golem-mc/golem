package entities

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

var armorStandItemID = servertest.RegistryItemID("minecraft:armor_stand")

func armorStandAt(t *testing.T, srv *server.Server, id int32) server.TestArmorStand {
	t.Helper()
	for _, ent := range srv.ArmorStandsInDimension(world.DimensionName) {
		if ent.ID == id {
			return ent
		}
	}
	t.Fatalf("no stand with entity ID %d stands in the overworld", id)
	return server.TestArmorStand{}
}

func TestASummonedArmorStandCarriesItsTag(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Summoner", servertest.OpsListing(t, "Summoner"))

	c.ChatCommand(`summon minecraft:armor_stand 1.5 64 1.5 {Small:1b,ShowArms:1b,` +
		`NoBasePlate:1b,Invisible:1b,DisabledSlots:1048576,` +
		`Pose:{Head:[90f,10f,20f],LeftArm:[-25f,0f,45f]}}`)
	spawn := c.ExpectArmorStandSpawn()

	if spawn.X != 1.5 || spawn.Y != 64 || spawn.Z != 1.5 {
		t.Errorf("the stand stands at (%v, %v, %v), want (1.5, 64, 1.5)", spawn.X, spawn.Y, spawn.Z)
	}
	if spawn.Yaw != 0 {
		t.Errorf("the summoned stand faces yaw %v, want 0", spawn.Yaw)
	}
	if got, want := spawn.Flags, uint8(protocol.EntityFlagInvisible); got != want {
		t.Errorf("the stand's shared flags = %#02x, want the invisible bit %#02x", got, want)
	}
	if !spawn.HasHealth || spawn.Health != 20 {
		t.Errorf("the stand's health travelled as %v at %v present, want 20", spawn.Health, spawn.HasHealth)
	}
	const wantStandFlags = protocol.ArmorStandFlagSmall | protocol.ArmorStandFlagArms | protocol.ArmorStandFlagNoBasePlate
	if spawn.StandFlags != wantStandFlags {
		t.Errorf("the stand's own flags = %#02x, want %#02x", spawn.StandFlags, wantStandFlags)
	}
	head, ok := spawn.Pose[protocol.MetadataIndexArmorStandHead]
	if !ok || head != [3]float32{90, 10, 20} {
		t.Errorf("the Head rotation = %v at index 16, want (90, 10, 20)", head)
	}
	arm, ok := spawn.Pose[protocol.MetadataIndexArmorStandLeftArm]
	if !ok || arm != [3]float32{-25, 0, 45} {
		t.Errorf("the LeftArm rotation = %v at index 18, want (-25, 0, 45)", arm)
	}
	if _, sent := spawn.Pose[protocol.MetadataIndexArmorStandBody]; sent {
		t.Errorf("the default Body rotation was sent, want it left out")
	}
	if _, sent := spawn.Pose[protocol.MetadataIndexArmorStandRightLeg]; sent {
		t.Errorf("the default RightLeg rotation was sent, want it left out")
	}
	if len(spawn.Equipment) != 6 {
		t.Fatalf("the stand's equipment carries %d entries, want all 6 slots", len(spawn.Equipment))
	}
	for _, e := range spawn.Equipment {
		if !e.Stack.Empty() {
			t.Errorf("slot %d of a fresh stand's equipment holds %v, want nothing", e.Slot, e.Stack)
		}
	}
	if servertest.StandsStanding(srv) != 1 {
		t.Errorf("the server holds %d armor stands, want the one that was summoned", servertest.StandsStanding(srv))
	}
	c.ExpectCommandFeedbackText("commands.summon.success",
		servertest.EntityDisplayComponent("minecraft:armor_stand", "entity.minecraft.armor_stand", spawn.Identity))
}

func TestAPlacedStandCarriesItsItemsEntityData(t *testing.T) {
	t.Parallel()
	_, c := servertest.Join(t, servertest.BlockTestConfig(), "Placer")

	fromComponent := protocol.Text{Text: "FromTheComponent"}
	stack := protocol.ItemStack{ItemID: armorStandItemID, Count: 1, CustomName: &fromComponent,
		Raw: []protocol.RawComponent{entityDataComponent(t, protocol.EntityTypeArmorStand,
			nbt.Compound{"Small": nbt.Byte(1)})}}
	c.SetCreativeSlot(player.HotbarSlot, stack)
	c.MoveToGrounded(3.5, 64, 5.5, 100, 40, true)
	c.Settle()

	c.PlaceBlock(3, 63, 3, protocol.FaceTop)
	spawn := c.ExpectArmorStandSpawn()
	if spawn.StandFlags&protocol.ArmorStandFlagSmall == 0 {
		t.Errorf("the placed stand's flags = %#02x, want the Small bit the item's entity_data names", spawn.StandFlags)
	}
	if !reflect.DeepEqual(spawn.Name, protocol.TextTag(fromComponent)) {
		t.Errorf("the placed stand's name = %v, want the item's custom_name", spawn.Name)
	}
}

func entityDataComponent(t *testing.T, entityType int32, compound nbt.Compound) protocol.RawComponent {
	t.Helper()
	tag, err := nbt.EncodeNetwork(compound)
	if err != nil {
		t.Fatalf("encoding an entity_data compound: %v", err)
	}
	var b protocol.Buffer
	b.PutVarInt(entityType)
	b.PutRaw(tag)
	return protocol.RawComponent{Type: protocol.DataComponentEntityData, Data: b.Bytes()}
}

func TestASurvivorsPunchesShakeThenBreakAnArmorStand(t *testing.T) {
	t.Parallel()
	clock := servertest.NewStepClock()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Attacker", servertest.OpsListing(t, "Attacker"), func(s *server.Server) {
		s.SetTickClock(clock, nil)
		s.SetKeepAlive(time.Hour, time.Hour)
	})

	chestplate := servertest.RegistryItemID("minecraft:diamond_chestplate")
	c.ChatCommand(`summon minecraft:armor_stand 3.5 64 3.5 {equipment:{chest:{id:"minecraft:diamond_chestplate",count:1}}}`)
	spawn := c.ExpectArmorStandSpawn()
	if got := servertest.EquipEntry(spawn.Equipment, 4); got.ItemID != chestplate {
		t.Fatalf("the summoned stand's chest holds item %d, want the chestplate %d", got.ItemID, chestplate)
	}

	c.MoveToGrounded(3.5, 64, 5.5, 180, 40, true)
	c.Settle()
	servertest.StepTicks(t, srv, clock, 10)
	c.Settle() // finish reading the equipped stand's initial attribute update

	c.Attack(spawn.EntityID)
	c.ExpectEntityEvent(spawn.EntityID, protocol.EntityStatusArmorStandShake)
	if got := servertest.StandsStanding(srv); got != 1 {
		t.Fatalf("the server holds %d armor stands after the shake, want the standing one", got)
	}

	c.Attack(spawn.EntityID)
	c.ExpectRemoval(spawn.EntityID)
	c.ExpectArmorStandSound("minecraft:entity.armor_stand.break", protocol.SoundCategoryNeutral, 1.0, 1.0, 3.5, 64, 3.5)
	drops := map[int32]int32{}
	for range 2 {
		item := c.ExpectDroppedItem()
		drops[item.Stack.ItemID] += item.Stack.Count
	}
	if drops[chestplate] != 1 {
		t.Errorf("the broken stand's drops hold %d chestplates, want its one", drops[chestplate])
	}
	if drops[armorStandItemID] != 1 {
		t.Errorf("the broken stand's drops hold %d armor stand items, want its one", drops[armorStandItemID])
	}
	servertest.WaitFor(t, srv, 200, func() bool { return servertest.StandsStanding(srv) == 0 })
}

func TestAnArrowBreaksAnArmorStandAndLaysItsDrops(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Archer", servertest.OpsListing(t, "Archer"))

	chestplate := servertest.RegistryItemID("minecraft:diamond_chestplate")
	c.ChatCommand(`summon minecraft:armor_stand 3.5 64 3.5 {equipment:{chest:{id:"minecraft:diamond_chestplate",count:1}}}`)
	spawn := c.ExpectArmorStandSpawn()
	if got := servertest.EquipEntry(spawn.Equipment, 4); got.ItemID != chestplate {
		t.Fatalf("the summoned stand's chest holds item %d, want the chestplate %d", got.ItemID, chestplate)
	}

	c.MoveToGrounded(3.5, 64, 6.5, 0, 0, true)
	c.Settle()

	if id := srv.ShootArrow(1.5, 64.5, 3.5, 10, 0, 0); id == 0 {
		t.Fatal("the arrow never flew")
	}
	c.ExpectRemoval(spawn.EntityID)
	c.ExpectArmorStandSound("minecraft:entity.armor_stand.break", protocol.SoundCategoryNeutral, 1.0, 1.0, 3.5, 64, 3.5)
	drops := map[int32]int32{}
	for range 2 {
		item := c.ExpectDroppedItem()
		drops[item.Stack.ItemID] += item.Stack.Count
	}
	if drops[chestplate] != 1 {
		t.Errorf("the broken stand's drops hold %d chestplates, want its one", drops[chestplate])
	}
	if drops[armorStandItemID] != 1 {
		t.Errorf("the broken stand's drops hold %d armor stand items, want its one", drops[armorStandItemID])
	}
	servertest.ExpectSoundEvent(t, c, "minecraft:entity.arrow.hit")
	servertest.WaitFor(t, srv, 200, func() bool { return servertest.StandsStanding(srv) == 0 })
}

func TestACreativePlayersArrowBreaksAnArmorStandWithoutDropping(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Archer", servertest.OpsListing(t, "Archer"))

	c.ChatCommand(`summon minecraft:armor_stand 3.5 64 3.5 {equipment:{chest:{id:"minecraft:diamond_chestplate",count:1}}}`)
	spawn := c.ExpectArmorStandSpawn()
	c.MoveToGrounded(3.5, 64, 6.5, 0, 0, true)
	c.Settle()

	if id := srv.ShootPlayerArrow("Archer", 1.5, 64.5, 3.5, 10, 0, 0); id == 0 {
		t.Fatal("the archer's arrow never flew")
	}
	c.ExpectRemoval(spawn.EntityID)
	c.ExpectArmorStandSound("minecraft:entity.armor_stand.break", protocol.SoundCategoryNeutral, 1.0, 1.0, 3.5, 64, 3.5)
	if servertest.ASpawnOfWithinTicks(c, srv, 40, protocol.EntityTypeItem) {
		t.Error("a creative shooter's shot laid the stand's drops")
	}
	if n := servertest.StandsStanding(srv); n != 0 {
		t.Errorf("the server holds %d armor stands after the shot, want none", n)
	}
}

func TestAnAdventurePlayersArrowCannotBreakAnArmorStand(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.SurvivalTestConfig(), "Archer", servertest.OpsListing(t, "Archer"))

	c.ChatCommand(`summon minecraft:armor_stand 3.5 64 3.5`)
	c.ExpectArmorStandSpawn()
	c.MoveToGrounded(3.5, 64, 6.5, 0, 0, true)
	c.Settle()

	c.ChatCommand("gamemode adventure Archer")
	servertest.WaitFor(t, srv, 1200, func() bool { return srv.PlayerGameMode("Archer") == protocol.GameModeAdventure })

	shaft := srv.ShootPlayerArrow("Archer", 1.5, 64.5, 3.5, 10, 0, 0)
	if shaft == 0 {
		t.Fatal("the archer's arrow never flew")
	}
	servertest.AwaitTicks(t, srv, 20)
	if n := servertest.StandsStanding(srv); n != 1 {
		t.Errorf("the server holds %d armor stands, want the adventure archer's shaft refused", n)
	}
	if !srv.ArrowAlive(shaft) {
		t.Error("the refused hurt spent the shaft, want it bounced and still in the world")
	}
}

func TestACreativePunchBreaksAnArmorStandAtOnce(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Creator", servertest.OpsListing(t, "Creator"))

	c.ChatCommand(`summon minecraft:armor_stand 3.5 64 3.5`)
	spawn := c.ExpectArmorStandSpawn()

	c.MoveToGrounded(3.5, 64, 5.5, 180, 40, true)
	c.Settle()

	c.Attack(spawn.EntityID)
	c.ExpectRemoval(spawn.EntityID)
	servertest.WaitFor(t, srv, 200, func() bool { return servertest.StandsStanding(srv) == 0 })
}

func TestAnArmorStandTakesAHeldPieceAtItsOwnSlot(t *testing.T) {
	t.Parallel()
	_, c := servertest.Join(t, servertest.BlockTestConfig(), "Dresser", servertest.OpsListing(t, "Dresser"))

	c.ChatCommand(`summon minecraft:armor_stand 3.5 64 3.5`)
	stand := c.ExpectArmorStandSpawn()
	c.MoveToGrounded(3.5, 64, 5.5, 180, 40, true)
	c.Settle()

	helmet := servertest.RegistryItemID("minecraft:diamond_helmet")
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: helmet, Count: 1})
	c.InteractAt(stand.EntityID, protocol.HandMain, 0, 0.2, 0)
	slot, held, onStand := c.ReadSwapAnswer(stand.EntityID, 5)
	if slot != int16(player.HotbarSlot) || held.ItemID != helmet {
		t.Errorf("the clicking hand's slot %d holds %v, want the creative hand keeping its helmet", slot, held)
	}
	if onStand.ItemID != helmet || onStand.Count != 1 {
		t.Errorf("the stand's head slot holds %v after the click at the feet, want the helmet", onStand)
	}

	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{})
	c.InteractAt(stand.EntityID, protocol.HandMain, 0, 1.7, 0)
	slot, held, onStand = c.ReadSwapAnswer(stand.EntityID, 5)
	if slot != int16(player.HotbarSlot) || held.ItemID != helmet {
		t.Errorf("the clicking hand's slot %d holds item %d after the take-back, want the helmet", slot, held.ItemID)
	}
	if !onStand.Empty() {
		t.Errorf("the stand's head slot holds %v after the take-back, want nothing", onStand)
	}
}

func TestAnArmlessStandRefusesAHandItem(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Dresser", servertest.OpsListing(t, "Dresser"))

	c.ChatCommand(`summon minecraft:armor_stand 3.5 64 3.5`)
	armless := c.ExpectArmorStandSpawn()
	c.ChatCommand(`summon minecraft:armor_stand 5.5 64 3.5 {ShowArms:1b}`)
	armed := c.ExpectArmorStandSpawn()
	c.MoveToGrounded(3.5, 64, 5.5, 180, 40, true)
	c.Settle()

	sword := servertest.RegistryItemID("minecraft:diamond_sword")
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: sword, Count: 1})
	c.InteractAt(armless.EntityID, protocol.HandMain, 0.3, 1.2, 0)
	c.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlayContainerSlot))

	c.InteractAt(armed.EntityID, protocol.HandMain, 0.3, 1.2, 0)
	slot, _, onStand := c.ReadSwapAnswer(armed.EntityID, 0)
	if slot != int16(player.HotbarSlot) || onStand.ItemID != sword {
		t.Errorf("the armed stand's main hand holds %v, want the sword", onStand)
	}
}

func TestALockedHeadSlotRefusesTheClick(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Dresser", servertest.OpsListing(t, "Dresser"))

	c.ChatCommand(`summon minecraft:armor_stand 3.5 64 3.5 {DisabledSlots:16}`)
	locked := c.ExpectArmorStandSpawn()
	c.MoveToGrounded(3.5, 64, 5.5, 180, 40, true)
	c.Settle()

	helmet := servertest.RegistryItemID("minecraft:diamond_helmet")
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: helmet, Count: 1})
	c.InteractAt(locked.EntityID, protocol.HandMain, 0, 1.7, 0)
	c.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlayContainerSlot))
}

func TestABlastKillsBothStandsInRange(t *testing.T) {
	t.Parallel()
	clock := servertest.NewStepClock()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Blaster", servertest.OpsListing(t, "Blaster"), func(s *server.Server) {
		s.SetTickClock(clock, nil)
		s.SetKeepAlive(time.Hour, time.Hour)
	})

	c.ChatCommand(`summon minecraft:armor_stand 3.5 100 3.5`)
	c.ExpectArmorStandSpawn()
	c.ChatCommand(`summon minecraft:armor_stand 5.5 100 3.5`)
	c.ExpectArmorStandSpawn()
	srv.StopTick()
	srv.BlastAt(4.5, 100, 3.5, 2)

	if got := servertest.StandsStanding(srv); got != 0 {
		t.Errorf("a blast left %d of two stands standing, want both killed outright", got)
	}
}

func TestAnArmorStandRefusesACeilingedPlacement(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Placer")

	stone, ok := registry.FindState("minecraft:stone", nil)
	if !ok {
		t.Fatal("the registry carries no stone")
	}
	srv.SetBlock(3, 65, 3, stone)

	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: armorStandItemID, Count: 1})
	c.MoveToGrounded(3.5, 64, 5.5, 100, 40, true)
	c.Settle()
	c.PlaceBlock(3, 63, 3, protocol.FaceTop)
	c.ExpectNoneWithinTicks(srv, 10, servertest.PacketIs(protocol.IDPlaySpawnEntity))
	if got := servertest.StandsStanding(srv); got != 0 {
		t.Errorf("the server holds %d armor stands, want none stood into the ceiling", got)
	}
}

func TestAnArmorStandSurvivesARestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	srv, c := servertest.Join(t, cfg, "Dresser", servertest.OpsListing(t, "Dresser"))

	chestplate := servertest.RegistryItemID("minecraft:diamond_chestplate")
	c.ChatCommand(`summon minecraft:armor_stand 1.5 64 1.5 {Small:1b,ShowArms:1b,NoGravity:1b,fall_distance:1.25d,` +
		`Pose:{Head:[90f,10f,20f]},equipment:{chest:{id:"minecraft:diamond_chestplate",count:1}}}`)
	left := c.ExpectArmorStandSpawn()
	if got := servertest.EquipEntry(left.Equipment, 4); got.ItemID != chestplate {
		t.Fatalf("the summoned stand's chest holds item %d, want the chestplate %d", got.ItemID, chestplate)
	}
	stand := left.Identity.String()
	checkFall := func(srv *server.Server, want string) {
		t.Helper()
		feedback := srv.RunLine("data get entity " + stand + " fall_distance")
		if len(feedback) != 1 || feedback[0].Translate != "commands.data.entity.query" || len(feedback[0].With) != 2 {
			t.Fatalf("querying fall_distance returned %v", feedback)
		}
		if got := feedback[0].With[1].Plain(); got != want {
			t.Errorf("fall_distance = %s, want %s", got, want)
		}
	}
	checkFall(srv, "1.25d")
	standCommandText(t, c, "data merge entity "+stand+" {fall_distance:3.25d}", "commands.data.entity.modified")
	checkFall(srv, "3.25d")

	srv.FlushMobs()
	c.Disconnect()
	srv.Shutdown()
	servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, "minecraft:armor_stand", func(compound nbt.Compound) {
		identity, ok := nbt.Get[nbt.IntArray](compound, "UUID")
		if !ok || len(identity) != 4 {
			t.Fatal("the saved stand has no four-word UUID")
		}
		want := servertest.UuidWords(left.Identity)
		for i := range want {
			if identity[i] != want[i] {
				t.Errorf("saved UUID = %v, want %v (the summoned stand's)", identity, want)
				break
			}
		}
		for key, want := range map[string]nbt.Tag{
			"Small":         nbt.Byte(1),
			"ShowArms":      nbt.Byte(1),
			"Invisible":     nbt.Byte(0),
			"NoBasePlate":   nbt.Byte(0),
			"DisabledSlots": nbt.Int(0),
			"fall_distance": nbt.Double(3.25),
		} {
			if got := compound[key]; !reflect.DeepEqual(got, want) {
				t.Errorf("the saved stand's %s = %v, want %v", key, got, want)
			}
		}
		if _, marked := compound["Marker"]; marked {
			t.Error("the saved stand wrote a Marker it does not carry")
		}
		pose, ok := nbt.Get[nbt.Compound](compound, "Pose")
		if !ok {
			t.Fatal("the saved stand carries no Pose")
		}
		head, ok := nbt.Get[nbt.List](pose, "Head")
		if !ok || len(head.Items) != 3 ||
			head.Items[0] != nbt.Tag(nbt.Float(90)) || head.Items[1] != nbt.Tag(nbt.Float(10)) ||
			head.Items[2] != nbt.Tag(nbt.Float(20)) {
			t.Errorf("the saved stand's Head pose = %v, want (90, 10, 20)", head.Items)
		}
		equipment, ok := nbt.Get[nbt.Compound](compound, "equipment")
		if !ok {
			t.Fatal("the saved stand carries no equipment compound")
		}
		chest, ok := nbt.Get[nbt.Compound](equipment, "chest")
		if !ok || string(chest["id"].(nbt.String)) != "minecraft:diamond_chestplate" {
			t.Errorf("the saved chest slot = %v, want the diamond chestplate", chest)
		}
	})

	restarted := *cfg
	againSrv, reconnect := servertest.Start(t, &restarted)
	again := reconnect()
	again.Login("Keeper")
	again.Configure()
	shown := again.JoinCapturing("Keeper", map[int32]string{
		protocol.EntityTypeArmorStand: "stand",
	})
	back := servertest.CapturedOr(t, again, shown, "stand", protocol.EntityTypeArmorStand)
	servertest.ExpectUUID(t, back.Uuid, left.Identity, "armor stand")
	if back.X != 1.5 || back.Y != 64 || back.Z != 1.5 {
		t.Errorf("the restored stand stands at (%v, %v, %v), want (1.5, 64, 1.5)", back.X, back.Y, back.Z)
	}
	flags := servertest.MetaOf(back.Meta, protocol.MetadataIndexArmorStandFlags)
	if flags == nil || flags.ByteVal != protocol.ArmorStandFlagSmall|protocol.ArmorStandFlagArms {
		t.Errorf("the restored stand's own flags = %v, want its small and arms bits", flags)
	}
	headPose := servertest.MetaOf(back.Meta, protocol.MetadataIndexArmorStandHead)
	if headPose == nil || headPose.RotVal != [3]float32{90, 10, 20} {
		t.Errorf("the restored stand's Head rotation = %v, want (90, 10, 20)", headPose)
	}
	if againSrv.ArmorStandCount() != 1 {
		t.Errorf("the restarted server holds %d armor stands, want the one that was saved", againSrv.ArmorStandCount())
	}
	checkFall(againSrv, "3.25d")
}

func witherSkullAtStand(t *testing.T, srv *server.Server, owner uuid.UUID) {
	t.Helper()
	words := servertest.UuidWords(owner)
	srv.RunLine(`summon minecraft:armor_stand 4.5 64 0.5`)
	srv.RunLine(fmt.Sprintf(`summon minecraft:wither_skull 0.5 64.5 0.5 {Owner:[I;%d,%d,%d,%d],Motion:[0.5d,0d,0d]}`,
		words[0], words[1], words[2], words[3]))
	servertest.UntilTicks(t, srv, 40, "the wither skull breaks the stand", func() bool {
		return servertest.StandsStanding(srv) == 0
	})
}
