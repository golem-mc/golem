package combat

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/server/servertest"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
)

type sweepFixture struct {
	srv      *server.Server
	connect  func() *servertest.Client
	fencer   *servertest.Client
	watcher  *servertest.Client
	fencerID int32
	whoID    int32
}

func newSweepFixture(t *testing.T) sweepFixture {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.CombatTestConfig(), servertest.OpsListing(t, "Fencer"))
	f := sweepFixture{srv: srv, connect: connect}
	f.watcher = connect()
	f.watcher.Login("Watcher")
	f.watcher.Configure()
	f.whoID = f.watcher.EnterWorldAs("Watcher")
	f.fencer = connect()
	f.fencer.Login("Fencer")
	f.fencer.Configure()
	f.fencerID = f.fencer.EnterWorldAs("Fencer")
	f.fencer.MoveToGround(2.5, 64, 5.5, true)
	f.fencer.MoveToGround(2.5, 64, 5.5, true)
	f.fencer.Settle()
	f.watcher.Settle()
	return f
}

func (f sweepFixture) ironSword(t *testing.T) {
	t.Helper()
	f.srv.GiveSlot("Fencer", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItemID(t, "minecraft:iron_sword"), Count: 1,
	})
	servertest.AwaitFullSwing(t, f.srv, "Fencer")
}

func wantShove(t *testing.T, shove []float64, want [3]float64, what string) {
	t.Helper()
	if shove == nil {
		t.Fatalf("%s was shoved nowhere", what)
	}
	for axis, got := range shove {
		if math.Abs(got-want[axis]) > 0.01 {
			t.Errorf("%s's shove was (%v, %v, %v), want (%v, %v, %v)",
				what, shove[0], shove[1], shove[2], want[0], want[1], want[2])
		}
	}
}

func TestASweepHurtsTheBodiesBesideItsVictim(t *testing.T) {
	t.Parallel()
	f := newSweepFixture(t)
	f.watcher.MoveToGround(40.5, 64, 40.5, true)
	f.watcher.Settle()
	f.ironSword(t)

	f.srv.StopTick()
	stricken := f.srv.SpawnMob("minecraft:cow", 4.5, 64, 5.5)
	beside := f.srv.SpawnMob("minecraft:cow", 5.45, 64, 5.5)
	behind := f.srv.SpawnMob("minecraft:cow", 4.5, 64, 6.45)
	far := f.srv.SpawnMob("minecraft:cow", 9.5, 64, 5.5)
	f.fencer.Settle()
	f.watcher.Settle()

	f.fencer.Attack(stricken)
	f.fencer.Settle()
	heard := f.watcher.HearBodies()
	for _, id := range []int32{stricken, beside, behind} {
		if got := heard.DamageEvents[id]; got != f.fencerID+1 {
			t.Errorf("the blow on %d named %d as the cause, want the fencer's %d", id, got, f.fencerID+1)
		}
		if !heard.HurtEvents[id] {
			t.Errorf("body %d took no hurt status", id)
		}
	}
	if got := heard.Healths[stricken]; math.Abs(float64(got)-4) > 0.01 {
		t.Errorf("the stricken cow was left at %v, want the blade's whole six off a ten", got)
	}
	for _, id := range []int32{beside, behind} {
		if got := heard.Healths[id]; math.Abs(float64(got)-9) > 0.01 {
			t.Errorf("a swept cow was left at %v, want the sweep's plain one off a ten", got)
		}
	}
	wantShove(t, heard.Motions[beside], [3]float64{0.2, 0.4, 0.4}, "the cow beside")
	if _, ok := heard.Motions[behind]; !ok {
		t.Error("the cow behind the stricken one was shoved nowhere")
	}
	for name, seen := range map[string]bool{
		"a damage event": heard.DamageEvents[far] != 0,
		"a hurt status":  heard.HurtEvents[far],
		"a shove":        heard.Motions[far] != nil,
		"a health":       heard.Healths[far] != 0,
	} {
		if seen {
			t.Errorf("the far cow out of the sweep's reach was sent %s", name)
		}
	}
}

func TestASweepHurtsTheBystanderBesideItsVictim(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name             string
		fencerX          float64
		edge             bool
		stricken, beside float64
		wantStricken     float32
		wantBeside       float32
		checkHurtEvent   bool
	}{
		{"in the next chunk", 13.5, false, 15.5, 16.45, 0, 9, true},
		{"with Sweeping Edge", 2.5, true, 4.5, 5.45, 4, 4.5, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newSweepFixture(t)
			f.watcher.MoveToGround(40.5, 64, 40.5, true)
			f.watcher.Settle()
			f.fencer.MoveToGround(tt.fencerX, 64, 5.5, true)
			f.fencer.MoveToGround(tt.fencerX, 64, 5.5, true)
			sword := servertest.ItemStack(t, "minecraft:iron_sword", 1)
			if tt.edge {
				sword = servertest.EnchantedStack(t, "minecraft:iron_sword", "minecraft:sweeping_edge", 3)
			}
			f.srv.GiveSlot("Fencer", player.HotbarSlot, sword)
			servertest.AwaitFullSwing(t, f.srv, "Fencer")

			f.srv.StopTick()
			stricken := f.srv.SpawnMob("minecraft:cow", tt.stricken, 64, 5.5)
			beside := f.srv.SpawnMob("minecraft:cow", tt.beside, 64, 5.5)
			f.fencer.Settle()
			f.watcher.Settle()

			f.fencer.Attack(stricken)
			f.fencer.Settle()
			heard := f.watcher.HearBodies()
			if tt.checkHurtEvent && !heard.HurtEvents[beside] {
				t.Error("the bystander took no hurt from the sweep")
			}
			if got := heard.Healths[stricken]; tt.wantStricken != 0 && math.Abs(float64(got-tt.wantStricken)) > 0.01 {
				t.Errorf("the stricken cow was left at %v, want %v", got, tt.wantStricken)
			}
			if got := heard.Healths[beside]; math.Abs(float64(got-tt.wantBeside)) > 0.01 {
				t.Errorf("the swept cow was left at %v, want %v", got, tt.wantBeside)
			}
		})
	}
}

func TestASweepHurtsAPlayerBesideItsVictim(t *testing.T) {
	t.Parallel()
	f := newSweepFixture(t)
	f.watcher.MoveToGround(5.45, 64, 5.5, true)
	f.watcher.Settle()
	f.ironSword(t)

	f.srv.StopTick()
	stricken := f.srv.SpawnMob("minecraft:cow", 4.5, 64, 5.5)
	f.fencer.Settle()
	f.watcher.Settle()

	f.fencer.Attack(stricken)
	f.fencer.Settle()
	var health float32
	var shove []float64
	f.watcher.SettleAndCollect(func(id int32, data []byte) {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlaySetHealth:
			health = r.ReadF32()
		case protocol.IDPlaySetEntityMotion:
			if body := r.ReadVarInt(); body == f.whoID {
				x, y, z := r.ReadLpVec3()
				shove = []float64{x, y, z}
			}
		}
	})
	if math.Abs(float64(health)-19) > 0.01 {
		t.Errorf("the swept player was left at %v of twenty, want the sweep's plain one off it", health)
	}
	wantShove(t, shove, [3]float64{0.2, 0.4, 0.4}, "the swept player")
}

func TestASweepSkipsACreativeBystander(t *testing.T) {
	t.Parallel()
	f := newSweepFixture(t)
	f.watcher.MoveToGround(5.45, 64, 5.5, true)
	f.watcher.Settle()
	f.ironSword(t)
	f.fencer.ChatCommand("gamemode creative Watcher")
	servertest.UntilTicks(t, f.srv, 1200, "condition", func() bool {
		return f.srv.PlayerGameMode("Watcher") == protocol.GameModeCreative
	})
	f.fencer.Settle()
	f.watcher.Settle()

	f.srv.StopTick()
	stricken := f.srv.SpawnMob("minecraft:cow", 4.5, 64, 5.5)
	behind := f.srv.SpawnMob("minecraft:cow", 4.5, 64, 6.45)
	f.fencer.Settle()
	f.watcher.Settle()

	f.fencer.Attack(stricken)
	f.fencer.Settle()
	heard := f.watcher.HearBodies()
	if got := heard.Healths[stricken]; math.Abs(float64(got)-4) > 0.01 {
		t.Errorf("the stricken cow was left at %v, want the blade's whole six off a ten", got)
	}
	if got := heard.Healths[behind]; math.Abs(float64(got)-9) > 0.01 {
		t.Errorf("the survival cow swept behind the stricken one was left at %v, want the sweep's plain one off a ten", got)
	}
	if got := f.srv.PlayerHealth("Watcher"); math.Abs(got-20) > 0.01 {
		t.Errorf("the creative bystander was left at %v of twenty, want no hurt at all", got)
	}
	if got := heard.DamageEvents[f.whoID]; got != 0 {
		t.Errorf("the creative bystander took a damage event naming %d", got)
	}
	if heard.Motions[f.whoID] != nil {
		t.Errorf("the creative bystander was shoved %v", heard.Motions[f.whoID])
	}
}

func TestASweepShakesTheArmorStandsBesideItsVictim(t *testing.T) {
	t.Parallel()
	f := newSweepFixture(t)
	f.watcher.MoveToGround(40.5, 64, 40.5, true)
	f.watcher.Settle()
	f.ironSword(t)

	f.srv.StopTick()
	f.fencer.ChatCommand(`summon armor_stand 4.5 64 6.45 {equipment:{feet:{id:"netherite_boots"},legs:{id:"netherite_leggings"},chest:{id:"netherite_chestplate"},head:{id:"netherite_helmet"}}}`)
	behind := f.fencer.ExpectArmorStandSpawn().EntityID
	stricken := f.srv.SpawnMob("minecraft:cow", 4.5, 64, 5.5)
	beside := f.srv.SpawnArmorStand(5.45, 64, 5.5)
	far := f.srv.SpawnArmorStand(9.5, 64, 5.5)
	f.fencer.Settle()
	f.watcher.Settle()

	f.fencer.Attack(stricken)
	f.fencer.Settle()
	shaken := map[int32]bool{}
	f.watcher.SettleAndCollect(func(id int32, data []byte) {
		if id != protocol.IDPlayEntityEvent {
			return
		}
		r := protocol.NewReader(data)
		if body, status := r.ReadI32(), r.ReadU8(); status == protocol.EntityStatusArmorStandShake {
			shaken[body] = true
		}
	})
	for name, id := range map[string]int32{"beside": beside, "behind": behind} {
		if !shaken[id] {
			t.Errorf("the stand %s the stricken cow was not shaken by the sweep", name)
		}
	}
	if shaken[far] {
		t.Error("the stand out of the sweep's reach was shaken")
	}
	vx, _, vz, ok := f.srv.ArmorStandVelocity(beside)
	bare := math.Hypot(vx, vz)
	if !ok || bare == 0 {
		t.Fatalf("bare stand shove = %v, present = %t", bare, ok)
	}
	vx, _, vz, ok = f.srv.ArmorStandVelocity(behind)
	if armored := math.Hypot(vx, vz); !ok || math.Abs(armored-0.6*bare) > 1e-6 {
		t.Errorf("netherite stand shove = %v, present = %t, want %v", armored, ok, 0.6*bare)
	}
}

func TestASweepHurtsTheMannequinBesideItsVictim(t *testing.T) {
	t.Parallel()
	f := newSweepFixture(t)
	f.ironSword(t)

	f.srv.StopTick()
	stricken := f.srv.SpawnMob("minecraft:cow", 4.5, 64, 5.5)
	beside := f.srv.SpawnMannequinForTest(5.45, 64, 5.5)
	far := f.srv.SpawnMannequinForTest(9.5, 64, 5.5)
	f.fencer.Settle()

	f.fencer.Attack(stricken)
	f.fencer.Settle()
	if got := f.srv.MannequinHealthForTest(beside); got >= 20 {
		t.Errorf("the mannequin beside the stricken cow was left at %v, want the sweep's damage off", got)
	}
	if got := f.srv.MannequinHealthForTest(far); got != 20 {
		t.Errorf("the mannequin out of the sweep's reach was left at %v, want 20", got)
	}
}
