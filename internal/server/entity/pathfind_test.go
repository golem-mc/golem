package entity

import (
	"fmt"
	"testing"
)

const pathMaxRange = 20

func TestWaypointReachUsesNavigationHeight(t *testing.T) {
	w := newTestWorld()
	for _, tc := range []struct {
		name    string
		kind    MobType
		y       float64
		swim    bool
		reached bool
	}{
		{name: "ground at limit", kind: TypeFox, y: 65},
		{name: "ground within limit", kind: TypeFox, y: 64.75, reached: true},
		{name: "water-bound at limit", kind: TypeCod, y: 64.5, swim: true},
		{name: "water-bound within limit", kind: TypeCod, y: 64.25, swim: true, reached: true},
		{name: "amphibious at limit", kind: TypeAxolotl, y: 65, swim: true},
		{name: "amphibious within limit", kind: TypeAxolotl, y: 64.75, swim: true, reached: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewMob(tc.kind, 1, 0.5, tc.y, 0.5, 1)
			m.OnGround = !tc.swim
			node := Waypoint{0, 64, 0}
			m.moveTo([]Waypoint{node}, node, 1)
			if tc.swim {
				m.swimNavTickAt(w, m.Pace())
			} else {
				m.navigate(w)
			}
			if reached := len(m.nav.passed) == 1; reached != tc.reached {
				t.Errorf("waypoint reached at Y=%.2f: %t, want %t", tc.y, reached, tc.reached)
			}
		})
	}
}

func TestAGroundMobCutsACornerOnlyWhenTheNodeAllowsIt(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	fire := defaultState(t, "minecraft:fire")
	for _, tc := range []struct {
		name   string
		next   Waypoint
		hazard bool
		passed int
	}{
		{name: "next closer and opposite", next: Waypoint{1, 65, 0}, passed: 1},
		{name: "next in the same direction", next: Waypoint{0, 63, 0}},
		{name: "next opposite but farther away", next: Waypoint{3, 65, 0}},
		{name: "fire beside current node", next: Waypoint{1, 65, 0}, hazard: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newTestWorld()
			w.set(0, 63, 0, stone)
			if tc.hazard {
				w.set(-1, 64, 0, fire)
			}
			m := NewMob(TypeFox, 1, 0.95, 65, 0.5, 1)
			m.OnGround = true
			m.moveTo([]Waypoint{{0, 64, 0}, tc.next}, tc.next, 1)
			m.navigate(w)
			if got := len(m.nav.passed); got != tc.passed {
				t.Errorf("advanced %d waypoints, want %d", got, tc.passed)
			}
		})
	}
}

func wall(w testWorld, state uint16, x, z0, z1, door0, door1 int32, y int32) {
	for _, layer := range []int32{y, y + 1} {
		for z := z0; z <= z1; z++ {
			if door0 <= z && z <= door1 {
				continue
			}
			w.set(x, layer, z, state)
		}
	}
}

func TestAPathFindsItsWayAroundAnObstacle(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -25, -25, 25, 25, 63, stone)
	wall(w, stone, 5, -25, 25, -1, 0, 64)

	path, ok := (*MobPathScratch)(nil).findPath(w, strideOf(t, 0.9, 1.4), Waypoint{2, 64, 4}, Waypoint{8, 64, 4}, pathMaxRange, 0)
	if !ok {
		t.Fatal("no path around the wall with a door open in it, want one found")
	}
	if len(path) == 0 {
		t.Fatal("the path is empty, want it walked from start to finish")
	}
	if path[len(path)-1] != (Waypoint{8, 64, 4}) {
		t.Errorf("the path ends at %v, want the finish it was asked for", path[len(path)-1])
	}
	throughDoor := false
	for _, step := range path {
		if step.X == 5 && (step.Z == -1 || step.Z == 0) {
			throughDoor = true
		}
		if !walkableAt(w, strideOf(t, 0.9, 1.4), step.X, step.Y, step.Z) {
			t.Errorf("the path runs through %v, which is not a place to stand", step)
		}
	}
	if !throughDoor {
		t.Error("the path crossed the wall somewhere other than the door, want it through")
	}
}

func TestAPathIsNotFoundWhenTheTargetIsEnclosed(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -25, -25, 25, 25, 63, stone)

	for x := int32(-1); x <= 1; x++ {
		for z := int32(-1); z <= 1; z++ {
			if x == 0 && z == 0 {
				continue
			}
			for y := int32(64); y <= 66; y++ {
				w.set(x, y, z, stone)
			}
		}
	}
	w.set(0, 66, 0, stone)

	if _, ok := (*MobPathScratch)(nil).findPath(w, strideOf(t, 0.9, 1.4), Waypoint{4, 64, 4}, Waypoint{0, 64, 0}, pathMaxRange, 0); ok {
		t.Error("a path was found into a sealed cell, want the search honest")
	}
}

func TestAPathClimbsOneAndDropsThreeNoFarther(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()

	for z := int32(-3); z <= 3; z++ {
		for x := int32(-6); x <= 1; x++ {
			w.set(x, 63, z, stone)
		}
		for x := int32(2); x <= 5; x++ {
			w.set(x, 64, z, stone)
			w.set(x, 61, z, stone)
		}
		for x := int32(6); x <= 9; x++ {
			w.set(x, 61, z, stone)
		}
	}

	if path, ok := (*MobPathScratch)(nil).findPath(w, strideOf(t, 0.9, 1.4), Waypoint{1, 64, 0}, Waypoint{2, 65, 0}, pathMaxRange, 0); !ok {
		t.Error("no path up a one-block step, want it climbed")
	} else if len(path) != 1 || path[0] != (Waypoint{2, 65, 0}) {
		t.Errorf("the climb came out as %v, want the single step onto the plateau", path)
	}

	if _, ok := (*MobPathScratch)(nil).findPath(w, strideOf(t, 0.9, 1.4), Waypoint{5, 65, 0}, Waypoint{6, 62, 0}, pathMaxRange, 0); !ok {
		t.Error("no path down a three-block drop, want it taken")
	}
	if path, ok := (*MobPathScratch)(nil).findPath(w, strideOf(t, 0.9, 1.4), Waypoint{2, 65, 0}, Waypoint{1, 64, 0}, pathMaxRange, 0); !ok {
		t.Error("no path back down off the plateau, want it stepped down")
	} else if len(path) != 1 || path[0] != (Waypoint{1, 64, 0}) {
		t.Errorf("the step down came out as %v, want the single cell off the plateau", path)
	}
}

func TestAFloatingMobPathsOutOfADeepPond(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	water := defaultState(t, "minecraft:water")
	w := newTestWorld()
	floor(w, -8, -8, 8, 8, 61, stone)
	for z := int32(-8); z <= 8; z++ {
		for x := int32(-8); x <= 3; x++ {
			w.set(x, 62, z, water)
			w.set(x, 63, z, water)
		}
		for x := int32(4); x <= 8; x++ {
			w.set(x, 62, z, stone)
			w.set(x, 63, z, stone)
		}
	}

	floating := strideOf(t, 0.9, 1.4)
	floating.floats = true
	path, reached := (*MobPathScratch)(nil).findPath(w, floating, Waypoint{0, 63, 0}, Waypoint{8, 64, 0}, pathMaxRange, 0)
	if !reached {
		t.Fatal("a body that may float found no way out of the pond, want it on the bank")
	}
	if end := path[len(path)-1]; end != (Waypoint{8, 64, 0}) {
		t.Errorf("the way out ends at %v, want the bank (8,64,0)", end)
	}

	sinking := strideOf(t, 0.9, 1.4)
	if _, reached := (*MobPathScratch)(nil).findPath(w, sinking, Waypoint{0, 63, 0}, Waypoint{8, 64, 0}, pathMaxRange, 0); reached {
		t.Error("a body that may not float climbed out of the pond, want the bank out of its reach")
	}
}

func strideOf(t *testing.T, width, height float64) footprint {
	t.Helper()
	return footprintOf(width, height)
}

func TestAWideMobWillNotSqueezeThroughANarrowGap(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -25, -25, 25, 25, 63, stone)
	wall(w, stone, 5, -25, 25, 0, 0, 64)

	zombie := strideOf(t, 0.6, 1.95)
	path, ok := (*MobPathScratch)(nil).findPath(w, zombie, Waypoint{2, 64, 0}, Waypoint{8, 64, 0}, pathMaxRange, 0)
	if !ok {
		t.Fatal("no path through a one-wide door for the one-wide zombie, want it walked")
	}
	throughDoor := false
	for _, step := range path {
		if step.X == 5 && step.Z == 0 {
			throughDoor = true
		}
		if !walkableAt(w, zombie, step.X, step.Y, step.Z) {
			t.Errorf("the path runs through %v, which is not a place to stand", step)
		}
	}
	if !throughDoor {
		t.Error("the path crossed the wall somewhere other than the door, want it through")
	}

	spider := strideOf(t, 1.4, 0.9)
	if _, ok := (*MobPathScratch)(nil).findPath(w, spider, Waypoint{2, 64, 0}, Waypoint{8, 64, 0}, pathMaxRange, 0); ok {
		t.Error("a path through a one-wide door for the two-wide spider, want the search honest")
	}
}

func TestAZombieDropsThreeButNotFour(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	zombie := strideOf(t, 0.6, 1.95)

	pillar := func(height int32) testWorld {
		w := newTestWorld()
		floor(w, -6, -6, 6, 6, 63, stone)
		for y := int32(64); y < 64+height; y++ {
			w.set(3, y, 0, stone)
		}
		return w
	}

	if _, ok := (*MobPathScratch)(nil).findPath(pillar(3), zombie, Waypoint{3, 67, 0}, Waypoint{2, 64, 0}, pathMaxRange, 0); !ok {
		t.Error("no way down a three-block drop, want it taken")
	}
	if _, ok := (*MobPathScratch)(nil).findPath(pillar(4), zombie, Waypoint{3, 68, 0}, Waypoint{2, 64, 0}, pathMaxRange, 0); ok {
		t.Error("a way down a four-block drop was found, want it beyond the fall a walker may take")
	}
}

func BenchmarkHunterFlatSearch(b *testing.B) {
	stone := defaultState(b, "minecraft:stone")
	w := newTestWorld()
	floor(w, -40, -40, 40, 40, 59, stone)
	for _, maxFall := range []int32{defaultMaxFall, 12, 64} {
		b.Run(fmt.Sprintf("fall%d", maxFall), func(b *testing.B) {
			foot := footprintOf(0.6, 1.95)
			foot.maxFall = maxFall
			for b.Loop() {
				(*MobPathScratch)(nil).findPath(w, foot, Waypoint{0, 60, 0}, Waypoint{500, 60, 0}, 16, 0)
			}
		})
	}
}

func TestMaxFallDistanceByKindAndDifficulty(t *testing.T) {
	for _, c := range []struct {
		kind       MobType
		difficulty uint8
		want       int32
	}{
		{TypeZombie, 0, 3 + 13 - 12},
		{TypeZombie, 1, 3 + 13 - 8},
		{TypeZombie, 2, 3 + 13 - 4},
		{TypeZombie, 3, 3 + 13},
		{TypeCreeper, 0, 3 + 19},
		{TypeCreeper, 3, 3 + 19},
	} {
		w := newTestWorld()
		w.diff, w.diffUp = c.difficulty, true
		m := NewMob(c.kind, 1, 0, 0, 0, 1)
		m.TargetID = 7
		if got := m.maxFallDistance(w); got != c.want {
			t.Errorf("kind %v difficulty %d: allowance %d, want %d", c.kind, c.difficulty, got, c.want)
		}
	}
}

func fireStrip(t *testing.T, strip uint16) testWorld {
	t.Helper()
	stone := defaultState(t, "minecraft:stone")
	w := newTestWorld()
	floor(w, -2, -8, 12, 8, 63, stone)
	for z := int32(-8); z <= 8; z++ {
		if z == 0 {
			continue
		}
		w.set(5, 64, z, strip)
	}
	return w
}

func TestAPathNeverCrossesARailUnlessTheBodyStandsOnOne(t *testing.T) {
	rail := defaultState(t, "minecraft:rail")
	w := fireStrip(t, rail)
	from, to := Waypoint{2, 64, 3}, Waypoint{8, 64, 3}
	for _, kind := range []MobType{TypeZombie, TypeCow} {
		m := NewMob(kind, 1, 2.5, 64, 3.5, 1)
		path, ok := (*MobPathScratch)(nil).findPath(w, m.pathFootprint(w), from, to, pathMaxRange*2, 0)
		if !ok {
			t.Fatalf("%s: no path through the gap", kind)
		}
		for _, c := range path {
			if c.X == 5 && c.Z != 0 {
				t.Fatalf("%s: path %v crosses a rail at %v", kind, path, c)
			}
		}
	}
	w.set(5, 64, 0, rail)
	for _, tc := range []struct {
		m     *Mob
		cross bool
	}{
		{NewMob(TypeZombie, 1, 2.5, 64, 3.5, 1), false},
		{NewMob(TypeCow, 1, 2.5, 64, 3.5, 1), false},
		{newTestWarden(), true},
	} {
		if _, ok := (*MobPathScratch)(nil).findPath(w, tc.m.pathFootprint(w), from, to, pathMaxRange*2, 0); ok != tc.cross {
			t.Errorf("%s: path across the rails = %v, want %v", tc.m.Type, ok, tc.cross)
		}
	}
	on := NewMob(TypeZombie, 1, 5.5, 64, 3.5, 1)
	foot := on.pathFootprint(w)
	if foot.railMalus != 0 {
		t.Fatalf("railMalus on a rail = %v, want 0", foot.railMalus)
	}
	if _, ok := (*MobPathScratch)(nil).findPath(w, foot, Waypoint{5, 64, 3}, to, pathMaxRange*2, 0); !ok {
		t.Fatal("a body on a rail finds no path")
	}
	for _, tc := range []struct {
		x     float64
		cross bool
	}{{2.5, false}, {5.5, true}} {
		m := NewMob(TypeZombie, 1, tc.x, 64, 3.5, 1)
		m.OnGround = true
		if _, _, reached := m.createReachingPath(w, 8.5, 64, 3.5); reached != tc.cross {
			t.Errorf("createReachingPath from x=%v across the rails = %v, want %v", tc.x, reached, tc.cross)
		}
	}
}

func TestPositionPathTypeClassifiesTheBlockInTheFeetCell(t *testing.T) {
	stone := defaultState(t, "minecraft:stone")
	for _, c := range []struct {
		block string
		want  int
	}{
		{"minecraft:rail", pathRail},
		{"minecraft:detector_rail", pathRail},
		{"minecraft:cocoa", pathCocoa},
		{"minecraft:powder_snow", pathPowderSnow},
		{"minecraft:pointed_dripstone", pathDamageCautious},
		{"minecraft:cactus", pathDamaging},
		{"minecraft:sweet_berry_bush", pathDamaging},
		{"minecraft:wither_rose", pathDamageCautious},
		{"minecraft:air", pathClear},
	} {
		w := newTestWorld()
		w.set(0, 63, 0, stone)
		w.set(0, 64, 0, defaultState(t, c.block))
		if got := positionPathType(w, 0, 64, 0); got != c.want {
			t.Errorf("%s in the feet cell is path type %d, want %d", c.block, got, c.want)
		}
		w.set(1, 64, 0, defaultState(t, "minecraft:fire"))
		if c.want != pathClear {
			if got := positionPathType(w, 0, 64, 0); got != c.want {
				t.Errorf("%s beside fire is path type %d, want %d", c.block, got, c.want)
			}
		}
	}
	w := newTestWorld()
	w.set(0, 63, 0, stone)
	w.set(1, 64, 0, defaultState(t, "minecraft:pointed_dripstone"))
	if got := positionPathType(w, 0, 64, 0); got != pathDamageCautious {
		t.Errorf("a cell beside dripstone is path type %d, want %d", got, pathDamageCautious)
	}
}

func TestAPathKeepsOutOfPowderSnowBerryBushesAndCactus(t *testing.T) {
	cases := []struct {
		block                string
		zombie, cow, fox, wd bool
	}{
		{"minecraft:powder_snow", false, false, false, true},
		{"minecraft:sweet_berry_bush", false, false, true, true},
		{"minecraft:cactus", false, false, true, true},
	}
	for _, c := range cases {
		state := defaultState(t, c.block)
		w := fireStrip(t, state)
		w.set(5, 64, 0, state)
		for _, k := range []struct {
			name string
			m    *Mob
			want bool
		}{
			{"zombie", NewMob(TypeZombie, 1, 2.5, 64, 3.5, 1), c.zombie},
			{"cow", NewMob(TypeCow, 1, 2.5, 64, 3.5, 1), c.cow},
			{"fox", NewMob(TypeFox, 1, 2.5, 64, 3.5, 1), c.fox},
			{"warden", newTestWarden(), c.wd},
		} {
			if k.name == "warden" {
				k.m.X, k.m.Y, k.m.Z = 2.5, 64, 3.5
			}
			_, ok := (*MobPathScratch)(nil).findPath(w, k.m.pathFootprint(w), Waypoint{2, 64, 3}, Waypoint{8, 64, 3}, pathMaxRange*2, 0)
			if ok != k.want {
				t.Errorf("%s across %s: ok=%v, want %v", k.name, c.block, ok, k.want)
			}
		}
	}

	bush := defaultState(t, "minecraft:sweet_berry_bush")
	w := fireStrip(t, bush)
	zombie := NewMob(TypeZombie, 1, 2.5, 64, 3.5, 1)
	foot := zombie.pathFootprint(w)
	path, ok := (*MobPathScratch)(nil).findPath(w, foot, Waypoint{2, 64, 3}, Waypoint{8, 64, 3}, pathMaxRange*2, 0)
	if !ok {
		t.Fatal("no path through the gap beside the bushes")
	}
	for _, c := range path {
		if c.X == 5 && c.Z != 0 {
			t.Fatalf("path %v crosses the bushes at %v", path, c)
		}
	}
	if got := cellMalus(w, foot, 5, 64, 0); got != 8 {
		t.Errorf("gap cell malus = %v, want 8", got)
	}

	stone := defaultState(t, "minecraft:stone")
	cw := newTestWorld()
	cw.set(0, 63, 0, stone)
	cw.set(1, 64, 0, defaultState(t, "minecraft:cactus"))
	if got := positionPathType(cw, 0, 64, 0); got != pathNearDamaging {
		t.Errorf("cell beside a cactus is path type %d, want %d", got, pathNearDamaging)
	}
	cw.set(-1, 64, 0, defaultState(t, "minecraft:wither_rose"))
	if got := positionPathType(cw, 0, 64, 0); got != pathDamageCautious {
		t.Errorf("cell beside a wither rose and a cactus is path type %d, want %d", got, pathDamageCautious)
	}
	if got := positionPathType(cw, 1, 65, 0); got != pathDamaging {
		t.Errorf("cell on a cactus is path type %d, want %d", got, pathDamaging)
	}
}

func axolotlStride(t *testing.T) footprint {
	t.Helper()
	f := strideOf(t, 0.75, 0.42)
	f.amphibious = true
	return f
}

func TestAPathStepsOntoAFenceOnlyWithPermission(t *testing.T) {
	for _, name := range []string{"oak_fence", "cobblestone_wall", "oak_fence_gate"} {
		for _, overFences := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/overFences=%v", name, overFences), func(t *testing.T) {
				w := newTestWorld()
				floor(w, -25, -25, 25, 25, 63, defaultState(t, "minecraft:stone"))
				for z := int32(-25); z <= 25; z++ {
					w.set(5, 64, z, defaultState(t, "minecraft:"+name))
				}
				foot := footprintOf(1.7, 2.375)
				foot.jumpHeight, foot.overFences = 1.5, overFences
				path, reached := (*MobPathScratch)(nil).findPath(w, foot, Waypoint{2, 64, 0}, Waypoint{8, 64, 0}, pathMaxRange, 0)
				if reached != overFences {
					t.Fatalf("path %v reached=%v, want %v", path, reached, overFences)
				}
				onBarrier := false
				for _, step := range path {
					onBarrier = onBarrier || step.X == 5 && step.Y == 65
					if !traversableAt(w, foot, step.X, step.Y, step.Z) {
						t.Fatalf("path enters an unwalkable cell: %v", step)
					}
				}
				if onBarrier != overFences {
					t.Errorf("path %v steps onto barrier=%v, want %v", path, onBarrier, overFences)
				}
				if !reached && (len(path) == 0 || path[len(path)-1] != (Waypoint{3, 64, 0})) {
					t.Errorf("path %v, want the two-cell body held at the barrier's foot", path)
				}
			})
		}
	}
}

func TestNarrowMobReachesWaypointPerAxis(t *testing.T) {
	m := NewMob(TypeFox, 1, 0.5, 64, 0.5, 1)
	reach := float64(float32(0.75) - float32(m.BbWidth())/2)
	for _, tc := range []struct {
		name   string
		dx, dz float64
		want   bool
	}{
		{"diagonal offset", 0.4, 0.4, true},
		{"negative diagonal offset", -0.4, 0.4, true},
		{"x at limit", reach, 0, false},
		{"z at limit", 0, -reach, false},
		{"just inside", reach - 1e-6, reach - 1e-6, true},
		{"one axis out", 0.1, 0.5, false},
	} {
		if got := m.atWaypoint(tc.dx, tc.dz); got != tc.want {
			t.Errorf("%s: atWaypoint(%v, %v) = %t, want %t", tc.name, tc.dx, tc.dz, got, tc.want)
		}
	}
}
