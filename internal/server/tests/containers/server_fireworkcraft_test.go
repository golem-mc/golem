package containers

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
)

func craftInGrid(w *servertest.WindowedClient, want protocol.ItemStack, stacks ...protocol.ItemStack) {
	w.T.Helper()
	for i, stack := range stacks {
		w.SetCreativeSlot(36, stack)
		w.Click(36, 0, protocol.ClickModePickup)
		w.ExpectClickResult(map[int16]protocol.ItemStack{36: {}}, stack)
		w.Click(int16(1+i), 0, protocol.ClickModePickup)
		corrected := map[int16]protocol.ItemStack{}
		if i == len(stacks)-1 {
			corrected[0] = want
		}
		w.ExpectClickResult(corrected, protocol.ItemStack{})
	}
}

func withComponent(t *testing.T, name string, count int32, component int32, data []byte) protocol.ItemStack {
	t.Helper()
	s := servertest.ItemStack(t, name, count)
	s.Raw = []protocol.RawComponent{{Type: component, Data: data}}
	return s
}

func explosionBytes(shape int32, colours, fade []int32, trail, twinkle bool) []byte {
	var b protocol.Buffer
	b.PutVarInt(shape)
	for _, list := range [][]int32{colours, fade} {
		b.PutVarInt(int32(len(list)))
		for _, c := range list {
			b.PutI32(c)
		}
	}
	b.PutBool(trail)
	b.PutBool(twinkle)
	return b.Bytes()
}

func TestFireworkStarCraftsFromGunpowderAndDyes(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	want := withComponent(t, "minecraft:firework_star", 1, protocol.DataComponentFireworkExplosion,
		explosionBytes(1, []int32{0xB3312C}, nil, true, false))
	craftInGrid(w, want,
		servertest.ItemStack(t, "minecraft:gunpowder", 1), servertest.ItemStack(t, "minecraft:red_dye", 1),
		servertest.ItemStack(t, "minecraft:fire_charge", 1), servertest.ItemStack(t, "minecraft:diamond", 1))
}

func TestFireworkRocketCraftsWithFlightAndExplosions(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	star := withComponent(t, "minecraft:firework_star", 1, protocol.DataComponentFireworkExplosion,
		explosionBytes(4, []int32{0xB3312C}, nil, false, false))
	var b protocol.Buffer
	b.PutVarInt(2) // flight: the gunpowder count
	b.PutVarInt(1)
	b.PutRaw(explosionBytes(4, []int32{0xB3312C}, nil, false, false))
	want := withComponent(t, "minecraft:firework_rocket", 3, protocol.DataComponentFireworks, b.Bytes())
	craftInGrid(w, want, servertest.ItemStack(t, "minecraft:paper", 1),
		servertest.ItemStack(t, "minecraft:gunpowder", 1), servertest.ItemStack(t, "minecraft:gunpowder", 1), star)
}

func TestSuspiciousStewCraftsInThePlayerGrid(t *testing.T) {
	t.Parallel()
	_, w := servertest.OpenWindowed(t, servertest.BlockTestConfig())
	var effects protocol.Buffer
	effects.PutVarInt(1)
	effects.PutVarInt(registry.MustMobEffect("minecraft:night_vision"))
	effects.PutVarInt(100)
	want := withComponent(t, "minecraft:suspicious_stew", 1, protocol.DataComponentSuspiciousStew, effects.Bytes())
	craftInGrid(w, want,
		servertest.ItemStack(t, "minecraft:bowl", 1), servertest.ItemStack(t, "minecraft:brown_mushroom", 1),
		servertest.ItemStack(t, "minecraft:red_mushroom", 1), servertest.ItemStack(t, "minecraft:poppy", 1))
}
