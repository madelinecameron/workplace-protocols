# Spec

Read this before working on the repo. It says what the project is, who uses
it, what it does, and what it is not. The [README](../README.md) has the
user-facing detail; this file points at the code.

## What it is

A Go module, `github.com/madelinecameron/workplace-protocols`, made of small
packages and one CLI. It gives the tools and AI agents that run across one
person's machines a single shared answer to a few questions:

- Which MCP servers do agents get, and how does each machine reach them?
- Where are the shared services (git remotes, databases, APIs)?
- What is a repository called, across every clone?
- What is an agent called, so messages and logs about it line up?
- How do records in separate systems point at each other?

Servers and services are described in one YAML file, the manifest, which
every machine reads. Agent names come from `WORKPLACE_PROTOCOLS_AGENT`,
repository ids from a git remote or path, and correlation references from
the caller. The manifest holds no secrets: it names environment variables, and the
values come from elsewhere.

## Who uses it

- **Programs written by the owner** import the packages to read the manifest,
  look up services, name agents and repositories, and attach correlation ids.
- **The owner, at a shell**, runs the CLI to check the manifest and to render
  MCP client config for Claude Code and Codex on each machine.
- **AI agents** (Claude Code, Codex) consume the rendered config. They do not
  call this module directly.

The module is public under the MIT license, so others can import it too.

## What it does

| Package | Does | Code |
|---|---|---|
| `discovery` | Loads the manifest from a path, `$WORKPLACE_PROTOCOLS_FILE` or `~/.workplace-protocols/`, or over SSH from a tailnet node tagged `tag:workplace`. Looks up `services` by name. | `discovery/discovery.go` |
| `tools` | Parses the `toolchain` and `mcp` sections (each server is an MCP Registry `server.json`, schema `2025-12-11`, in YAML), validates them, resolves each server to an endpoint for this machine (by tag, OS, role, project), and renders Claude Code JSON and Codex TOML. | `tools/tools.go`, `tools/resolve.go`, `tools/render.go` |
| `sources` | An MCP client over stdio or HTTP that calls only allowlisted tools. By default each must be marked `readOnlyHint: true`; a source with `trust: "grants"` skips that check and the basis is recorded on each tool. Servers that break the rules or can't be reached become blind spots; the rest keep working. | `sources/sources.go`, `sources/config.go` |
| `agentid` | Parses and normalizes agent, human and role addresses (`agent:scout`, `role:owner/acme`), reads `WORKPLACE_PROTOCOLS_AGENT`, and derives fixed-width ids and session ids. | `agentid/agentid.go` |
| `repoid` | One id per repository regardless of SSH/HTTPS form or clone path, when clones share a remote; a repo with no remote is keyed by its path, so its id differs per clone; `PathID` names one checkout on one machine. | `repoid/repoid.go` |
| `protocol` | Correlation ids (`correlationid`, `causationid`, `sessionid`) as CloudEvents attributes, each a `namespace:value` reference, with a JSON Schema. See [protocol.md](protocol.md), and [outcomes.md](outcomes.md) for reading outcomes and evidence across services. | `protocol/` |
| `tailnet` | Parses `tailscale status --json` into nodes with names, tags and online state. | `tailnet/tailnet.go` |
| `internal/idhash` | The 12-hex-char SHA-256 prefix shared by `agentid` and `repoid`. | `internal/idhash/idhash.go` |

The CLI, `cmd/workplace-protocols/main.go`, has four commands:

- `validate` checks the manifest and reports every problem at once.
- `render claude|codex` prints MCP client config. `-role` picks servers for
  the machine's role; `-values` writes environment variable values into the
  config in place of references.
- `servers [-json]` lists the servers this machine gets and how it reaches
  each. Only `-json` adds the variables each needs (`needs`, `claude_needs`).
- `list -json` prints every `mcp` entry, including disabled ones.

Examples in `examples/` are parsed by the tests, so they track the code.

## How to check a change

- `make verify` runs gofmt, `go vet`, `golangci-lint`, `go test ./...` and
  `go build ./...`. Exit 0 means the change is shippable. It writes
  `.verify/summary.md` with a log per step.
- `make verify-full` adds the schema checks CI runs: the protocol fixture
  against `protocol/schema/v2/correlation.schema.json`, and the `server`
  entries under `toolchain.tools` in the example manifest against the MCP
  Registry schema. Entries under `mcp` are not schema-checked. It needs `uvx` and `yq`.

CI (`.github/workflows/test.yml`) runs the same steps as `verify-full`;
`secret-scan.yml` runs gitleaks.

## What it is not

- **Not an installer or deployer.** `role`, `build`, `install_cmd`, `repo`,
  `sha256` and `channel` on a tool are stored and never acted on.
- **Not a secret store.** It names environment variables; where their values
  come from is up to the caller.
- **Not authorization.** Declaring a server, or setting a `correlationid`,
  grants no authority. Receivers authenticate and authorize as usual.
- **Not an MCP server.** It renders config for MCP clients and, in `sources`,
  acts as a read-only MCP client.
- **Not a service.** There is nothing to run or host; it is a library and a
  CLI that read a file.

## Open questions

- Which of the owner's programs import these packages today. The README
  describes consumers generically ("your own tools"); the repo does not name
  them.
- Whether outside users are expected or supported beyond the MIT license and
  `SECURITY.md` ("only the latest release gets fixes").
- Whether a changelog is wanted. `fleet-release.yml` tags a release when a
  `feat` or `fix` changes the CLI, and `release.yml` publishes its binaries.
