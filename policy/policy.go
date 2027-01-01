// Package policy reads what agents may do from the registry's
// ops/review-policy.yaml, so no service keeps a copy of it. It reads the
// registry checkout it is given. A file that is missing or invalid means
// "ask", never "allowed".
//
// clients/python/policy.py is the same reader for Python. Both pass
// testdata/cases.json.
package policy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// TIERS runs from the least free tier to the freest.
var TIERS = []string{"ask", "act_notify", "silent"}

// File is the policy file's path inside a registry checkout.
const File = "ops/review-policy.yaml"

// Decision answers May. Tier is the freest tier the action may have; it is
// "ask" when Allowed is false. CheckLimits is true when Allowed and the action
// has Limits text that May did not check: Allowed with CheckLimits is not a
// yes, and the caller must prove the limits are met, or ask. HardStop names
// the hard stop that applies, if one does.
type Decision struct {
	Allowed     bool   `json:"allowed"`
	Tier        string `json:"tier"`
	Limits      string `json:"limits"`
	CheckLimits bool   `json:"check_limits"`
	Reason      string `json:"reason"`
	HardStop    string `json:"hard_stop"`
}

// HardStop is one hard stop: an agent stops and asks the owner, naming it.
type HardStop struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

type action struct {
	Ceiling string `yaml:"ceiling"`
	Scope   struct {
		Stage        string `yaml:"stage"`
		Repositories map[string]struct {
			Paths []string `yaml:"paths"`
		} `yaml:"repositories"`
	} `yaml:"scope"`
	Except   []string `yaml:"except"`
	Does     string   `yaml:"does"`
	Limits   string   `yaml:"limits"`
	HardStop string   `yaml:"hard_stop"`
	Guard    *struct {
		What string `yaml:"what"`
		Live bool   `yaml:"live"`
	} `yaml:"guard"`
}

// Policy is the parsed file. Load never returns nil.
type Policy struct {
	err       error
	repos     map[string]string
	actions   map[string]action
	order     []string
	protected []string
}

// Registry is the repo whose files the unqualified entries of `protected:`
// name. An entry owner/repo:pattern names a file of another repo.
const Registry = "madelinecameron/registry"

// Load reads <registry>/ops/review-policy.yaml. When it cannot, the Policy
// answers "ask" to every May and Err says why.
func Load(registry string) *Policy {
	p := &Policy{}
	p.err = p.read(filepath.Join(registry, File))
	return p
}

func (p *Policy) read(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc struct {
		Repos map[string]struct {
			Stage string `yaml:"stage"`
		} `yaml:"repos"`
		Actions   yaml.Node `yaml:"actions"`
		Protected []string  `yaml:"protected"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if doc.Repos == nil {
		return errors.New("no repos mapping")
	}
	if doc.Actions.Kind != yaml.MappingNode {
		return errors.New("no actions mapping")
	}
	p.repos = map[string]string{}
	for repo, r := range doc.Repos {
		p.repos[repo] = r.Stage
	}
	p.protected = doc.Protected
	p.actions = map[string]action{}
	for i := 0; i+1 < len(doc.Actions.Content); i += 2 {
		var a action
		if err := doc.Actions.Content[i+1].Decode(&a); err != nil {
			return err
		}
		name := doc.Actions.Content[i].Value
		p.actions[name] = a
		p.order = append(p.order, name)
	}
	return nil
}

// Err is why the file could not be read, or nil.
func (p *Policy) Err() error { return p.err }

// Stage defaults unlisted repositories to internal only after a successful load.
func (p *Policy) Stage(repo string) string {
	if p.err != nil || p.repos == nil {
		return "live"
	}
	s, listed := p.repos[repo]
	if !listed {
		for name, stage := range p.repos {
			if strings.EqualFold(name, repo) {
				s, listed = stage, true
				break
			}
		}
		if !listed {
			return "internal"
		}
	}
	if s == "" {
		return "live"
	}
	return s
}

// Repos lists the repos in the file's `repos:`, sorted.
func (p *Policy) Repos() []string {
	out := make([]string, 0, len(p.repos))
	for r := range p.repos {
		out = append(out, r)
	}
	slices.Sort(out)
	return out
}

// HardStops lists the hard stops in file order.
func (p *Policy) HardStops() []HardStop {
	var out []HardStop
	for _, name := range p.order {
		if text := p.actions[name].HardStop; text != "" {
			out = append(out, HardStop{name, text})
		}
	}
	return out
}

// Protected lists the `protected:` patterns for the repo's files, in file
// order: a change to a matching file waits for the owner. A pattern is a shell
// glob, matched as Python's fnmatch.fnmatchcase matches it, so `*` crosses
// `/`. An entry narrowed to a key with `#` names part of a file, so it is left
// out.
func (p *Policy) Protected(repo string) []string {
	var out []string
	for _, e := range p.protected {
		if strings.Contains(e, "#") {
			continue
		}
		r, pattern, ok := strings.Cut(e, ":")
		if !ok {
			r, pattern = Registry, e
		}
		if strings.EqualFold(r, repo) {
			out = append(out, pattern)
		}
	}
	return out
}

func ask(reason string) Decision { return Decision{Tier: "ask", Reason: reason} }

// May says whether an agent may take the action on the target. The target is
// a repo (owner/repo), a repo and path (owner/repo:path) or a machine name,
// whichever the action's scope and except list are written in. The proof is
// what the caller has shown: "ticket" (an approved ticket names it), "signed"
// (a change signed by an owner machine), "backup" (a checked backup), "cap"
// (the key has a monthly cap), "own-service" (the key is for one of the company's own
// services, not a customer, bank, Stripe or personal one), "costs-money" and "spending" (the spending
// permission covers it). limitRefusal refuses the five actions whose limits
// the proof does not meet. The rest of the limits, in words, are returned for
// the caller to check.
func (p *Policy) May(name, target string, proof ...string) Decision {
	if p.err != nil {
		return ask(File + " is missing or invalid")
	}
	a, ok := p.actions[name]
	if !ok {
		return ask("the policy has no action " + name)
	}
	if a.HardStop != "" {
		d := ask(name + " is a hard stop: ask the owner")
		d.HardStop = name
		return d
	}
	denied := func(reason string) Decision {
		d := ask(reason)
		d.Limits = a.Limits
		return d
	}
	for _, e := range a.Except {
		if e == target {
			d := denied(fmt.Sprintf("%s never acts on %s", name, target))
			d.HardStop = p.stopNaming(target)
			return d
		}
	}
	repo, path, _ := strings.Cut(target, ":")
	if repos := a.Scope.Repositories; repos != nil {
		r, ok := repos[repo]
		if !ok {
			return denied(fmt.Sprintf("%s is not listed for %s", repo, name))
		}
		if len(r.Paths) > 0 && !slices.Contains(r.Paths, path) {
			return denied(fmt.Sprintf("%s may not touch %q in %s", name, path, repo))
		}
	}
	if s := a.Scope.Stage; s != "" && p.Stage(repo) != s {
		return denied(fmt.Sprintf("%s is at stage %s, not %s", repo, p.Stage(repo), s))
	}
	if g := a.Guard; g != nil && !g.Live {
		return denied("its guard is not live: " + g.What)
	}
	if why := limitRefusal(name, target, proof); why != "" {
		d := denied(why)
		return d
	}
	reason := name + " is allowed"
	if a.Does != "" {
		reason = a.Does + " is allowed"
	}
	// adopt-repo and drop-database have no limit left that limitRefusal did not check.
	checked := name == "adopt-repo" || name == "drop-database"
	return Decision{Allowed: true, Tier: a.Ceiling, Limits: a.Limits, CheckLimits: a.Limits != "" && !checked, Reason: reason}
}

// limitRefusal is why the proof does not meet the limit of adopt-repo,
// create-private-repo, drop-database, issue-service-key or create-machine, or
// "" when it does or the action is another.
func limitRefusal(name, target string, proof []string) string {
	has := func(what string) bool { return slices.Contains(proof, what) }
	owner, _, _ := strings.Cut(Registry, "/")
	if (name == "adopt-repo" || name == "create-private-repo") && !strings.HasPrefix(target, owner+"/") {
		return fmt.Sprintf("%s is not a repo the company owns", target)
	}
	switch {
	case name == "create-private-repo" && !has("ticket") && !has("signed"):
		return "a private repo needs an approved ticket or a change signed by an owner machine"
	case name == "drop-database" && (!has("ticket") || !has("backup")):
		return "a database is dropped only when an approved ticket names it, after a checked backup"
	case name == "issue-service-key" && !has("own-service"):
		return fmt.Sprintf("%s is not shown to be a key of the company's own services", target)
	case name == "issue-service-key" && target == "litellm" && !has("cap"):
		return "a LiteLLM key needs a monthly cap"
	case name == "create-machine" && has("costs-money") && !has("spending"):
		return "a machine that costs money needs the spending permission"
	}
	return ""
}

// stopNaming is the first hard stop whose text mentions the target, such as
// "Vault", or "".
func (p *Policy) stopNaming(target string) string {
	for _, s := range p.HardStops() {
		if strings.Contains(strings.ToLower(s.Text), strings.ToLower(target)) {
			return s.Name
		}
	}
	return ""
}

// keywords: the standing permissions of 2026-12-23 let agents handle keys for
// the company's own services, create a machine and adopt a repo, so those do
// not match. A key of a customer, a bank, Stripe or the owner still does.
var keywords = regexp.MustCompile(`(?i)\b(` +
	`billing|invoice|payment|budget|paid (account|plan)|provision\w*` +
	`|customers?|bank\w*|stripe|personal accounts?|oauth|consent screens?|sign-?in screens?` +
	`|drop (the )?(database|table|role)|delete (the )?backups?|destructive migration` +
	`|feature flag|rollout|tailnet polic\w+|tailnet-policy|restart\w* vault` +
	`|DELEGATION\.md|review-policy\.yaml` +
	`|send (an )?email` +
	`)\b`)

// FindHardStop is the first hard-stop phrase in an issue's title and body, or
// "". It is a keyword check, moved here from factory's lib/factory/delegation.py.
func FindHardStop(text string) string {
	return keywords.FindString(text)
}
