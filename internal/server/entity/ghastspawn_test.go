package entity

import (
	"math/rand"
	"slices"
	"testing"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type fortressTestWorld struct {
	spawnTestWorld
	inBounds, inPiece bool
}

func (w fortressTestWorld) FortressAt(x, y, z int32) (bool, bool) { return w.inBounds, w.inPiece }

func netherSpawnWorld(t *testing.T) spawnTestWorld {
	t.Helper()
	w := newSpawnTestWorld()
	w.dimension = world.NetherName
	w.biomeName = "minecraft:nether_wastes"
	w.groundAt(t, 10, 63, 10)
	w.blockLights[[3]int32{10, 64, 10}] = 15
	return w
}

func TestBlazesSpawnInLightAndGhastsOnOneRollInTwenty(t *testing.T) {
	w := netherSpawnWorld(t)
	rng := rand.New(rand.NewSource(1))
	if !validSpawnPositionAt(w, GoDice{rng}, TypeBlaze, 10.5, 64, 10.5, 100, CategoryMonster) {
		t.Error("a blaze was refused in block light 15, vanilla has no light check")
	}
	if validSpawnPositionAt(w, GoDice{rng}, TypeZombie, 10.5, 64, 10.5, 100, CategoryMonster) {
		t.Error("a zombie spawned in block light 15")
	}
	const trials = 4000
	passed := 0
	for range trials {
		if validSpawnPositionAt(w, GoDice{rng}, TypeGhast, 10.5, 64, 10.5, 100, CategoryMonster) {
			passed++
		}
	}
	if passed < trials/20*7/10 || passed > trials/20*13/10 {
		t.Errorf("%d of %d ghast rolls passed, want about one in twenty", passed, trials)
	}
	if got := maxSpawnClusterSize(TypeGhast); got != 1 {
		t.Errorf("the ghast cluster size = %d, want 1", got)
	}
}

func TestAFortressPieceSpawnsTheFortressList(t *testing.T) {
	base := netherSpawnWorld(t)
	list := func(w SpawnWorld) []spawnData {
		ctx := naturalSpawnContext{w: w}
		return ctx.listAt(10, 64, 10, CategoryMonster, w.Biome(10, 64, 10)).entries
	}
	inList := func(w SpawnWorld, mob MobType) bool {
		for _, d := range list(w) {
			if d.mob == mob {
				return true
			}
		}
		return false
	}
	piece := fortressTestWorld{spawnTestWorld: base, inBounds: true, inPiece: true}
	if !inList(piece, TypeWitherSkeleton) {
		t.Error("a piece of the fortress does not list the wither skeleton")
	}
	bounds := fortressTestWorld{spawnTestWorld: netherSpawnWorld(t), inBounds: true}
	if inList(bounds, TypeWitherSkeleton) {
		t.Error("the fortress's bounds over stone list the wither skeleton")
	}
	bricks := fortressTestWorld{spawnTestWorld: netherSpawnWorld(t), inBounds: true}
	bricks.set(10, 63, 10, defaultState(t, "minecraft:nether_bricks"))
	if !inList(bricks, TypeWitherSkeleton) {
		t.Error("nether bricks inside the fortress's bounds do not list the wither skeleton")
	}
	if inList(base, TypeWitherSkeleton) {
		t.Error("a nether wastes position outside a fortress lists the wither skeleton")
	}
	data := fortressEnemies[2]
	if !slices.Contains(list(piece), data) {
		t.Error("the fortress's entry is refused inside the fortress")
	}
	if slices.Contains(list(base), data) {
		t.Error("the fortress's entry is allowed outside the fortress")
	}
}

func TestOnlyAPlayersFireballHurtsAGhastAndItKillsAndDropsTheDisc(t *testing.T) {
	m := NewMob(TypeGhast, 1, 0.5, 64, 0.5, 1)
	if hurt := m.HurtVia(6, rules.DamageTypeFireball, HurtSource{ID: 9, Living: true}, uuid.Nil, -1, 0, nil); hurt.Accepted || m.Health != 10 {
		t.Fatalf("a mob's fireball hurt a ghast: landed %v health %v", hurt.Accepted, m.Health)
	}
	if hurt := m.HurtByReflectedFireball(1, 0, HurtSource{ID: 7, Living: true, Player: true}); !hurt.Accepted || m.Health != 0 {
		t.Fatalf("a reflected fireball left the ghast landed %v health %v", hurt.Accepted, m.Health)
	}
	killer := rules.LootKiller{Weapon: rules.LootTool{Item: "minecraft:iron_sword"}}
	discs := 0
	for seed := range 20 {
		g := NewMob(TypeGhast, 1, 0.5, 64, 0.5, int64(seed))
		g.HurtByReflectedFireball(1, 0, HurtSource{ID: 7, Living: true, Player: true})
		for _, stack := range g.RollDrops(killer, rules.LevelAt(stubLevelWorld{}, nil, 0, 64, 0)) {
			if name, _ := registry.ItemName(stack.ItemID); name == "minecraft:music_disc_tears" {
				discs++
			}
		}
	}
	if discs != 20 {
		t.Errorf("%d discs from 20 reflected kills, want 20", discs)
	}
	bare := rules.LootKiller{Player: true}
	g := NewMob(TypeGhast, 1, 0.5, 64, 0.5, 1)
	g.HurtByReflectedFireball(1, 0, HurtSource{ID: 7, Living: true, Player: true})
	found := false
	for _, stack := range g.RollDrops(bare, rules.LevelAt(stubLevelWorld{}, nil, 0, 64, 0)) {
		if name, _ := registry.ItemName(stack.ItemID); name == "minecraft:music_disc_tears" {
			found = true
		}
	}
	if !found {
		t.Error("a bare-handed player's reflected kill dropped no disc")
	}
}

type stubLevelWorld struct{}

func (stubLevelWorld) IsRaining() bool                                            { return false }
func (stubLevelWorld) IsThundering() bool                                         { return false }
func (stubLevelWorld) ClockTime(string) (worldAge, total int64, ok bool)          { return 0, 0, false }
func (stubLevelWorld) EnvironmentFloat(string, float64, float64, float64) float32 { return 0 }

func (stubLevelWorld) EnvironmentColor(string, float64, float64, float64) registry.EnvColor {
	return registry.EnvColor{}
}
