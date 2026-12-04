# bigbang-cli

`bigbang` is a command line tool and MCP server that lets AI agents search the shop
[bigbang.rs](https://www.bigbang.rs) (computers, phones, TVs, appliances). It finds
products by name or by specification and budget, and shows prices in RSD, specs, stock
and links. It reads the public site only (GET requests, rate limited). It also ships as
a Claude Code plugin: a skill plus the MCP server.

Output is JSON by default (for agents). Use `--format text` for a table for people.

## Install

The `bigbang` binary must be on your `PATH`.

- Release binary: download the archive for your system from the
  [releases](https://github.com/dusansimic/bigbang-cli/releases) page,
  check it with `checksums.txt`, and put `bigbang` in a directory on your `PATH`.
  Platforms:
  - linux: amd64, arm64, 386, armv6, armv7, riscv64, ppc64le, s390x
  - darwin: amd64, arm64
  - windows: amd64, arm64, 386 (zip archive)
  - freebsd: amd64, arm64

  The binaries are static. They need no libc or other system library.
  Linux and macOS archives are `tar.gz`. Windows archives are `zip`.
- From source (Go 1.26):

  ```sh
  go install github.com/dusansimic/bigbang-cli/cmd/bigbang@latest
  ```

## Use with Claude Code

Plugin (skill + MCP server):

```text
/plugin marketplace add dusansimic/bigbang-cli
/plugin install bigbang@bigbang-cli
/bigbang:search cheapest 27-inch 144 Hz monitor
```

Without the plugin, install the skill only. It uses the CLI through the Bash tool:

```sh
bigbang skill install            # writes ~/.claude/skills/bigbang/SKILL.md (--dir, --force)
```

Then use `/bigbang cheapest 27-inch 144 Hz monitor`.

MCP server only, for any MCP client:

```sh
claude mcp add bigbang -- bigbang mcp
```

The six tools are `search`, `categories`, `facets`, `browse`, `product` and `compare`.

## CLI examples

```sh
bigbang search iphone 17                                  # brand or model
bigbang categories --find monitor                         # find a category slug
bigbang facets monitori                                   # filters and price range
bigbang browse monitori --sort price-asc --min-price 20000 --max-price 45000 \
  --filter "Proizvođač=ASUS"                              # specs and budget
bigbang product 354097                                    # details, stock, price
bigbang compare 354097 293933                             # specs side by side
bigbang browse laptopovi --sort price-asc --format text   # table for people
```

Errors are JSON on stderr: `{"error": {"code", "message", "candidates"}}`. Exit code 1 is
bad input, 2 is a site problem, 130 is an interrupt. Global flags: `--format`, `--rps`,
`--cache-dir`, `--no-cache`, `--user-agent`, `--base-url`. Category data is cached for
24 hours; prices are never cached.

## Development

Tools are managed with [mise](https://mise.jdx.dev). Run `mise install`, then:

| Task | What it does |
| --- | --- |
| `mise run build` | Build `bin/bigbang` |
| `mise run lint` | golangci-lint, `go mod tidy` check, skill copy check, `claude plugin validate` |
| `mise run fmt` | Format code |
| `mise run test` | Unit + integration + e2e |
| `mise run fixtures` | Download fresh HTML fixtures into `testdata/fixtures` |
| `mise run fakesite` | Run the fixture replay server |
| `mise run release:snapshot` | Build all 15 release binaries and archives into `dist/` (no publish) |
| `mise run release:check` | Snapshot build, `goreleaser check`, and static link check of every binary |

If you change `skills/search/SKILL.md`, run `go generate ./...`. It updates the embedded
copy in `internal/skillfiles`.

| Level | Command | Real parts | Fake parts |
| --- | --- | --- | --- |
| Unit | `mise run test:unit` | one package | fixtures, httptest |
| Integration | `mise run test:integration` | client to service | fakesite in process |
| E2E | `mise run test:e2e` | built binary, CLI + MCP + skill install | fakesite process |
| Live | `mise run test:live` | everything, real bigbang.rs | nothing |
| Agent | `mise run test:agent` | Claude Code + plugin + real site | nothing (needs `ANTHROPIC_API_KEY`, costs money) |

The fakesite replays saved pages and supports fault injection (`--fault 429-once|503|challenge|slow`).
After a site change, run `mise run fixtures`, then the tests, and review the diff.

## CI

- `ci.yml` (pull request, main): lint, unit (ubuntu + macos), integration, e2e, and
  `release-check`. The `release-check` job builds all 15 binaries and checks that they are static.
- `live.yml`: nightly check against the real site. A failure opens or updates the issue
  "Live site check failing". Also runs on pull requests with the label `live-test`.
- `agent-e2e.yml`: manual, and part of the release. Claude Code runs three prompts with the
  plugin. If `ANTHROPIC_API_KEY` is not set, it prints a warning and skips (it does not fail).
- `release.yml`: on tag `v*`. Runs ci and agent e2e, then goreleaser publishes the binaries.
  The version in `.claude-plugin/plugin.json` must equal the tag. A last step checks that the
  release has at least 16 assets (15 archives and `checksums.txt`).

## License

BSD 2-Clause. See [LICENSE](LICENSE).
