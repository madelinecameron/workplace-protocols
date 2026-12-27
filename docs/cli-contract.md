# Offline CLI contract

A fleet tool answers `--version` and `--help` from its own binary, before it
reads configuration, credentials, stdin or the network, and without writing a
file.

| Arguments | Exit | stdout | stderr |
|---|---|---|---|
| `--version` | 0 | `<name> <version>` and one newline | empty |
| `--version --json` | 0 | one JSON object: `name`, `version` and, when known, `revision`; one newline | empty |
| `--help`, `-h` | 0 | usage with a `commands:` section | empty |
| any other mix of these, or extra arguments after them | 2 | empty | the problem, then the usage |

`-version` and `-help` are accepted as spellings of the long flags, and
`--json` may come before `--version`. A probe is recognised only in the first
argument, so a command's own flags keep their meaning: `workplace-protocols
redact --version` prints the rules version.

## Version and revision

`<version>` is the exact string the build was stamped with: a release tag such
as `v0.4.2`, or a revision pin as written in the manifest. It is never read from
the manifest at run time, so changing the desired pin changes nothing until a
new artifact is built. An unstamped build prints `dev`. `revision` is the
commit, left out when unknown.

Go tools take the release linker variables:

```sh
go build -ldflags "-X main.Version=$TAG -X main.version=$TAG -X main.Revision=$SHA" ./cmd/<name>
```

## Go helper

`github.com/madelinecameron/workplace-protocols/fleetcli` implements the table
above. Call it first in `main`:

```go
p := fleetcli.Program{Name: "tool", Version: Version, Revision: Revision, Usage: usage}
if code, ok := p.Probe(os.Args[1:], os.Stdout, os.Stderr); ok {
	os.Exit(code)
}
```

`Program.Check` runs the conformance cases against any `fleetcli.Runner`.
`fleetcli.ExecRunner{Path: "dist/tool"}.Run` runs a built artifact with an empty
home and working directory, a closed stdin, a five second limit and a check that
it wrote nothing. Release CI for a consumer calls it from a Go test with the
version and revision it stamped. The helper is released with the repository's
tags; consumers `go get` the tag.

## Scripts

A script follows the same table: handle the probe in its first lines, before
sourcing configuration or touching the network, print `<name> <version>` from a
value stamped when the script is published (`dev` when unstamped), and send
usage errors to stderr with exit 2. The conformance cases above apply to it
through `ExecRunner`.
