package mobs

import (
	"github.com/golem-mc/golem/internal/server/servertest"

	"reflect"
	"testing"

	"github.com/golem-mc/golem/nbt"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func variantNight(t *testing.T, kind string) (*server.Server, *servertest.Client, int32, servertest.VariantSeen) {
	t.Helper()
	srv, connect := servertest.Start(t, servertest.BowTestConfig())
	srv.SetDifficulty(3) // hard
	srv.SetDayTime(18000)
	c := connect()
	playerID := c.JoinAs("Prey")
	srv.SpawnMob(kind, 8.5, 64, 0.5)
	return srv, c, playerID, c.WatchVariant(srv, kind)
}

func awaitTippedShot(srv *server.Server, t *testing.T, c *servertest.Client, playerID, shooterID int32, effectName string, ticks int32) {
	t.Helper()
	id := registry.MustMobEffect(effectName)
	wantColor := int32(uint32(0xFF000000) | uint32(registry.MobEffectOf(id).Color))
	arrows := map[int32]bool{}
	colored, hit := false, false
	c.ReadTicksSkipping(srv, servertest.SkeletonTicks, servertest.HostileSkip, func(packetID int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch packetID {
		case protocol.IDPlaySpawnEntity:
			arrowID := r.ReadVarInt()
			r.ReadUUID()
			if r.ReadVarInt() == protocol.EntityTypeArrow {
				r.ReadF64()
				r.ReadF64()
				r.ReadF64()
				r.ReadLpVec3()
				r.ReadAngle()
				r.ReadAngle()
				r.ReadAngle()
				if r.ReadVarInt() == shooterID {
					arrows[arrowID] = true
				}
			}
		case protocol.IDPlayEntityMetadata:
			arrowID := r.ReadVarInt()
			if !arrows[arrowID] {
				return false
			}
			m, _ := servertest.MetadataFor(t, data, arrowID)
			if e := servertest.MetaOf(m, protocol.MetadataIndexArrowColor); e != nil {
				colored = true
				if e.VarintVal != wantColor {
					t.Errorf("arrow colour = %#x, want %s's %#x", uint32(e.VarintVal), effectName, uint32(wantColor))
				}
			}
		case protocol.IDPlayUpdateMobEffect:
			got := servertest.MobEffect{Entity: r.ReadVarInt(), Effect: r.ReadVarInt(), Amplifier: r.ReadVarInt(), Duration: r.ReadVarInt(), Flags: r.ReadU8()}
			if got.Entity != playerID {
				return false
			}
			hit = true
			if got.Effect != id || got.Amplifier != 0 || got.Duration != ticks {
				t.Errorf("the arrow gave %+v, want %s I for %d ticks", got, effectName, ticks)
			}
			return true
		}
		return false
	})
	if !colored {
		t.Errorf("the arrow never carried its %s colour", effectName)
	}
	if !hit {
		t.Errorf("the arrow never gave its %s", effectName)
	}
}

func TestABoggedsArrowsPoison(t *testing.T) {
	t.Parallel()
	srv, c, playerID, bogged := variantNight(t, "minecraft:bogged")
	if bogged.Health != 16 || bogged.Speed != 0.25 {
		t.Errorf("bogged health %v, speed %v; want 16 and 0.25", bogged.Health, bogged.Speed)
	}
	if bogged.MainHand.ItemID != servertest.MustItem("minecraft:bow") {
		t.Errorf("bogged holds %+v, want a bow", bogged.MainHand)
	}
	if _, ok := bogged.Meta[protocol.MetadataIndexBoggedSheared]; ok {
		t.Error("a fresh bogged's spawn carries the sheared flag, want its default left out")
	}
	awaitTippedShot(srv, t, c, playerID, bogged.EntityID, "minecraft:poison", 100)
}

func TestAZombieVillagerCarriesItsVillagerData(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.GameMode = "creative"
	srv, c := servertest.Join(t, cfg, "Watcher")
	srv.SpawnMob("minecraft:zombie_villager", 4.5, 64, 4.5)
	zv := c.WatchVariant(srv, "minecraft:zombie_villager")
	if zv.Health != 20 || zv.Speed != float64(float32(0.23)) {
		t.Errorf("zombie villager health %v, speed %v; want the zombie's 20 and 0.23", zv.Health, zv.Speed)
	}
	if got := zv.Meta[protocol.MetadataIndexVillagerDataFinalized]; len(got) != 1 || got[0] != 1 {
		t.Errorf("villager data finalized = %v, want true", got)
	}
	data := zv.Meta[protocol.MetadataIndexVillagerData]
	if len(data) != 3 || data[0] != 2 || data[1] < 0 || data[1] > 14 || data[2] != 1 {
		t.Errorf("villager data = %v, want the plains type (2), a profession, level 1", data)
	}
}

func TestZombiesDrownIntoDrownedAndHusksIntoZombies(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.GameMode = "creative"
	cfg.LevelName = t.TempDir()
	srv, c := servertest.Join(t, cfg, "Diver")
	srv.StopTick()

	water, _ := registry.FindState("minecraft:water", nil)
	stone, _ := registry.FindState("minecraft:stone", nil)
	for x := int32(2); x <= 6; x++ {
		for z := int32(-2); z <= 2; z++ {
			for y := int32(64); y <= 68; y++ {
				if x == 2 || x == 6 || z == -2 || z == 2 {
					srv.SetBlock(x, y, z, stone)
				} else {
					srv.SetBlock(x, y, z, water)
				}
			}
		}
	}
	zombieID := srv.SpawnMob("minecraft:zombie", 3.5, 64, 0.5)
	srv.SpawnMob("minecraft:husk", 5.5, 64, 0.5)
	srv.GiveSlot("Diver", player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.MustItem("minecraft:name_tag"), Count: 1, CustomName: &protocol.Text{Text: "Bob"},
	})
	c.Settle()
	c.UseOn(zombieID)
	c.Settle()
	srv.TickMobs(drownTicks)

	kinds := map[string]int{}
	for _, m := range srv.Mobs() {
		kinds[m.Kind]++
	}
	if kinds["minecraft:drowned"] != 1 || kinds["minecraft:zombie"] != 1 || kinds["minecraft:husk"] != 0 {
		t.Errorf("after %d ticks under water the mobs are %v, want one drowned and one zombie", drownTicks, kinds)
	}

	flagged := false
	events := map[int32]bool{}
	skip := func(id int32) bool { return id != protocol.IDPlayWorldEvent && servertest.HostileSkip(id) }
	c.ReadTicksSkipping(srv, 100, skip, func(id int32, data []byte) bool {
		r := protocol.NewReader(data)
		switch id {
		case protocol.IDPlayEntityMetadata:
			if r.ReadVarInt() == zombieID {
				v := servertest.VariantSeen{Meta: map[uint8][]int32{}}
				c.ReadVariantMetadata(r, &v)
				if got := v.Meta[protocol.MetadataIndexZombieDrowning]; len(got) == 1 && got[0] == 1 {
					flagged = true
				}
			}
		case protocol.IDPlayWorldEvent:
			events[r.ReadI32()] = true
		}
		return flagged && events[protocol.WorldEventZombieDrowned] && events[protocol.WorldEventHuskDrowned]
	})
	if !flagged || !events[protocol.WorldEventZombieDrowned] || !events[protocol.WorldEventHuskDrowned] {
		t.Errorf("drowning flag %v, world events %v; want the flag and both 1040 and 1041", flagged, events)
	}

	srv.FlushMobs()
	srv.Shutdown()
	servertest.EntityFileIs(t, cfg.LevelName, world.ChunkPos{X: 0, Z: 0}, "minecraft:drowned", func(compound nbt.Compound) {
		if got := compound["CustomName"]; !reflect.DeepEqual(got, nbt.String("Bob")) {
			t.Errorf("the drowned's CustomName = %v, want the zombie's Bob", got)
		}
		if persistent, _ := nbt.Get[nbt.Byte](compound, "PersistenceRequired"); persistent != 1 {
			t.Error("the drowned lost the persistence the name tag gave the zombie")
		}
	})
}

func TestAZombieThatLeavesTheWaterStopsDrowning(t *testing.T) {
	t.Parallel()
	cfg := servertest.HostileTestConfig()
	cfg.GameMode = "creative"
	cfg.LevelName = t.TempDir()
	srv, c := servertest.Join(t, cfg, "Diver")
	srv.StopTick()

	water, _ := registry.FindState("minecraft:water", nil)
	stone, _ := registry.FindState("minecraft:stone", nil)
	for x := int32(2); x <= 6; x++ {
		for z := int32(-2); z <= 2; z++ {
			for y := int32(64); y <= 68; y++ {
				if x == 2 || x == 6 || z == -2 || z == 2 {
					srv.SetBlock(x, y, z, stone)
				} else {
					srv.SetBlock(x, y, z, water)
				}
			}
		}
	}
	zombieID := srv.SpawnMob("minecraft:zombie", 3.5, 64, 0.5)
	c.Settle()
	srv.TickMobs(650)
	for x := int32(3); x <= 5; x++ {
		for z := int32(-1); z <= 1; z++ {
			for y := int32(64); y <= 68; y++ {
				srv.SetBlock(x, y, z, 0)
			}
		}
	}
	srv.TickMobs(300)

	kinds := map[string]int{}
	for _, m := range srv.Mobs() {
		kinds[m.Kind]++
	}
	if kinds["minecraft:zombie"] != 1 || kinds["minecraft:drowned"] != 0 {
		t.Errorf("after leaving the water the mobs are %v, want one zombie and no drowned", kinds)
	}

	raised, cleared := false, false
	c.ReadTicksSkipping(srv, 100, servertest.HostileSkip, func(id int32, data []byte) bool {
		if id != protocol.IDPlayEntityMetadata {
			return false
		}
		r := protocol.NewReader(data)
		if r.ReadVarInt() == zombieID {
			v := servertest.VariantSeen{Meta: map[uint8][]int32{}}
			c.ReadVariantMetadata(r, &v)
			if got := v.Meta[protocol.MetadataIndexZombieDrowning]; len(got) == 1 {
				raised = raised || got[0] == 1
				cleared = raised && got[0] == 0
			}
		}
		return cleared
	})
	if !raised || !cleared {
		t.Errorf("drowning flag raised %v, cleared %v; want both after the drain", raised, cleared)
	}
}

const drownTicks = 600 + 300 + 5
