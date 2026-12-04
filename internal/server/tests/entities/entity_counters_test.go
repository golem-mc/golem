package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
)

const entityCounterTag = `{Fire:50s,TicksFrozen:30,PortalCooldown:40,NoGravity:1b,Tags:["counter_test"]}`

type entityCounterValues struct {
	fire, cooldown, frozen string
}

var entityCountersAtSummon = entityCounterValues{"50s", "40", "30"}

var entityCounterCases = []struct {
	kind      string
	afterTick entityCounterValues
}{
	{"area_effect_cloud", entityCounterValues{"0s", "39", "30"}},
	{"painting", entityCounterValues{"50s", "40", "30"}},
	{"item_frame", entityCounterValues{"50s", "40", "30"}},
	{"glow_item_frame", entityCounterValues{"50s", "40", "30"}},
	{"leash_knot", entityCounterValues{"50s", "40", "30"}},
	{"end_crystal", entityCounterValues{"0s", "39", "30"}},
	{"eye_of_ender", entityCounterValues{"49s", "39", "30"}},
	{"evoker_fangs", entityCounterValues{"49s", "39", "30"}},
	{"llama_spit", entityCounterValues{"49s", "39", "30"}},
	{"snowball", entityCounterValues{cooldown: "39"}},
	{"egg", entityCounterValues{cooldown: "39"}},
	{"ender_pearl", entityCounterValues{cooldown: "39"}},
	{"experience_bottle", entityCounterValues{cooldown: "39"}},
	{"splash_potion", entityCounterValues{cooldown: "39"}},
	{"lingering_potion", entityCounterValues{cooldown: "39"}},
	{"wind_charge", entityCounterValues{cooldown: "39"}},
	{"breeze_wind_charge", entityCounterValues{cooldown: "39"}},
	{"shulker_bullet", entityCounterValues{cooldown: "39"}},
	{"fireball", entityCounterValues{cooldown: "39"}},
	{"small_fireball", entityCounterValues{cooldown: "39"}},
	{"dragon_fireball", entityCounterValues{cooldown: "39"}},
	{"wither_skull", entityCounterValues{cooldown: "39"}},
}

func summonEntityWithCounters(t *testing.T, srv *server.Server, kind string) string {
	t.Helper()
	out := srv.RunRconLine("summon " + kind + " 5.5 68 5.5 " + entityCounterTag)
	if len(out) != 1 || out[0].Translate != "commands.summon.success" {
		t.Fatalf("summon %s: %v", kind, out)
	}
	return "@e[type=minecraft:" + kind + ",tag=counter_test,limit=1]"
}

func checkEntityCounters(t *testing.T, srv *server.Server, selector, stage string, want entityCounterValues) {
	t.Helper()
	for _, field := range []struct{ name, want string }{
		{"Fire", want.fire}, {"PortalCooldown", want.cooldown}, {"TicksFrozen", want.frozen},
	} {
		if field.want == "" {
			continue
		}
		out := srv.RunRconLine("data get entity " + selector + " " + field.name)
		if len(out) != 1 {
			t.Errorf("%s, %s: got %d replies, want one with %s", stage, field.name, len(out), field.want)
		} else if out[0].Translate != "commands.data.entity.query" || len(out[0].With) != 2 {
			t.Errorf("%s, %s: %s, want %s", stage, field.name, out[0].Plain(), field.want)
		} else if got := out[0].With[1].Plain(); got != field.want {
			t.Errorf("%s, %s = %s, want %s", stage, field.name, got, field.want)
		}
	}
}

// vanilla: Entity.load, Entity.saveWithoutId, Entity.baseTick, BlockAttachedEntity.tick
func TestNonLivingEntityCountersOnSummonAndTick(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.BroadcastRconToOps = false
	srv, _ := servertest.Join(t, cfg, "Watcher")
	servertest.HoldTicks(t, srv)
	srv.RunRconLine("tick freeze")

	for _, tc := range entityCounterCases {
		t.Run(tc.kind, func(t *testing.T) {
			selector := summonEntityWithCounters(t, srv, tc.kind)
			t.Cleanup(func() { srv.RunRconLine("kill " + selector) })
			checkEntityCounters(t, srv, selector, "before stepping", entityCountersAtSummon)
			srv.RunRconLine("tick step 1")
			servertest.RunTicks(t, srv, 1)
			checkEntityCounters(t, srv, selector, "after stepping", tc.afterTick)
		})
	}
}

func TestCloudCountersSurviveDimensionChange(t *testing.T) {
	t.Parallel()
	cfg := servertest.CrossingTestConfig(t)
	cfg.BroadcastRconToOps = false
	srv, _ := servertest.Join(t, cfg, "Watcher")
	servertest.HoldTicks(t, srv)
	t.Cleanup(srv.HoldChunkInDimension(world.NetherName, 8, 8))

	selector := summonEntityWithCounters(t, srv, "area_effect_cloud")
	out := srv.RunRconLine("execute in minecraft:the_nether run tp " + selector + " 8.5 70 8.5")
	if len(out) != 1 || out[0].Translate != "commands.teleport.success.location.single" {
		t.Fatalf("teleport cloud: %v", out)
	}
	clouds := srv.ServerOnlyBodiesInDimension("cloud", world.NetherName)
	if len(clouds) != 1 {
		t.Fatalf("got %d clouds in the Nether, want 1", len(clouds))
	}
	checkEntityCounters(t, srv, clouds[0].UUID.String(), "after changing dimension", entityCountersAtSummon)
}

// vanilla: Entity.saveAsPassenger, EntityTypes.LEASH_KNOT
func TestNonLivingEntityCountersSurviveRestart(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	cfg.BroadcastRconToOps = false
	srv, c := servertest.Join(t, cfg, "Watcher")
	servertest.HoldTicks(t, srv)
	selectors := make(map[string]string)
	for _, tc := range entityCounterCases {
		selectors[tc.kind] = summonEntityWithCounters(t, srv, tc.kind)
	}
	srv.RunRconLine("save-all flush")
	c.Disconnect()
	srv.Shutdown()

	restarted := *cfg
	again, connect := servertest.Start(t, &restarted)
	servertest.FreezeUntilHeld(t, again)
	connect().Join("Watcher")
	servertest.HoldTicks(t, again)
	// Summoning in the saved chunk wakes its entity file before a game tick.
	again.RunRconLine("summon marker 5.5 72 5.5")
	for _, tc := range entityCounterCases {
		t.Run(tc.kind, func(t *testing.T) {
			selector := selectors[tc.kind]
			if tc.kind == "leash_knot" {
				if out := again.RunRconLine("execute if entity " + selector); len(out) != 1 || !namesTranslation(out[0], "commands.execute.conditional.fail") {
					t.Fatalf("expected the leash knot to be absent on restart, got %v", out)
				}
				return
			}
			checkEntityCounters(t, again, selector, "after restart", entityCountersAtSummon)
		})
	}
}
