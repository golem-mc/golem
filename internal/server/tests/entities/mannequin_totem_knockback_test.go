package entities

import (
	"math"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
)

// mannequinPath is whether the first mannequin has a value at path.
func mannequinPath(t *testing.T, c *servertest.Client, srv *server.Server, path string) bool {
	t.Helper()
	c.ChatCommand("data get entity @e[type=mannequin,limit=1] " + path)
	found := false
	c.ReadTicks(srv, 3, func(id int32, data []byte) bool {
		if id != protocol.IDPlaySystemChat {
			return false
		}
		text, ok := protocol.ReadText(protocol.NewReader(data))
		if ok && text.Translate == "commands.data.entity.query" {
			found = true
			return true
		}
		return false
	})
	return found
}

// vanilla: LivingEntity.hurtServer, checkTotemDeathProtection
func TestATotemSavesAMannequin(t *testing.T) {
	t.Parallel()
	srv, c := joinMannequinOp(t, "TotemHolder")
	c.ChatCommand(`summon mannequin ~ ~ ~1 {immovable:1b,equipment:{mainhand:{id:"totem_of_undying"}}}`)
	awaitMannequin(t, c, srv)
	c.ChatCommand("damage @e[type=mannequin,limit=1] 100 generic")
	if health, ok := mannequinData(t, c, srv, "Health"); !ok || health != 1 {
		t.Fatalf("health = %v alive=%v, want 1", health, ok)
	}
	if mannequinPath(t, c, srv, "equipment.mainhand") {
		t.Error("the totem was not used up")
	}
	if !mannequinPath(t, c, srv, "active_effects[{id:\"minecraft:regeneration\"}]") {
		t.Error("no regeneration from the totem")
	}
}

// vanilla: LivingEntity.knockback
func TestAMannequinsKnockbackResistanceStopsAPunch(t *testing.T) {
	t.Parallel()
	for _, resist := range []bool{false, true} {
		t.Run(map[bool]string{false: "free", true: "resistant"}[resist], func(t *testing.T) {
			t.Parallel()
			punchWithResistance(t, resist)
		})
	}
}

func punchWithResistance(t *testing.T, resist bool) {
	{
		srv, c := joinMannequinOp(t, "Puncher")
		c.ChatCommand("summon minecraft:mannequin ~ ~ ~1")
		id := awaitMannequin(t, c, srv).id
		if resist {
			c.ChatCommand("attribute @e[type=mannequin,limit=1] minecraft:knockback_resistance base set 1")
		}
		servertest.AwaitFullSwing(t, srv, "Puncher")
		x0, _ := mannequinData(t, c, srv, "Pos[0]")
		z0, _ := mannequinData(t, c, srv, "Pos[2]")
		c.Attack(id)
		c.Settle()
		servertest.RunTicks(t, srv, 10)
		x1, _ := mannequinData(t, c, srv, "Pos[0]")
		z1, _ := mannequinData(t, c, srv, "Pos[2]")
		moved := math.Abs(x1-x0)+math.Abs(z1-z0) > 1e-6
		if moved == resist {
			t.Errorf("resistance=%v: moved=%v (%v,%v -> %v,%v)", resist, moved, x0, z0, x1, z1)
		}
	}
}
