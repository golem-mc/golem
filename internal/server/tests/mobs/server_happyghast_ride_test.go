package mobs

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// TestAHarnessedHappyGhastSeatsRidersAndFliesWhereTheFirstSteers: a plain
// click on a harnessed ghast seats the player with the goggles coming down,
// a second player takes the next seat, the first's Move Vehicle reports fly
// it, and stepping off sets the rider on top; the last one off lifts the
// goggles.
// vanilla: HappyGhast.mobInteract, addPassenger, removePassenger,
// getControllingPassenger, getDismountLocationForPassenger
func TestAHarnessedHappyGhastSeatsRidersAndFliesWhereTheFirstSteers(t *testing.T) {
	t.Parallel()
	srv, connect, c := wolfSceneWith(t, "Rider", servertest.MobTestConfig())
	id := srv.SpawnMob("minecraft:happy_ghast", 4.5, 64, 0.5)
	srv.SetMobNoAI(id)
	giveHand(t, srv, "Rider", "minecraft:blue_harness", 1)
	c.UseOn(id)
	watchWolf(t, c, srv, id, 2)
	if got := bodyItem(srv, id); got != "minecraft:blue_harness" {
		t.Fatalf("body = %q, want the blue harness", got)
	}

	c.UseOn(id)
	seen := watchWolf(t, c, srv, id, 2)
	if got := srv.MobPassengerIDs(id); !slices.Equal(got, []int32{c.PlayerEntityID}) {
		t.Fatalf("passengers = %v after the click, want the rider %d", got, c.PlayerEntityID)
	}
	if !seen.heard("minecraft:entity.happy_ghast.harness_goggles_down") {
		t.Errorf("no goggles-down sound in %v", seen.sounds)
	}

	other := connect().Join("Second")
	other.MoveToGround(2.5, 64, 0.5, true)
	other.Settle()
	other.UseOn(id)
	other.Settle()
	if got := srv.MobPassengerIDs(id); !slices.Equal(got, []int32{c.PlayerEntityID, other.PlayerEntityID}) {
		t.Fatalf("passengers = %v, want the rider then the second player", got)
	}

	c.Send(protocol.IDPlayMoveVehicleIn, func(b *protocol.Buffer) {
		b.PutF64(4.5)
		b.PutF64(68)
		b.PutF64(0.5)
		b.PutF32(0)
		b.PutF32(0)
		b.PutBool(false)
	})
	c.SettleAndCollect(func(pid int32, _ []byte) {
		if pid == protocol.IDPlayMoveVehicle {
			t.Error("the steered ghast's reported move was put back, want it accepted")
		}
	})
	if _, y, _, _ := srv.MobPos(id); y != 68 {
		t.Errorf("ghast at y=%v after the report, want 68", y)
	}
	srv.TickMobs(1)
	other.Settle()
	if pos := srv.PlayerPosition("Second"); pos.Y < 71 {
		t.Errorf("the second rider is at y=%v, want carried up onto the seat at 71.4", pos.Y)
	}

	other.SendSneak(true)
	other.Settle()
	if pos := srv.PlayerPosition("Second"); pos.Y != 72 {
		t.Errorf("the second rider stepped off to y=%v, want on top of the ghast at 72", pos.Y)
	}
	c.SendSneak(true)
	seen = watchWolf(t, c, srv, id, 2)
	if got := srv.MobPassengerIDs(id); len(got) != 0 {
		t.Errorf("passengers = %v after both stepped off", got)
	}
	if !seen.heard("minecraft:entity.happy_ghast.harness_goggles_up") {
		t.Errorf("no goggles-up sound in %v", seen.sounds)
	}
}

// vanilla: HappyGhast.addPassenger, HappyGhast.removePassenger
func TestHappyGhastGogglesFollowFixturePassengers(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.MobTestConfig(), "Observer")
	servertest.HoldTicks(t, srv)
	srv.RunLine(`summon happy_ghast 4.5 64 0.5 {NoAI:1b,Tags:["ghast"]}`)
	srv.RunLine(`item replace entity @e[tag=ghast,limit=1] armor.body with blue_harness`)
	srv.RunLine(`summon text_display 4.5 64 2.5 {Tags:["first"],text:"First rider"}`)
	srv.RunLine(`summon text_display 4.5 64 3.5 {Tags:["second"],text:"Second rider"}`)
	srv.RunLine(`summon armor_stand 4.5 64 4.5 {Tags:["stand"]}`)
	c.Settle()

	const down = registry.SoundEntityHappyGhastHarnessGogglesDown
	const up = registry.SoundEntityHappyGhastHarnessGogglesUp
	for _, step := range []struct {
		command string
		want    []registry.Sound
	}{
		{`ride @e[tag=first,limit=1] mount @e[tag=ghast,limit=1]`, []registry.Sound{down}},
		{`ride @e[tag=second,limit=1] mount @e[tag=ghast,limit=1]`, nil},
		{`ride @e[tag=first,limit=1] dismount`, nil},
		{`ride @e[tag=second,limit=1] dismount`, []registry.Sound{up}},
		{`ride @e[tag=first,limit=1] mount @e[tag=ghast,limit=1]`, []registry.Sound{down}},
		{`ride @e[tag=first,limit=1] dismount`, []registry.Sound{up}},
		{`ride @e[tag=stand,limit=1] mount @e[tag=ghast,limit=1]`, []registry.Sound{down}},
		{`ride Observer mount @e[tag=ghast,limit=1]`, nil},
		{`ride Observer dismount`, nil},
		{`ride @e[tag=stand,limit=1] dismount`, []registry.Sound{up}},
	} {
		if reply := srv.RunLine(step.command); len(reply) != 1 || reply[0].Translate != "commands.ride.mount.success" && reply[0].Translate != "commands.ride.dismount.success" {
			t.Fatalf("%s: unexpected feedback %v", step.command, reply)
		}
		var got []registry.Sound
		c.SettleAndCollect(func(id int32, data []byte) {
			if id != protocol.IDPlaySoundEffect {
				return
			}
			sound := servertest.DecodePlaySoundEffect(t, data)
			holder := registry.Sound(sound.RegistryID + 1)
			if holder != down && holder != up {
				return
			}
			got = append(got, holder)
			if sound.Category != protocol.SoundCategoryNeutral || sound.X != 36 || sound.Y != 512 || sound.Z != 4 ||
				sound.Volume != 1 || sound.Pitch != 1 || !sound.HasSeed {
				t.Errorf("%s: sound packet = %+v, want a neutral sound at the ghast with unit volume and pitch", step.command, sound)
			}
		})
		if !slices.Equal(got, step.want) {
			t.Errorf("%s: goggles sounds = %v, want %v", step.command, got, step.want)
		}
	}
}
