package outcome_test

import (
	"fmt"
	"time"

	"github.com/madelinecameron/workplace-protocols/protocol/outcome"
)

// Count release attempts for one day. The caller has already chosen which
// sources are authoritative and passes one NativeRef per attempt and target.
func Example() {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	t := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }
	root := "work:7c0e5a4e-3b9d-4f1a-9c2e-5d8b1f6a2c47"

	obs := []outcome.Observation{
		// Attempt 1 failed, and its webhook was delivered twice.
		{Source: "deploy", NativeRef: "deploy:attempt/1/target/eu", Outcome: "failed", ObservedAt: t(9), OccurredAt: t(9), CorrelationID: root},
		{Source: "deploy", NativeRef: "deploy:attempt/1/target/eu", Outcome: "failed", ObservedAt: t(10), OccurredAt: t(9), CorrelationID: root},
		// The retry, attempt 2, succeeded with evidence.
		{Source: "deploy", NativeRef: "deploy:attempt/2/target/eu", Outcome: "succeeded", ObservedAt: t(11), EvidenceRef: "ci:run/42", CorrelationID: root},
		// A success claimed without evidence.
		{Source: "deploy", NativeRef: "deploy:attempt/3/target/us", Outcome: "succeeded", ObservedAt: t(12)},
	}
	s := outcome.Reduce(obs, outcome.Window{Start: day, End: day.AddDate(0, 0, 1)})

	for _, u := range s.Units {
		fmt.Println(u.NativeRef, u.State, u.Reasons)
	}
	rate, ok := s.Rate(outcome.Succeeded)
	fmt.Printf("succeeded %d of %d (%.2f, measured %v); duplicates %d, unlinked %d\n",
		s.Counts[outcome.Succeeded], len(s.Units), rate, ok, s.Duplicates, s.Unlinked)
	// Output:
	// deploy:attempt/1/target/eu failed []
	// deploy:attempt/2/target/eu succeeded []
	// deploy:attempt/3/target/us unknown [missing_evidence]
	// succeeded 1 of 3 (0.33, measured true); duplicates 1, unlinked 1
}
