# CLAUDE.md

Go packages and the `workplace-protocols` CLI. See README.md for what each
package does.

## Set up

Go 1.26 or newer (see `go.mod`). `make verify` also needs `golangci-lint` v2.
`make verify-full` also needs `python3` (3.9+), Node 22.18 or newer (for
TypeScript type stripping), `uvx` (from uv) and `yq`, and network access to
fetch `check-jsonschema` and the MCP Registry schema.

## Build, test, run

| Task | Command |
|---|---|
| Is this change shippable? | `make verify` (format, vet, lint, test, build) |
| Everything CI checks | `make verify-full` (adds the Python and TypeScript client tests and the protocol and MCP Registry schema checks) |
| Tests only | `go test ./...` |
| One test | `go test ./tools -run TestName` |
| Python client tests | `python3 -m unittest discover -s clients/python -p '*_test.py'` |
| TypeScript client tests | `node --test clients/typescript/workplace_protocols.test.ts` |
| Build | `go build ./...` |
| Run the CLI | `go run ./cmd/workplace-protocols -f examples/workplace-protocols.yaml validate` |

Run `make verify` before you commit. It writes `.verify/summary.md` and one log
per step in `.verify/`; on failure, read the log it names. Fix formatting with
`gofmt -w .`.

Other CLI commands: `render claude`, `render codex`, `servers [-json]`,
`list -json`. `go run ./cmd/workplace-protocols -h` lists them with their
flags.

## Do not touch

- **Secrets.** Never put a credential in `examples/` or any manifest. Manifests
  reference secrets as `{name}` variables bound to environment variables (see
  "Secrets" in README.md). CI runs gitleaks over the full history.
- **Generated output.** `.verify/` is written by `make`; it is gitignored.
  `render claude` output (`.mcp.json`) and `render codex` output belong in the
  user's config, not in this repo.
- **The published protocol schema.** `protocol/schema/v2/` is the contract
  other systems validate against, embedded at `protocol.Version`. A breaking
  change needs a new version directory, not an edit to v2.
- **CI config.** `.github/workflows/` pins actions by commit SHA
  and tool versions by number. Change them only when the task is about CI.
