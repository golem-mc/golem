package entities

import (
	"maps"
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/nbt"
)

func TestSavedEntityDataMatchesVanilla(t *testing.T) {
	t.Parallel()
	srv, _ := joinMannequinOp(t, "SavedData")
	srv.RunLine("setblock 3 65 3 oak_fence")

	for _, kind := range []string{"end_crystal", "leash_knot"} {
		t.Run(kind, func(t *testing.T) {
			srv.RunLine("summon " + kind + ` 3.5 65 3.5 {NoGravity:1b,Silent:1b,Tags:["gravity"]}`)
			got := savedEntityData(t, srv, "@e[type="+kind+",tag=gravity,limit=1]")
			if gravity, _ := nbt.Get[nbt.Byte](got, "NoGravity"); gravity != 1 {
				t.Errorf("NoGravity = %v, want 1b", got["NoGravity"])
			}
		})
	}

	for _, kind := range []string{"slime", "magma_cube"} {
		t.Run(kind, func(t *testing.T) {
			srv.RunLine("summon " + kind + ` 5.5 65 5.5 {NoAI:1b,NoGravity:1b,Silent:1b,Size:3,Tags:["cube"]}`)
			want := map[string]float64{
				"minecraft:attack_damage":  4,
				"minecraft:movement_speed": 0.6000000238418579,
				"minecraft:max_health":     16,
			}
			if kind == "magma_cube" {
				want["minecraft:armor"] = 12
			}
			checkSavedAttributeBases(t, srv, "@e[type="+kind+",tag=cube,limit=1]", want)
		})
	}

	t.Run("zombie_villager", func(t *testing.T) {
		srv.RunLine(`summon zombie_villager 7.5 65 7.5 {NoAI:1b,NoGravity:1b,Silent:1b,Tags:["no_gossips"]}`)
		srv.RunLine(`summon zombie_villager 8.5 65 8.5 {NoAI:1b,NoGravity:1b,Silent:1b,Tags:["empty_gossips"],Gossips:[]}`)
		if got := savedEntityData(t, srv, "@e[tag=no_gossips,limit=1]"); got["Gossips"] != nil {
			t.Errorf("Gossips = %v, want an absent key", got["Gossips"])
		}
		got := savedEntityData(t, srv, "@e[tag=empty_gossips,limit=1]")
		if list, ok := nbt.Get[nbt.List](got, "Gossips"); !ok || len(list.Items) != 0 {
			t.Errorf("Gossips = %v, want an empty list", got["Gossips"])
		}
	})

	t.Run("first_tick", func(t *testing.T) {
		srv.RunLine(`summon ender_dragon 9.5 65 9.5 {NoAI:1b,NoGravity:1b,Silent:1b,Tags:["dragon"]}`)
		srv.RunLine(`summon mannequin 11.5 65 11.5 {NoGravity:1b,Silent:1b,Tags:["mannequin"]}`)
		checkSavedAttributeBases(t, srv, "@e[tag=dragon,limit=1]", nil)
		checkSavedAttributeBases(t, srv, "@e[tag=mannequin,limit=1]", nil)
		servertest.RunTicks(t, srv, 1)
		checkSavedAttributeBases(t, srv, "@e[tag=dragon,limit=1]", nil)
		checkSavedAttributeBases(t, srv, "@e[tag=mannequin,limit=1]", map[string]float64{"minecraft:movement_speed": 0.7})
	})
}

func savedEntityData(t *testing.T, srv *server.Server, selector string) nbt.Compound {
	t.Helper()
	for _, text := range srv.RunLine("data get entity " + selector) {
		if text.Translate != "commands.data.entity.query" || len(text.With) != 2 {
			continue
		}
		tag, err := nbt.ParseSNBT(text.With[1].Plain())
		if err != nil {
			t.Fatalf("parse saved data for %s: %v", selector, err)
		}
		return tag
	}
	t.Fatalf("no entity data for %s", selector)
	return nil
}

func checkSavedAttributeBases(t *testing.T, srv *server.Server, selector string, want map[string]float64) {
	t.Helper()
	tag := savedEntityData(t, srv, selector)
	list, ok := nbt.Get[nbt.List](tag, "attributes")
	if !ok {
		t.Fatalf("%s has no attributes list", selector)
	}
	got := make(map[string]float64)
	for _, item := range list.Items {
		entry, _ := nbt.CompoundView(item)
		id, hasID := nbt.Get[nbt.String](entry, "id")
		base, hasBase := nbt.Get[nbt.Double](entry, "base")
		if !hasID || !hasBase {
			t.Fatalf("%s has an invalid attribute entry %v", selector, item)
		}
		got[string(id)] = float64(base)
	}
	if len(list.Items) != len(want) || !maps.Equal(got, want) {
		t.Errorf("%s attributes = %v, want %v", selector, got, want)
	}
}
