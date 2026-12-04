package entity

import (
	"math"
	"math/rand"
	"testing"
)

type seatWorld struct{ testWorld }

func (w seatWorld) IsAirAt(x, y, z int32) bool { return w.BlockAt(x, y, z) == 0 }

func TestACatSeatIsAFreeChestALitFurnaceOrABedsFoot(t *testing.T) {
	cat := NewMob(TypeCat, 1, 0.5, 64, 0.5, 1)
	g := newCatSitOnBlockGoal(cat)
	bed := func(part string) uint16 {
		return beeBlock(t, "minecraft:red_bed", map[string]string{"part": part, "facing": "south", "occupied": "false"})
	}
	chest := beeBlock(t, "minecraft:chest", map[string]string{"facing": "north"})
	furnace := func(lit string) uint16 {
		return beeBlock(t, "minecraft:furnace", map[string]string{"facing": "north", "lit": lit})
	}
	cat.ChestOpen = func(x, y, z int32) bool { return x == 9 }
	for _, tc := range []struct {
		name  string
		state uint16
		x     int32
		above uint16
		want  bool
	}{
		{"bed foot", bed("foot"), 0, 0, true},
		{"bed head", bed("head"), 0, 0, false},
		{"free chest", chest, 0, 0, true},
		{"open chest", chest, 9, 0, false},
		{"covered chest", chest, 0, beeBlock(t, "minecraft:stone", nil), false},
		{"lit furnace", furnace("true"), 0, 0, true},
		{"unlit furnace", furnace("false"), 0, 0, false},
	} {
		w := seatWorld{newTestWorld()}
		w.blocks.set(tc.x, 64, 0, tc.state)
		if tc.above != 0 {
			w.blocks.set(tc.x, 65, 0, tc.above)
		}
		if got := g.seat(w, tc.x, 64, 0); got != tc.want {
			t.Errorf("%s: seat = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func catGiftEvents(t *testing.T, holder *LeashHolder, bodyYaw float32) (*Mob, []MobEvent) {
	w := newTestWorld()
	floor(w, -5, -5, 11, 5, 63, defaultState(t, "minecraft:stone"))
	cat := NewMob(TypeCat, 1, 0.5, 64, 0.5, 1)
	cat.Rand = rand.New(rand.NewSource(3))
	cat.Yaw = 0
	cat.look.bodyYaw, cat.look.bodyYawSet = bodyYaw, true
	if holder != nil {
		cat.LeashHolderID, cat.leash = holder.EntityID, holder
	}
	view := &tickView{w: w}
	(&catRelaxOnOwnerGoal{m: cat}).giveGift(view)
	return cat, view.events
}

func TestCatMorningGiftStartsFromTheLeashHolderAndDropsBehindTheBody(t *testing.T) {
	loose, _ := catGiftEvents(t, nil, 0)
	holder := &LeashHolder{EntityID: 9, X: 5.5, Y: 64, Z: 0.5, Present: true, SameLevel: true}
	tied, events := catGiftEvents(t, holder, 90)
	// Reuse the seed to hold the teleport offsets constant.
	if dx := tied.X - loose.X; dx != 5 {
		t.Fatalf("tethering shifted the teleport by %v blocks in X, want 5", dx)
	}
	if loose.Z != tied.Z {
		t.Fatalf("Z differs: %v vs %v", loose.Z, tied.Z)
	}
	for _, ev := range events {
		if ev.Kind != MobGaveGift {
			continue
		}
		cell := tied.cell()
		if math.Abs(ev.X-(float64(cell.X)-1)) > 1e-9 || math.Abs(ev.Z-float64(cell.Z)) > 1e-9 {
			t.Fatalf("gift at (%v,%v), cat block %v: want one block behind the body", ev.X, ev.Z, cell)
		}
		return
	}
	t.Fatal("no gift rolled")
}
