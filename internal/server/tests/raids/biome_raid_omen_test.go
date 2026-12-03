package raids

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/registry"
)

// TestBiomeRaidOmen checks that CAN_START_RAID is evaluated at the stored Raid
// Omen position's biome rather than the dimension default or the player's
// position when the omen expires.
// vanilla: Raids.createOrExtendRaid, EnvironmentAttributes.CAN_START_RAID
func TestBiomeRaidOmen(t *testing.T) {
	// Pack biome tables are process-wide.
	t.Cleanup(func() {
		entity.ApplyPackBiomeSpawns(nil)
		registry.ApplyPackBiomeClimates(nil)
		registry.ApplyPackBiomeEnvAttributes(nil)
		registry.ApplyPackRegistries(nil)
	})

	cfg := servertest.HostileTestConfig()
	cfg.ViewDistance, cfg.SimulationDistance = config.MinDistance, config.MinDistance
	cfg.LevelName = t.TempDir()
	pack := filepath.Join(cfg.LevelName, "datapacks", "raid_biomes")
	for file, body := range map[string]string{
		"pack.mcmeta": `{"pack":{"description":"Biome raid overrides"}}`,
		"data/minecraft/worldgen/biome/plains.json": `{
			"has_precipitation": true,
			"temperature": 0.8,
			"downfall": 0.4,
			"attributes": {"minecraft:gameplay/can_start_raid": false}
		}`,
		"data/minecraft/worldgen/biome/desert.json": `{
			"has_precipitation": false,
			"temperature": 2.0,
			"downfall": 0.0,
			"attributes": {"minecraft:gameplay/can_start_raid": true}
		}`,
	} {
		path := filepath.Join(pack, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	srv, c := servertest.Join(t, cfg, "Hero", servertest.OpsListing(t, "Hero"))
	srv.SetDifficulty(rules.DifficultyNormal)
	servertest.HoldTicks(t, srv)

	pos := srv.PlayerPosition("Hero")
	originX, y, originZ := int32(pos.X), int32(pos.Y), int32(pos.Z)
	bell := [3]int32{originX + 3, y, originZ}
	if !srv.SetBlock(bell[0], bell[1], bell[2], registry.MustState("minecraft:bell", nil)) {
		t.Fatalf("the bell was not placed")
	}
	spawnVillager(t, srv, bell)

	awayX := originX + 16
	fillRegion := func(x1, x2 int32, biome string) {
		t.Helper()
		c.ChatCommand(fmt.Sprintf("fillbiome %d %d %d %d %d %d %s", x1, y-4, originZ-4, x2, y+7, originZ+7, biome))
		c.Settle()
	}
	moveTo := func(x int32) {
		t.Helper()
		cur := srv.PlayerPosition("Hero").X
		target := float64(x) + 0.5
		// Step in small hops so movement validation accepts the move.
		for cur != target {
			step := target - cur
			if step > 4 {
				step = 4
			} else if step < -4 {
				step = -4
			}
			cur += step
			c.FacePlayer(cur, float64(y), float64(originZ)+0.5, 0, 0)
			c.Settle()
		}
		if got := int32(srv.PlayerPosition("Hero").X); got != x {
			t.Fatalf("player x = %d, want %d", got, x)
		}
	}

	// Trigger Raid Omen in the disabled village (plains), then move into the
	// enabled biome (desert) before expiration: no raid may start.
	fillRegion(originX-4, originX+7, "minecraft:plains")
	fillRegion(awayX-4, awayX+7, "minecraft:desert")
	if got := srv.OverworldNoiseBiomeAt(originX, y, originZ); got != "minecraft:plains" {
		t.Fatalf("village biome = %s, want minecraft:plains", got)
	}
	if got := srv.OverworldNoiseBiomeAt(awayX, y, originZ); got != "minecraft:desert" {
		t.Fatalf("away biome = %s, want minecraft:desert", got)
	}

	moveTo(originX)
	srv.GiveEffect("Hero", "minecraft:bad_omen", 100000, 0, true)
	run(c, srv, 2)
	if _, _, ok := srv.PlayerEffect("Hero", "minecraft:raid_omen"); !ok {
		t.Fatalf("bad omen did not become raid omen in the disabled village")
	}
	moveTo(awayX)
	run(c, srv, 601)
	if _, _, ok := srv.PlayerEffect("Hero", "minecraft:raid_omen"); ok {
		t.Fatalf("raid omen did not expire")
	}
	if raids := srv.Raids(); len(raids) != 0 {
		t.Fatalf("raids after omen in disabled village = %+v, want none", raids)
	}

	// Reverse the two biomes: trigger Raid Omen in the enabled village
	// (desert), then move into the disabled biome (plains) before expiration.
	// One raid must start at the saved village.
	fillRegion(originX-4, originX+7, "minecraft:desert")
	fillRegion(awayX-4, awayX+7, "minecraft:plains")
	if got := srv.OverworldNoiseBiomeAt(originX, y, originZ); got != "minecraft:desert" {
		t.Fatalf("reversed village biome = %s, want minecraft:desert", got)
	}
	if got := srv.OverworldNoiseBiomeAt(awayX, y, originZ); got != "minecraft:plains" {
		t.Fatalf("reversed away biome = %s, want minecraft:plains", got)
	}

	moveTo(originX)
	srv.GiveEffect("Hero", "minecraft:bad_omen", 100000, 0, true)
	run(c, srv, 2)
	if _, _, ok := srv.PlayerEffect("Hero", "minecraft:raid_omen"); !ok {
		t.Fatalf("bad omen did not become raid omen in the enabled village")
	}
	moveTo(awayX)
	run(c, srv, 601)
	if _, _, ok := srv.PlayerEffect("Hero", "minecraft:raid_omen"); ok {
		t.Fatalf("raid omen did not expire in reversed case")
	}
	raids := srv.Raids()
	if len(raids) != 1 {
		t.Fatalf("raids after omen in enabled village = %d, want 1", len(raids))
	}
	if r := raids[0]; r.X != int(bell[0]) || r.Y != int(bell[1]) || r.Z != int(bell[2]) {
		t.Fatalf("raid center = (%d,%d,%d), want saved village bell (%d,%d,%d)", r.X, r.Y, r.Z, bell[0], bell[1], bell[2])
	}
}
