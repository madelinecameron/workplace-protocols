package policy_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/madelinecameron/workplace-protocols/policy"
)

// Cases is shared with the Python reader and the command.
type Cases struct {
	Stages    map[string]string   `json:"stages"`
	HardStops []string            `json:"hard_stops"`
	Keywords  map[string]string   `json:"keywords"`
	Protected map[string][]string `json:"protected"`
	Cases     []struct {
		Name     string          `json:"name"`
		Registry string          `json:"registry"`
		Action   string          `json:"action"`
		Target   string          `json:"target"`
		Proof    []string        `json:"proof"`
		Want     policy.Decision `json:"want"`
	} `json:"cases"`
}

func TestMissingInventory(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, policy.File)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("actions: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := policy.Load(root)
	if p.Err() == nil || p.Stage("someone/unlisted") != "live" {
		t.Fatal("missing inventory must not grant internal authority")
	}
}

func loadCases(t *testing.T) Cases {
	t.Helper()
	data, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c Cases
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMay(t *testing.T) {
	for _, c := range loadCases(t).Cases {
		t.Run(c.Name, func(t *testing.T) {
			got := policy.Load(filepath.Join("testdata", c.Registry)).May(c.Action, c.Target, c.Proof...)
			if got != c.Want {
				t.Errorf("May(%q, %q) = %+v, want %+v", c.Action, c.Target, got, c.Want)
			}
		})
	}
}

func TestStageAndHardStops(t *testing.T) {
	cases := loadCases(t)
	p := policy.Load("testdata/registry")
	if got := p.Stage("MadelineCameron/IffNot"); got != "live" {
		t.Errorf("mixed-case stage = %q, want live", got)
	}
	if p.Err() != nil {
		t.Fatal(p.Err())
	}
	for repo, want := range cases.Stages {
		if got := p.Stage(repo); got != want {
			t.Errorf("Stage(%q) = %q, want %q", repo, got, want)
		}
	}
	var names []string
	for _, s := range p.HardStops() {
		if s.Text == "" {
			t.Errorf("hard stop %q has no text", s.Name)
		}
		names = append(names, s.Name)
	}
	if !slices.Equal(names, cases.HardStops) {
		t.Errorf("HardStops names = %v, want %v", names, cases.HardStops)
	}
	if !slices.Equal(policy.TIERS, []string{"ask", "act_notify", "silent"}) {
		t.Errorf("TIERS = %v", policy.TIERS)
	}
}

func TestFindHardStop(t *testing.T) {
	for text, want := range loadCases(t).Keywords {
		if got := policy.FindHardStop(text); got != want {
			t.Errorf("FindHardStop(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestRepos(t *testing.T) {
	repos := policy.Load("testdata/registry").Repos()
	for repo, want := range loadCases(t).Stages {
		if got := slices.Contains(repos, repo); got != (repo != "someone/unlisted") {
			t.Errorf("Repos() has %q = %t, stage %s", repo, got, want)
		}
	}
}

func TestProtected(t *testing.T) {
	p := policy.Load("testdata/registry")
	for repo, want := range loadCases(t).Protected {
		if got := p.Protected(repo); !slices.Equal(got, want) {
			t.Errorf("Protected(%q) = %v, want %v", repo, got, want)
		}
	}
}

func TestStageWithoutPolicy(t *testing.T) {
	if got := policy.Load(t.TempDir()).Stage("someone/unlisted"); got != "live" {
		t.Fatalf("stage without policy = %q", got)
	}
}
