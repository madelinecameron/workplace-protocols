package fleetcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Runner runs the tool with args and returns what it printed and its exit
// code. Use ExecRunner for a built artifact, or wrap Program.Probe.
type Runner func(args []string) (stdout, stderr string, code int, err error)

// Check runs the conformance cases against run and returns the first
// failure.
func (p Program) Check(run Runner) error {
	name, version := p.Name, p.version()
	line := name + " " + version + "\n"
	cases := []struct {
		args   []string
		code   int
		stdout func(string) bool
		stderr func(string) bool
	}{
		{[]string{"--version"}, 0, equal(line), empty},
		{[]string{"--version", "--json"}, 0, p.isVersionJSON, empty},
		{[]string{"--help"}, 0, isUsage, empty},
		{[]string{"-h"}, 0, isUsage, empty},
		{[]string{"--version", "--help"}, 2, empty, isUsage},
		{[]string{"--version", "extra"}, 2, empty, isUsage},
		{[]string{"--help", "--json"}, 2, empty, isUsage},
		{[]string{"--json"}, 2, empty, isUsage},
		{[]string{"--version", "--version"}, 2, empty, isUsage},
		{[]string{"--help", "-h"}, 2, empty, isUsage},
		{[]string{"--version", "--json", "--json"}, 2, empty, isUsage},
	}
	for _, c := range cases {
		stdout, stderr, code, err := run(c.args)
		if err != nil {
			return fmt.Errorf("%v: %w", c.args, err)
		}
		if code != 0 && c.code == 0 || code == 0 && c.code != 0 {
			return fmt.Errorf("%v: exit %d, want %d", c.args, code, c.code)
		}
		if !c.stdout(stdout) {
			return fmt.Errorf("%v: unexpected stdout %q", c.args, stdout)
		}
		if !c.stderr(stderr) {
			return fmt.Errorf("%v: unexpected stderr %q", c.args, stderr)
		}
	}
	return nil
}

func equal(want string) func(string) bool { return func(s string) bool { return s == want } }
func empty(s string) bool                 { return s == "" }

func isUsage(s string) bool {
	return strings.Contains(s, "usage:") && strings.Contains(s, "commands:")
}

func (p Program) isVersionJSON(s string) bool {
	if !strings.HasSuffix(s, "\n") || strings.Count(s, "\n") != 1 {
		return false
	}
	var got map[string]string
	if json.Unmarshal([]byte(s), &got) != nil {
		return false
	}
	want := map[string]string{"name": p.Name, "version": p.version()}
	if p.Revision != "" {
		want["revision"] = p.Revision
	}
	if len(got) != len(want) {
		return false
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

// ExecRunner runs the executable at Path with an empty home, a closed stdin
// and only Env in its environment, in an empty directory, and gives up after
// five seconds.
type ExecRunner struct {
	Path string
	Env  []string
}

// Run implements Runner.
func (e ExecRunner) Run(args []string) (string, string, int, error) {
	dir, err := os.MkdirTemp("", "fleetcli")
	if err != nil {
		return "", "", 0, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.Path, args...)
	cmd.Dir = dir
	cmd.Env = append([]string{"HOME=" + dir}, e.Env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		return stdout.String(), stderr.String(), exit.ExitCode(), nil
	}
	if err != nil {
		return "", "", 0, err
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		return "", "", 0, fmt.Errorf("%v wrote files", args)
	}
	return stdout.String(), stderr.String(), 0, nil
}
