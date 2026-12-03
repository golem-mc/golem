package entities

import (
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestMannequinBlockContacts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, block, summon, health string
		wither                      bool
	}{
		{"magma", "3 63 3 magma_block", "3.5 64 3.5", "16.0f", false},
		{"immovable on magma", "3 63 3 magma_block", "3.5 64 3.5 {immovable:1b,OnGround:1b}", "16.0f", false},
		{"frost walker", "3 63 3 magma_block", `3.5 64 3.5 {equipment:{feet:{id:"minecraft:diamond_boots",count:1,components:{"minecraft:enchantments":{"minecraft:frost_walker":1}}}}}`, "20.0f", false},
		{"cactus", "3 64 3 cactus", "3.5 64 3.5 {immovable:1b}", "16.0f", false},
		// The rose refreshes the duration to 40 every tick, so the hurt window sets the pace.
		{"wither rose", "3 64 3 wither_rose", "3.5 64 3.5 {immovable:1b}", "16.0f", true},
		{"grown berry bush", "3 64 3 sweet_berry_bush[age=3]", "3.2 64 3.5 {Motion:[0.1d,0d,0d]}", "19.0f", false},
		{"still in grown berry bush", "3 64 3 sweet_berry_bush[age=3]", "3.5 64 3.5 {immovable:1b}", "20.0f", false},
		{"young berry bush", "3 64 3 sweet_berry_bush[age=0]", "3.2 64 3.5 {Motion:[0.1d,0d,0d]}", "20.0f", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := joinMannequinOp(t, "Contact")
			srv.RunLine("difficulty normal")
			srv.RunLine("tick freeze")
			srv.RunLine("setblock 3 63 3 sand")
			srv.RunLine("setblock " + tc.block)
			srv.RunLine("summon mannequin " + tc.summon)
			srv.RunLine("tick step 40")
			servertest.RunTicks(t, srv, 40)
			if got := dataOfMannequin(t, c, srv, "Health"); got != tc.health {
				t.Errorf("health after 40 ticks = %s, want %s", got, tc.health)
			}
			if tc.wither {
				saved := dataOfMannequin(t, c, srv, "active_effects")
				tag, err := nbt.ParseSNBT("{active_effects:" + saved + "}")
				if err != nil {
					t.Fatal(err)
				}
				list, _ := nbt.Get[nbt.List](tag, "active_effects")
				effects := effect.Decode(list)
				if in, ok := effects.Get(registry.MobEffectWither); !ok || in.Amplifier != 0 || in.Duration != 40 {
					t.Errorf("active effects after 40 ticks = %s, want refreshed Wither I", saved)
				}
			}
		})
	}
}

func TestAMannequinFallsSafelyIntoCobweb(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "Cobweb")
	srv.RunLine("tick freeze")
	srv.RunLine("setblock 3 63 3 stone")
	srv.RunLine("setblock 4 64 3 cobweb")
	// The box catches the web's edge before the feet hit stone.
	srv.RunLine("summon mannequin 3.8 74 3.5")
	// The web lets the mannequin descend only a few thousandths of a block per tick.
	srv.RunLine("tick step 300")
	servertest.RunTicks(t, srv, 300)
	tag := mannequinTravelData(t, c, srv)
	if y := mannequinTravelPosition(t, tag)[1]; y != 64 || !nbt.BoolField(tag, "OnGround") {
		t.Errorf("after 300 ticks y = %v, on ground = %v, want landed at y = 64", y, nbt.BoolField(tag, "OnGround"))
	}
	if hp, _ := nbt.FloatField(tag, "Health"); hp != 20 {
		t.Errorf("health after falling into a cobweb = %v, want 20", hp)
	}
}

func TestMannequinBubbleColumnContact(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, base, drag, tag string
		direction             float64
	}{
		{"rise", "soul_sand", "false", "", 1},
		{"sink", "magma_block", "true", "", -1},
		{"immovable", "soul_sand", "false", " {immovable:1b}", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, c := joinMannequinOp(t, "Column")
			srv.RunLine("tick freeze")
			srv.RunLine("fill 2 64 2 4 76 4 glass hollow")
			srv.RunLine("setblock 3 64 3 " + tc.base)
			srv.RunLine("fill 3 65 3 3 75 3 bubble_column[drag=" + tc.drag + "]")
			srv.RunLine("summon mannequin 3.5 70 3.5" + tc.tag)
			srv.RunLine("tick step 8")
			servertest.RunTicks(t, srv, 8)
			pos := mannequinTravelPosition(t, mannequinTravelData(t, c, srv))
			if tc.tag != "" && pos[1] != 70 || tc.tag == "" && tc.direction*(pos[1]-70) < 0.5 {
				t.Errorf("height after 8 ticks in the column = %v", pos[1])
			}
			if vy, ok := mannequinData(t, c, srv, "Motion[1]"); !ok || tc.direction*vy < 0.1 {
				t.Errorf("vertical speed after 8 ticks in the column = %v, want direction %v", vy, tc.direction)
			}
		})
	}
}

func TestMannequinAtBubbleColumnSurfaceSplashes(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "Splash")
	srv.RunLine("tick freeze")
	srv.RunLine("setblock 3 63 3 soul_sand")
	srv.RunLine("setblock 3 64 3 bubble_column[drag=false]")
	srv.RunLine("summon mannequin 3.5 64 3.5 {immovable:1b}")
	srv.RunLine("tick step 1")
	var splash, bubble bool
	c.ReadTicks(srv, 1, func(id int32, data []byte) bool {
		if id == protocol.IDPlayLevelParticles {
			if p, ok := servertest.ParseLevelParticles(data); ok && p.Y == 65 {
				splash = splash || p.Type == protocol.ParticleSplash
				bubble = bubble || p.Type == protocol.ParticleBubble
			}
		}
		return splash && bubble
	})
	if !splash || !bubble {
		t.Errorf("column surface particles: splash=%v, bubble=%v, want both", splash, bubble)
	}
}
