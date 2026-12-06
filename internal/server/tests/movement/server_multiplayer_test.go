package movement

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func TestPlayersSeeEachOther(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	joiner := connect()
	joiner.Login("Joiner")
	joiner.Configure()

	info := protocol.NewReader(joiner.AwaitPlay(protocol.IDPlayPlayerInfoUpdate))
	info.ReadU8() // actions
	if got := info.ReadVarInt(); got != 2 {
		t.Fatalf("player info entries = %d, want 2", got)
	}
	listed := map[string]bool{}
	for range 2 {
		info.ReadUUID()
		listed[info.ReadString(16)] = true
		info.SkipProfileProperties()
		if info.ReadBool() {
			t.Fatal("offline player unexpectedly has a chat session")
		}
		info.ReadVarInt() // game mode
		info.ReadBool()   // listed
		info.ReadVarInt() // latency
		info.ReadBool()   // hat
	}
	if err := info.Err(); err != nil {
		t.Fatalf("player info update: %v", err)
	}
	if !listed["Watcher"] || !listed["Joiner"] {
		t.Errorf("tab list = %v, want both players", listed)
	}

	spawn := protocol.NewReader(joiner.Expect(protocol.IDPlaySpawnEntity))
	spawn.ReadVarInt() // entity ID
	if got, want := spawn.ReadUUID(), protocol.OfflineUUID("Watcher"); got != want {
		t.Errorf("spawned %s, want the watcher (%s)", got, want)
	}
	if got := spawn.ReadVarInt(); got != protocol.EntityTypePlayer {
		t.Errorf("spawn entity type = %d, want %d", got, protocol.EntityTypePlayer)
	}

	if got := joiner.ExpectMetadata(); got.SkinParts != 0x7F {
		t.Errorf("skin parts = %#02x, want 0x7F", got.SkinParts)
	}

	joiner.ReadJoin(func(packetID int32, _ []byte) {
		if packetID == protocol.IDPlaySpawnEntity {
			t.Error("the joining player was spawned more than once")
		}
	})

	joinerEntity := watcher.ExpectPlayerAdded("Joiner")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Joiner")

	joiner.Conn.Close()
	watcher.ExpectPlayerRemoved(joinerEntity, "Joiner")
	watcher.ExpectAnnouncement("multiplayer.player.left", "Joiner")
}

func TestALeavingPlayerIsAnnouncedBeforeItsSavesDrain(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	connect().Join("Leaver")

	gone := srv.Gone("Leaver")
	if gone == nil {
		t.Fatal("the leaver was not online to look up")
	}

	reached := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	srv.LeaveWaitBetween(func() {
		once.Do(func() { close(reached) })
		<-release
	})

	if !srv.DropConnection("Leaver") {
		t.Fatal("the leaver was not connected to drop")
	}
	select {
	case <-reached:
	case <-time.After(10 * time.Second):
		t.Fatal("the departure never reached the wait for its chunks' saves")
	}

	keeper := connect().Join("Keeper")

	close(release)
	select {
	case <-gone:
	case <-time.After(20 * time.Second):
		t.Fatal("the departure did not finish once released")
	}

	var sawLeave bool
	keeper.SettleAndCollect(func(id int32, _ []byte) {
		if id == protocol.IDPlaySystemChat {
			sawLeave = true
		}
	})
	if sawLeave {
		t.Error("the player who arrived after the departure read its leave message")
	}
}

func TestMovementReachesTheOtherPlayers(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	mover := connect().Join("Mover")

	entityID := watcher.ExpectPlayerAdded("Mover")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Mover")

	servertest.HoldTicks(t, srv)
	watcher.SettleAndCollect(func(int32, []byte) {})

	const startX, startY, startZ = 0.5, 64.0, 0.5

	mover.Send(protocol.IDPlayPosition, func(b *protocol.Buffer) {
		b.PutF64(startX + 1)
		b.PutF64(startY)
		b.PutF64(startZ)
		b.PutU8(0x00)
	})
	mover.SettleAndCollect(func(int32, []byte) {})
	servertest.RunTicks(t, srv, 3)
	step := protocol.NewReader(watcher.ExpectPlay(protocol.IDPlayEntityPosition))
	if got := step.ReadVarInt(); got != entityID {
		t.Errorf("moved entity = %d, want %d", got, entityID)
	}
	onGround := step.ReadVarInt()&1 != 0
	dx, dy, dz := step.ReadI16(), step.ReadI16(), step.ReadI16()
	if dx != 4096 || dy != 0 || dz != 0 {
		t.Errorf("step = (%d, %d, %d), want (4096, 0, 0)", dx, dy, dz)
	}
	if onGround {
		t.Error("the player was reported on the ground, want airborne")
	}

	mover.Send(protocol.IDPlayRotation, func(b *protocol.Buffer) {
		b.PutF32(90)
		b.PutF32(0)
		b.PutU8(0x00)
	})
	mover.SettleAndCollect(func(int32, []byte) {})
	servertest.RunTicks(t, srv, 3)
	turn := protocol.NewReader(watcher.ExpectPlay(protocol.IDPlayEntityRotation))
	turn.ReadVarInt() // entity ID
	turn.ReadBool()   // onGround
	if got := turn.ReadU8(); got != 64 {
		t.Errorf("yaw = %d, want 64 (a quarter turn)", got)
	}
	head := protocol.NewReader(watcher.ExpectPlay(protocol.IDPlayHeadRotation))
	head.ReadVarInt() // entity ID
	if got := head.ReadU8(); got != 64 {
		t.Errorf("head yaw = %d, want 64 (a quarter turn)", got)
	}

	mover.Send(protocol.IDPlayPosition, func(b *protocol.Buffer) {
		b.PutF64(startX + 30)
		b.PutF64(startY)
		b.PutF64(startZ)
		b.PutU8(0x00) // airborne
	})
	jump := protocol.NewReader(watcher.ExpectPlay(protocol.IDPlayTeleportEntity))
	if got := jump.ReadVarInt(); got != entityID {
		t.Errorf("teleported entity = %d, want %d", got, entityID)
	}
	jump.ReadVarInt() // position path
	if got := jump.ReadF64(); got != startX+30 {
		t.Errorf("teleported to x=%g, want %g", got, startX+30)
	}

	mover.Send(protocol.IDPlayPosition, func(b *protocol.Buffer) {
		b.PutF64(startX + 30)
		b.PutF64(startY)
		b.PutF64(startZ)
		b.PutU8(0x00)
	})
	mover.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Mover")
}

func TestEquipmentReachesTheOtherPlayers(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.GameMode = "creative" // items are handed out through the creative inventory
	cfg.OnlineMode = false

	_, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	actor := connect().Join("Actor")

	entityID := watcher.ExpectPlayerAdded("Actor")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Actor")

	helmet, _ := registry.ItemID("minecraft:diamond_helmet")
	diamond, _ := registry.ItemID("minecraft:diamond")
	shield, _ := registry.ItemID("minecraft:shield")
	stone, _ := registry.ItemID("minecraft:stone")

	actor.Send(protocol.IDPlayCreativeSlot, func(b *protocol.Buffer) {
		b.PutI16(player.ArmorSlot)
		b.PutSlot(protocol.ItemStack{ItemID: helmet, Count: 1})
	})
	entries := watcher.ExpectEquipment(entityID)
	if got := servertest.EquipEntry(entries, protocol.EquipHead); got.ItemID != helmet || got.Count != 1 {
		t.Errorf("head = %+v, want the helmet", got)
	}

	actor.Send(protocol.IDPlayCreativeSlot, func(b *protocol.Buffer) {
		b.PutI16(player.HotbarSlot)
		b.PutSlot(protocol.ItemStack{ItemID: diamond, Count: 1})
	})
	entries = watcher.ExpectEquipment(entityID)
	if got := servertest.EquipEntry(entries, protocol.EquipMainHand); got.ItemID != diamond || got.Count != 1 {
		t.Errorf("main hand = %+v, want the diamond", got)
	}

	actor.Send(protocol.IDPlayCreativeSlot, func(b *protocol.Buffer) {
		b.PutI16(player.OffHandSlot)
		b.PutSlot(protocol.ItemStack{ItemID: shield, Count: 1})
	})
	entries = watcher.ExpectEquipment(entityID)
	if got := servertest.EquipEntry(entries, protocol.EquipOffHand); got.ItemID != shield || got.Count != 1 {
		t.Errorf("off hand = %+v, want the shield", got)
	}

	actor.Send(protocol.IDPlayCreativeSlot, func(b *protocol.Buffer) {
		b.PutI16(player.HotbarSlot + 1)
		b.PutSlot(protocol.ItemStack{ItemID: stone, Count: 1})
	})

	actor.Send(protocol.IDPlayHeldItemIn, func(b *protocol.Buffer) { b.PutI16(1) })
	entries = watcher.ExpectEquipment(entityID)
	if got := servertest.EquipEntry(entries, protocol.EquipMainHand); got.ItemID != stone || got.Count != 1 {
		t.Errorf("main hand after switching = %+v, want the stone", got)
	}
	if len(entries) != 1 {
		t.Errorf("switching sent %d equipment entries, want only the main hand", len(entries))
	}

	actor.Send(protocol.IDPlayHeldItemIn, func(b *protocol.Buffer) { b.PutI16(1) }) // no change, no packet

	actor.Send(protocol.IDPlayPlayerAction, func(b *protocol.Buffer) {
		b.PutVarInt(protocol.PlayerActionSwapItemInHand)
		b.PutPosition(0, 0, 0) // unused for a swap
		b.PutI8(-1)            // -Y, the documented placeholder face
		b.PutVarInt(0)         // sequence, also unused
	})
	entries = watcher.ExpectEquipment(entityID)
	if got := servertest.EquipEntry(entries, protocol.EquipMainHand); got.ItemID != shield || got.Count != 1 {
		t.Errorf("main hand after swap = %+v, want the shield", got)
	}
	if got := servertest.EquipEntry(entries, protocol.EquipOffHand); got.ItemID != stone || got.Count != 1 {
		t.Errorf("off hand after swap = %+v, want the stone", got)
	}

	actor.Conn.Close()
	watcher.ExpectPlayerRemoved(entityID, "Actor")
}

func TestASecondLoginReplacesTheFirstConnection(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.OnlineMode = false

	srv, connect := servertest.Start(t, cfg)

	watcher := connect().Join("Watcher")

	first := connect().Join("Alpha")
	oldEntity := watcher.ExpectPlayerAdded("Alpha")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Alpha")

	first.MoveTo(42.5, 70, 12.5, 0, 0)
	first.Settle()

	first.NoBatchAcks = true

	second := connect()
	second.Login("Alpha")
	second.Configure()

	watcher.ExpectPlayerRemoved(oldEntity, "Alpha")
	watcher.ExpectAnnouncement("multiplayer.player.left", "Alpha")
	newEntity := watcher.ExpectPlayerAdded("Alpha")
	watcher.ExpectAnnouncement("multiplayer.player.joined", "Alpha")
	if newEntity == oldEntity {
		t.Errorf("replacement reused entity id %d, want a fresh body", oldEntity)
	}

	data := first.AwaitPlay(protocol.IDPlayDisconnect)
	var want protocol.Buffer
	want.PutText(protocol.Text{Translate: "multiplayer.disconnect.duplicate_login"})
	if !bytes.Equal(data, want.Bytes()) {
		t.Errorf("disconnect reason = % X, want % X", data, want.Bytes())
	}

	if got := second.SpawnedAt(); got.X != 42.5 || got.Y != 70 || got.Z != 12.5 {
		t.Errorf("rejoined at (%g, %g, %g), want (42.5, 70, 12.5)", got.X, got.Y, got.Z)
	}
	servertest.PollUntil(t, 5*time.Second, func() bool { return srv.PlayerCount() == 2 })
}
