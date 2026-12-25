package protocol

import (
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"
)

// compatCase is one entry of testdata/correlation_cases.json. Field names the
// first field Validate rejects; it is empty for valid cases.
type compatCase struct {
	Name  string            `json:"name"`
	Valid bool              `json:"valid"`
	Field string            `json:"field"`
	Input map[string]string `json:"input"`
}

func loadCompatCases(t *testing.T) []compatCase {
	t.Helper()
	data, err := os.ReadFile("testdata/correlation_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Version string       `json:"version"`
		Cases   []compatCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != Version {
		t.Fatalf("fixture version = %q, want %q", doc.Version, Version)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}
	return doc.Cases
}

func TestCompatibilityCases(t *testing.T) {
	for _, tc := range loadCompatCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			raw, err := json.Marshal(tc.Input)
			if err != nil {
				t.Fatal(err)
			}
			var c Correlation
			if err := json.Unmarshal(raw, &c); err != nil {
				t.Fatal(err)
			}
			if tc.Valid {
				checkValidCase(t, tc, c)
			} else {
				checkInvalidCase(t, tc, c)
			}
		})
	}
}

func checkValidCase(t *testing.T, tc compatCase, c Correlation) {
	t.Helper()
	want := Correlation{
		CorrelationID: tc.Input["correlationid"],
		CausationID:   tc.Input["causationid"],
		SessionID:     tc.Input["sessionid"],
	}
	if c != want {
		t.Fatalf("decoded %+v, want %+v", c, want)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	if attrs := c.Attributes(); !maps.Equal(attrs, tc.Input) {
		t.Fatalf("Attributes() = %v, want %v", attrs, tc.Input)
	}
	back, err := FromAttributes(tc.Input)
	if err != nil || back != c {
		t.Fatalf("FromAttributes = %+v, %v; want %+v", back, err, c)
	}
	out, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var reencoded map[string]string
	if err := json.Unmarshal(out, &reencoded); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(reencoded, tc.Input) {
		t.Fatalf("json.Marshal = %s, want %v", out, tc.Input)
	}
}

func checkInvalidCase(t *testing.T, tc compatCase, c Correlation) {
	t.Helper()
	if tc.Field == "" {
		t.Fatal("invalid case does not name a field")
	}
	prefix := "protocol: " + tc.Field + ":"
	if err := c.Validate(); err == nil || !strings.HasPrefix(err.Error(), prefix) {
		t.Fatalf("Validate() = %v, want an error starting %q", err, prefix)
	}
	if _, err := FromAttributes(tc.Input); err == nil || !strings.HasPrefix(err.Error(), prefix) {
		t.Fatalf("FromAttributes() error = %v, want an error starting %q", err, prefix)
	}
}

// TestCompatibilityCasesCoverTheByteLimit keeps the boundary samples honest:
// the fixture must hold ASCII references of exactly 255 and 256 bytes.
func TestCompatibilityCasesCoverTheByteLimit(t *testing.T) {
	seen := map[int]bool{}
	for _, tc := range loadCompatCases(t) {
		for _, v := range tc.Input {
			seen[len(v)] = true
		}
	}
	for _, n := range []int{255, 256} {
		if !seen[n] {
			t.Errorf("no reference of exactly %d bytes in the fixture", n)
		}
	}
}
