package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/madelinecameron/workplace-protocols/redact"
)

func redactCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("redact", flag.ContinueOnError)
	flags.SetOutput(stderr)
	also := flags.String("also", "", "extra category to hide: email")
	hook := flags.String("hook", "", "answer a PostToolUse hook of this `client`: claude or codex")
	jsonl := flags.Bool("jsonl", false, "read and write one JSON document per line")
	version := flags.Bool("version", false, "print the version of the rules")
	showCounts := flags.Bool("counts", false, "print what was hidden, by kind, to stderr")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("redact reads stdin and takes no argument: %q", flags.Arg(0))
	}

	var profile redact.Profile
	switch *also {
	case "":
	case "email":
		profile = redact.With(redact.Email)
	default:
		return errors.New("unknown redaction category (expected email)")
	}
	var total redact.Counts
	var err error
	switch {
	case *version:
		_, err = fmt.Fprintln(stdout, redact.Version)
		return err
	case *hook != "":
		total, err = redactHook(*hook, stdin, stdout, profile)
	case *jsonl:
		total, err = redactLines(stdin, stdout, profile)
	default:
		var text []byte
		if text, err = io.ReadAll(stdin); err != nil {
			return err
		}
		var hidden string
		hidden, total = profile.String(string(text))
		_, err = io.WriteString(stdout, hidden)
	}
	if err == nil && *showCounts {
		_, err = fmt.Fprintln(stderr, total)
	}
	return err
}

func redactLines(stdin io.Reader, stdout io.Writer, profile redact.Profile) (redact.Counts, error) {
	total := redact.Counts{}
	in := bufio.NewReader(stdin)
	for {
		line, readErr := in.ReadBytes('\n')
		if len(line) > 0 {
			body := bytes.TrimSuffix(line, []byte("\n"))
			end := line[len(body):]
			hidden, counts, err := profile.JSON(body)
			if err != nil {
				var text string
				text, counts = profile.String(string(body))
				hidden = []byte(text)
			}
			for kind, n := range counts {
				total[kind] += n
			}
			if _, err := stdout.Write(append(bytes.Clone(hidden), end...)); err != nil {
				return total, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return total, nil
		}
		if readErr != nil {
			return total, readErr
		}
	}
}

// redactHook prints the answer that makes the client show the model the tool
// result without its secrets. It prints nothing when there is no secret.
func redactHook(client string, stdin io.Reader, stdout io.Writer, profile redact.Profile) (redact.Counts, error) {
	if client != "claude" && client != "codex" {
		return nil, fmt.Errorf("unknown hook client %q: claude or codex", client)
	}
	var payload struct {
		ToolResponse json.RawMessage `json:"tool_response"`
	}
	if err := json.NewDecoder(stdin).Decode(&payload); err != nil {
		return nil, fmt.Errorf("read the hook payload: %w", err)
	}
	if len(payload.ToolResponse) == 0 {
		return redact.Counts{}, nil
	}
	hidden, counts, err := profile.JSON(payload.ToolResponse)
	if err != nil || len(counts) == 0 {
		return counts, err
	}
	var answer any
	if client == "claude" {
		answer = map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName": "PostToolUse", "updatedToolOutput": json.RawMessage(hidden),
		}}
	} else {
		text := string(hidden)
		var plain string
		if json.Unmarshal(hidden, &plain) == nil {
			text = plain
		}
		answer = map[string]any{
			"decision": "block",
			"reason":   "The tool ran. Its output, with secrets hidden (" + counts.String() + "):\n" + text,
		}
	}
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	return counts, enc.Encode(answer)
}
