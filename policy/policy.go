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
	err     error
	repos   map[string]string
	actions map[string]action
	order   []string
}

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
		Actions yaml.Node `yaml:"actions"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if doc.Actions.Kind != yaml.MappingNode {
		return errors.New("no actions mapping")
	}
	p.repos = map[string]string{}
	for repo, r := range doc.Repos {
		p.repos[repo] = r.Stage
	}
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

// Stage is the repo's stage in the file. A repo that is not listed, or a file
// that cannot be read, gives "live".
func (p *Policy) Stage(repo string) string {
	if s := p.repos[repo]; s != "" {
		return s
	}
	return "live"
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

func ask(reason string) Decision { return Decision{Tier: "ask", Reason: reason} }

// May says whether an agent may take the action on the target. The target is
// a repo (owner/repo), a repo and path (owner/repo:path) or a machine name,
// whichever the action's scope and except list are written in. The limits the
// file only describes in words are returned for the caller to check.
func (p *Policy) May(name, target string) Decision {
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
	reason := name + " is allowed"
	if a.Does != "" {
		reason = a.Does + " is allowed"
	}
	return Decision{Allowed: true, Tier: a.Ceiling, Limits: a.Limits, CheckLimits: a.Limits != "", Reason: reason}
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

var keywords = regexp.MustCompile(`(?i)\b(` +
	`billing|invoice|payment|budget|paid (account|plan)|provision\w*` +
	`|credentials?|secrets?|api keys?|rotat\w+ (the |a )?(key|token|secret)|revok\w+|oauth` +
	`|drop (the )?(database|table|role)|delete (the )?backups?|destructive migration` +
	`|feature flag|rollout|tailnet polic\w+|tailnet-policy|restart vault` +
	`|DELEGATION\.md|review-policy\.yaml` +
	`|send (an )?email|customers?` +
	`)\b`)

// FindHardStop is the first hard-stop phrase in an issue's title and body, or
// "". It is a keyword check, moved here from factory's lib/factory/delegation.py.
func FindHardStop(text string) string {
	return keywords.FindString(text)
}
