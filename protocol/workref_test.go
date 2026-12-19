package protocol

import (
	"fmt"
	"regexp"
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
