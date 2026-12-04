package commands

import (
	"strings"
	"testing"

	"github.com/golem-mc/golem/internal/config"
	"github.com/golem-mc/golem/internal/server/servertest"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

// vanilla: NbtPathArgument.NbtPath.insert, ListTag.addTag
func TestStorageSingleTargetListEdits(t *testing.T) {
	c := dataWorld(t, "Tester")
	const id = "test:lists"
	modify := func(edit string) {
		c.ChatCommand("data modify storage " + id + " " + edit)
		c.ExpectCommandFeedback("commands.data.storage.modified", id)
	}
	get := func(path, want string) {
		c.ChatCommand("data get storage " + id + " " + path)
		c.ExpectCommandFeedback("commands.data.storage.query", id, want)
	}
	c.ChatCommand(`data merge storage test:lists {queue:{list:[{a:1}]},typed:[I;1]}`)
	c.ExpectCommandFeedback("commands.data.storage.modified", id)
	c.ChatCommand("data get storage test:lists queue.list")
	before := c.NextSystemChat()
	modify("prior set from storage test:lists queue.list")

	modify("queue.list append value {a:2}")
	get("queue.list", "[{a: 1}, {a: 2}]")
	get("prior", "[{a: 1}]")
	const query = "commands.data.storage.query"
	servertest.CheckCommandFeedback(t, before, query, servertest.FeedbackArgsForTest(query, []string{id, "[{a: 1}]"})...)
	modify("queue.list prepend value {a:0}")
	get("queue.list", "[{a: 0}, {a: 1}, {a: 2}]")
	modify("queue.list insert -2 value {a:3}")
	const inserted = "[{a: 0}, {a: 1}, {a: 3}, {a: 2}]"
	get("queue.list", inserted)
	c.ChatCommand("data modify storage test:lists queue.list insert 5 value {a:4}")
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.modify.invalid_index", "5"))
	get("queue.list", inserted)

	modify(`queue.list append value "mixed"`)
	get("queue.list", `[{a: 0}, {a: 1}, {a: 3}, {a: 2}, "mixed"]`)
	c.ChatCommand(`data modify storage test:lists typed append value "wrong"`)
	c.ExpectCommandFailure(servertest.CommandErrorMessageForTest("commands.data.merge.failed"))
	get("typed", "[I; 1]")
	c.ChatCommand("data remove storage test:lists queue.list[-1]")
	c.ExpectCommandFeedback("commands.data.storage.modified", id)
	get("queue.list", inserted)

	modify("queue.list[-1] set value {a:8}")
	get("queue.list", "[{a: 0}, {a: 1}, {a: 3}, {a: 8}]")
	c.ChatCommand("execute store result storage test:lists queue.list[0].a int 2 run data get storage test:lists queue.list[-1].a")
	c.ExpectCommandFeedback("commands.data.storage.query", id, "8")
	const stored = "[{a: 16}, {a: 1}, {a: 3}, {a: 8}]"
	get("queue.list", stored)
	c.ChatCommand("execute store result storage test:lists queue.list[5].a int 4 run data get storage test:lists queue.list[-1].a")
	c.ExpectCommandFeedback("commands.data.storage.query", id, "8")
	get("queue.list", stored)
	c.Disconnect()
}

func TestStorageListEditsAvoidCopyingEntries(t *testing.T) {
	srv, _ := startFunctionServerWith(t, t.TempDir(), nil, nil)
	servertest.HoldTicks(t, srv)
	const entries = 256
	initial := `data merge storage test:lists {list:[` + strings.Repeat(`{a:1},`, entries-1) + `{a:1}]}`
	if feedback := srv.RunRconLine(initial); len(feedback) != 1 || feedback[0].Translate != "commands.data.storage.modified" {
		t.Fatalf("populate storage: %+v", feedback)
	}
	for _, commands := range [][]string{
		{"data modify storage test:lists list append value {a:2}", "data remove storage test:lists list[-1]"},
		{
			"execute store result storage test:lists list[0].a int 2 run data get storage test:lists list[-1].a",
			"execute store result storage test:lists list[0].a int 1 run data get storage test:lists list[-1].a",
		},
		{"data modify storage test:lists list[0].a set value 2", "data modify storage test:lists list[0].a set value 1"},
	} {
		allocs := testing.AllocsPerRun(5, func() {
			for _, cmd := range commands {
				srv.RunRconLine(cmd)
			}
		})
		if allocs >= entries {
			t.Errorf("%q allocated %.0f times for a %d-entry list", commands, allocs, entries)
		}
	}
}

// vanilla: DataCommands.manipulateData
func TestStoragePathRefusalsDiscardEdits(t *testing.T) {
	root := t.TempDir()
	srv, _ := startFunctionServerWith(t, t.TempDir(), nil, func(cfg *config.Config) {
		cfg.LevelName = root
	})
	servertest.HoldTicks(t, srv)
	wantSaved := map[string]nbt.Compound{}
	for _, tc := range []struct {
		name, initial, edit, refusal string
	}{
		{"partial_insert", `{rows:[[1,2],[1]]}`, `rows[] insert 2 value 9`, "commands.data.modify.invalid_index"},
		{"created_list", `{rows:[{v:[1,2]},{}]}`, `rows[].v insert 2 value 9`, "commands.data.modify.invalid_index"},
		{"partial_append", `{rows:[{v:[1]},{v:2}]}`, `rows[].v append value 9`, "commands.data.modify.expected_list"},
		{"partial_merge", `{rows:[{v:{a:1}},{v:2}]}`, `rows[].v merge value {b:2}`, "commands.data.modify.expected_object"},
		{"created_compound", `{rows:[{},{v:2}]}`, `rows[].v merge value {b:2}`, "commands.data.modify.expected_object"},
		{"created_root_key", `{guard:1}`, `missing.rows insert 2 value 9`, "commands.data.modify.invalid_index"},
		{"created_parent_no_change", `{guard:1}`, `missing.rows[1] set value 9`, "commands.data.merge.failed"},
		{"matching_root", `{guard:1,rows:[[1,2],[1]]}`, `{guard:1}.rows[] insert 2 value 9`, "commands.data.modify.invalid_index"},
		{"mismatching_root", `{guard:1,rows:[[1,2],[1]]}`, `{guard:2}.rows[] insert 2 value 9`, "arguments.nbtpath.nothing_found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "t:" + tc.name
			initial, err := nbt.ParseSNBT(tc.initial)
			if err != nil {
				t.Fatal(err)
			}
			wantSaved[id] = initial
			if feedback := srv.RunRconLine("data merge storage " + id + " " + tc.initial); len(feedback) != 1 || feedback[0].Translate != "commands.data.storage.modified" {
				t.Fatalf("populate: %+v", feedback)
			}
			before := srv.RunRconLine("data get storage " + id)[0].With[1].Plain()
			if feedback := srv.RunRconLine("data modify storage " + id + " " + tc.edit); len(feedback) != 1 || feedback[0].Color != "red" || len(feedback[0].Extra) == 0 || feedback[0].Extra[0].Translate != tc.refusal {
				t.Fatalf("refusal: %+v, want %s", feedback, tc.refusal)
			}
			feedback := srv.RunRconLine("data get storage " + id)
			if len(feedback) != 1 || len(feedback[0].With) != 2 {
				t.Fatalf("query: %+v", feedback)
			}
			if got := feedback[0].With[1].Plain(); got != before {
				t.Errorf("storage after refusal = %s, want %s", got, before)
			}
		})
	}
	// Another successful write must not persist any of the refused edits.
	srv.RunRconLine(`data modify storage t:other v set value 1`)
	srv.Shutdown()
	stored := world.NewCommandStorages(root)
	for id, want := range wantSaved {
		stored.Read(id, func(got nbt.CompoundTag) {
			if !nbt.Equal(got, want) {
				t.Errorf("saved %s = %s, want %s", id, nbt.Stringify(got), nbt.Stringify(want))
			}
		})
	}
}
