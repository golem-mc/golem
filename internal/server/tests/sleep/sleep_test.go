package sleep

import (
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

const (
	testMidnight = 18000
	testNoon     = 1000
)

const sleepRaceRounds = 60

const bedRaceRounds = 60

const wakeRaceRounds = 40

const bedClickSpam = 10

const (
	sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ = 5, 64, 1
	sleepBedFootZ                               = sleepBedHeadZ - 1
)

func TestBedClickAtNightPutsTheBodyInTheBed(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.NoTimeSync)

	c.ExpectSleepStarted(srv, 6.5, 0.5, 0)

	if !srv.Sleeping("Actor") {
		t.Fatal("the click did not put the player to sleep")
	}
	if got := srv.PlayerPosition("Actor"); got.X != 5.5 || got.Y != 64.6875 || got.Z != 1.5 {
		t.Errorf("sleeping body stands at (%f,%f,%f), want (5.5,64.6875,1.5)", got.X, got.Y, got.Z)
	}
	servertest.ExpectBlockNamed(t, srv, sleepBedHeadX, sleepBedHeadY, sleepBedFootZ, "minecraft:red_bed", map[string]string{"occupied": "true", "part": "foot"})
	if spawn, _, ok := srv.SpawnPointOf("Actor"); !ok || spawn.X != sleepBedHeadX || spawn.Y != sleepBedHeadY || spawn.Z != sleepBedHeadZ {
		t.Errorf("the sleep left the spawn at (%v,%v,%v), want the head", spawn.X, spawn.Y, spawn.Z)
	}
}

func TestBedClickIsRefused(t *testing.T) {
	tests := []struct {
		name  string
		start func(t *testing.T) (*server.Server, *servertest.Client)
		set   func(t *testing.T, srv *server.Server)
		key   string
		fail  string
	}{
		{"by day", func(t *testing.T) (*server.Server, *servertest.Client) {
			return servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.NoTimeSync)
		}, func(t *testing.T, srv *server.Server) {
			servertest.StandSleepBed(t, srv)
			srv.SetPaused(true)
			srv.SetDayTime(testNoon)
		}, "block.minecraft.bed.no_sleep", "a day click put the player to sleep"},
		{"monster by the bed", func(t *testing.T) (*server.Server, *servertest.Client) {
			srv, c := servertest.Dial(t, servertest.SurvivalConfig(), servertest.NoTimeSync)
			srv.StopTick()
			c.Join("Actor")
			return srv, c
		}, func(t *testing.T, srv *server.Server) {
			servertest.StandSleepBed(t, srv)
			servertest.SetNight(t, srv)
			srv.SpawnMob("minecraft:zombie", 7.5, 64, 2.5)
		}, "block.minecraft.bed.not_safe", "a monster by the bed did not keep the sleeper up"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv, c := tt.start(t)
			tt.set(t, srv)
			c.MoveTo(6.5, 64, 0.5, 0, 0)
			c.Settle()
			c.UseBlock(sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ)

			c.ExpectSystemChat("block.minecraft.set_spawn", false)
			c.ExpectSystemChat(tt.key, true)
			if srv.Sleeping("Actor") {
				t.Error(tt.fail)
			}
			servertest.ExpectBlockNamed(t, srv, sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ, "minecraft:red_bed", map[string]string{"occupied": "false"})
		})
	}
}

func TestLeaveBedStandsTheSleeperUp(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.NoTimeSync)

	srv.StopTick()
	c.ExpectSleepStarted(srv, 6.5, 0.5, 0)

	c.LeaveBed()
	srv.StartTick()
	c.ExpectNextAnimation(c.PlayerEntityID, protocol.AnimationLeaveBed)
	c.ExpectSystemChat("sleep.players_sleeping", true,
		protocol.Text{Text: "0"}, protocol.Text{Text: "1"})
	sync := c.ExpectNextSyncPosition()
	if sync.X != 4.5 || sync.Y != 64 || sync.Z != 1.5 {
		t.Errorf("wake position = (%f,%f,%f), want (4.5,64,1.5)", sync.X, sync.Y, sync.Z)
	}
	if sync.Yaw != -90 {
		t.Errorf("wake yaw = %f, want -90", sync.Yaw)
	}
	c.ExpectNextBlockUpdate(sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ,
		"minecraft:red_bed", map[string]string{"occupied": "false"})
	m := c.ExpectNextSleepMetadata()
	if m.Pose != protocol.PoseStanding {
		t.Errorf("wake metadata pose = %d, want %d", m.Pose, protocol.PoseStanding)
	}
	if m.Sleeping {
		t.Error("wake metadata still names a bed")
	}
	if srv.Sleeping("Actor") {
		t.Error("the leave bed left the player asleep")
	}
	if got := srv.PlayerPosition("Actor"); got.X != 4.5 || got.Y != 64 || got.Z != 1.5 {
		t.Errorf("woke body stands at (%f,%f,%f), want (4.5,64,1.5)", got.X, got.Y, got.Z)
	}
}

func TestTheNightPassesWhenTheSleeperHasLainAHundredTicks(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.NoTimeSync)

	srv.StopTick()
	c.ExpectSleepStarted(srv, 6.5, 0.5, 0)
	srv.SetWeatherState(true, false, 1000, 1000, 0)
	for range 21 {
		srv.TickWeather()
	}

	for range sleepTicksToSkip + 1 {
		srv.TickSleeping()
	}
	_, dayTime := srv.Time()
	if dayTime != 24000 {
		t.Errorf("the night left the clock at %d, want 24000", dayTime)
	}
	if srv.Sleeping("Actor") {
		t.Error("the night passed and left the sleeper lying")
	}
	if srv.Raining() {
		t.Error("the night passed and left the rain falling")
	}
	if got := srv.PlayerPosition("Actor"); got.X != 4.5 || got.Y != 64 || got.Z != 1.5 {
		t.Errorf("woke body stands at (%f,%f,%f), want (4.5,64,1.5)", got.X, got.Y, got.Z)
	}

	srv.StartTick()
	id, _ := c.NextSleepPacket()
	if id != protocol.IDPlayUpdateTime {
		t.Fatalf("the skip's first packet is 0x%02X, want the update time", id)
	}
	c.ExpectNextAnimation(c.PlayerEntityID, protocol.AnimationLeaveBed)
	c.ExpectNextSyncPosition()
	c.ExpectNextBlockUpdate(sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ,
		"minecraft:red_bed", map[string]string{"occupied": "false"})
	if m := c.ExpectNextSleepMetadata(); m.Sleeping {
		t.Error("the night's passing left the metadata asleep")
	}
}

func TestTheSleepingPercentageRuleLetsOneSleeperPassTheNight(t *testing.T) {
	t.Parallel()
	for _, pct := range []int32{0, 50} {
		srv, connect := servertest.Start(t, servertest.BlockTestConfig(), servertest.NoTimeSync)
		srv.StopTick()
		a := connect().Join("Actor")
		connect().Join("Watcher")

		srv.SetGameRuleValue("players_sleeping_percentage", pct)
		servertest.StandSleepBed(t, srv)
		servertest.SetNight(t, srv)
		a.MoveTo(6.5, 64, 0.5, 0, 0)
		a.Settle()
		a.UseBlock(sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ)

		a.ExpectSystemChat("block.minecraft.set_spawn", false)
		a.ExpectSystemChat("sleep.skipping_night", true)
		a.ExpectNextBlockUpdate(sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ,
			"minecraft:red_bed", map[string]string{"occupied": "true"})
		a.ExpectNextBlockUpdate(sleepBedHeadX, sleepBedHeadY, sleepBedFootZ,
			"minecraft:red_bed", map[string]string{"occupied": "true", "part": "foot"})
		a.ExpectSleepMetadata()
		a.ExpectUseEchoes(sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ, protocol.FaceTop)

		for range sleepTicksToSkip + 1 {
			srv.TickSleeping()
		}
		if _, dayTime := srv.Time(); dayTime != 24000 {
			t.Fatalf("the rule at %d left the clock at %d after the night, want 24000", pct, dayTime)
		}
		if srv.Sleeping("Actor") {
			t.Fatalf("the rule at %d passed the night and left the sleeper lying", pct)
		}
	}
}

func TestBreakingTheBedStandsTheSleeperUp(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Actor", servertest.NoTimeSync)

	srv.StopTick()
	c.ExpectSleepStarted(srv, 6.5, 0.5, 0)

	if !srv.SetBlock(sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ, 0) {
		t.Fatal("could not break the bed")
	}
	srv.TickSleeping()

	if srv.Sleeping("Actor") {
		t.Fatal("a broken bed left the sleeper lying")
	}
	if got := srv.PlayerPosition("Actor"); got.X != 5.5 || got.Y != 64.6875 || got.Z != 1.5 {
		t.Errorf("the body left the bed it woke out of: stands at (%f,%f,%f)", got.X, got.Y, got.Z)
	}
	servertest.ExpectBlockNamed(t, srv, sleepBedHeadX, sleepBedHeadY, sleepBedFootZ, "minecraft:red_bed", nil)

	srv.StartTick()
	c.ExpectNextAnimation(c.PlayerEntityID, protocol.AnimationLeaveBed)
	c.ExpectSystemChat("sleep.players_sleeping", true,
		protocol.Text{Text: "0"}, protocol.Text{Text: "1"})
	c.ExpectNextSyncPosition()
	if m := c.ExpectNextSleepMetadata(); m.Sleeping {
		t.Error("the broken bed's wake left the metadata asleep")
	}
}

const sleepTicksToSkip = 100

func clickBedAtNight(t *testing.T, srv *server.Server, c *servertest.Client) {
	t.Helper()
	servertest.StandSleepBed(t, srv)
	servertest.SetNight(t, srv)
	c.MoveTo(6.5, 64, 0.5, 0, 0)
	c.Settle()
	c.UseBlock(sleepBedHeadX, sleepBedHeadY, sleepBedHeadZ)
	c.Settle()
	servertest.RunTicks(t, srv, 2)
}

func sleepMobConfig() *config.Config {
	cfg := servertest.SurvivalConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	return cfg
}
