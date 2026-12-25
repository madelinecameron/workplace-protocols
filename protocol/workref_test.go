package protocol

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

var workRefPattern = regexp.MustCompile(`^work:[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestNewWorkRef(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		ref, err := NewWorkRef()
		if err != nil {
			t.Fatal(err)
		}
		if !workRefPattern.MatchString(ref) {
			t.Fatalf("NewWorkRef() = %q, want work:<lowercase uuidv4>", ref)
		}
		if err := ValidateRef(ref); err != nil {
			t.Fatalf("ValidateRef(%q) = %v", ref, err)
		}
		if seen[ref] {
			t.Fatalf("NewWorkRef() repeated %q", ref)
		}
		seen[ref] = true
	}
}

func TestWorkRefRoundTripsWithLegacyRefs(t *testing.T) {
	work, err := NewWorkRef()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Correlation{
		{CorrelationID: work, CausationID: "mail:message/7"},
		{CorrelationID: "mail:thread/42", CausationID: "mail:message/7"},
		{CorrelationID: "operator:problem/disk-full", CausationID: work},
	} {
		back, err := FromAttributes(c.Attributes())
		if err != nil || back != c {
			t.Fatalf("FromAttributes(%+v.Attributes()) = %+v, %v", c, back, err)
		}
	}
	for _, bad := range []string{"work:", "Work:" + work[5:], "work:a b"} {
		if _, err := FromAttributes(map[string]string{"correlationid": bad}); err == nil {
			t.Fatalf("FromAttributes accepted correlationid %q", bad)
		}
	}
}

// Mint the reference once, when the objective starts, then copy it onto every
// message in the chain.
func ExampleNewWorkRef() {
	work, err := NewWorkRef()
	if err != nil {
		panic(err)
	}
	request := Correlation{CorrelationID: work, CausationID: "mail:message/1"}
	reply := Correlation{CorrelationID: request.CorrelationID, CausationID: "mail:message/2"}
	fmt.Println(request.Validate() == nil, reply.Validate() == nil, reply.CorrelationID == work)
	// Output: true true true
}

func TestInheritOrNewWorkRef(t *testing.T) {
	for _, root := range []string{"operator:482", "mail:thread/42", "work:3f2b8c1e-6a4d-4e9f-b7c2-5d1a0e9f8b6c"} {
		got, err := InheritOrNewWorkRef(root)
		if err != nil || got != root {
			t.Fatalf("InheritOrNewWorkRef(%q) = %q, %v; want it unchanged", root, got, err)
		}
	}
	a, errA := InheritOrNewWorkRef("")
	b, errB := InheritOrNewWorkRef("")
	if errA != nil || errB != nil || !workRefPattern.MatchString(a) || !workRefPattern.MatchString(b) || a == b {
		t.Fatalf("InheritOrNewWorkRef(\"\") twice = %q, %v and %q, %v; want two distinct work refs", a, errA, b, errB)
	}
	for _, tc := range loadCompatCases(t) {
		root := tc.Input["correlationid"]
		if root == "" {
			continue
		}
		got, err := InheritOrNewWorkRef(root)
		if tc.Field == "correlationid" {
			if err == nil || got != "" {
				t.Errorf("%s: InheritOrNewWorkRef = %q, %v; want an error and no reference", tc.Name, got, err)
			}
		} else if err != nil || got != root {
			t.Errorf("%s: InheritOrNewWorkRef = %q, %v; want %q", tc.Name, got, err, root)
		}
	}
}

// TestValidateRefCountsUTF8Bytes covers multibyte references, which the
// ASCII-only fixture does not.
func TestValidateRefCountsUTF8Bytes(t *testing.T) {
	for _, tc := range []struct {
		ref   string
		valid bool
	}{
		{"work:" + strings.Repeat("é", 125), true},        // 255 bytes, 130 characters
		{"work:" + strings.Repeat("é", 125) + "a", false}, // 256 bytes
		{"work:" + strings.Repeat("€", 84), false},        // 257 bytes, 89 characters
	} {
		if err := ValidateRef(tc.ref); (err == nil) != tc.valid {
			t.Errorf("ValidateRef(%d bytes) = %v, want valid=%v", len(tc.ref), err, tc.valid)
		}
	}
}
