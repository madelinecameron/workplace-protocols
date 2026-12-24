package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/madelinecameron/workplace-protocols/policy"
)

// envRegistry names the registry checkout that `policy` reads.
const envRegistry = "WORKPLACE_PROTOCOLS_REGISTRY"

const policyUsage = "usage: policy may <action> <target> [-proof a,b] [-limits-met] | stage <repo> | repos | hard-stops | protected <repo> | tiers | find-hard-stop (text on stdin); flags -registry checkout, -json"

// policyArgs is how many words each policy command takes, its name included.
var policyArgs = map[string]int{"may": 3, "stage": 2, "repos": 1, "hard-stops": 1, "protected": 2, "tiers": 1, "find-hard-stop": 1}

func policyCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("policy", flag.ContinueOnError)
	flags.SetOutput(stderr)
	registry := flags.String("registry", os.Getenv(envRegistry), "registry `checkout`; else $"+envRegistry)
	asJSON := flags.Bool("json", false, "print the answer as JSON")
	proof := flags.String("proof", "", "comma-separated proof the caller has: ticket, signed, backup, cap, own-service, costs-money, spending")
	limitsMet := flags.Bool("limits-met", false, "the caller has proved the action's worded limits are met")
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
	if len(rest) == 0 || policyArgs[rest[0]] != len(rest) {
		return errors.New(policyUsage)
	}
	switch rest[0] {
	case "tiers":
		return printList(stdout, *asJSON, policy.TIERS)
	case "find-hard-stop":
		text, err := io.ReadAll(stdin)
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(stdout).Encode(policy.FindHardStop(string(text)))
		}
		_, err = fmt.Fprintln(stdout, policy.FindHardStop(string(text)))
		return err
	case "may":
		return may(policy.Load(*registry), rest[1], rest[2], *asJSON, *limitsMet, *proof, stdout)
	}
	// stage, repos, protected and hard-stops refuse a file they cannot read, so that
	// a caller never takes "no hard stops" or "nothing protected" from it.
	p := policy.Load(*registry)
	if p.Err() != nil {
		return fmt.Errorf("%s is missing or invalid: %w", policy.File, p.Err())
	}
	switch rest[0] {
	case "stage":
		if *asJSON {
			return json.NewEncoder(stdout).Encode(p.Stage(rest[1]))
		}
		_, err := fmt.Fprintln(stdout, p.Stage(rest[1]))
		return err
	case "repos":
		return printList(stdout, *asJSON, p.Repos())
	case "protected":
		return printList(stdout, *asJSON, p.Protected(rest[1]))
	}
	stops := p.HardStops()
	if *asJSON {
		if stops == nil {
			stops = []policy.HardStop{}
		}
		return json.NewEncoder(stdout).Encode(stops)
	}
	for _, s := range stops {
		if _, err := fmt.Fprintf(stdout, "%s: %s\n", s.Name, s.Text); err != nil {
			return err
		}
	}
	return nil
}

// printList prints one item a line, or a JSON array.
func printList(stdout io.Writer, asJSON bool, items []string) error {
	if asJSON {
		if items == nil {
			items = []string{}
		}
		return json.NewEncoder(stdout).Encode(items)
	}
	if len(items) == 0 {
		return nil
	}
	_, err := fmt.Fprintln(stdout, strings.Join(items, "\n"))
	return err
}

func may(p *policy.Policy, action, target string, asJSON, limitsMet bool, proof string, stdout io.Writer) error {
	d := p.May(action, target, strings.FieldsFunc(proof, func(r rune) bool { return r == ',' })...)
	if asJSON {
		if err := json.NewEncoder(stdout).Encode(d); err != nil {
			return err
		}
	} else if _, err := fmt.Fprintf(stdout, "allowed: %t\ntier: %s\nlimits: %s\ncheck limits: %t\nreason: %s\nhard stop: %s\n",
		d.Allowed, d.Tier, d.Limits, d.CheckLimits, d.Reason, d.HardStop); err != nil {
		return err
	}
	if d.CheckLimits && !limitsMet {
		return errors.New("allowed only within limits the reader cannot check: prove they are met and pass -limits-met, or ask the owner")
	}
	return nil
}
