package redstone

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func shriekerScene(t *testing.T, canSummon string) (*server.Server, *servertest.Client) {
	t.Helper()
	return shriekerSceneWithWarning(t, canSummon, 0)
}

func shriekerSceneWithWarning(t *testing.T, canSummon string, warning int32) (*server.Server, *servertest.Client) {
	t.Helper()
	cfg := servertest.BlockTestConfig()
	if warning != 0 {
		cfg.LevelName = t.TempDir()
		servertest.WritePlayerFile(t, servertest.PlayerFile(cfg.LevelName, "Actor"), nbt.Compound{
			"warden_spawn_tracker": nbt.Compound{
				"warning_level": nbt.Int(warning), "cooldown_ticks": nbt.Int(0), "ticks_since_last_warning": nbt.Int(0),
			},
		})
	}
	srv, c := servertest.Join(t, cfg, "Actor", servertest.OpsListing(t, "Actor"))
	srv.SetBlock(4, 64, 4, servertest.MustState(t, "minecraft:sculk_sensor", nil))
	srv.SetBlock(6, 64, 4, servertest.MustState(t, "minecraft:sculk_shrieker",
		map[string]string{"can_summon": canSummon}))
	servertest.HoldTicks(t, srv)
	return srv, c
}

func expectShrieker(t *testing.T, srv *server.Server, canSummon, shrieking string) {
	t.Helper()
	servertest.ExpectBlockNamed(t, srv, 6, 64, 4, "minecraft:sculk_shrieker",
		map[string]string{"shrieking": shrieking, "can_summon": canSummon})
}

func TestASensorsClickMakesAShriekerShriek(t *testing.T) {
	t.Parallel()
	srv, c := shriekerScene(t, "false")

	placeStoneAt(c, 2)
	servertest.RunTicks(t, srv, 2)
	expectShrieker(t, srv, "false", "false")
	_, counts, _ := servertest.CollectSoundsTicks(c, srv, 4)
	expectShrieker(t, srv, "false", "true")
	if counts[protocol.IDPlayWorldEvent] == 0 {
		t.Error("no world event told the shriek's particles")
	}
	servertest.RunTicks(t, srv, 86)
	expectShrieker(t, srv, "false", "true")
	servertest.RunTicks(t, srv, 2)
	expectShrieker(t, srv, "false", "false")
}

func TestAShriekWarnsAndDarkensWhenItCanSummon(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		canSummon string
		survival  bool
		sound     int
		darkness  int
	}{
		{"true", true, 1, 1},
		{"false", true, 0, 0},
	} {
		t.Run(fmt.Sprintf("can_summon=%s,survival=%v", tc.canSummon, tc.survival), func(t *testing.T) {
			t.Parallel()
			srv, c := shriekerScene(t, tc.canSummon)
			placeStoneAt(c, 2)
			servertest.RunTicks(t, srv, 5)
			expectShrieker(t, srv, tc.canSummon, "true")
			if tc.survival {
				c.SendChangeGameMode(protocol.GameModeSurvival)
				c.Settle()
			}
			heard, counts, _ := servertest.CollectSoundsTicks(c, srv, 90)
			if got := servertest.CountSounds(heard, "minecraft:entity.warden.nearby_close", protocol.SoundCategoryHostile); got != tc.sound {
				t.Errorf("heard the level 1 warning %d times, want %d", got, tc.sound)
			}
			if got := counts[protocol.IDPlayUpdateMobEffect]; got != tc.darkness {
				t.Errorf("darkness was told %d times, want %d", got, tc.darkness)
			}
		})
	}
}

func TestSteppingOnAShriekerSetsItOff(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	srv.SetBlock(0, 63, 4, servertest.MustState(t, "minecraft:sculk_shrieker", nil))
	servertest.HoldTicks(t, srv)
	c.MoveToGround(0.5, 63.5, 4.5, true)
	c.Settle()
	servertest.RunTicks(t, srv, 3)
	servertest.ExpectBlockNamed(t, srv, 0, 63, 4, "minecraft:sculk_shrieker",
		map[string]string{"shrieking": "true", "can_summon": "false"})
}

func TestAnActivatingSensorMakesAnAmethystBlockResonate(t *testing.T) {
	t.Parallel()
	srv, c := servertest.AttachActor(t)
	srv.SetBlock(4, 64, 4, servertest.MustState(t, "minecraft:sculk_sensor", nil))
	srv.SetBlock(5, 64, 4, servertest.MustState(t, "minecraft:amethyst_block", nil))
	srv.SetBlock(11, 64, 4, servertest.MustState(t, "minecraft:sculk_sensor", nil))
	servertest.HoldTicks(t, srv)

	placeStoneAt(c, 2)
	servertest.RunTicks(t, srv, 1)
	heard, _, _ := servertest.CollectSoundsTicks(c, srv, 2)
	if got := servertest.CountSounds(heard, "minecraft:block.amethyst_block.resonate", protocol.SoundCategoryBlock); got != 1 {
		t.Errorf("the amethyst chimed %d times, want 1", got)
	}
	expectSensor(t, srv, 11, 64, 4, "inactive", "0")
	servertest.RunTicks(t, srv, 5)
	expectSensor(t, srv, 11, 64, 4, "active", "4")
}
