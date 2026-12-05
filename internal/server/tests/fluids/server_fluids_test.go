package fluids

import (
	"github.com/golem-mc/golem/internal/server/servertest"
	"strconv"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func fluidPool(t *testing.T, srv *server.Server, x, z int32, block string) {
	t.Helper()
	state, ok := registry.FindState(block, nil)
	if !ok {
		t.Fatalf("the block registry has no %s", block)
	}
	if !srv.SetBlock(x, 63, z, state) {
		t.Fatal("the pool's chunk is not loaded")
	}
}

type fluidItem struct {
	entityID     int32
	spawnY       float64
	y            float64
	lowestY      float64
	landed       bool
	roseAgain    bool
	removed      bool
	burned       bool
	extinguished bool
}

type fluidWatcher struct {
	t    *testing.T
	c    *servertest.Client
	id   int32
	item fluidItem
}

func newFluidWatcher(t *testing.T, c *servertest.Client, id int32) *fluidWatcher {
	return &fluidWatcher{t: t, c: c, id: id}
}

func (w *fluidWatcher) watch(srv *server.Server, ticks uint64) {
	w.t.Helper()
	w.c.PumpTicks(srv, ticks, func(gotID int32, data []byte) bool {
		w.read(gotID, data)
		return false
	})
}

func (w *fluidWatcher) sawHeight() {
	if w.item.y < w.item.lowestY {
		w.item.lowestY = w.item.y
	}
	if w.item.y < 63.3 {
		w.item.landed = true
	}
	if w.item.landed && w.item.y > 63.5 {
		w.item.roseAgain = true
	}
}

func (w *fluidWatcher) read(gotID int32, data []byte) {
	w.t.Helper()
	switch gotID {
	case protocol.IDPlaySpawnEntity:
		r := protocol.NewReader(data)
		id := r.ReadVarInt()
		r.ReadUUID()
		kind := r.ReadVarInt()
		_, y, _ := r.ReadF64(), r.ReadF64(), r.ReadF64()
		if kind != protocol.EntityTypeItem || (w.id != 0 && id != w.id) {
			return
		}
		w.id = id
		w.item.entityID = id
		w.item.spawnY = y
		w.item.y = y
		w.item.lowestY = y
	case protocol.IDPlayEntityPosition:
		r := protocol.NewReader(data)
		if id := r.ReadVarInt(); id != w.id {
			return
		}
		r.ReadVarInt() // properties
		r.ReadI16()
		w.item.y += float64(r.ReadI16()) / 4096
		r.ReadI16()
		w.sawHeight()
	case protocol.IDPlayTeleportEntity:
		r := protocol.NewReader(data)
		if id := r.ReadVarInt(); id != w.id {
			return
		}
		r.ReadVarInt() // position path
		r.ReadF64()
		w.item.y = r.ReadF64()
		w.sawHeight()
	case protocol.IDPlayRemoveEntities:
		r := protocol.NewReader(data)
		for range r.ReadVarInt() {
			if r.ReadVarInt() == w.id {
				w.item.removed = true
			}
		}
	case protocol.IDPlaySoundEffect:
		r := protocol.NewReader(data)
		sound := r.ReadVarInt()
		var name string
		if sound == 0 {
			name = r.ReadString(int32(64)) // an inline definition
		} else {
			name, _ = servertest.SoundEventName(sound - 1)
		}
		if name == "minecraft:entity.generic.burn" {
			w.item.burned = true
		}
		if name == "minecraft:entity.generic.extinguish_fire" {
			w.item.extinguished = true
		}
	}
}

func dropIntoThePool(t *testing.T, c *servertest.Client, item string) {
	t.Helper()
	id, ok := registry.ItemID(item)
	if !ok {
		t.Fatalf("the item registry has no %s", item)
	}
	c.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{ItemID: id, Count: 1})
	c.MoveTo(0.5, 64, 0.5, 0, 90)
	c.Settle()
	c.DropKey(false)
	c.MoveTo(2.5, 64, 0.5, 0, 0)
}

func TestAnItemDroppedIntoWaterFloatsUpToTheSurface(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Dropper")
	servertest.HoldTicks(t, srv)

	fluidPool(t, srv, 0, 0, "minecraft:water")

	w := newFluidWatcher(t, c, 0)
	dropIntoThePool(t, c, "minecraft:stone")
	w.watch(srv, 160)
	if w.item.entityID == 0 {
		t.Fatal("the drop never arrived")
	}
	if !w.item.landed {
		t.Errorf("the item was never seen down at the pool's floor (lowest %v), want the drop to have reached the water", w.item.lowestY)
	}
	if !w.item.roseAgain {
		t.Errorf("the item touched the pool's floor and never rose again (lowest %v), want the water's drift to float it up", w.item.lowestY)
	}
	if w.item.removed {
		t.Error("the item floating in water was taken away, want it swimming still")
	}
}

func TestAnItemDroppedIntoLavaBurnsUp(t *testing.T) {
	t.Parallel()
	srv, c := servertest.Join(t, servertest.BlockTestConfig(), "Dropper")
	servertest.HoldTicks(t, srv)

	fluidPool(t, srv, 0, 0, "minecraft:lava")

	w := newFluidWatcher(t, c, 0)
	dropIntoThePool(t, c, "minecraft:stone")
	w.watch(srv, 160)
	if w.item.entityID == 0 {
		t.Fatal("the drop never arrived")
	}
	if !w.item.removed {
		t.Error("the item in lava was never taken away, want it burned up")
	}
	if !w.item.burned {
		t.Error("the item burning in lava played no burn, want the fizz vanilla plays for it")
	}
}

type orbTravel struct {
	id      int32
	spawnY  float64
	y       float64
	lowest  float64
	highest float64
	seen    bool
}

func stoneRoom(t *testing.T, srv *server.Server, x0, z0, floorY, depth int32) {
	t.Helper()
	stone := servertest.BlockState(t, "minecraft:stone")
	water := servertest.BlockState(t, "minecraft:water")
	roof := floorY + depth + 3
	for x := x0 - 1; x <= x0+3; x++ {
		for z := z0 - 1; z <= z0+3; z++ {
			for y := floorY - 1; y <= roof; y++ {
				state := uint16(0)
				switch {
				case x < x0 || x > x0+2 || z < z0 || z > z0+2 || y < floorY || y == roof:
					state = stone
				case y < floorY+depth:
					state = water
				}
				srv.SetBlock(x, y, z, state) // false where the block was already so
			}
		}
	}
	if srv.BlockAt(x0, roof, z0) != stone {
		t.Fatal("the room's chunk is not loaded")
	}
}

func itemFeet(t *testing.T, srv *server.Server, id int32) (x, y, z float64) {
	t.Helper()
	for _, it := range srv.ItemsInDimension(world.DimensionName) {
		if it.ID == id {
			return it.X, it.Y - entity.ItemHalfSize, it.Z
		}
	}
	t.Fatalf("item %d is gone", id)
	return 0, 0, 0
}

const (
	deepPoolSurface = -60.0
	bobLow          = deepPoolSurface - 0.9
	bobHigh         = deepPoolSurface - 0.1
)

func TestAnItemInFlowingWaterDriftsWithTheCurrent(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Dropper")
	srv.StopTick()

	stone := servertest.BlockState(t, "minecraft:stone")
	for x := int32(-1); x <= 8; x++ {
		for z := int32(4); z <= 6; z++ {
			for y := int32(-62); y <= -58; y++ {
				state := uint16(0)
				switch {
				case x < 0 || x > 7 || z != 5 || y == -62 || y == -58:
					state = stone
				case y == -61:
					state = servertest.BlockStateWith(t, "minecraft:water", "level="+strconv.Itoa(int(x)))
				}
				srv.SetBlock(x, y, z, state)
			}
		}
	}
	if srv.BlockAt(0, -61, 5) != servertest.BlockState(t, "minecraft:water") {
		t.Fatal("the channel's chunk is not loaded")
	}

	id := srv.SpawnItemEntity(1.5, -61+entity.ItemHalfSize, 5.5, "minecraft:stone", 1)
	srv.TickEntities(40)
	x, _, z := itemFeet(t, srv, id)
	if x < 3.5 {
		t.Errorf("the item drifted to x=%v in 40 ticks, want the current to carry it at least two blocks from 1.5", x)
	}
	if z != 5.5 {
		t.Errorf("the item drifted to z=%v, want it kept on the channel's line at 5.5", z)
	}
}

const lavaFireSeed = int64(20261016)

const lavaFireTickSpeed = 50

func TestLavaLightsAFireBesideFlammableGround(t *testing.T) {
	t.Parallel()
	srv, _ := servertest.Join(t, servertest.BlockTestConfig(), "Kindler")

	srv.StopTick()
	servertest.SeedPhysics(t, srv, lavaFireSeed)
	srv.SetGameRuleValue(world.RuleRandomTickSpeed.String(), lavaFireTickSpeed)

	fluidPool(t, srv, 0, 0, "minecraft:lava")
	planks, ok := registry.FindState("minecraft:oak_planks", nil)
	if !ok {
		t.Fatal("the block registry has no oak planks")
	}
	if !srv.SetBlock(1, 63, 0, planks) {
		t.Fatal("the planks were not placed")
	}

	srv.TickRandomTicks(20000)

	got := srv.BlockAt(1, 64, 0)
	if name, _, ok := registry.BlockStateName(got); !ok || name != "minecraft:fire" {
		t.Errorf("the cell over the planks = %d (%s), want a fire the lava lit", got, name)
	}
}
