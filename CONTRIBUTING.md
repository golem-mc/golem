# Contributing to golem

Thanks for wanting to help. golem is a Minecraft: Java Edition server written
from scratch in Go. Its goal is a server that a vanilla client cannot tell
apart from the vanilla one, plus Bukkit-style plugins written in Go. It
implements exactly one Minecraft version at a time (currently 26.3), so
"matches vanilla" always means that version. golem matches what a player or a
client can observe, but it is not a port of vanilla's Java: the code is meant
to be simple, fast, idiomatic Go.

The rules for the code itself (where things live, the patterns to copy,
comments and tests) are in [AGENTS.md](AGENTS.md). They are written for
coding agents and apply to everyone.

## Setup

The toolchain (Go, golangci-lint, gotestsum) is managed by
[mise](https://mise.jdx.dev/); nothing else has to be installed by hand.

```bash
mise install
mise run dev      # run the server from source
```

Run Go through mise (`mise exec -- go build ./...`) so you get the pinned Go
version. [tools/README.md](tools/README.md) describes the development tools.

## Before you open a pull request

Run the cheap checks:

```bash
mise run fmt && mise run fix && mise run tidy
mise run build
mise run lint
```

`fmt:check`, `fix:check` and `tidy:check` only verify, which is what CI runs.
If you touched the example plugin, `mise run examples:build` builds it.

For tests, run the ones you added or changed, then repeat them to catch flakes:

```bash
mise exec -- go test ./internal/server/tests/... -run 'TestA|TestB'
mise run test:changed
```

There is no need to run the whole suite locally (`mise run test` and
`mise run check` do); CI runs it on every pull request, alongside the Build,
Lint, Fix, Format and Tidy jobs.

Tests have to be cheap, because every pull request waits for the whole suite;
[AGENTS.md](AGENTS.md#tests) says how to keep them so.

## Matching vanilla

Do not write packet IDs or field layouts from memory; they change between
Minecraft versions. Read them from the vanilla server of this exact version:

```bash
mise run reference:setup      # vanilla server, client jar and decompiler
mise run reference:reports    # packet IDs and registries under reference-server/
mise run probe 127.0.0.1:25565
```

`reference:reports` writes every packet ID, and the decompiler gives you the
`Clientbound...Packet` and `Serverbound...Packet` classes with their fields.
The probe logs in, transcribes every packet and prints `leftover=N` for each;
run it against the vanilla server (`mise run reference:run`) and then against
golem and compare. For anything a player can see, also check it in the real
client with `mise run client:setup` and `client:run`; see
[tools/README.md](tools/README.md). Minecraft is not free, so use the client
only with a copy of the game you own.

Where golem deliberately differs from vanilla, the difference is documented
(for example `/help` is Bukkit's paged help, described in
[docs/plugins.md](docs/plugins.md)). If you think a deviation is warranted,
raise it in the pull request instead of slipping it in.

## Plugins

The public API is the packages `plugin`, `registry`, `nbt`, `app` and
`plugintest`; everything else is under `internal/` and is not an API. A plugin
may import only `plugin`, `registry` and `nbt` (and `plugintest` in its tests).
See [docs/plugins.md](docs/plugins.md) for the guide and
[examples/plugins/hello](examples/plugins/hello) for a complete plugin. The
example is a module of its own, which is why it has separate build and tidy
steps.

## Commit messages and pull requests

Commit messages and pull request titles follow
[Conventional Commits](https://www.conventionalcommits.org): a type, an
optional scope, and a short summary in the imperative.

```
feat: add the /tick command
fix(launcher): keep launcher.json pinned after an update
docs: explain local plugin directories
```

Use `feat` for new behaviour, `fix` for a bug fix, and `docs`, `test`,
`refactor`, `perf`, `build`, `ci` or `chore` for the rest. Mark a breaking
change with `!` after the type (`feat!: ...`) and explain it in a
`BREAKING CHANGE:` footer. Pull requests are squash-merged with their title as
the commit message, so CI checks the title, and the release notes and
`CHANGELOG.md` are made from these messages.

- Keep them small and focused: one behaviour or one fix, with its tests.
- Say what you verified and how: which tests, whether you compared against the
  vanilla server with the probe, and whether you looked at it in the real
  client. If something could not be checked in a real client, say so plainly
  rather than implying it was.
- Mention any deliberate difference from vanilla.

## License

By contributing you agree that your contribution is licensed under the
[MIT License](LICENSE). Data taken from Minecraft itself, such as structure
templates, translation strings and generated tables, belongs to Mojang and is
not covered by it.
