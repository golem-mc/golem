# AGENTS.md

Rules for writing code in golem, for coding agents and people alike.
[CONTRIBUTING.md](CONTRIBUTING.md) covers setup and the pull request process.

golem is a Minecraft: Java Edition server for 26.3 (protocol 777), with Bukkit-style plugins
written in Go. The goal is a server a player cannot tell apart from vanilla, written as
simple, fast, idiomatic Go and not as a port of vanilla's Java. Match vanilla in what a player
or a client can observe; everywhere else, write less.

## Where things live

Search these before writing anything new:

- `internal/server`: the game loop, players, mobs and the other entity kinds
- `internal/server/world`: blocks, block ticks, redstone, fluids, light and chunks
- `internal/server/entity`: entity bodies and movement
- `internal/server/command`: commands
- `internal/protocol`: packets
- `registry`: blocks, items, block states and tags; most of it is generated (`*_gen.go`)
- `nbt`: NBT reading and writing
- `plugin`: the plugin API ([docs/plugins.md](docs/plugins.md)). It carries server concerns
  only. Services that plugins share, such as an economy, chat prefixes or permission groups,
  belong in plugins (for example github.com/golem-mc/vault), not in golem.
- `internal/server/servertest`: test helpers. Reuse them instead of writing new fixtures.
- `internal/server/tests/...`: black-box tests. A restructure must keep them passing
  unchanged.
- `tools/`: the reference server, the generators, the probe and the client tools
  ([tools/README.md](tools/README.md))

## Writing code

- Make the smallest change that solves the problem. Don't refactor, rename or tidy unrelated
  code.
- Before writing a function, search for an existing one, then reuse or extend it. Copy the
  nearest example below; if a case doesn't fit it, extend the shared mechanism instead of
  writing a private copy.
- Delete what your change makes obsolete, in the same change.
- A refactor shrinks the code: its production diff is net zero or negative.

Patterns to copy:

- **Entity kinds** are tracked by the generic tracker (`internal/server/tracker.go`): embed
  `bodyTrack[S]` and declare a `trackedKind`. `internal/server/orbs.go` is a small, complete
  example.
- **Synched entity metadata** is declared once, in one table that builds the spawn payload,
  the tick delta and the `/data` write (`mobmeta.go`, `arrowmeta.go`, `minecartmeta.go`).
- **A large tick is phased**: read inputs with no lock held, step under the locks while
  collecting effects into a typed collector, then apply them in a documented order
  (`mobtick.go` + `mobeffects.go`).
- **Item uses on a block** are entries in the ordered table in
  `internal/server/itemuseon.go`.
- **Block state**:
  - read with `registry.StateValue` / `StateBool` / `StateInt`, and write with
    `registry.WithProp` / `WithBool` / `WithInt` / `WithProps`;
  - test membership with `registry.BlocksOf`, a per-block table or `Block.InTag`;
  - never use a map of block names or a name suffix.
- **Items**: compare `registry.Item` constants, test tags with `Item.InTag`, and never
  compare an item's name.
- **Lenient NBT reads** use `nbt.IntField`, `nbt.BoolField` and the other `*Field` readers,
  which floor a fraction like vanilla's `getXOr`. A key vanilla reads through a codec uses
  `nbt.IntValue`, which truncates.
- **Generated tables (`*_gen.go`)** come from a generator in `tools/gen`, never from a hand
  edit. Run `mise run gen` to regenerate and `mise run gen:check` to verify.

## Matching vanilla

The vanilla source is the specification of behaviour, not a design to copy.

- **Match what is observable**:
  - the packets a client receives;
  - saved data;
  - what happens in which game tick, and in which order (redstone updates, entity and block
    ticks);
  - the random draws whose sequence a player or a seed can tell apart;
  - command output.
- **Write the rest the Go way.** Use plain structs, functions and tables, sized for what the
  feature needs:
  - no class hierarchies rebuilt from embedded structs;
  - no getters and setters, factories, builders, visitors or listener chains, because Java
    had them;
  - no Java names, and no one Go file per Java class.

  If vanilla takes ten classes for something a table and a function can do, write the table
  and the function.
- **Be fast:**
  - avoid allocation and map lookups on tick paths;
  - look things up by index or chunk, not by scanning;
  - skip work whose result cannot change.

  Vanilla's algorithm is the minimum standard for correctness, not the target for speed.
- Read the behaviour in the vanilla server of this exact version; never recall it from
  memory. The same goes for packet IDs and field layouts:
  - `mise run reference:setup` fetches the server and a decompiler;
  - `mise run reference:reports` writes the packet IDs and registries;
  - `mise run probe` shows what a server really sends.

  [tools/README.md](tools/README.md) has the details.
- A deliberate difference from vanilla is documented and raised in the pull request, never
  slipped in.
- If you cannot check a change in the real client, say so plainly instead of implying that
  you did.

## Comments

The code is the source of truth. Read the code, not the comments: where they disagree, the
code wins, so fix or delete the comment. Comments go stale and cost every reader tokens and
time, so write none by default. A comment earns its line only for what the code cannot
show, in one short line:

- the vanilla source, as a tag: `// vanilla: ServerExplosion.calculateExplodedPositions`;
- a deliberate difference from vanilla;
- an invariant, a lock order or a trap that the code alone does not reveal;
- the unit of a number, or where a constant comes from.

Never:
- restate or narrate the code;
- explain vanilla's behaviour in prose;
- describe history ("now", "no longer", "fixed");
- name the issue, test or person behind a change.

Doc comments are for the plugin API (`plugin`, `registry`, `nbt`, `app`): one sentence that
starts with the name. Elsewhere, a good name replaces the doc comment. When you change code
under a comment, update or delete the comment.

## Tests

Tests are code we maintain, and every pull request waits for the whole suite, so each test
must earn its place.

- Add at most one test per behaviour change. Extend an existing test that covers the same
  unit before writing a new one, prefer a table-driven test to several near-identical ones,
  and merge duplicates you find.
- Test through the black-box tests in `internal/server/tests/...`. Tests in
  `internal/server/*_test.go` are only for package `server`'s internals.
- Join with `servertest.Join` / `JoinAs` (and `Client.Join` for a second player) and count
  waits in ticks (`HoldTicks`, `RunTicks`, `UntilTicks`, the `*WithinTicks` readers). Hold or
  freeze the loop (`HoldTicks`, `FreezeUntilHeld`) whenever the test counts ticks or reads
  state that changes on its own.
- Keep tests fast:
  - generate only the chunks the assertion needs (an overworld chunk costs about 0.1 s);
  - share the package's generator or fixture;
  - stay well under 10 s, or say in a comment why not.
- Don't test what the types or upstream validation already rule out, and don't mock what you
  can construct cheaply.
- A test that fails only on a busy machine is a flaky test: fix it rather than rerunning it.
- A refactor that must not change the wire proves it with a golden test:
  - add it in the first commit, recorded on unmodified main;
  - keep it byte-identical through the refactor;
  - delete it in the last commit.

## Build and test

Every tool comes through mise (`mise.toml`): run `mise exec -- go ...`, or a task.

```bash
mise exec -- go build ./...
mise exec -- go test ./pkg -run 'TestA|TestB'   # only the new or changed tests
mise run fmt && mise run fix && mise run tidy && mise run lint
mise run test:changed                           # repeat them to catch flakes
```

Don't run the whole suite locally (`mise run test`, `mise run check`); CI runs it on every
pull request.

## Commits and pull requests

Titles follow [Conventional Commits](https://www.conventionalcommits.org), because pull
requests are squash-merged and the release notes are built from them.

- `fix:` a bug a player or plugin can notice; `feat:` new behaviour, a command or plugin API
- `perf:`, `refactor:`, `test:`, `docs:`, `build:`, `ci:` or `chore:` for anything else
- `!` only for a breaking change to the plugin API, the launcher or saved data

Write the summary in lower case and the imperative, and say what changes for a user, e.g.
`fix: keep a sprinting player's hunger in step with vanilla`. Write `Fixes #N` in the body,
never in the title. Don't edit this file or CONTRIBUTING.md unless that is the task.

## Before finishing

Review your own diff:

1. Is there a comment that restates the code or describes the change? Remove it.
2. Is there more than one new test for one behaviour? Merge them.
3. Is there a helper that already exists, or a copy of a pattern above? Use the original.
4. Is there dead code left behind? Delete it.
5. Did you check the behaviour against the vanilla source, not memory? And is the code Go
   written for the feature, not a translation of the Java classes you read?
6. Could the diff be smaller? Make it smaller.
