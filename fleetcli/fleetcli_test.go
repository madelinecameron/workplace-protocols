package fleetcli_test

import (
	"bytes"
	"testing"

	"github.com/madelinecameron/workplace-protocols/fleetcli"
)

const usage = "usage: demo <command>\n\ncommands:\n  run  do it\n"

func inProcess(p fleetcli.Program) fleetcli.Runner {
	return func(args []string) (string, string, int, error) {
		var out, errOut bytes.Buffer
		code, handled := p.Probe(args, &out, &errOut)
		if !handled {
			return "", "", 0, nil
		}
		return out.String(), errOut.String(), code, nil
	}
}

// A consumer's own program passes the shared cases with no executable.
func TestConformance(t *testing.T) {
	for _, p := range []fleetcli.Program{
		{Name: "demo", Version: "v1.2.3", Revision: "0123abc", Usage: usage},
		{Name: "demo", Version: "9f8e7d6c5b4a", Usage: usage}, // revision pin
		{Name: "demo", Usage: usage},                          // unstamped
	} {
		if err := p.Check(inProcess(p)); err != nil {
			t.Errorf("%+v: %v", p, err)
		}
	}
}

func TestUnstampedIsDev(t *testing.T) {
	var out bytes.Buffer
	fleetcli.Program{Name: "demo", Usage: usage}.Probe([]string{"--version"}, &out, nil)
	if out.String() != "demo dev\n" {
		t.Errorf("got %q", out.String())
	}
}

func TestNotAProbe(t *testing.T) {
	p := fleetcli.Program{Name: "demo", Usage: usage}
	for _, args := range [][]string{nil, {"redact", "--version"}, {"-f", "x", "validate"}} {
		if _, handled := p.Probe(args, nil, nil); handled {
			t.Errorf("%v was handled", args)
		}
	}
}
