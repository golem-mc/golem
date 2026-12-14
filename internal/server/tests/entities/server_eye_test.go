package entities

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

type fixedEyeTarget struct{ x, y, z int32 }

func (f fixedEyeTarget) NearestEyeTarget(_, _, _ int32, _ int) (int32, int32, int32, bool) {
	return f.x, f.y, f.z, true
}

type noEyeTarget struct{}

func (noEyeTarget) NearestEyeTarget(_, _, _ int32, _ int) (int32, int32, int32, bool) {
	return 0, 0, 0, false
}

func eyeFlight(t *testing.T, targets interface {
	NearestEyeTarget(x, y, z int32, radius int) (int32, int32, int32, bool)
}, mode string) (srv *server.Server, c *servertest.Client) {
	t.Helper()
	cfg := servertest.BowTestConfig()
	cfg.GameMode = mode
	srv, connect := servertest.Start(t, cfg)
	c = connect()
	c.Join("Thrower")
	srv.GiveSlot("Thrower", 36, protocol.ItemStack{ItemID: servertest.MustItem("minecraft:ender_eye"), Count: 3})
	srv.SetEyeTargets(targets)
	srv.StopTick()
	c.MoveTo(0.5, 64, 0.5, -90, 0)
	return srv, c
}

func TestAnEyeOfEnderFliesTowardTheStrongholdAndEnds(t *testing.T) {
	t.Parallel()
	srv, c := eyeFlight(t, fixedEyeTarget{40, 30, 0}, "survival")
	srv.GiveSlot("Thrower", 36, protocol.ItemStack{
		ItemID:     servertest.MustItem("minecraft:ender_eye"),
		Count:      3,
		CustomName: &protocol.Text{Text: "Wayfinder"},
	})
	servertest.UseHeld(c, -90, 0)
	eye := c.ExpectThrownSpawn(srv, protocol.EntityTypeEyeOfEnder)
	if d := eye.Y - (64 + 0.9); d < -0.01 || d > 0.01 {
		t.Errorf("the eye was born at y=%v, want half the player's height up", eye.Y)
	}
	held := srv.InventorySlot("Thrower", 36)
	if held.Count != 2 || held.CustomName == nil || held.CustomName.Text != "Wayfinder" {
		t.Errorf("held eyes after the throw = count %d name %v, want 2 named Wayfinder", held.Count, held.CustomName)
	}
	var eyeItem string
	for _, text := range srv.RunLine("data get entity @e[type=eye_of_ender,limit=1] Item") {
		if text.Translate == "commands.data.entity.query" && len(text.With) == 2 {
			eyeItem = text.With[1].Plain()
			break
		}
	}
	if !strings.Contains(eyeItem, "count: 1") || !strings.Contains(eyeItem, `"minecraft:custom_name": "Wayfinder"`) {
		t.Errorf("live eye Item = %q, want count 1 and custom name Wayfinder", eyeItem)
	}
	srv.TickEntities(81)

	launch, _ := registry.SoundEventID("minecraft:entity.ender_eye.launch")
	death, _ := registry.SoundEventID("minecraft:entity.ender_eye.death")
	var launches, deaths, removed, drops, shatters, swings int
	c.SettleAndCollect(func(id int32, data []byte) {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlaySoundEffect:
			switch r.ReadVarInt() - 1 {
			case launch:
				launches++
			case death:
				deaths++
			}
		case protocol.IDPlaySwingAnimation:
			if r.ReadVarInt() == c.PlayerEntityID && r.ReadVarInt() == protocol.HandMain {
				swings++
			}
		case protocol.IDPlayRemoveEntities:
			for range r.ReadVarInt() {
				if r.ReadVarInt() == eye.EntityID {
					removed++
				}
			}
		case protocol.IDPlaySpawnEntity:
			r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeItem {
				drops++
			}
		case protocol.IDPlayWorldEvent:
			if r.ReadI32() == 2003 {
				shatters++
			}
		}
	})
	if launches != 1 || deaths != 1 || removed != 1 {
		t.Errorf("launch sounds %d, death sounds %d, removals %d; want one each", launches, deaths, removed)
	}
	if swings != 1 {
		t.Errorf("thrower's arm swung %d times, want once", swings)
	}
	if drops+shatters != 1 {
		t.Errorf("the flight ended with %d item drops and %d shatters, want exactly one of them", drops, shatters)
	}
}

func TestAnEyeOfEnderWithNothingToLocateDoesNothing(t *testing.T) {
	t.Parallel()
	srv, c := eyeFlight(t, noEyeTarget{}, "survival")
	servertest.UseHeld(c, -90, 0)
	srv.TickEntities(2)
	c.SettleAndCollect(func(id int32, data []byte) {
		if id == protocol.IDPlaySpawnEntity {
			r := protocol.NewReader(data)
			r.ReadVarInt()
			r.ReadUUID()
			if typ := r.ReadVarInt(); typ == protocol.EntityTypeEyeOfEnder {
				t.Errorf("an eye flew with no target to locate")
			}
		}
		if id == protocol.IDPlayContainerSlot {
			t.Errorf("a container slot changed though nothing was thrown")
		}
	})
}

func TestAThrownSnowballSwingsForOthersOnly(t *testing.T) {
	t.Parallel()
	srv, watcher := servertest.Join(t, servertest.BowTestConfig(), "Watcher")
	c := servertest.DialServer(t, srv)
	id := c.JoinAs("Thrower")
	watcher.ExpectPlayerAdded("Thrower")
	c.Settle()
	servertest.HoldTicks(t, srv)
	srv.GiveSlot("Thrower", 36, protocol.ItemStack{ItemID: int32(registry.ItemSnowball), Count: 4})
	servertest.RunTicks(t, srv, 30)
	servertest.UseHeld(c, -90, 0)
	c.SettleKeeping()
	if got := srv.AttackTicks("Thrower"); got != 0 {
		t.Errorf("attack ticks after throw = %d, want 0", got)
	}
	r := protocol.NewReader(watcher.ExpectWithinTicks(srv, 20, protocol.IDPlaySwingAnimation))
	if got := r.ReadVarInt(); got != id {
		t.Errorf("swing entity = %d, want %d", got, id)
	}
	if got := r.ReadVarInt(); got != protocol.HandMain {
		t.Errorf("swing hand = %d", got)
	}
	c.ExpectNoneWithinTicks(srv, 5, servertest.PacketIs(protocol.IDPlaySwingAnimation))
}
