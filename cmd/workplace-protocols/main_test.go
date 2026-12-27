package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/madelinecameron/workplace-protocols/fleetcli"
)

var example = filepath.Join("..", "..", "examples", "workplace-protocols.yaml")

func TestValidateTheShippedExample(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-f", example, "validate"}, &stdout, &stderr); err != nil {
		t.Fatalf("validate: %v\n%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "is valid: 3 tools, 5 MCP servers, 2 services") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRejectsUnknownCommandsAndClients(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"-f", example, "deploy"}, &out, &out); err == nil {
		t.Fatal("an unknown command should fail")
	}
	if err := run([]string{"-f", example, "render", "vim"}, &out, &out); err == nil {
		t.Fatal("an unknown client should fail")
	}
}

func TestRenderClaudeWithValuesLeavesOutServersStillMissingOne(t *testing.T) {
	values := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(values, []byte(`{"OTHER": "x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err := run([]string{"-f", example, "-values", values, "render", "claude"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "mailbox (needs MAILBOX_TOKEN)") {
		t.Fatalf("error = %v, want mailbox named as missing MAILBOX_TOKEN", err)
	}
	if strings.Contains(stdout.String(), "mailbox") || !strings.Contains(stdout.String(), "playwright") {
		t.Fatalf("stdout = %s", stdout.String())
	}

	if err := os.WriteFile(values, []byte(`{"MAILBOX_TOKEN": "s3cret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := run([]string{"-f", example, "-values", values, "render", "claude"}, &stdout, &stderr); err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(stdout.String(), `"Bearer s3cret"`) {
		t.Fatalf("stdout = %s, want the value filled in", stdout.String())
	}
}

func TestListPrintsEveryEntry(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-f", example, "list", "-json"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 {
		t.Fatalf("rows = %d, want 5", len(rows))
	}
}

func TestServersJSONSeparatesWhatClaudeNeeds(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-f", example, "servers", "-json"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Name        string   `json:"name"`
		Needs       []string `json:"needs"`
		ClaudeNeeds []string `json:"claude_needs"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Name == "mailbox" && (len(r.Needs) != 1 || len(r.ClaudeNeeds) != 1) {
			t.Fatalf("mailbox = %+v", r)
		}
	}
}

func TestPolicyMayMatchesCases(t *testing.T) {
	data, err := os.ReadFile("../../policy/testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Cases []struct {
			Name     string          `json:"name"`
			Registry string          `json:"registry"`
			Action   string          `json:"action"`
			Target   string          `json:"target"`
			Proof    []string        `json:"proof"`
			Want     json.RawMessage `json:"want"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases.Cases {
		t.Run(c.Name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			dir := "../../policy/testdata/" + c.Registry
			args := []string{"policy", "may", c.Action, c.Target, "-registry", dir, "-json", "-proof", strings.Join(c.Proof, ",")}
			err := run(args, &out, &errOut)
			var want map[string]any
			if err := json.Unmarshal(c.Want, &want); err != nil {
				t.Fatal(err)
			}
			if want["check_limits"] == true {
				if err == nil {
					t.Fatal("exit 0 without -limits-met")
				}
				out.Reset()
				err = run(append(args, "-limits-met"), &out, &errOut)
			}
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestPolicyReadsMatchCases(t *testing.T) {
	data, err := os.ReadFile("../../policy/testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Stages    map[string]string   `json:"stages"`
		HardStops []string            `json:"hard_stops"`
		Protected map[string][]string `json:"protected"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	dir := "../../policy/testdata/registry"
	read := func(args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if err := run(append([]string{"policy", "-registry", dir}, args...), &out, &errOut); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}
	for repo, want := range cases.Stages {
		if got := read("stage", repo); got != want+"\n" {
			t.Errorf("stage %s = %q, want %q", repo, got, want)
		}
		if got := read("stage", repo, "-json"); got != `"`+want+`"`+"\n" {
			t.Errorf("stage %s -json = %q, want %q", repo, got, want)
		}
	}
	for repo, want := range cases.Protected {
		var got []string
		if err := json.Unmarshal([]byte(read("protected", repo, "-json")), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("protected %s = %v, want %v", repo, got, want)
		}
	}
	var stops []struct{ Name, Text string }
	if err := json.Unmarshal([]byte(read("hard-stops", "-json")), &stops); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range stops {
		names = append(names, s.Name)
	}
	if !reflect.DeepEqual(names, cases.HardStops) {
		t.Errorf("hard-stops = %v, want %v", names, cases.HardStops)
	}
	var repos []string
	if err := json.Unmarshal([]byte(read("repos", "-json")), &repos); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(repos, "madelinecameron/valetbird") || slices.Contains(repos, "someone/unlisted") {
		t.Errorf("repos = %v", repos)
	}
	if got := read("tiers"); got != "ask\nact_notify\nsilent\n" {
		t.Errorf("tiers = %q", got)
	}
	var out bytes.Buffer
	if err := run([]string{"policy", "-registry", "no-such-dir", "hard-stops"}, &out, &out); err == nil {
		t.Error("hard-stops read a missing file without an error")
	}
}

func TestPolicyFindHardStopMatchesCases(t *testing.T) {
	data, err := os.ReadFile("../../policy/testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Keywords map[string]string `json:"keywords"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for text, want := range cases.Keywords {
		var out bytes.Buffer
		if err := policyCommand([]string{"find-hard-stop"}, strings.NewReader(text), &out, &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != want+"\n" {
			t.Errorf("find-hard-stop %q = %q, want %q", text, out.String(), want)
		}
		out.Reset()
		if err := policyCommand([]string{"find-hard-stop", "-json"}, strings.NewReader(text), &out, &out); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got != want {
			t.Errorf("find-hard-stop -json %q = %q, want %q", text, out.String(), want)
		}
	}
}

// buildArtifact builds the command as the release does, stamped with ldflags.
func buildArtifact(t *testing.T, ldflags string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workplace-protocols")
	out, err := exec.Command("go", "build", "-ldflags", ldflags, "-o", path, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return path
}

func TestArtifactProbes(t *testing.T) {
	manifest := filepath.Join(t.TempDir(), "wp.yaml")
	if err := os.WriteFile(manifest, []byte("toolchain:\n  tools:\n    - name: wp\n      version: v9.9.9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, ldflags string
		want          fleetcli.Program
	}{
		{"tag", "-X main.Version=v0.4.2 -X main.version=v0.4.2 -X main.Revision=0123456789abcdef",
			fleetcli.Program{Name: "workplace-protocols", Version: "v0.4.2", Revision: "0123456789abcdef"}},
		{"revision pin", "-X main.Version=0123456789ab",
			fleetcli.Program{Name: "workplace-protocols", Version: "0123456789ab"}},
		{"unstamped", "-s",
			fleetcli.Program{Name: "workplace-protocols"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.want.Usage = program().Usage
			// The desired manifest pin does not change what the artifact reports.
			r := fleetcli.ExecRunner{Path: buildArtifact(t, c.ldflags), Env: []string{"WORKPLACE_PROTOCOLS_FILE=" + manifest}}
			if err := c.want.Check(r.Run); err != nil {
				t.Error(err)
			}
		})
	}
}
