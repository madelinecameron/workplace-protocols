package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/madelinecameron/workplace-protocols/redact"
)

const secret = "q7Zp2Lx9" + "Vb4Nc8Rt5Wd1"

func redactOut(t *testing.T, input string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := redactCommand(args, strings.NewReader(input), &stdout, &stderr); err != nil {
		t.Fatalf("redact %v: %v", args, err)
	}
	return stdout.String()
}

func TestRedactHidesSecretsInText(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := redactCommand([]string{"--counts"}, strings.NewReader("A=1\nAPI_KEY="+secret+"\n"), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "A=1\nAPI_KEY=[hidden: api_key]\n" || stderr.String() != "api_key: 1\n" {
		t.Errorf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

func TestRedactNeedsNoManifest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var out bytes.Buffer
	if err := run([]string{"redact", "--version"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := json.Unmarshal(out.Bytes(), &version); err != nil || version != redact.Version {
		t.Errorf("printed %q", out.String())
	}
}

func TestRedactJSONLKeepsEachLine(t *testing.T) {
	got := redactOut(t, `{"token":"`+secret+`"}`+"\n\nTOKEN="+secret+"\n"+`{"b":1}`, "--jsonl")
	if want := `{"token":"[hidden: token]"}` + "\n\nTOKEN=[hidden: token]\n" + `{"b":1}`; got != want {
		t.Errorf("got %q", got)
	}
}

func TestRedactJSONLAnswersBeforeTheNextLine(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := redactCommand([]string{"--jsonl"}, inR, outW, io.Discard)
		_ = outW.Close()
		done <- err
	}()
	answers := bufio.NewReader(outR)
	for range 3 {
		if _, err := io.WriteString(inW, `{"a":1}`+"\n"); err != nil {
			t.Fatal(err)
		}
		if line, err := answers.ReadString('\n'); err != nil || line != `{"a":1}`+"\n" {
			t.Fatalf("line = %q, %v", line, err)
		}
	}
	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRedactHookForClaudeKeepsTheShapeOfTheResult(t *testing.T) {
	got := redactOut(t, `{"tool_name":"Bash","tool_response":{"stdout":"TOKEN=`+secret+`","stderr":"","interrupted":false}}`, "--hook", "claude")
	want := `{"hookSpecificOutput":{"hookEventName":"PostToolUse","updatedToolOutput":{"stdout":"TOKEN=[hidden: token]","stderr":"","interrupted":false}}}` + "\n"
	if got != want {
		t.Errorf("got %s", got)
	}
}

func TestRedactHookForCodexReplacesTheResult(t *testing.T) {
	for name, response := range map[string]string{
		"text": `"line 1\nTOKEN=` + secret + `"`,
		"mcp":  `{"content":[{"type":"text","text":"TOKEN=` + secret + `"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var answer struct{ Decision, Reason string }
			if err := json.Unmarshal([]byte(redactOut(t, `{"tool_response":`+response+`}`, "--hook", "codex")), &answer); err != nil {
				t.Fatal(err)
			}
			if answer.Decision != "block" || strings.Contains(answer.Reason, secret) || !strings.Contains(answer.Reason, "TOKEN=[hidden: token]") {
				t.Errorf("answer = %+v", answer)
			}
		})
	}
}

func TestRedactHookSaysNothingWithoutASecret(t *testing.T) {
	for _, client := range []string{"claude", "codex"} {
		for _, payload := range []string{`{"tool_response":{"stdout":"ok"}}`, `{"tool_name":"Bash"}`} {
			if got := redactOut(t, payload, "--hook", client); got != "" {
				t.Errorf("%s: got %q", client, got)
			}
		}
	}
}

func TestRedactRejectsBadInput(t *testing.T) {
	for _, args := range [][]string{{"--hook", "vim"}, {"--hook", "claude"}, {"file.txt"}} {
		if err := redactCommand(args, strings.NewReader("not json"), io.Discard, io.Discard); err == nil {
			t.Errorf("%v should fail", args)
		}
	}
}

func TestRedactEmail(t *testing.T) {
	addr := "user@example.org"
	if got := redactOut(t, addr); got != addr {
		t.Fatal("default changed")
	}
	var out, counts bytes.Buffer
	if err := redactCommand([]string{"--also", "email", "--counts"}, strings.NewReader(addr), &out, &counts); err != nil || out.String() != "[hidden: email]" || counts.String() != "email: 1\n" {
		t.Fatal(err, out.String(), counts.String())
	}
	if got := redactOut(t, `["user@example.org"]`+"\n"+addr, "--jsonl", "--also", "email"); got != `["[hidden: email]"]`+"\n[hidden: email]" {
		t.Fatal(got)
	}
	for _, client := range []string{"claude", "codex"} {
		got := redactOut(t, `{"tool_response":"user@example.org"}`, "--hook", client, "--also", "email")
		if strings.Contains(got, addr) || !strings.Contains(got, "[hidden: email]") {
			t.Fatal(got)
		}
	}
	out.Reset()
	if err := redactCommand([]string{"--also", "unknown"}, strings.NewReader(addr), &out, io.Discard); err == nil || out.Len() != 0 {
		t.Fatal("unknown category accepted")
	}
}
