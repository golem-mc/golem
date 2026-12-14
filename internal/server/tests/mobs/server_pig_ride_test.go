package mobs

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
	"testing"
)

const pigSaddleTag = `{NoAI:1b,equipment:{saddle:{id:"minecraft:saddle",count:1}}}`

func pigTypeID(t *testing.T) int32 {
	t.Helper()
	id, ok := registry.EntityTypeID("minecraft:pig")
	if !ok {
		t.Fatal("no pig entity type")
	}
	return id
}

func pigSteer(t *testing.T, held string) (*servertest.Client, *server.Server, int32) {
	t.Helper()
	srv, c := striderWorld(t)
	if held != "" {
		srv.GiveSlot("Rider", player.HotbarSlot, servertest.ItemStack(t, held, 1))
		c.Settle()
	}
	c.ChatCommand("summon minecraft:pig 5.5 64 5.5 " + pigSaddleTag)
	spawn := c.ExpectMobSpawn(pigTypeID(t))
	c.UseOn(spawn.EntityID)
	c.Settle()
	return c, srv, spawn.EntityID
}

func TestASaddledMountFollowsARiderWithAStick(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		held  string
		steer func(t *testing.T, held string) (*servertest.Client, *server.Server, int32)
	}{
		{"pig with a carrot stick", "minecraft:carrot_on_a_stick", pigSteer},
		{"strider with a fungus stick", "minecraft:warped_fungus_on_a_stick", striderSteer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, srv, id := tt.steer(t, tt.held)
			if got := srv.MobVehicleID(id); got != 0 {
				t.Fatalf("mount has vehicle %d", got)
			}
			if ids := srv.MobPassengerIDs(id); len(ids) != 1 {
				t.Fatalf("passengers %v, want the rider alone", ids)
			}
			for _, step := range []struct {
				x, z float64
				yaw  float32
			}{
				{7.5, 5.5, -90}, {7.5, 7.5, 0}, {5.5, 7.5, 90}, {5.5, 5.5, -180},
			} {
				moveVehicle(c, step.x, 64, step.z, step.yaw)
				m, ok := mobWithID(srv, id)
				if !ok || m.X != step.x || m.Z != step.z || m.Yaw != step.yaw || m.HeadYaw != step.yaw {
					t.Fatalf("rider report %+v: mount %+v", step, m)
				}
			}
		})
	}
}

func TestAPigIgnoresARiderWithoutACarrotStick(t *testing.T) {
	t.Parallel()
	c, srv, id := pigSteer(t, "")
	if ids := srv.MobPassengerIDs(id); len(ids) != 1 {
		t.Fatalf("passengers %v, want the rider alone", ids)
	}
	moveVehicle(c, 7.5, 64, 5.5, -90)
	if x, _, _, _ := srv.MobPos(id); x != 5.5 {
		t.Errorf("pig at x=%v, want it unmoved at 5.5 without the stick", x)
	}
}

func TestSaddlingFitsAndSpendsTheSaddle(t *testing.T) {
	t.Parallel()
	mobs := []struct {
		name   string
		kind   string
		typeID func(t *testing.T) int32
		sound  string
	}{
		{"strider", "minecraft:strider", striderTypeID, ""},
		{"pig", "minecraft:pig", pigTypeID, "minecraft:entity.pig.saddle"},
	}
	modes := []struct {
		name      string
		mode      int32
		wantCount int32
	}{
		{"survival", protocol.GameModeSurvival, 0},
		{"creative", protocol.GameModeCreative, 1},
	}
	for _, tt := range mobs {
		for _, mm := range modes {
			t.Run(tt.name+"/"+mm.name, func(t *testing.T) {
				t.Parallel()
				srv, c := striderWorld(t)
				srv.SetPlayerGameMode("Rider", mm.mode)
				saddle, _ := registry.ItemID("minecraft:saddle")
				srv.GiveSlot("Rider", player.HotbarSlot, protocol.ItemStack{ItemID: saddle, Count: 1})
				c.Settle()
				id := srv.SpawnMob(tt.kind, 5.5, 64, 5.5)
				srv.TickMobs(1)
				spawn := c.ExpectMobSpawn(tt.typeID(t))
				if spawn.EntityID != id {
					t.Fatalf("spawned %d, want %d", spawn.EntityID, id)
				}
				c.UseOn(id)
				told, sounded := false, false
				record := func(packet int32, data []byte) {
					if packet == protocol.IDPlaySoundEffect && tt.sound != "" {
						var sound servertest.SoundSee
						sound.ReadSoundSee(t, data)
						sounded = sounded || sound.Sound == servertest.ConduitSoundID(t, tt.sound)
					}
					if packet != protocol.IDPlayEntityEquipment {
						return
					}
					r := protocol.NewReader(data)
					if r.ReadVarInt() != id {
						return
					}
					for {
						slot := r.ReadU8()
						stack, ok := r.ReadSlot()
						if slot&0x7F == 7 && ok && stack.ItemID == saddle && stack.Count == 1 {
							told = true
						}
						if slot&0x80 == 0 {
							return
						}
					}
				}
				c.SettleAndCollect(record)
				srv.TickMobs(1)
				c.SettleAndCollect(record)
				if tt.sound != "" && !sounded {
					t.Error("no saddle sound")
				}
				if !told {
					t.Error("the saddle was not told in equipment slot 7")
				}
				if got := srv.InventorySlot("Rider", player.HotbarSlot).Count; got != mm.wantCount {
					t.Errorf("%d saddles left in hand, want %d", got, mm.wantCount)
				}
			})
		}
	}
}

func TestAFoodOnAStickBoostsTheMountOnceAtATime(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		held    string
		steer   func(t *testing.T, held string) (*servertest.Client, *server.Server, int32)
		wear    int32
		counted bool
	}{
		{"carrot stick on a pig", "minecraft:carrot_on_a_stick", pigSteer, 7, true},
		{"fungus stick on a strider", "minecraft:warped_fungus_on_a_stick", striderSteer, 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, srv, id := tt.steer(t, tt.held)
			var boost int32
			record := striderBoostTime(c, id, &boost)
			c.UseItemRightClicks(protocol.HandMain)
			c.Settle()
			srv.TickMobs(1)
			c.SettleAndCollect(record)
			if boost < 140 || boost > 980 {
				t.Fatalf("boost length %d, want 140 to 980", boost)
			}
			if got := srv.InventorySlot("Rider", player.HotbarSlot).Damage; got != tt.wear {
				t.Fatalf("stick wear %d after one use, want %d", got, tt.wear)
			}
			if tt.counted {
				if got := srv.StatValue("Rider", registry.StatUsed, tt.held); got != 0 {
					t.Errorf("boosting use counted %d, want 0", got)
				}
			}
			c.UseItemRightClicks(protocol.HandMain)
			c.Settle()
			if got := srv.InventorySlot("Rider", player.HotbarSlot).Damage; got != tt.wear {
				t.Errorf("stick wear %d after a use during the boost, want %d", got, tt.wear)
			}
			if tt.counted {
				if got := srv.StatValue("Rider", registry.StatUsed, tt.held); got != 1 {
					t.Errorf("failed boost counted %d, want 1", got)
				}
			}
		})
	}
}

func TestAPigMountsUnlessThePlayerSneaks(t *testing.T) {
	t.Parallel()
	srv, c := striderWorld(t)
	c.ChatCommand("summon minecraft:pig 5.5 64 5.5 " + pigSaddleTag)
	id := c.ExpectMobSpawn(pigTypeID(t)).EntityID
	c.SendSneak(true)
	c.Settle()
	c.Send(protocol.IDPlayInteractIn, func(b *protocol.Buffer) {
		b.PutVarInt(id)
		b.PutVarInt(protocol.HandMain)
		b.PutLpVec3(0.1, 0.9, 0.2)
		b.PutBool(true)
	})
	c.Settle()
	if ids := srv.MobPassengerIDs(id); len(ids) != 0 {
		t.Fatalf("sneaking mounted: %v", ids)
	}
	c.SendSneak(false)
	c.Settle()
	c.UseOn(id)
	passengers := c.ExpectPlay(protocol.IDPlaySetPassengers)
	r := protocol.NewReader(passengers)
	if got, count := r.ReadVarInt(), r.ReadVarInt(); got != id || count != 1 {
		t.Fatalf("passenger packet: id %d count %d", got, count)
	}
	c.Settle()
	if ids := srv.MobPassengerIDs(id); len(ids) != 1 {
		t.Fatalf("passengers = %v", ids)
	}
}
