package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/madelinecameron/workplace-protocols/policy"
)

// envRegistry names the registry checkout that `policy` reads.
const envRegistry = "WORKPLACE_PROTOCOLS_REGISTRY"

func policyCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("policy", flag.ContinueOnError)
	flags.SetOutput(stderr)
	registry := flags.String("registry", os.Getenv(envRegistry), "registry `checkout`; else $"+envRegistry)
	asJSON := flags.Bool("json", false, "print the answer as JSON")
	// Flags may come before or after the positional arguments.
	var rest []string
	for {
		if err := flags.Parse(args); err != nil {
			return err
		}
		if flags.NArg() == 0 {
			break
		}
		rest = append(rest, flags.Arg(0))
		args = flags.Args()[1:]
	}
	if len(rest) != 3 || rest[0] != "may" {
		return errors.New("usage: policy may <action> <target> [-registry checkout] [-json]")
	}
	d := policy.Load(*registry).May(rest[1], rest[2])
	if *asJSON {
		return json.NewEncoder(stdout).Encode(d)
	}
	_, err := fmt.Fprintf(stdout, "allowed: %t\ntier: %s\nlimits: %s\nreason: %s\nhard stop: %s\n",
		d.Allowed, d.Tier, d.Limits, d.Reason, d.HardStop)
	return err
}
