// Package fleetcli gives a command line tool the fleet's offline probes:
// --version, --version --json and --help (or -h). Call Probe first thing in
// main, before reading configuration or starting anything; see
// docs/cli-contract.md.
package fleetcli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Program describes the tool. Set Version and Revision from the build's
// linker variables; Version defaults to "dev" when the build is unstamped.
type Program struct {
	Name     string
	Version  string // exact release tag or revision pin
	Revision string // optional commit
	Usage    string // printed for --help; starts "usage:" and has a "commands:" section
}

func (p Program) version() string {
	if p.Version == "" {
		return "dev"
	}
	return p.Version
}

// Probe answers the probe arguments. It reports handled=false when args are
// not a probe, and the caller carries on. Otherwise it writes the answer and
// returns the exit code: 0 for a valid probe, 2 for an invalid combination,
// which writes only to stderr.
func (p Program) Probe(args []string, stdout, stderr io.Writer) (code int, handled bool) {
	if len(args) == 0 || !isProbeFlag(args[0]) {
		return 0, false
	}
	var versions, helps, jsons int
	for _, a := range args {
		switch a {
		case "--version", "-version":
			versions++
		case "--help", "-help", "-h":
			helps++
		case "--json":
			jsons++
		default:
			return p.usageError(stderr, fmt.Sprintf("unexpected argument %q with %s", a, args[0])), true
		}
	}
	// Valid: one version flag with at most one --json, or one help flag alone.
	asJSON := jsons == 1
	switch {
	case versions > 0 && helps > 0:
		return p.usageError(stderr, "--version and --help cannot be combined"), true
	case versions > 1 || helps > 1 || jsons > 1:
		return p.usageError(stderr, "each probe flag goes once"), true
	case versions == 0 && helps == 0, helps == 1 && asJSON:
		return p.usageError(stderr, "--json goes with --version"), true
	case helps == 1:
		_, _ = io.WriteString(stdout, p.Usage)
	case asJSON:
		out := struct {
			Name     string `json:"name"`
			Version  string `json:"version"`
			Revision string `json:"revision,omitempty"`
		}{p.Name, p.version(), p.Revision}
		data, _ := json.Marshal(out)
		_, _ = fmt.Fprintf(stdout, "%s\n", data)
	default:
		_, _ = fmt.Fprintf(stdout, "%s %s\n", p.Name, p.version())
	}
	return 0, true
}

func isProbeFlag(a string) bool {
	switch a {
	case "--version", "-version", "--help", "-help", "-h", "--json":
		return true
	}
	return false
}

func (p Program) usageError(stderr io.Writer, msg string) int {
	_, _ = fmt.Fprintf(stderr, "%s: %s\n%s", p.Name, msg, p.Usage)
	if !strings.HasSuffix(p.Usage, "\n") {
		_, _ = fmt.Fprintln(stderr)
	}
	return 2
}
