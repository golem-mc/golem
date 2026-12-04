package entity

import (
	"math"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func openShell(m *Mob, w testWorld, others []*Mob, n int) {
	m.Shulker.Peek = shulkerOpenPeek
	tv := tickView{w: w, others: others}
	for range n {
		m.stepShulkerPeek(w, &tv)
	}
}

func TestAScaledShulkerBoxFollowsItsAttachFace(t *testing.T) {
	for _, tc := range []struct {
		face uint8
		want AABB
	}{
		{faceDown, AABB{-0.5, 64, -0.5, 1.5, 68, 1.5}},
		{faceUp, AABB{-0.5, 62, -0.5, 1.5, 66, 1.5}},
		{faceNorth, AABB{-0.5, 64, -0.5, 1.5, 66, 3.5}},
		{faceSouth, AABB{-0.5, 64, -2.5, 1.5, 66, 1.5}},
		{faceWest, AABB{-0.5, 64, -0.5, 3.5, 66, 1.5}},
		{faceEast, AABB{-2.5, 64, -0.5, 1.5, 66, 1.5}},
	} {
		m := NewMob(TypeShulker, 1, 0.5, 64, 0.5, 3)
		m.SetAttributes(m.BuildAttributes(nbt.List{}))
		m.attrs.SetBase(registry.AttributeScale, 2)
		m.Shulker.Face, m.Shulker.peekNow = tc.face, 1
		if got := m.shulkerBox(); got != tc.want {
			t.Errorf("face %d: box %+v, want %+v", tc.face, got, tc.want)
		}
	}
}

func TestAShulkerBoxGrowsTowardItsOpeningAsTheShellOpens(t *testing.T) {
	w := shulkerFloor(t)
	m := NewMob(TypeShulker, 1, 0.5, 64, 0.5, 3)
	if _, _, _, _, maxY, _ := m.BlastBox(); maxY != 65 {
		t.Fatalf("a shut shulker's box tops out at %v, want 65", maxY)
	}
	openShell(m, w, nil, 1)
	_, _, _, _, maxY, _ := m.BlastBox()
	if want := 65 + float64(physicalPeek(0.05)); maxY != want || maxY <= 65 {
		t.Errorf("after one tick the box tops out at %v, want %v", maxY, want)
	}
	openShell(m, w, nil, 30)
	minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
	if math.Abs(maxY-66) > 1e-6 || minY != 64 || maxX-minX != 1 || maxZ-minZ != 1 {
		t.Errorf("the open box is %v..%v high and %v by %v wide, want 64..66 and 1 by 1", minY, maxY, maxX-minX, maxZ-minZ)
	}
}

func TestAnOpeningShellPushesTheMobInItsWay(t *testing.T) {
	w := shulkerFloor(t)
	m := NewMob(TypeShulker, 1, 0.5, 64, 0.5, 3)
	above := NewMob(TypePig, 2, 0.5, 65, 0.5, 4)
	beside := NewMob(TypePig, 3, 3.5, 65, 0.5, 5)
	openShell(m, w, []*Mob{m, above, beside}, 10)
	if above.Y <= 65 {
		t.Errorf("the pig over the shell stands at %v, want it lifted", above.Y)
	}
	if beside.Y != 65 || beside.X != 3.5 {
		t.Errorf("the pig beside the shell moved to %v,%v", beside.X, beside.Y)
	}
}

type hullWorld struct {
	testWorld
	hulls []AABB
}

func (h hullWorld) BodyBoxes(AABB) []AABB { return h.hulls }

func TestAStepUpObstacleFollowsTheNearestHull(t *testing.T) {
	pig := AABB{0, 63.6, 0, 0.6, 64.4, 0.6}
	for _, dir := range []float64{1, -1} {
		near := AABB{0.7, 63, 0, 1.7, 64, 1}
		far := AABB{1.1, 63, 0, 2.1, 66, 1}
		mover := pig
		if dir < 0 {
			mover = AABB{1.5, 63.6, 0, 2.1, 64.4, 0.6}
			near = AABB{0.4, 63, 0, 1.4, 64, 1}
			far = AABB{-0.5, 63, 0, 1, 66, 1}
		}
		for _, order := range [][]AABB{{far, near}, {near, far}} {
			w := hullWorld{testWorld: newTestWorld(), hulls: order}
			_, top, blocked := clipMove(w, collideCtx{}, mover, 0, dir)
			if !blocked || top != 64 {
				t.Errorf("direction %v, hulls %v: step-up obstacle top %v (blocked %v), want 64", dir, order, top, blocked)
			}
		}
	}
}

func TestAShulkerKeepsItsColourInItsFile(t *testing.T) {
	m := NewMob(TypeShulker, 1, 0.5, 64, 0.5, 3)
	saved := nbt.Compound{}
	m.shulkerFields(mobCodec{tag: saved.Entries(), out: saved})
	if got, _ := nbt.ByteValue(saved["Color"]); got != 16 {
		t.Errorf("an undyed shulker saved Color %d, want 16", got)
	}
	m.shulkerFields(mobCodec{tag: nbt.Compound{"Color": nbt.Byte(3)}, load: true})
	if m.ShulkerColor() != 3 {
		t.Errorf("Color 3 loaded as %d, want 3", m.ShulkerColor())
	}
	saved = nbt.Compound{}
	m.shulkerFields(mobCodec{tag: saved.Entries(), out: saved})
	if got, _ := nbt.ByteValue(saved["Color"]); got != 3 {
		t.Errorf("a dyed shulker saved Color %d, want 3", got)
	}
	m.shulkerFields(mobCodec{tag: nbt.Compound{}, load: true})
	if m.ShulkerColor() != 16 {
		t.Errorf("a missing Color loaded as %d, want 16", m.ShulkerColor())
	}
	m.shulkerFields(mobCodec{tag: nbt.Compound{"Color": nbt.Byte(20)}, load: true})
	saved = nbt.Compound{}
	m.shulkerFields(mobCodec{tag: saved.Entries(), out: saved})
	if got, _ := nbt.ByteValue(saved["Color"]); got != 20 || m.ShulkerColor() != 20 || m.dyeColor() != 16 {
		t.Errorf("Color 20 kept as %d (wire %d, copy %d), want 20, 20, 16", got, m.ShulkerColor(), m.dyeColor())
	}
	m.shulkerFields(mobCodec{tag: nbt.Compound{"Color": nbt.Byte(-3)}, load: true})
	if m.ShulkerColor() != 253 || m.dyeColor() != 0 {
		t.Errorf("Color -3 kept as wire %d, copy %d, want 253, 0", m.ShulkerColor(), m.dyeColor())
	}
}

func TestShulkerCoveredArmorSurvivesSaveAndReload(t *testing.T) {
	t.Parallel()
	for _, mapped := range []bool{false, true} {
		m := NewMob(TypeShulker, 1, 0.5, 64, 0.5, 3)
		if mapped {
			m.SetAttributes(m.BuildAttributes(nbt.List{}))
			m.attrs.SetBase(registry.AttributeArmor, 5)
			m.attrs.AddModifier(registry.AttributeArmor, player.Modifier{ID: "test:kept", Amount: 2, Persistent: true})
		}
		tv := tickView{}
		m.setPeek(shulkerOpenPeek, &tv)
		m.setPeek(0, &tv)
		for _, covered := range []bool{true, false} {
			if !covered {
				m.setPeek(shulkerOpenPeek, &tv)
			}
			saved := nbt.Compound{}
			if mapped {
				m.SaveWith(saved, nil, nil, func() {
					if list := m.attrs.SaveInstances(nil, true); list != nil {
						saved.Set("attributes", *list)
					}
				}, nil, nil)
			} else {
				m.SaveTo(saved, nil)
				if m.Attributes() != nil {
					t.Fatal("native shell state installed an attribute map")
				}
			}
			back := NewMob(TypeShulker, 2, 0.5, 64, 0.5, 4)
			back.LoadFrom(saved, nil, nil)
			want := 0.0
			if covered {
				want = 20
			}
			if armor := back.baseArmor(); armor != want {
				t.Errorf("mapped %v, covered %v: reloaded base armor = %v, want %v", mapped, covered, armor, want)
			}
			if !mapped && back.Attributes() != nil {
				t.Error("native saved shell state installed an attribute map on reload")
			}
			// Peek alone could otherwise hide a missing saved modifier.
			attrs := back.BuildAttributes(saved["attributes"].(nbt.List))
			if mapped {
				want += 7
			}
			if armor := attrs.Value(registry.AttributeArmor); armor != want {
				t.Errorf("mapped %v, covered %v: saved armor attribute = %v, want %v", mapped, covered, armor, want)
			}
		}
	}
}

func TestAShellShoveRefilesTheMobInThePushGrid(t *testing.T) {
	w := shulkerFloor(t)
	m := NewMob(TypeShulker, 1, 0.5, 64, 0.5, 3)
	pig := NewMob(TypePig, 2, 0.5, 65, 0.5, 4)
	herd := []*Mob{m, pig}
	g := takePushGrid(len(herd), nil)
	defer g.release()
	g.build(herd)
	m.push = g
	openShell(m, w, herd, 3)
	if pig.Y <= 65 {
		t.Fatalf("the pig stands at %v, want it lifted", pig.Y)
	}
	if got := g.cell(pig.pushCell)[pig.pushSlot]; got != g.entryOf(pig) {
		t.Errorf("grid holds %+v for the pig, want %+v", got, g.entryOf(pig))
	}
}

func TestAShellShoveMeetsLiveHullsInSnapshotOrder(t *testing.T) {
	for _, grid := range []bool{false, true} {
		w := newTestWorld()
		m := NewMob(TypeShulker, 1, 0.5, 70, 4.5, 3)
		m.Shulker.Face, m.Shulker.peekNow = faceWest, 0.15
		low := NewMob(TypeShulker, 3, 2.5, 70, 4.5, 5)
		low.Shulker.Face, low.Shulker.peekNow = faceEast, 0.1
		tall := NewMob(TypeShulker, 4, 2.5, 71, 3.5, 6)
		pig := NewMob(TypePig, 2, low.mobBox().minX-0.45-1e-4, 70.7, 4, 4)
		pig.OnGround = true
		herd := []*Mob{m, pig, low, tall}
		if grid {
			if cellOf(tall.X, tall.Z) == cellOf(low.X, low.Z) {
				t.Fatal("the hulls share a grid cell")
			}
			g := takePushGrid(len(herd), nil)
			g.build(herd)
			m.push = g
			defer g.release()
		}
		m.Shulker.Peek = shulkerOpenPeek
		tv := tickView{w: w, others: herd}
		m.stepShulkerPeek(m.shulkerWorld(&tv), &tv)
		if pig.Y != 71 {
			t.Errorf("grid %v: the pig stands at Y %v, want it stepped onto the low hull at 71", grid, pig.Y)
		}
	}
}

func TestAnEndermanKeepsItsOwnCollisionView(t *testing.T) {
	b := &Bodies{World: newTestWorld(), Boxes: make([]AABB, 2), Skip: []int32{0}}
	m := NewMob(TypeEnderman, 1, 0.5, 64, 0.5, 3)
	m.endermanStep(b, nil)
	b.Skip[0] = 1
	b.Skip = b.Skip[:0]
	if got := m.enderman.w.(*Bodies).Skip; !slices.Equal(got, []int32{0}) {
		t.Errorf("retained skip %v, want [0]", got)
	}
}

func TestAShellsHullQueryIgnoresAFarWideBody(t *testing.T) {
	seen := func(giant bool) int {
		herd := []*Mob{NewMob(TypeShulker, 0, 0.5, 64, 0.5, 0)}
		for i := range 400 {
			herd = append(herd, NewMob(TypeCow, int32(i+1), float64(i%20)*4-40, 64, float64(i/20)*4-40, int64(i+1)))
		}
		if giant {
			big := NewMob(TypeCow, 1000, 1000, 64, 1000, 1000)
			big.SetAttributes(big.BuildAttributes(nbt.List{}))
			big.attrs.SetBase(registry.AttributeScale, 16)
			herd = append(herd, big)
		}
		g := takePushGrid(len(herd), nil)
		defer g.release()
		g.build(herd)
		herd[0].push = g
		n := 0
		g.gathered = &n
		tv := tickView{w: newTestWorld(), others: herd}
		herd[0].shulkerWorld(&tv).BodyBoxes(herd[0].mobBox())
		return n
	}
	plain, wide := seen(false), seen(true)
	if plain == 0 || wide != plain {
		t.Errorf("the shell's query looked at %d entries, %d with a giant cow far away; want the same", plain, wide)
	}
}

func TestAnOpeningShulkerLeavesItsRideChainUnmoved(t *testing.T) {
	for _, grid := range []bool{false, true} {
		w := newTestWorld()
		m := NewMob(TypeShulker, 1, 0.5, 64, 0.5, 1)
		m.Shulker.Face = faceDown
		pig := NewMob(TypePig, 2, 0.5, 65, 0.5, 2)
		sibling := NewMob(TypePig, 3, 0.5, 65, 0.5, 3)
		free := NewMob(TypePig, 4, 0.5, 65, 0.5, 4)
		m.Vehicle, sibling.Vehicle = pig, pig
		herd := []*Mob{m, pig, sibling, free}
		if grid {
			g := takePushGrid(len(herd), nil)
			g.build(herd)
			m.push = g
			defer g.release()
		}
		openShell(m, w, herd, 1)
		if pig.Y != 65 || sibling.Y != 65 {
			t.Errorf("grid %v: chain y = %v, %v, want 65", grid, pig.Y, sibling.Y)
		}
		if free.Y == 65 {
			t.Errorf("grid %v: the free pig was not pushed", grid)
		}
	}
}
