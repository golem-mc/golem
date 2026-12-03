package entity

import (
	"github.com/google/uuid"
	"math"
	"math/rand"
	"testing"
)

// seatWorld reads air from the blocks, which testWorld does not.
type seatWorld struct{ testWorld }

func (w seatWorld) IsAirAt(x, y, z int32) bool { return w.BlockAt(x, y, z) == 0 }

// TestACatSeatIsAFreeChestALitFurnaceOrABedsFoot: the head of a bed, a chest
// somebody has open and an unlit furnace are no seat, and a seat needs air
// above it.
// vanilla: CatSitOnBlockGoal.isValidTarget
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

// catGiftEvents runs giveGift from a fresh cat with a fixed seed and returns
// the cat's block after the teleport attempt and the gift events.
func catGiftEvents(t *testing.T, holder *LeashHolder, bodyYaw float32) (*Mob, []MobEvent) {
	w := newTestWorld()
	wideFloor(w, t)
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

// vanilla: CatRelaxOnOwnerGoal.giveMorningGift
func TestCatMorningGiftStartsFromTheLeashHolderAndDropsBehindTheBody(t *testing.T) {
	loose, _ := catGiftEvents(t, nil, 0)
	holder := &LeashHolder{EntityID: 9, X: 5.5, Y: 64, Z: 0.5, Present: true, SameLevel: true}
	tied, events := catGiftEvents(t, holder, 90)
	// Same seed, so the same offsets: the start cell moved five blocks in X.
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
		// body yaw 90: sin = 1, cos = 0, so the item lies at -1 in X.
		cell := tied.cell()
		if math.Abs(ev.X-(float64(cell.X)-1)) > 1e-9 || math.Abs(ev.Z-float64(cell.Z)) > 1e-9 {
			t.Fatalf("gift at (%v,%v), cat block %v: want one block behind the body", ev.X, ev.Z, cell)
		}
		return
	}
	t.Fatal("no gift rolled")
}

// giftWorld always rolls the morning gift.
type giftWorld struct{ seatWorld }

func (giftWorld) CatGiftChance() float32 { return 1 }

// catWakeGift runs a tame cat through Mobs.Tick while its owner sleeps on a
// bed, then wakes them, and returns the cat once its gift has dropped.
func catWakeGift(t *testing.T, holder *LeashHolder) *Mob {
	w := giftWorld{seatWorld{newTestWorld()}}
	wideFloor(w.testWorld, t)
	w.blocks.set(1, 64, 0, beeBlock(t, "minecraft:red_bed", map[string]string{"part": "foot", "facing": "south", "occupied": "true"}))
	cat := NewMob(TypeCat, 1, 0.5, 64, 0.5, 1)
	cat.Rand = rand.New(rand.NewSource(3))
	cat.Tamable.Tame, cat.Tamable.Owner = true, uuid.MustParse("00000000-0000-0000-0000-0000000000aa")
	var holders []LeashHolder
	if holder != nil {
		cat.LeashHolderID = holder.EntityID
		holders = []LeashHolder{*holder}
	}
	mobs := Mobs{cat}
	owner := Player{UUID: cat.Tamable.Owner, X: 1.5, Y: 64.5, Z: 0.5, Sleeping: true}
	for range 40 {
		mobs.Tick(w, []Player{owner}, holders)
	}
	owner.Sleeping, owner.SleepTimer = false, catGiftSleep
	for range 3 {
		for _, ev := range mobs.Tick(w, []Player{owner}, holders) {
			if ev.Kind == MobGaveGift {
				return cat
			}
		}
	}
	t.Fatal("no gift rolled after the owner woke")
	return nil
}

// A leashed cat's wake-up gift runs after leashStep, so the holder must still
// be resolved when the goal stops.
// vanilla: CatRelaxOnOwnerGoal.giveMorningGift
func TestCatMorningGiftFromTheHolderThroughTick(t *testing.T) {
	loose := catWakeGift(t, nil)
	tied := catWakeGift(t, &LeashHolder{EntityID: 9, X: 5.5, Y: 64, Z: 0.5, Present: true, SameLevel: true})
	if tied.X-loose.X < 5 {
		t.Fatalf("tethered cat at X %v, loose at %v: want it shifted by the holder's five blocks", tied.X, loose.X)
	}
}
